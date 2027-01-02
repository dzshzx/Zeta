package prompt

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func busLine(body bridgeproto.Body) string {
	raw, err := bridgeproto.EncodeFrame(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-test"}, body)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

var (
	bashLine = busLine(bridgeproto.PermissionRequestBody{
		RequestID:      "r1",
		ToolName:       "Bash",
		Input:          json.RawMessage(`{"command":"touch a"}`),
		DecisionReason: "需要写文件",
		AgentID:        "a7",
		ToolCallID:     "t1",
	})

	planLine = busLine(bridgeproto.PermissionRequestBody{
		RequestID: "p",
		ToolName:  "ExitPlanMode",
		Input:     json.RawMessage(`{"plan":"# 计划","planFilePath":"/h/.zeta/plans/x.md"}`),
	})

	askQuestions = `[
		{"question":"用哪个库？","header":"库","multiSelect":false,"options":[{"label":"A","description":"a","preview":"import a"},{"label":"B","description":"b"}]},
		{"question":"要哪些？","header":"功能","multiSelect":true,"options":[{"label":"X","description":""},{"label":"Y","description":""}]}]`

	askLine = busLine(bridgeproto.PermissionRequestBody{
		RequestID: "q",
		ToolName:  "AskUserQuestion",
		Input:     json.RawMessage(`{"questions":` + askQuestions + `}`),
	})

	formLine = busLine(bridgeproto.ElicitationRequestBody{
		RequestID:  "e",
		ServerName: "eli",
		Message:    "请填写",
		Mode:       "form",
		RequestedSchema: json.RawMessage(`{"type":"object","required":["name"],"properties":{
			"count":{"type":"integer","title":"实例数","minimum":1,"maximum":5,"default":2},
			"name":{"type":"string","title":"名字","minLength":2},
			"prod":{"type":"boolean","title":"生产环境","default":false},
			"region":{"type":"string","title":"地区","enum":["cn","us"],"enumNames":["中国","美国"]},
			"tags":{"type":"array","title":"标签","items":{"anyOf":[{"const":"a","title":"甲"},{"const":"b","title":"乙"}]}}}}`),
	})

	urlLine = busLine(bridgeproto.ElicitationRequestBody{
		RequestID:  "u",
		ServerName: "eli",
		Message:    "去登录",
		Mode:       "url",
		URL:        "https://example.com/a",
	})
)

func sameJSON(t *testing.T, what string, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("%s：结果不是 JSON：%v\n%s", what, err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("%s：期望不是 JSON：%v", what, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("%s\n得到 %s\n期望 %s", what, got, want)
	}
}

func mustParse(t *testing.T, line string) *Prompt {
	t.Helper()
	p := Parse([]byte(line))
	if p == nil {
		t.Fatalf("没读出请求：%s", line)
	}
	return p
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParse(t *testing.T) {
	cases := []struct {
		name string
		line string
		want string // 推给客户端的 JSON；null 是不用回应
	}{
		{"工具确认", bashLine, `{"kind":"permission","request_id":"r1","tool_name":"Bash","input":{"command":"touch a"},
			"reason":"需要写文件","agent_id":"a7","tool_use_id":"t1","notice":"请求使用 Bash"}`},
		{"非权限总线帧不是要用户回应的", busLine(bridgeproto.NoticeBody{Subtype: "notice", Message: "hi"}), `null`},
		{"历史 control_request 不再解析", `{"type":"control_request","request_id":"m","request":{"subtype":"can_use_tool","tool_name":"Bash"}}`, `null`},
		{"不是 JSON", `{"type":`, `null`},
		{"计划审批", planLine, `{"kind":"permission","request_id":"p","tool_name":"ExitPlanMode",
			"input":{"plan":"# 计划","planFilePath":"/h/.zeta/plans/x.md"},"is_plan":true,"notice":"计划已提交，等待审批"}`},
		{"提问", askLine, `{"kind":"permission","request_id":"q","tool_name":"AskUserQuestion","input":{"questions":` + askQuestions + `},
			"questions":[
				{"question":"用哪个库？","header":"库","options":[{"label":"A","description":"a","preview":"import a"},{"label":"B","description":"b"}],"takes_notes":true},
				{"question":"要哪些？","header":"功能","options":[{"label":"X","description":""},{"label":"Y","description":""}],"multi_select":true}],
			"notice":"有问题需要你回答","asks_input":true}`},
		{"多选题有预览也不收备注", busLine(bridgeproto.PermissionRequestBody{
			RequestID: "q2",
			ToolName:  "AskUserQuestion",
			Input:     json.RawMessage(`{"questions":[{"question":"哪些","header":"h","multiSelect":true,"options":[{"label":"X","description":"","preview":"x"}]},"不是对象"]}`),
		}),
			`{"kind":"permission","request_id":"q2","tool_name":"AskUserQuestion","input":{"questions":[{"question":"哪些","header":"h","multiSelect":true,"options":[{"label":"X","description":"","preview":"x"}]},"不是对象"]},
			"questions":[{"question":"哪些","header":"h","options":[{"label":"X","description":"","preview":"x"}],"multi_select":true}],
			"notice":"有问题需要你回答","asks_input":true}`},
		{"没有参数时是空对象", busLine(bridgeproto.PermissionRequestBody{
			RequestID: "x",
			ToolName:  "Read",
		}),
			`{"kind":"permission","request_id":"x","tool_name":"Read","input":{},"notice":"请求使用 Read"}`},
		{"MCP 表单", formLine, `{"kind":"elicitation","request_id":"e","server":"eli","message":"请填写",
			"requested_schema":{"type":"object","required":["name"],"properties":{
			"count":{"type":"integer","title":"实例数","minimum":1,"maximum":5,"default":2},
			"name":{"type":"string","title":"名字","minLength":2},
			"prod":{"type":"boolean","title":"生产环境","default":false},
			"region":{"type":"string","title":"地区","enum":["cn","us"],"enumNames":["中国","美国"]},
			"tags":{"type":"array","title":"标签","items":{"anyOf":[{"const":"a","title":"甲"},{"const":"b","title":"乙"}]}}}},
			"fields":[
			{"key":"count","title":"实例数","kind":"integer","default":["2"],"min":1,"max":5},
			{"key":"name","title":"名字","required":true,"kind":"text","min_length":2},
			{"key":"prod","title":"生产环境","kind":"toggle","default":["false"]},
			{"key":"region","title":"地区","kind":"single","choices":[{"value":"cn","label":"中国"},{"value":"us","label":"美国"}]},
			{"key":"tags","title":"标签","kind":"multi","choices":[{"value":"a","label":"甲"},{"value":"b","label":"乙"}]}],
			"notice":"MCP 服务器 eli 需要你填写信息","asks_input":true}`},
		{"MCP 网址", urlLine, `{"kind":"elicitation","request_id":"u","server":"eli","message":"去登录","url":"https://example.com/a",
			"notice":"MCP 服务器 eli 需要你在网页中完成操作","asks_input":true}`},
		{"没有 property_order 时按 properties 里的先后", busLine(bridgeproto.ElicitationRequestBody{
			RequestID:  "o2",
			ServerName: "表单",
			RequestedSchema: json.RawMessage(`{"properties":{
			"z":{"type":"number","description":"说明","minItems":0,"format":"email"},"a":{"oneOf":[{"const":1},{"const":"y","title":""}]},"skip":3}}`),
		}),
			`{"kind":"elicitation","request_id":"o2","server":"表单",
			"requested_schema":{"properties":{
			"z":{"type":"number","description":"说明","minItems":0,"format":"email"},"a":{"oneOf":[{"const":1},{"const":"y","title":""}]},"skip":3}},
			"fields":[
			{"key":"z","title":"z","description":"说明","kind":"number","min":0,"format":"email"},
			{"key":"a","title":"a","kind":"single","choices":[{"value":"1","label":"1"},{"value":"y","label":""}]}],
			"notice":"MCP 服务器 表单 需要你填写信息","asks_input":true}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sameJSON(t, c.name, withoutCodes(t, marshal(t, Parse([]byte(c.line)))), c.want)
		})
	}
}

func TestPromptStopsTurnDynamicOptions(t *testing.T) {
	p := &Prompt{
		Kind:      KindPermission,
		RequestID: "req-dyn",
		Options: []bridgeproto.PermissionOption{
			{OptionID: "opt-allow", Kind: bridgeproto.PermissionAllowOnce},
			{OptionID: "opt-always", Kind: bridgeproto.PermissionAllowAlways},
			{OptionID: "opt-rej-once", Kind: bridgeproto.PermissionRejectOnce},
			{OptionID: "opt-rej-always", Kind: bridgeproto.PermissionRejectAlways},
		},
	}
	cases := []struct {
		name  string
		reply Reply
		want  bool
	}{
		{"deny无理由停轮", Reply{Kind: ReplyDeny}, true},
		{"deny带理由不停轮", Reply{Kind: ReplyDeny, Feedback: "换个做法"}, false},
		{"reject_once无理由停轮", Reply{Kind: ReplySelectOption, OptionID: "opt-rej-once"}, true},
		{"reject_always无理由停轮", Reply{Kind: ReplySelectOption, OptionID: "opt-rej-always"}, true},
		{"reject_once带理由不停轮", Reply{Kind: ReplySelectOption, OptionID: "opt-rej-once", Feedback: "改读文件"}, false},
		{"allow_once不停轮", Reply{Kind: ReplySelectOption, OptionID: "opt-allow"}, false},
		{"allow_always不停轮", Reply{Kind: ReplySelectOption, OptionID: "opt-always"}, false},
		{"未知option_id不停轮", Reply{Kind: ReplySelectOption, OptionID: "opt-unknown"}, false},
	}
	for _, tc := range cases {
		if got := p.StopsTurn(tc.reply); got != tc.want {
			t.Errorf("%s: StopsTurn(%+v) = %v, want %v", tc.name, tc.reply, got, tc.want)
		}
	}
}

func TestAnswerKeepsInputOrder(t *testing.T) {
	p := mustParse(t, busLine(bridgeproto.PermissionRequestBody{
		RequestID: "q",
		ToolName:  "AskUserQuestion",
		Input:     json.RawMessage(`{"z":1,"answers":{"旧":"x"},"questions":[],"a":2}`),
	}))
	resp, err := p.RespondBus(Reply{Kind: ReplyAnswer, Answers: map[string]string{"新": "y"}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"z":1,"answers":{"新":"y"},"questions":[],"a":2}`
	if string(resp.UpdatedInput) != want {
		t.Errorf("得到 %s，期望 %s", resp.UpdatedInput, want)
	}
}

// Antigravity 的 ask_question 用字符串数组 options 和 is_multi_select；解析与回填 answers 都须兼容。
func TestParseAndAnswerAgyAskQuestion(t *testing.T) {
	line := busLine(bridgeproto.PermissionRequestBody{
		RequestID: "aq-1",
		ToolName:  "ask_question",
		Input: json.RawMessage(`{"questions":[
			{"question":"选语言？","options":["Go","Rust",123,null],"is_multi_select":false},
			{"question":"要开哪些功能？","options":["日志",{"label":"监控","description":"采集指标"}],"is_multi_select":true}
		]}`),
	})
	p := mustParse(t, line)
	if !p.AsksInput || p.ToolName != "ask_question" {
		t.Fatalf("parsed prompt = %+v", p)
	}
	if len(p.Questions) != 2 {
		t.Fatalf("questions len = %d, want 2", len(p.Questions))
	}
	q0 := p.Questions[0]
	if q0.Question != "选语言？" || q0.MultiSelect || q0.TakesNotes {
		t.Fatalf("q0 = %+v", q0)
	}
	wantOpts0 := []Option{{Label: "Go"}, {Label: "Rust"}}
	if !reflect.DeepEqual(q0.Options, wantOpts0) {
		t.Fatalf("q0.Options = %+v, want %+v", q0.Options, wantOpts0)
	}
	q1 := p.Questions[1]
	if q1.Question != "要开哪些功能？" || !q1.MultiSelect || q1.TakesNotes {
		t.Fatalf("q1 = %+v", q1)
	}
	wantOpts1 := []Option{{Label: "日志"}, {Label: "监控", Description: "采集指标"}}
	if !reflect.DeepEqual(q1.Options, wantOpts1) {
		t.Fatalf("q1.Options = %+v, want %+v", q1.Options, wantOpts1)
	}

	resp, err := p.RespondBus(Reply{
		Kind: ReplyAnswer,
		Answers: map[string]string{
			"选语言？":    "Go",
			"要开哪些功能？": "日志, 监控",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Behavior != "allow" {
		t.Fatalf("behavior = %q, want allow", resp.Behavior)
	}
	var updated struct {
		Questions []json.RawMessage `json:"questions"`
		Answers   map[string]string `json:"answers"`
	}
	if err := json.Unmarshal(resp.UpdatedInput, &updated); err != nil {
		t.Fatalf("unmarshal updatedInput: %v", err)
	}
	if len(updated.Questions) != 2 {
		t.Fatalf("updatedInput.questions len = %d, want 2", len(updated.Questions))
	}
	wantAnswers := map[string]string{"选语言？": "Go", "要开哪些功能？": "日志, 监控"}
	if !reflect.DeepEqual(updated.Answers, wantAnswers) {
		t.Fatalf("updatedInput.answers = %v, want %v", updated.Answers, wantAnswers)
	}
}

func TestContent(t *testing.T) {
	fields := mustParse(t, formLine).Fields
	cases := []struct {
		name     string
		values   map[string][]string
		want     string // 空的是有错误、不交
		problems map[string]string
	}{
		{"按类型交回去", map[string][]string{"count": {"3"}, "name": {" svc "}, "prod": {"true"}, "region": {"cn"}, "tags": {"a", "b"}},
			`{"count":3,"name":"svc","prod":true,"region":"cn","tags":["a","b"]}`, map[string]string{}},
		{"超出范围、太短", map[string][]string{"count": {"9"}, "name": {"x"}}, "",
			map[string]string{"count": "不能大于 5", "name": "至少 2 个字符"}},
		{"必填的没填", map[string][]string{}, "", map[string]string{"name": "必填"}},
		{"整数不收小数", map[string][]string{"name": {"ok"}, "count": {"1.5"}}, "", map[string]string{"count": "请填写整数"}},
		{"没填的可选项不交，开关没动就是关", map[string][]string{"name": {"ok"}}, `{"name":"ok","prod":false}`, map[string]string{}},
		{"小于下限", map[string][]string{"name": {"ok"}, "count": {"0"}}, "", map[string]string{"count": "不能小于 1"}},
		{"整数可以写成 2.0", map[string][]string{"name": {"ok"}, "count": {"2.0"}}, `{"count":2,"name":"ok","prod":false}`, map[string]string{}},
		{"不是数字", map[string][]string{"name": {"ok"}, "count": {"NaN"}}, "", map[string]string{"count": "请填写整数"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			content, problems := Content(fields, c.values, "")
			if !reflect.DeepEqual(problems, c.problems) {
				t.Errorf("错误 %v，期望 %v", problems, c.problems)
			}
			if c.want == "" {
				if content != nil {
					t.Errorf("有错误时不该交：%s", content)
				}
				return
			}
			sameJSON(t, c.name, content, c.want)
		})
	}
}

func TestContentChecks(t *testing.T) {
	ptr := func(f float64) *float64 { return &f }
	length := 3
	cases := []struct {
		name  string
		field Field
		raw   []string
		want  string
		error string
	}{
		{"数字照原值交", Field{Key: "n", Kind: FieldNumber}, []string{"1.5"}, `1.5`, ""},
		{"数字不收别的字", Field{Key: "n", Kind: FieldNumber}, []string{"abc"}, ``, "请填写数字"},
		{"数字的下限带小数", Field{Key: "n", Kind: FieldNumber, Min: ptr(0.5)}, []string{"0.25"}, `0.25`, "不能小于 0.5"},
		{"多选至少几项", Field{Key: "m", Kind: FieldMulti, Min: ptr(2)}, []string{"a"}, `["a"]`, "至少选择 2 项"},
		{"多选最多几项", Field{Key: "m", Kind: FieldMulti, Max: ptr(1)}, []string{"a", "b"}, `["a","b"]`, "最多选择 1 项"},
		{"必填的多选没选", Field{Key: "m", Kind: FieldMulti, Required: true}, nil, ``, "必填"},
		{"字数按字算", Field{Key: "t", Kind: FieldText, MaxLength: &length}, []string{"一二三四"}, `"一二三四"`, "最多 3 个字符"},
		{"三个汉字不超三个字", Field{Key: "t", Kind: FieldText, MaxLength: &length}, []string{"一二三"}, `"一二三"`, ""},
		{"单选交选中的值", Field{Key: "s", Kind: FieldSingle}, []string{" cn "}, `"cn"`, ""},
		{"开关只认 true", Field{Key: "b", Kind: FieldToggle}, []string{"True"}, `false`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			value, problem := c.field.value(c.raw)
			if problem.String() != c.error {
				t.Errorf("错误 %q，期望 %q", problem.String(), c.error)
			}
			if string(value) != c.want {
				t.Errorf("值 %s，期望 %s", value, c.want)
			}
		})
	}
}

func TestElicit(t *testing.T) {
	form := mustParse(t, formLine)
	url := mustParse(t, urlLine)
	cases := []struct {
		name     string
		prompt   *Prompt
		action   ElicitAction
		values   map[string][]string
		want     string // 空的是不应答
		problems map[string]string
	}{
		{"拒绝", form, ElicitDecline, nil, `{"action":"decline"}`, nil},
		{"取消", form, ElicitCancel, nil, `{"action":"cancel"}`, nil},
		{"提交表单", form, ElicitAccept, map[string][]string{"name": {"svc"}}, `{"action":"accept","content":{"name":"svc","prod":false}}`, nil},
		{"表单没填对时不应答", form, ElicitAccept, nil, "", map[string]string{"name": "必填"}},
		{"网址模式接受不带内容", url, ElicitAccept, nil, `{"action":"accept"}`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp, problems, err := c.prompt.Elicit(c.action, c.values, "")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(problems, c.problems) {
				t.Errorf("错误 %v，期望 %v", problems, c.problems)
			}
			if c.want == "" {
				if resp.Action != "" {
					t.Errorf("有错误时不该应答：%+v", resp)
				}
				return
			}
			sameJSON(t, c.name, marshal(t, resp), c.want)
		})
	}
	if _, _, err := form.Elicit("later", nil, ""); err == nil {
		t.Error("认不出的回应应该出错")
	}
	if _, _, err := mustParse(t, bashLine).Elicit(ElicitAccept, nil, ""); err == nil {
		t.Error("工具确认不能当 MCP 表单回应")
	}
}

func TestAsksInput(t *testing.T) {
	for line, want := range map[string]bool{bashLine: false, planLine: false, askLine: true, formLine: true, urlLine: true} {
		p := mustParse(t, line)
		if p.AsksInput != want {
			t.Errorf("%s 的 AsksInput = %v，期望 %v", p.RequestID, p.AsksInput, want)
		}
	}
}

func TestRejectWithFeedbackText(t *testing.T) {
	want := "The user doesn't want to proceed with this tool use. The tool use was rejected (eg. if it was a file edit, the new_string was NOT written to the file). To tell you how to proceed, the user said:\n"
	if RejectWithFeedback != want {
		t.Errorf("交给模型的话和 TUI 的不一样：%q", RejectWithFeedback)
	}
}

// withoutCodes 去掉 got 里的种类码字段（notice_code、notice_args）和工具调用的样子（icon、title 等）：
// TestParse 按值对照，种类码由 TestNoticeCodes 核对，样子由 TestPermissionLook 核对。
func withoutCodes(t *testing.T, got []byte) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "notice_code")
	delete(m, "notice_args")
	for _, k := range []string{"icon", "title", "title_code", "title_args", "phone_tool", "phone_args", "path", "has_detail"} {
		delete(m, k)
	}
	return marshal(t, m)
}

func TestNoticeCodes(t *testing.T) {
	cases := []struct{ line, zh, en string }{
		{bashLine, "请求使用 Bash", "Zeta wants to use Bash"},
		{planLine, "计划已提交，等待审批", "Zeta has a plan for you to review"},
		{askLine, "有问题需要你回答", "Zeta has a question for you"},
		{formLine, "MCP 服务器 eli 需要你填写信息", "MCP server eli needs some information from you"},
		{urlLine, "MCP 服务器 eli 需要你在网页中完成操作", "MCP server eli needs you to do something on a web page"},
	}
	for _, c := range cases {
		p := Parse([]byte(c.line))
		if p.Notice != c.zh || p.NoticeIn("") != c.zh || p.NoticeIn("en") != c.en {
			t.Errorf("%q %q %q，期望 %q %q", p.Notice, p.NoticeIn(""), p.NoticeIn("en"), c.zh, c.en)
		}
	}
	old := Prompt{Notice: "旧核心的话"}
	if old.NoticeIn("en") != "旧核心的话" {
		t.Errorf("旧核心：%q", old.NoticeIn("en"))
	}
}

func TestContentInEnglish(t *testing.T) {
	length, two := 1, 2.0
	fields := []Field{{Key: "a", Kind: FieldText, Required: true}, {Key: "b", Kind: FieldText, MaxLength: &length},
		{Key: "c", Kind: FieldMulti, Min: &two}}
	_, problems := Content(fields, map[string][]string{"b": {"xy"}, "c": {"x"}}, "en")
	want := map[string]string{"a": "Required", "b": "At most 1 character", "c": "Choose at least 2"}
	if !reflect.DeepEqual(problems, want) {
		t.Errorf("%q，期望 %q", problems, want)
	}
}

func TestPromptCloneDeepCopiesExitCode(t *testing.T) {
	code := 127
	orig := &Prompt{Kind: KindPermission, RequestID: "r1"}
	orig.Look.ExitCode = &code
	cp := orig.Clone()
	if cp == nil || cp.Look.ExitCode == nil || cp.Look.ExitCode == orig.Look.ExitCode || *cp.Look.ExitCode != 127 {
		t.Fatalf("Clone 未深拷贝 ExitCode: orig=%p cp=%+v", orig.Look.ExitCode, cp)
	}
	*cp.Look.ExitCode = 1
	if *orig.Look.ExitCode != 127 {
		t.Fatalf("修改克隆体的 ExitCode 污染了原对象: got=%d", *orig.Look.ExitCode)
	}
}

func TestPromptDelegatedWorktreeJSONAndClone(t *testing.T) {
	plain := &Prompt{Kind: KindPermission, RequestID: "r-plain", Notice: "请求使用 Bash"}
	rawPlain := string(marshal(t, plain))
	for _, key := range []string{"delegated_access_mode", "delegated_worktree_path", "delegated_worktree_branch"} {
		if strings.Contains(rawPlain, key) {
			t.Fatalf("空字段 %s 应被 omitempty 省略: %s", key, rawPlain)
		}
	}

	orig := &Prompt{
		Kind:                    KindPermission,
		RequestID:               "del:1:r2:p1",
		DelegatedTaskID:         "del-1",
		DelegatedHarness:        "codex",
		DelegatedRound:          2,
		DelegatedAccessMode:     "write",
		DelegatedWorktreePath:   "/tmp/wt/del-1",
		DelegatedWorktreeBranch: "task/del-1",
		Notice:                  "请求使用 Bash",
	}
	raw := marshal(t, orig)
	var decoded Prompt
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("JSON 解码失败: %v", err)
	}
	if decoded.DelegatedAccessMode != "write" ||
		decoded.DelegatedWorktreePath != "/tmp/wt/del-1" ||
		decoded.DelegatedWorktreeBranch != "task/del-1" {
		t.Fatalf("委派 worktree 字段 JSON 往返不匹配: %+v", decoded)
	}

	cp := orig.Clone()
	cp.DelegatedAccessMode = "read-only"
	cp.DelegatedWorktreePath = "/tmp/other"
	cp.DelegatedWorktreeBranch = "task/other"
	if orig.DelegatedAccessMode != "write" ||
		orig.DelegatedWorktreePath != "/tmp/wt/del-1" ||
		orig.DelegatedWorktreeBranch != "task/del-1" {
		t.Fatalf("Clone 后修改副本不应污染原对象: orig=%+v", orig)
	}
	if cp2 := orig.Clone(); cp2.DelegatedAccessMode != "write" ||
		cp2.DelegatedWorktreePath != "/tmp/wt/del-1" ||
		cp2.DelegatedWorktreeBranch != "task/del-1" {
		t.Fatalf("Clone 未拷贝委派 worktree 字段: cp=%+v", cp2)
	}
}
