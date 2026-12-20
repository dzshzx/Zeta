package codexstore

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

const testSID3 = "019b1234-5678-7abc-def0-333333333333"

// rollout 按 codex-cli 0.177.3 的写法拼一份记录：每行给 type 与 payload，编号从 first 起，时刻每行加一秒。
func rollout(t *testing.T, codexDir, sid string, first int, lines ...[2]string) string {
	t.Helper()
	dir := filepath.Join(codexDir, "sessions", "2026", "12", "12")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for i, l := range lines {
		fmt.Fprintf(&sb, `{"ordinal":%d,"timestamp":"2026-12-12T05:00:%02dZ","type":"%s","payload":%s}`+"\n", first+i, i, l[0], l[1])
	}
	path := filepath.Join(dir, "rollout-2026-12-12T13-00-00-"+sid+".jsonl")
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func meta(sid, extra string) [2]string {
	return [2]string{"session_meta", `{"id":"` + sid + `","cwd":"/repo","cli_version":"0.177.3","source":"vscode","history_mode":"paginated"` + extra + `}`}
}

func item(payload string) [2]string {
	return [2]string{"event_msg", `{"type":"item_completed","item":` + payload + `}`}
}

func model(payload string) [2]string { return [2]string{"response_item", payload} }

func outline(events []conv.HistoryEvent) []string {
	var out []string
	for _, e := range events {
		if e.Message == nil {
			out = append(out, e.Type+" "+e.Subtype)
			continue
		}
		for _, b := range e.Message.Content.Blocks {
			switch b.Type {
			case "tool_use":
				out = append(out, "调用 "+b.Name+" "+string(b.Input))
			case "tool_result":
				line := "结果 " + b.Content.Flatten()
				for _, c := range b.Content.Blocks {
					if c.Type == "image" {
						line += " 图" + c.Ref
					}
				}
				if b.IsError {
					line += " 失败"
				}
				if r := e.ToolUseResult; r != nil {
					line += fmt.Sprintf(" 对比%d段", len(r.StructuredPatch)) + r.AgentID
				}
				out = append(out, line)
			case "image":
				out = append(out, "图 "+b.Ref)
			default:
				out = append(out, e.Type+" "+b.Text+b.Thinking)
			}
		}
	}
	return out
}

func wantOutline(t *testing.T, events []conv.HistoryEvent, want ...string) {
	t.Helper()
	if got := outline(events); !slices.Equal(got, want) {
		t.Errorf("历史不对\n得到：\n%s\n应为：\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

const png1 = "iVBORw0KGgo="

func TestPaginatedTimeline(t *testing.T) {
	codexDir := Dir(t.TempDir())
	cipher := "gAAAA" + strings.Repeat("x", 100)
	path := rollout(t, codexDir, testSID1, 0,
		meta(testSID1, ""),
		model(`{"type":"message","role":"user","content":[{"type":"input_text","text":"# AGENTS.md instructions\n\n<INSTRUCTIONS>…"},{"type":"input_text","text":"<environment_context>…"}]}`),
		// 用户消息：原文夹着图片占位，条目里是用户写的；图片数据只在原文里
		model(`{"type":"message","role":"user","content":[{"type":"input_text","text":"看图"},{"type":"input_text","text":"<image name=[Image #1]>"},{"type":"input_image","image_url":"data:image/png;base64,`+png1+`"},{"type":"input_text","text":"</image>"}]}`),
		item(`{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"看图","text_elements":[]},{"type":"local_image","path":"/tmp/gone.png"}]}`),
		model(`{"type":"custom_tool_call","call_id":"c1","name":"exec","input":"text(await tools.exec_command({cmd:'sleep 3'}))"}`),
		model(`{"type":"custom_tool_call_output","call_id":"c1","output":[{"type":"input_text","text":"Script completed"}]}`),
		item(`{"type":"Reasoning","id":"r1","summary_text":["想一想","再想想"],"raw_content":[]}`),
		[2]string{"event_msg", `{"type":"item_completed","started_at_ms":1797051604500,"completed_at_ms":1797051607000,"item":{"type":"CommandExecution","id":"exec-1","command":["/usr/bin/zsh","-lc","sleep 3"],"cwd":"file:///repo","parsed_cmd":[{"type":"unknown","cmd":"sleep 3"}],"aggregated_output":"","exit_code":0,"status":"completed"}}`},
		item(`{"type":"FileChange","id":"exec-2","status":"completed","changes":{"/repo/a.go":{"type":"update","unified_diff":"@@ -1 +1 @@\n-a\n+b\n","move_path":null}}}`),
		// 派子代理：调用里的正文是密文，子会话 ID 在活动条目里
		model(`{"type":"function_call","call_id":"c2","name":"spawn_agent","arguments":"{\"task_name\":\"count\",\"message\":\"`+cipher+`\"}"}`),
		item(`{"type":"SubAgentActivity","id":"c2","kind":"started","agent_thread_id":"`+testSID2+`","agent_path":"/root/count"}`),
		model(`{"type":"function_call_output","call_id":"c2","output":"{\"task_name\":\"/root/count\"}"}`),
		model(`{"type":"function_call","call_id":"c3","name":"request_user_input_async","arguments":"{}"}`),
		item(`{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"要继续吗？"}],"delivery":"async"}`),
		model(`{"type":"function_call_output","call_id":"c3","output":"ok"}`),
		item(`{"type":"UserMessage","id":"u2","content":[{"type":"text","text":"<send_user_message_question_reply>\n[{\"questionItemId\":\"x\",\"question\":\"要继续吗？\",\"answer\":\"继续\"}]\n</send_user_message_question_reply>"}]}`),
		// 审查：写给审查代理的要求不是用户说的
		item(`{"type":"EnteredReviewMode","id":"v1","user_facing_hint":"current changes"}`),
		item(`{"type":"UserMessage","id":"u3","content":[{"type":"text","text":"Review the current code changes"}]}`),
		item(`{"type":"ExitedReviewMode","id":"v2","review_output":{}}`),
		item(`{"type":"AgentMessage","id":"m2","content":[{"type":"Text","text":"没有问题"}]}`),
		[2]string{"compacted", `{}`},
		item(`{"type":"ContextCompaction","id":"k1"}`),
		model(`{"type":"function_call","call_id":"c4","name":"exec_command","arguments":"{\"cmd\":\"make\"}"}`),
	)
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	wantOutline(t, tl.Events,
		"user 看图", "图 2.0",
		`调用 exec_command {"command":"sleep 3","cwd":"/repo"}`,
		"assistant 想一想\n\n再想想",
		"结果 ",
		`调用 file_change {"path":"/repo/a.go"}`,
		"结果 /repo/a.go 对比1段",
		`调用 spawn_agent {"task_name":"count"}`,
		`结果 /root/count 对比0段`+testSID2,
		"assistant 要继续吗？",
		"user > 要继续吗？\n\n继续",
		`调用 review_mode {"review":"current changes"}`, "结果 ",
		"assistant 没有问题",
		"system compact_boundary",
		`调用 exec_command {"cmd":"make"}`,
	)
	if mt, data, err := ReadSessionImage(path, "2.0"); err != nil || mt != "image/png" || data != png1 {
		t.Errorf("ReadSessionImage = (%q, %q, %v)", mt, data, err)
	}
	for _, bad := range []string{"2.1", "0.0", "99.0", "x", "", "-1.0"} {
		if _, _, err := ReadSessionImage(path, bad); err == nil {
			t.Errorf("位置 %q 应当取不到图", bad)
		}
	}
	if s, ok, err := Summarize(codexDir, path); err != nil || !ok || s.Preview != "看图" {
		t.Errorf("Summarize = (%+v, %v, %v)", s, ok, err)
	}
}

// 0.149 之前，exec 脚本里跑的命令没有另存条目，从脚本里认出那条命令；有条目的那些照样不重复。
func TestPaginatedOldExecWithoutItems(t *testing.T) {
	path := rollout(t, Dir(t.TempDir()), testSID1, 0,
		[2]string{"session_meta", `{"id":"` + testSID1 + `","cli_version":"0.144.1","history_mode":"paginated"}`},
		model(`{"type":"custom_tool_call","call_id":"c1","name":"exec","input":"tools.exec_command({cmd:'ls'})"}`),
		model(`{"type":"custom_tool_call_output","call_id":"c1","output":"a.go"}`),
		model(`{"type":"custom_tool_call","call_id":"c2","name":"exec","input":"tools.apply_patch('…')"}`),
		item(`{"type":"FileChange","id":"p1","status":"completed","changes":{"/repo/n":{"type":"add","content":"x\n"}}}`),
		model(`{"type":"custom_tool_call_output","call_id":"c2","output":"ok"}`),
	)
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	wantOutline(t, tl.Events,
		`调用 exec_command {"command":"ls"}`, "结果 a.go",
		`调用 file_add {"content":"x\n","path":"/repo/n"}`, "结果 /repo/n 对比0段",
	)
}

func TestForkShowsHistoryBeforeIt(t *testing.T) {
	codexDir := Dir(t.TempDir())
	rollout(t, codexDir, testSID1, 0,
		meta(testSID1, ""),
		model(`{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,`+png1+`"}]}`),
		item(`{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"原来的问题"},{"type":"local_image","path":"/x.png"}]}`),
		item(`{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"原来的回答"}]}`),
		[2]string{"event_msg", `{"type":"token_count","info":{"total_token_usage":{"input_tokens":100,"output_tokens":10}}}`},
		item(`{"type":"UserMessage","id":"u2","content":[{"type":"text","text":"分叉之后原会话又说的"}]}`),
	)
	fork := rollout(t, codexDir, testSID2, 5,
		meta(testSID2, `,"forked_from_id":"`+testSID1+`","history_base":{"thread_id":"`+testSID1+`","end_ordinal_exclusive":5,"end_byte_offset":1}`),
		item(`{"type":"UserMessage","id":"u3","content":[{"type":"text","text":"新的问题"}]}`),
		[2]string{"event_msg", `{"type":"token_count","info":{"total_token_usage":{"input_tokens":130,"output_tokens":15}}}`},
	)
	tl, err := ReadTimeline(fork)
	if err != nil {
		t.Fatal(err)
	}
	wantOutline(t, tl.Events, "user 原来的问题", "图 "+testSID1+":1.0", "assistant 原来的回答", "user 新的问题")
	if u := tl.fullUsage("", nil, nil).Snapshot(nil); u.Total != (usage.Tokens{Input: 130, Output: 15}) || len(u.Turns) != 2 {
		t.Errorf("用量 = %+v", u)
	}
	if _, data, err := ReadSessionImage(fork, testSID1+":1.0"); err != nil || data != png1 {
		t.Errorf("分叉之前的图片取不到：%q %v", data, err)
	}
}

func TestSubagentSkipsInheritedHistory(t *testing.T) {
	codexDir := Dir(t.TempDir())
	path := rollout(t, codexDir, testSID3, 0,
		[2]string{"session_meta", `{"id":"` + testSID3 + `","cli_version":"0.177.3","history_mode":"paginated","subagent_history_start_ordinal":4,"source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + testSID1 + `"}}}}`},
		meta(testSID1, ""),
		item(`{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"父会话的问题"}]}`),
		[2]string{"compacted", `{}`},
		item(`{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"开始"}]}`),
		model(`{"type":"function_call","call_id":"c1","name":"exec_command","arguments":"{\"cmd\":\"make\"}"}`),
		model(`{"type":"function_call_output","call_id":"c1","output":[{"type":"input_text","text":"好了"},{"type":"input_image","image_url":"data:image/png;base64,`+png1+`"},{"type":"encrypted_content","encrypted_content":"gAAAA"}]}`),
	)
	if _, ok, err := Summarize(codexDir, path); ok || err != nil {
		t.Errorf("子代理的会话不该单独列出：ok=%v err=%v", ok, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cut := strings.Index(string(raw), `{"ordinal":6`)
	first, line := subagentChunkEventsUncached(path, raw[:cut], 0)
	second, _ := subagentChunkEventsUncached(path, raw[cut:], line)
	var events []conv.HistoryEvent
	for _, e := range append(first, second...) {
		events = append(events, conv.HistoryEvent{Type: e.Type, Message: &e.Message, ToolUseResult: e.ToolUseResult})
	}
	wantOutline(t, events, "assistant 开始", `调用 exec_command {"cmd":"make"}`, `调用 exec_command {"cmd":"make"}`, "结果 好了 图6.0")
	if a, b := events[1].Message.Content.Blocks[0].ID, events[2].Message.Content.Blocks[0].ID; a != b {
		t.Errorf("同一次调用的编号不同：%q、%q", a, b)
	}
	if _, data, err := ReadSessionImage(path, "6.0"); err != nil || data != png1 {
		t.Errorf("输出里的图片取不到：%q %v", data, err)
	}
}

func TestPlanCallUsesCommonSteps(t *testing.T) {
	path := rollout(t, Dir(t.TempDir()), testSID1, 0,
		meta(testSID1, ""),
		model(`{"type":"function_call","call_id":"c1","name":"update_plan","arguments":"{\"plan\":[{\"step\":\"查\",\"status\":\"completed\"},{\"step\":\"改\",\"status\":\"in_progress\"}]}"}`),
	)
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	wantOutline(t, tl.Events, `调用 update_plan {"steps":[{"status":"completed","title":"查"},{"status":"in_progress","title":"改"}]}`)
}

func TestSearchReadsWhatTheUserSees(t *testing.T) {
	path := rollout(t, Dir(t.TempDir()), testSID1, 0,
		meta(testSID1, ""),
		model(`{"type":"message","role":"user","content":[{"type":"input_text","text":"# AGENTS.md instructions 内部规则"}]}`),
		item(`{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"修 Bug"}]}`),
		item(`{"type":"EnteredReviewMode","id":"v1"}`),
		item(`{"type":"UserMessage","id":"u2","content":[{"type":"text","text":"Review the changes"}]}`),
		item(`{"type":"ExitedReviewMode","id":"v2"}`),
		item(`{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"修好了"}]}`),
		item(`{"type":"Plan","id":"p1","text":"先写测试"}`),
	)
	for needle, want := range map[string]string{"bug": "user", "修好了": "assistant", "先写": "assistant", "内部规则": "", "review the": ""} {
		if role, text, ok := SearchTranscript(t.Context(), path, needle); ok != (want != "") || (ok && role != want) {
			t.Errorf("搜 %q = (%q, %q, %v)，应由 %q 说", needle, role, text, ok, want)
		}
	}
}

func TestAgentScanSkipsInheritedHistory(t *testing.T) {
	codexDir := Dir(t.TempDir())
	path := rollout(t, codexDir, testSID3, 0,
		[2]string{"session_meta", `{"id":"` + testSID3 + `","cli_version":"0.177.3","history_mode":"paginated","subagent_history_start_ordinal":4}`},
		[2]string{"session_meta", `{"id":"` + testSID1 + `","agent_nickname":"父会话"}`},
		model(`{"type":"function_call","call_id":"p1","name":"spawn_agent","arguments":"{}"}`),
		[2]string{"turn_context", `{"model":"gpt-6-luna"}`},
		[2]string{"event_msg", `{"type":"task_started"}`},
		model(`{"type":"custom_tool_call","call_id":"c1","name":"exec","input":"text(await tools.exec_command({cmd:\"rg \\\"a b\\\" .\"}))"}`),
		item(`{"type":"CommandExecution","id":"exec-1","command":["rg","a b","."],"exit_code":0}`),
		item(`{"type":"CommandExecution","id":"exec-2","command":["ls"],"exit_code":0}`),
		model(`{"type":"custom_tool_call_output","call_id":"c1","output":"ok"}`),
		model(`{"type":"function_call","call_id":"c2","name":"exec_command","arguments":"{\"cmd\":\"ls\"}"}`),
		item(`{"type":"CommandExecution","id":"c2","command":["ls"],"exit_code":0}`),
		item(`{"type":"FileChange","id":"exec-3","status":"completed","changes":{"/r/a":{"type":"add","content":"x"},"/r/b":{"type":"add","content":"y"}}}`),
		model(`{"type":"function_call","call_id":"q1","name":"request_user_input_async","arguments":"{}"}`),
		model(`{"type":"function_call_output","call_id":"q1","output":"ok"}`),
		model(`{"type":"custom_tool_call","call_id":"c3","name":"exec","input":"text(await tools.exec_command({cmd:\"rg \\\"a b\\\" .\"}))"}`),
	)
	st := NewAgentTreeReader().readRolloutScan(codexDir, path, fsutil.StatFile(path))
	if st == nil {
		t.Fatal("没读出来")
	}
	if st.toolUses != 5 || len(st.pendingTools) != 2 || st.metaNickname != "" || st.model != "gpt-6-luna" {
		t.Errorf("步数 %d、没做完 %d、名字 %q、模型 %q", st.toolUses, len(st.pendingTools), st.metaNickname, st.model)
	}
	if st.lastActivity != `rg "a b" .` {
		t.Errorf("正在做 %q，应是脚本里的命令", st.lastActivity)
	}
	if want := parseTimestampMillis("2026-12-12T05:00:00Z"); st.startedAt != want {
		t.Errorf("开始时刻 %d，应为 %d", st.startedAt, want)
	}
}

func TestSubagentUsageExcludesInherited(t *testing.T) {
	tokens := func(in, out string) [2]string {
		return [2]string{"event_msg", `{"type":"token_count","info":{"total_token_usage":{"input_tokens":` + in + `,"output_tokens":` + out + `}}}`}
	}
	path := rollout(t, Dir(t.TempDir()), testSID3, 0,
		[2]string{"session_meta", `{"id":"` + testSID3 + `","cli_version":"0.177.3","history_mode":"paginated","subagent_history_start_ordinal":3}`},
		meta(testSID1, ""),
		tokens("100", "10"),
		tokens("30", "5"),
	)
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	if u := tl.fullUsage("", nil, nil).Snapshot(nil); u.Total != (usage.Tokens{Input: 30, Output: 5}) {
		t.Errorf("用量 = %+v", u)
	}
}

func TestMessagesAfterUnfinishedReview(t *testing.T) {
	started := [2]string{"event_msg", `{"type":"task_started"}`}
	path := rollout(t, Dir(t.TempDir()), testSID1, 0,
		meta(testSID1, ""), started,
		item(`{"type":"EnteredReviewMode","id":"v1","review":"current changes"}`), started,
		item(`{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"Review the changes"}]}`),
		started,
		item(`{"type":"UserMessage","id":"u2","content":[{"type":"text","text":"接着说"}]}`),
	)
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	wantOutline(t, tl.Events, `调用 review_mode {"review":"current changes"}`, "结果 ", "user 接着说")
	if _, _, ok := SearchTranscript(t.Context(), path, "接着说"); !ok {
		t.Error("搜不到审查之后的消息")
	}
	if s, _, _ := Summarize("", path); s.Preview != "接着说" {
		t.Errorf("预览 = %q", s.Preview)
	}
}

func TestFirstUserPreview(t *testing.T) {
	for _, tc := range []struct{ content, want string }{
		{`{"type":"text","text":"[Attached file: /a/file.png]\n\n/skill 处理图片"},{"type":"skill","name":"skill"}`, "/skill 处理图片"},
		{`{"type":"local_image","path":"/a/image.png"}`, locales.M("previewImage").String()},
		{`{"type":"text","text":"[Attached file: /a/note.txt]"}`, "note.txt"},
		{`{"type":"text","text":"# AGENTS.md instructions 怎么写"}`, "# AGENTS.md instructions 怎么写"},
	} {
		dir := Dir(t.TempDir())
		path := rollout(t, dir, testSID1, 0, meta(testSID1, ""),
			item(`{"type":"UserMessage","id":"answer","content":[{"type":"text","text":"<send_user_message_question_reply>[{\"questionItemId\":\"q\",\"question\":\"继续吗\",\"answer\":\"是\"}]</send_user_message_question_reply>"}]}`),
			item(`{"type":"UserMessage","id":"u1","content":[`+tc.content+`]}`),
			item(`{"type":"UserMessage","id":"u2","content":[{"type":"text","text":"继续"}]}`))
		s, ok, err := Summarize(dir, path)
		if err != nil || !ok || s.Title != "" || s.Preview != tc.want {
			t.Fatalf("标题 %q，预览 %q，要 %q，错误 %v", s.Title, s.Preview, tc.want, err)
		}
	}
}

func TestImageViewUsesRecordedOutput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "changed.png")
	if err := os.WriteFile(path, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	const second = "AAAA"
	output := model(`{"type":"custom_tool_call_output","call_id":"c","output":[{"type":"input_image","image_url":"data:image/png;base64,` + png1 + `"},{"type":"input_text","text":"ok"},{"type":"input_image","image_url":"data:image/png;base64,` + second + `"}]}`)
	file := rollout(t, Dir(dir), testSID1, 0, meta(testSID1, ""),
		model(`{"type":"custom_tool_call","call_id":"c","name":"exec","input":"view()"}`),
		item(`{"type":"ImageView","id":"v1","path":"file://`+path+`"}`),
		item(`{"type":"ImageView","id":"v2","path":"file://`+path+`.gone.png"}`), output)
	tl, err := ReadTimeline(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(tl.Events) != 4 {
		t.Fatalf("步骤重复：%v", outline(tl.Events))
	}
	for i, want := range []string{png1, second} {
		images := tl.Events[2*i+1].Message.Content.Blocks[0].Content.Blocks
		if len(images) != 1 {
			t.Fatalf("图片丢失：%v", outline(tl.Events))
		}
		if _, data, err := ReadSessionImage(file, images[0].Ref); err != nil || data != want {
			t.Fatalf("图 %d 取回 %q, %v", i, data, err)
		}
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	events, _ := subagentChunkEventsUncached(file, []byte(strings.SplitAfter(string(raw), "\n")[4]), 4)
	if len(events) != 2 || events[1].Message.Content.Blocks[0].Content.Blocks[0].Ref != "4.1" {
		t.Fatalf("分段读取时没有更新旧步骤：%+v", events)
	}
}

func TestLegacyUserImage(t *testing.T) {
	file := rollout(t, Dir(t.TempDir()), testSID1, 0, [2]string{"session_meta", `{"id":"` + testSID1 + `"}`},
		model(`{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,`+png1+`"}]}`))
	tl, err := ReadTimeline(file)
	if err != nil {
		t.Fatal(err)
	}
	wantOutline(t, tl.Events, "图 1.0")
}

func TestImageViewAvoidsAmbiguousOutput(t *testing.T) {
	for _, tc := range []struct {
		calls int
		views int
	}{{2, 1}, {1, 2}} {
		dir := t.TempDir()
		lines := [][2]string{meta(testSID1, "")}
		for i := range tc.calls {
			lines = append(lines, model(fmt.Sprintf(`{"type":"custom_tool_call","call_id":"c%d","name":"exec","input":"run()"}`, i)))
		}
		for i := range tc.views {
			lines = append(lines, item(fmt.Sprintf(`{"type":"ImageView","id":"v%d","path":"file://%s/missing.png"}`, i, dir)))
		}
		lines = append(lines, model(`{"type":"custom_tool_call_output","call_id":"c0","output":[{"type":"input_image","image_url":"data:image/png;base64,`+png1+`"}]}`))
		tl, err := ReadTimeline(rollout(t, Dir(dir), testSID1, 0, lines...))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(outline(tl.Events), "\n"); strings.Contains(got, "图") || len(tl.Events) != 2*tc.views {
			t.Fatalf("不能确定归属的图片被分给了步骤：%s", got)
		}
	}
}

func TestCommandExitCodeInRollout(t *testing.T) {
	path := rollout(t, Dir(t.TempDir()), testSID1, 0,
		meta(testSID1, ""),
		item(`{"type":"CommandExecution","id":"c-out","command":["sh","-c","false"],"cwd":"file:///repo","aggregated_output":"exit code 9\nboom\n","exit_code":3,"status":"failed"}`),
		item(`{"type":"CommandExecution","id":"c-empty","command":["sh","-c","exit 5"],"cwd":"file:///repo","aggregated_output":"","exit_code":5,"status":"failed"}`),
	)
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	r := transcript.New("")
	for _, ev := range tl.Events {
		if ev.Message == nil {
			continue
		}
		switch ev.Type {
		case "assistant":
			r.ApplyAssistant(*ev.Message, true)
		case "user":
			r.ApplyUser(*ev.Message, false, transcript.UserOptions{Result: ev.ToolUseResult})
		}
	}
	byID := map[string]*transcript.Step{}
	for _, it := range r.Items {
		for _, s := range it.Steps {
			byID[s.ID] = s
		}
	}
	if s := byID["c-out"]; s == nil || s.Status != transcript.ToolFailed || s.ExitCode == nil || *s.ExitCode != 3 || s.Outcome != "boom" {
		t.Fatalf("有输出非零退出码步骤不对：%+v", s)
	}
	if s := byID["c-empty"]; s == nil || s.Status != transcript.ToolFailed || s.ExitCode == nil || *s.ExitCode != 5 || s.Outcome != "" || s.Result != "" {
		t.Fatalf("空输出非零退出码步骤不对：%+v", s)
	}
}

func TestPlanExplanationAndOutputNormalization(t *testing.T) {
	lines := [][2]string{
		model(`{"type":"function_call","call_id":"c1","name":"update_plan","arguments":"{\"explanation\":\"  先调研再改  \",\"plan\":[{\"step\":\"查\",\"status\":\"completed\"},{\"step\":\"改\",\"status\":\"in_progress\"}]}"}`),
		model(`{"type":"function_call_output","call_id":"c1","output":"Plan updated"}`),
		model(`{"type":"function_call","call_id":"c2","name":"update_plan","arguments":"{\"explanation\":\"失败说明\",\"plan\":[{\"step\":\"验\",\"status\":\"pending\"}]}"}`),
		model(`{"type":"function_call_output","call_id":"c2","output":"error: invalid plan"}`),
		model(`{"type":"function_call","call_id":"c3","name":"update_plan","arguments":"{\"plan\":[{\"step\":\"收尾\",\"status\":\"completed\"}]}"}`),
		model(`{"type":"function_call_output","call_id":"c3","output":"Plan updated"}`),
		model(`{"type":"function_call","call_id":"c4","name":"update_plan","arguments":"{\"plan\":[{\"step\":\"甲\",\"status\":\"inProgress\"},{\"step\":\"乙\",\"status\":\"in-progress\"},{\"step\":\"丙\",\"status\":\"DONE\"},{\"step\":\"丁\",\"status\":\"canceled\"}]}"}`),
		model(`{"type":"function_call_output","call_id":"c4","output":""}`),
		model(`{"type":"function_call","call_id":"c5","name":"update_plan","arguments":"{\"plan\":[]}"}`),
		model(`{"type":"function_call_output","call_id":"c5","output":""}`),
	}
	for _, tc := range []struct {
		name string
		mode string
	}{
		{"paginated", "paginated"},
		{"legacy", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			all := append([][2]string{meta(testSID1, tc.mode)}, lines...)
			tl, err := ReadTimeline(rollout(t, Dir(t.TempDir()), testSID1, 0, all...))
			if err != nil {
				t.Fatal(err)
			}
			wantOutline(t, tl.Events,
				`调用 update_plan {"explanation":"先调研再改","steps":[{"status":"completed","title":"查"},{"status":"in_progress","title":"改"}]}`,
				`结果 先调研再改`,
				`调用 update_plan {"explanation":"失败说明","steps":[{"status":"pending","title":"验"}]}`,
				`结果 error: invalid plan`,
				`调用 update_plan {"steps":[{"status":"completed","title":"收尾"}]}`,
				`结果 plan updated`,
				`调用 update_plan {"steps":[{"status":"in_progress","title":"甲"},{"status":"in_progress","title":"乙"},{"status":"completed","title":"丙"},{"status":"cancelled","title":"丁"}]}`,
				`结果 plan updated`,
				`调用 update_plan {"steps":[]}`,
				`结果 plan updated`,
			)
		})
	}
}
