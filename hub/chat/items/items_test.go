package items

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtures(t *testing.T) map[string][]Item {
	t.Helper()
	paths, err := filepath.Glob("../../../helper/testdata/transcript/*.items.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("找不到 helper/testdata/transcript/*.items.json")
	}
	out := map[string][]Item{}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		list, err := Decode(data)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		out[filepath.Base(p)] = list
	}
	return out
}

func TestDecodeFixtures(t *testing.T) {
	all := fixtures(t)
	history := all["history.items.json"]
	if len(history) == 0 {
		t.Fatal("history.items.json 是空的")
	}
	user := history[0]
	if user.Kind != User || user.Text != "看看这些文件" || len(user.Files) != 3 || user.UUID != "uuid-1" {
		t.Errorf("第一条用户消息：%+v", user)
	}
	read := stepsOf(history, "read_file")[0]
	if !strings.Contains(string(read.Input), `"/work/x.png"`) || read.Status != ToolSuccess || read.Result != "读到图片" {
		t.Errorf("read_file 那一步：%+v", read)
	}
	if len(read.Images) != 2 || read.Images[0].Kind != Session || read.Images[1].Kind != Inline || read.Images[1].Data != "AAAA" ||
		read.Images[0].ReadFrom != "/work/x.png" || read.Images[1].ReadFrom != "/work/x.png" {
		t.Errorf("read_file 的图（该标着读的文件）：%+v", read.Images)
	}
	if read.Diff != nil || read.Running() {
		t.Errorf("read_file 不该有改动、不该在跑：%+v", read)
	}
	var patched []Step
	for _, list := range all {
		for _, s := range append(stepsOf(list, "edit_file"), stepsOf(list, "write_file")...) {
			if s.Diff != nil && len(s.Diff.Hunks) > 0 {
				patched = append(patched, s)
			}
		}
	}
	if len(patched) == 0 {
		t.Error("用例里没有带改动的工具调用")
	}
	for _, s := range patched {
		if s.Diff.Path == "" || !s.Diff.Numbered {
			t.Errorf("%s 的改动缺文件或没标真实行号：%+v", s.Name, s.Diff)
		}
		for _, l := range s.Diff.Hunks[0].Lines {
			if l.Kind == Added && l.New == 0 || l.Kind == Removed && l.Old == 0 {
				t.Errorf("%s 的改动行缺行号：%+v", s.Name, l)
			}
		}
	}
	for _, name := range []string{"live-stream.items.json", "interrupted.items.json"} {
		thinking := 0
		for _, it := range all[name] {
			for _, s := range it.Steps {
				if s.Kind == Thinking {
					thinking++
					if !s.Live {
						t.Errorf("%s 实时思考步 %q 应解码为 Live=true", name, s.ID)
					}
				}
			}
		}
		if thinking == 0 {
			t.Errorf("%s 缺少思考步夹具", name)
		}
	}
	for _, it := range history {
		for _, s := range it.Steps {
			if s.Kind == Thinking && s.Live {
				t.Errorf("history.items.json 历史思考步 %q 不应为 Live=true", s.ID)
			}
		}
	}
}

func stepsOf(list []Item, name string) []Step {
	var out []Step
	for _, it := range list {
		for _, s := range it.Steps {
			if s.Name == name {
				out = append(out, s)
			}
		}
	}
	return out
}

func TestDecodeMissingFields(t *testing.T) {
	list, err := Decode([]byte(`[
		{"kind":"user","id":"u"},
		{"kind":"answer","id":"a","text":"好"},
		{"kind":"work","id":"w","steps":[{"kind":"thinking","id":"t","seconds":0},{"kind":"tool","id":"x","name":"Bash","input":null,"result":null,"status":"running"}]},
		{"kind":"notice","id":"n","text":"已停止","error":null}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	if list[0].Text != "" || list[0].Images != nil || list[0].UUID != "" {
		t.Errorf("用户消息：%+v", list[0])
	}
	if list[1].Streaming {
		t.Error("没写 streaming 的回答当成了流式")
	}
	think := list[2].Steps[0]
	if think.Seconds == nil || *think.Seconds != 0 || think.Running() {
		t.Errorf("思考：%+v", think)
	}
	tool := list[2].Steps[1]
	if tool.HasInput() || tool.Result != "" || !tool.Running() || !list[2].Running() {
		t.Errorf("工具：%+v", tool)
	}
	if list[3].Error {
		t.Error("error 为 null 的提示当成了出错")
	}

	inputCases, err := Decode([]byte(`[
		{"kind":"work","id":"w-in","steps":[
			{"kind":"tool","id":"empty1","name":"Bash","input":{}},
			{"kind":"tool","id":"empty2","name":"Bash","input":{ }},
			{"kind":"tool","id":"big","name":"mcp__demo__get","input":{"id":9007199254740993}}
		]}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	steps := inputCases[0].Steps
	if steps[0].HasInput() || steps[1].HasInput() {
		t.Errorf("空对象（含空白）HasInput 应为 false：%q / %q", steps[0].Input, steps[1].Input)
	}
	if !steps[2].HasInput() || string(steps[2].Input) != `{"id":9007199254740993}` {
		t.Errorf("大整数原始 JSON 应原样保留，实际 %q", steps[2].Input)
	}
}

func TestDecodePeerFieldsDefaultAndExplicit(t *testing.T) {
	list, err := Decode([]byte(`[
		{"kind":"user","id":"u1","text":"hi","peer":"旧版对等"},
		{"kind":"user","id":"u2","text":"跨工具","peer":"Codex 助手","peer_session":"11111111-1111-4111-8111-111111111111","peer_harness":"codex"}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	if list[0].Peer != "旧版对等" || list[0].PeerSession != "" || list[0].PeerHarness != "" {
		t.Fatalf("缺省对等字段应兼容为零值：%+v", list[0])
	}
	if list[1].Peer != "Codex 助手" || list[1].PeerSession != "11111111-1111-4111-8111-111111111111" || list[1].PeerHarness != "codex" {
		t.Fatalf("显式对等字段解析不对：%+v", list[1])
	}
}

func TestStepElapsedMs(t *testing.T) {
	running := Step{Kind: Tool, Status: ToolRunning, StartedAt: 10_000}
	if ms, ok := running.ElapsedMs(15_200); !ok || ms != 5_200 {
		t.Fatalf("运行中耗时应为 5200，得到 %d, %v", ms, ok)
	}
	if ms, ok := running.ElapsedMs(8_000); !ok || ms != 0 {
		t.Fatalf("时钟倒退时运行中耗时应兜底为 0，得到 %d, %v", ms, ok)
	}
	done := Step{Kind: Tool, Status: ToolSuccess, StartedAt: 10_000, EndedAt: 18_500}
	if ms, ok := done.ElapsedMs(99_000); !ok || ms != 8_500 {
		t.Fatalf("已完成耗时应为 8500，得到 %d, %v", ms, ok)
	}
	noEnd := Step{Kind: Tool, Status: ToolSuccess, StartedAt: 10_000}
	if _, ok := noEnd.ElapsedMs(99_000); ok {
		t.Fatal("缺少结束时刻的已完成步骤不应返回耗时")
	}
	thinking := Step{Kind: Thinking, Thinking: true, StartedAt: 10_000}
	if ms, ok := thinking.ElapsedMs(15_000); !ok || ms != 5_000 {
		t.Fatalf("进行中的思考步骤应返回已耗时 5000，得到 %d, %v", ms, ok)
	}
	thinkingDone := Step{Kind: Thinking, Thinking: false, StartedAt: 10_000}
	if _, ok := thinkingDone.ElapsedMs(15_000); ok {
		t.Fatal("已完成的思考步骤不应走工具耗时")
	}
}

func TestDecodeError(t *testing.T) {
	if _, err := Decode([]byte(`{"kind":"user"}`)); err == nil {
		t.Error("不是数组也解码成功了")
	}
}

func TestSplice(t *testing.T) {
	list := []Item{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	got, err := Splice(list, 1, 1, []Item{{ID: "x"}, {ID: "y"}})
	if err != nil {
		t.Fatal(err)
	}
	if ids(got) != "axyc" || ids(list) != "abc" {
		t.Errorf("替换后 %s，原列表 %s", ids(got), ids(list))
	}
	got, err = Splice(list, 3, 0, []Item{{ID: "d"}})
	if err != nil || ids(got) != "abcd" {
		t.Errorf("追加：%s %v", ids(got), err)
	}
	got, err = Splice(list, 0, 3, nil)
	if err != nil || ids(got) != "" {
		t.Errorf("清空：%s %v", ids(got), err)
	}
	for _, c := range [][2]int{{-1, 0}, {2, 2}, {4, 0}, {0, -1}, {math.MaxInt, 1}, {1, math.MaxInt}} {
		if _, err := Splice(list, c[0], c[1], nil); err == nil {
			t.Errorf("越界的替换 %v 没报错", c)
		}
	}
}

func ids(list []Item) string {
	s := ""
	for _, it := range list {
		s += it.ID
	}
	return s
}

func TestImageCacheKey(t *testing.T) {
	a := Image{Kind: Inline, Key: "k"}
	b := Image{Kind: Session, File: "f", Ref: "1.0"}
	if a.CacheKey() == b.CacheKey() || b.CacheKey() != (Image{Kind: Session, File: "f", Ref: "1.0"}).CacheKey() {
		t.Errorf("缓存键：%q %q", a.CacheKey(), b.CacheKey())
	}
	c, d := Image{Kind: Linked, URL: "/a.png"}, Image{Kind: Linked, URL: "https://h/a.png"}
	if c.CacheKey() == d.CacheKey() || c.CacheKey() == a.CacheKey() || c.Remote() || !d.Remote() || b.Remote() {
		t.Errorf("回答里写的图：%q %q，网络图 %v %v", c.CacheKey(), d.CacheKey(), c.Remote(), d.Remote())
	}
	f1 := Image{Kind: File, Path: "/a.png", Version: "1-2"}
	f2 := Image{Kind: File, Path: "/a.png", Version: "3-4"}
	f0 := Image{Kind: File, Path: "/a.png"}
	if f1.CacheKey() == f2.CacheKey() || f1.CacheKey() == f0.CacheKey() || f1.Remote() || f1.FilePath() != "/a.png" {
		t.Errorf("文件图缓存键不对：f1=%q f2=%q f0=%q path=%q", f1.CacheKey(), f2.CacheKey(), f0.CacheKey(), f1.FilePath())
	}
	r := Image{Kind: Remote, URL: "https://example.com/x.png"}
	if !r.Remote() || r.CacheKey() != "remote:https://example.com/x.png" {
		t.Errorf("网络图：%q remote=%v", r.CacheKey(), r.Remote())
	}
}

func TestDecodeAnswerImages(t *testing.T) {
	list, err := Decode([]byte(`[{
		"kind":"answer","id":"a1","text":"看图\n\n![x](/tmp/a.png)",
		"answer_images":{
			"text":"看图",
			"groups":[[{"kind":"file","path":"/tmp/a.png","version":"k1-9"}]]
		}
	}]`))
	if err != nil {
		t.Fatal(err)
	}
	it := list[0]
	if it.DisplayText() != "看图" || it.AnswerImages == nil || len(it.AnswerImages.Groups) != 1 || len(it.AnswerImages.Flat()) != 1 {
		t.Fatalf("AnswerImages 解码不对：%+v", it)
	}
	img := it.AnswerImages.Flat()[0]
	if img.Kind != File || img.Path != "/tmp/a.png" || img.Version != "k1-9" {
		t.Fatalf("图片条目不对：%+v", img)
	}
}

func TestDecodeConversationLinks(t *testing.T) {
	list, err := Decode([]byte(`[
		{
			"kind":"answer","id":"a1","text":"看 [新](conversation://11112222-aaaa) 与 [旧](conversation://deadbeef-bbbb)",
			"rendered_text":"看 [新](conversation://11112222-aaaa) 与 旧 (deadbeef)",
			"conversation_links":[
				{"id":"11112222-aaaa","label":"新","exists":true},
				{"id":"deadbeef-bbbb","label":"旧","exists":false}
			]
		},
		{
			"kind":"thought","id":"t1","text":"思考 <conversation://deadbeef-bbbb>",
			"rendered_text":"思考 deadbeef"
		}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("len = %d", len(list))
	}
	if got := list[0].DisplayText(); got != "看 [新](conversation://11112222-aaaa) 与 旧 (deadbeef)" {
		t.Fatalf("answer DisplayText = %q", got)
	}
	if len(list[0].ConversationLinks) != 2 || !list[0].ConversationLinks[0].Exists || list[0].ConversationLinks[1].Exists {
		t.Fatalf("ConversationLinks = %+v", list[0].ConversationLinks)
	}
	if got := list[1].DisplayText(); got != "思考 deadbeef" {
		t.Fatalf("thought DisplayText = %q", got)
	}
}

func TestRounds(t *testing.T) {
	list, err := Decode([]byte(`[{"kind":"notice","id":"n0"},
		{"kind":"user","id":"u1","uuid":"x1","round_last":"a1"},{"kind":"work","id":"w1"},{"kind":"answer","id":"a1"},
		{"kind":"user","id":"u2","forkable":true,"round_last":"e2"},{"kind":"notice","id":"e2","error":true},
		{"kind":"user","id":"u3","uuid":"x3","forkable":true}]`))
	if err != nil {
		t.Fatal(err)
	}
	if u := list[1]; u.Forkable || u.RoundLast != "a1" {
		t.Fatalf("第一轮：%+v", u)
	}
	if u := list[4]; !u.Forkable || u.RoundLast != "e2" {
		t.Fatalf("第二轮：%+v", u)
	}
}

func TestApplyAppend(t *testing.T) {
	list := []Item{
		{Kind: User, ID: "u1", Text: "hi"},
		{Kind: Answer, ID: "a1", Text: "你好", Streaming: true},
		{Kind: Thought, ID: "t1", Text: "先看", Streaming: true},
		{Kind: Work, ID: "w1", Steps: []Step{
			{Kind: Tool, ID: "tool1", Name: "Bash", Status: ToolSuccess, Result: "ok"},
			{Kind: Thinking, ID: "th1", Text: "步骤一", Thinking: true},
		}},
	}
	got, err := ApplyAppend(list, 1, Append{ID: "a1", Text: "，世界"})
	if err != nil || got[1].Text != "你好，世界" || list[1].Text != "你好" {
		t.Fatalf("回答追加失败：got=%+v orig=%q err=%v", got, list[1].Text, err)
	}
	got, err = ApplyAppend(got, 2, Append{ID: "t1", Text: "代码"})
	if err != nil || got[2].Text != "先看代码" {
		t.Fatalf("中间说明追加失败：got=%+v err=%v", got, err)
	}
	got, err = ApplyAppend(got, 3, Append{ID: "w1", StepID: "th1", Text: "→步骤二"})
	if err != nil || got[3].Steps[1].Text != "步骤一→步骤二" || list[3].Steps[1].Text != "步骤一" {
		t.Fatalf("工作组思考追加失败：got=%+v orig=%q err=%v", got, list[3].Steps[1].Text, err)
	}
	bad := []struct {
		at int
		ap Append
	}{
		{-1, Append{ID: "a1", Text: "x"}},
		{9, Append{ID: "a1", Text: "x"}},
		{1, Append{ID: "wrong", Text: "x"}},
		{0, Append{ID: "u1", Text: "x"}},
		{1, Append{ID: "a1", StepID: "th1", Text: "x"}},
		{3, Append{ID: "w1", StepID: "tool1", Text: "x"}},
		{3, Append{ID: "w1", StepID: "missing", Text: "x"}},
	}
	for _, tc := range bad {
		if _, err := ApplyAppend(list, tc.at, tc.ap); err == nil {
			t.Errorf("预期失败却成功：at=%d ap=%+v", tc.at, tc.ap)
		}
	}
}

func TestThumbnailMinEdgeAndCacheKey(t *testing.T) {
	full := Image{Kind: Session, File: "/brain/s/transcript.jsonl", Ref: "agy-artifact:a.png"}
	maxOnly := full.Thumbnail(1024)
	minOnly := full.ThumbnailMinEdge(600, 0)
	both := full.ThumbnailMinEdge(600, 1800)

	keys := map[string]bool{
		full.CacheKey():    true,
		maxOnly.CacheKey(): true,
		minOnly.CacheKey(): true,
		both.CacheKey():    true,
	}
	if len(keys) != 4 {
		t.Fatalf("四种取法缓存键应互不相同：%q, %q, %q, %q", full.CacheKey(), maxOnly.CacheKey(), minOnly.CacheKey(), both.CacheKey())
	}
	if both.MinEdge != 600 || both.MaxEdge != 1800 {
		t.Fatalf("ThumbnailMinEdge = (%d, %d)，期望 (600, 1800)", both.MinEdge, both.MaxEdge)
	}
	if inline := (Image{Kind: Inline, Key: "k"}).ThumbnailMinEdge(600, 1800); inline.MinEdge != 0 || inline.MaxEdge != 0 {
		t.Fatalf("非 session 图不应修改缩略图字段：%+v", inline)
	}
}

func TestApplyStepPatch(t *testing.T) {
	list := []Item{
		{Kind: User, ID: "u1", Text: "hi"},
		{Kind: Work, ID: "w1", Steps: []Step{
			{Kind: Tool, ID: "t1", Name: "Read", Status: ToolRunning, HasDetail: true},
			{Kind: Tool, ID: "t2", Name: "Write", Status: ToolRunning, HasDetail: true},
		}},
	}
	got, err := ApplyStepPatch(list, 1, StepPatch{
		ID: "w1",
		Updates: []StepPatchUpdate{
			{Index: 0, Step: Step{Kind: Tool, ID: "t1", Name: "Read", Status: ToolSuccess, Result: "done", HasDetail: true}},
		},
	})
	if err != nil || len(got[1].Steps) != 2 || got[1].Steps[0].Status != ToolSuccess || got[1].Steps[0].Result != "done" ||
		list[1].Steps[0].Status != ToolRunning {
		t.Fatalf("仅更新步骤失败：got=%+v orig=%+v err=%v", got, list, err)
	}
	got, err = ApplyStepPatch(got, 1, StepPatch{
		ID: "w1",
		Updates: []StepPatchUpdate{
			{Index: 1, Step: Step{Kind: Tool, ID: "t2", Name: "Write", Status: ToolSuccess}},
		},
		Append: []Step{
			{Kind: Tool, ID: "t3", Name: "Bash", Status: ToolRunning, HasDetail: true},
		},
	})
	if err != nil || len(got[1].Steps) != 3 || got[1].Steps[1].Status != ToolSuccess || got[1].Steps[2].ID != "t3" ||
		len(list[1].Steps) != 2 {
		t.Fatalf("更新并追加步骤失败：got=%+v orig=%+v err=%v", got, list, err)
	}
	for _, tc := range []struct {
		at int
		sp StepPatch
	}{
		{-1, StepPatch{ID: "w1"}},
		{5, StepPatch{ID: "w1"}},
		{0, StepPatch{ID: "u1"}},
		{1, StepPatch{ID: "wrong"}},
		{1, StepPatch{ID: "w1", Updates: []StepPatchUpdate{{Index: -1}}}},
		{1, StepPatch{ID: "w1", Updates: []StepPatchUpdate{{Index: 2}}}},
	} {
		if _, err := ApplyStepPatch(list, tc.at, tc.sp); err == nil {
			t.Errorf("预期失败却成功：at=%d sp=%+v", tc.at, tc.sp)
		}
	}
}

func TestDecodeStepExitCode(t *testing.T) {
	list, err := Decode([]byte(`[
		{"kind":"work","id":"w1","steps":[
			{"kind":"tool","id":"s1","name":"Bash","status":"success"},
			{"kind":"tool","id":"s2","name":"Bash","status":"failed","exit_code":null},
			{"kind":"tool","id":"s3","name":"Bash","status":"failed","exit_code":2}
		]}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	steps := list[0].Steps
	if steps[0].ExitCode != nil || steps[1].ExitCode != nil {
		t.Fatalf("缺失或 null 的 exit_code 应解码为 nil：%v / %v", steps[0].ExitCode, steps[1].ExitCode)
	}
	if steps[2].ExitCode == nil || *steps[2].ExitCode != 2 {
		t.Fatalf("显式 exit_code 解码错误：%v", steps[2].ExitCode)
	}
}

func TestDecodeAndPreserveStepLive(t *testing.T) {
	list, err := Decode([]byte(`[
		{"kind":"work","id":"w1","steps":[
			{"kind":"thinking","id":"t-live","text":"stream","running":true,"live":true},
			{"kind":"thinking","id":"t-hist","text":"replay","running":false}
		]}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	steps := list[0].Steps
	if !steps[0].Live || steps[1].Live {
		t.Fatalf("Step.Live 解码异常：live=%v hist=%v", steps[0].Live, steps[1].Live)
	}

	rawLive, err := json.Marshal(steps[0])
	if err != nil || !strings.Contains(string(rawLive), `"live":true`) {
		t.Fatalf("实时步序列化应含 live:true，实际 %s err=%v", rawLive, err)
	}
	rawHist, err := json.Marshal(steps[1])
	if err != nil || strings.Contains(string(rawHist), `"live"`) {
		t.Fatalf("历史步序列化应省略 live，实际 %s err=%v", rawHist, err)
	}

	appended, err := ApplyAppend(list, 0, Append{ID: "w1", StepID: "t-live", Text: " more"})
	if err != nil || !appended[0].Steps[0].Live || appended[0].Steps[0].Text != "stream more" {
		t.Fatalf("ApplyAppend 不得丢弃 Step.Live：%+v err=%v", appended, err)
	}
	patched, err := ApplyStepPatch(appended, 0, StepPatch{
		ID: "w1",
		Updates: []StepPatchUpdate{
			{Index: 0, Step: Step{Kind: Thinking, ID: "t-live", Text: "stream more", Thinking: false, Live: true}},
		},
	})
	if err != nil || !patched[0].Steps[0].Live || patched[0].Steps[0].Thinking {
		t.Fatalf("ApplyStepPatch 应保留 Step.Live：%+v err=%v", patched, err)
	}
}

func TestDecodeRunGUITaskLookFields(t *testing.T) {
	list, err := Decode([]byte(`[
		{"kind":"work","id":"w1","steps":[
			{"kind":"tool","id":"g1","name":"mcp__zeta-phone-use__run_gui_task","phone_tool":"run_gui_task","status":"success","gui_needs_user":true},
			{"kind":"tool","id":"g2","name":"mcp__zeta-phone-use__run_gui_task","phone_tool":"run_gui_task","status":"failed","gui_standby_id":"ep-bak","gui_standby_name":"备用视觉"},
			{"kind":"tool","id":"g3","name":"exec_command","status":"success"}
		]}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	steps := list[0].Steps
	if !steps[0].GuiNeedsUser || steps[0].GuiStandbyID != "" || steps[0].GuiStandbyName != "" {
		t.Fatalf("needs_user 解码不对：%+v", steps[0])
	}
	if steps[1].GuiNeedsUser || steps[1].GuiStandbyID != "ep-bak" || steps[1].GuiStandbyName != "备用视觉" {
		t.Fatalf("standby 解码不对：%+v", steps[1])
	}
	raw, err := json.Marshal(steps[2])
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"gui_needs_user", "gui_standby_id", "gui_standby_name"} {
		if strings.Contains(string(raw), key) {
			t.Fatalf("零值字段不应序列化 %s：%s", key, raw)
		}
	}
}
