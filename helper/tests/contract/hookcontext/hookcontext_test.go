// Package hookcontext 固定真 Claude Code 对 SessionStart hook 附加上下文的行为：输出里的 hook_response 和会话记录里的
// hook_additional_context 附件各在什么时候出现。helper/conv/hookcontext.go 照这些行为从输出得出和读历史时一样的提示。
package hookcontext

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

const settings = `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"printf '{\"hookSpecificOutput\":{\"hookEventName\":\"SessionStart\",\"additionalContext\":\"仓库信息\"}}'"}]}]}}`

// serve 是假的 Messages API：压缩的请求回一段摘要，别的回 ok。
func serve(w http.ResponseWriter, r *http.Request) {
	if !harness.IsMessagesRequest(r) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	body, _ := harness.ParseObj(string(raw))
	text := "ok"
	if msgs := harness.Arr(body, "messages"); len(msgs) > 0 {
		last, _ := msgs[len(msgs)-1].(map[string]any)
		if strings.Contains(strings.ToLower(harness.TextOf(last["content"])), "summary") {
			text = "<summary>fake summary</summary>"
		}
	}
	stream, _ := harness.Bool(body, "stream")
	harness.WriteMessagesResponse(w, stream, "msg_"+harness.RandomUUID(), "claude-fake", 100, []map[string]any{harness.TextBlock(text)}, "end_turn")
}

// turn 发一条消息，返回从上次读到的地方起到这一轮结束的各行里对话用得上的：
// hook:<名字>:<附加上下文>、init、compact_boundary、result。
func turn(c *harness.Claude, prompt string) []string {
	c.User(prompt, "", nil)
	var out []string
	for _, e := range c.Until(90*time.Second, func(o map[string]any) bool { return harness.Str(o, "type") == "result" }) {
		switch kind := harness.Str(e, "type") + "/" + harness.Str(e, "subtype"); kind {
		case "system/hook_response":
			hook, _ := harness.ParseObj(harness.Str(e, "stdout"))
			out = append(out, "hook:"+harness.Str(e, "hook_name")+":"+harness.Str(harness.Obj(hook, "hookSpecificOutput"), "additionalContext"))
		case "system/init", "system/compact_boundary":
			out = append(out, harness.Str(e, "subtype"))
		case "result/success":
			out = append(out, "result")
		}
	}
	return out
}

// recorded 是会话记录里的 hook 附件、压缩标记和测试发的那几条消息，按先后。
func recorded(t *testing.T, home string, prompts ...string) []string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", "*.jsonl"))
	if len(files) != 1 {
		t.Fatalf("会话记录应只有一份：%v", files)
	}
	f, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		o, ok := harness.ParseObj(sc.Text())
		if !ok {
			continue
		}
		att := harness.Obj(o, "attachment")
		text := harness.TextOf(harness.Obj(o, "message")["content"])
		switch {
		case harness.Str(att, "type") == "hook_additional_context":
			var parts []string
			for _, p := range harness.Arr(att, "content") {
				s, _ := p.(string)
				parts = append(parts, s)
			}
			out = append(out, "hook:"+strings.Join(parts, "|"))
		case harness.Str(o, "subtype") == "compact_boundary":
			out = append(out, "compact_boundary")
		case harness.Str(o, "type") == "user" && contains(prompts, text):
			out = append(out, "user:"+text)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func expect(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s：%q，应为 %q", what, got, want)
	}
}

func TestSessionStartHookContext(t *testing.T) {
	harness.RequireClaude(t)
	home := harness.NewHome(t)
	server := httptest.NewServer(http.HandlerFunc(serve))
	t.Cleanup(server.Close)
	start := func(args ...string) *harness.Claude {
		return harness.StartClaude(t, harness.ClaudeOptions{Home: home, BaseURL: server.URL, Settings: settings,
			Args: append([]string{"--permission-mode", "default"}, args...)})
	}

	// 进程刚起来就跑 hook，hook_response 排在第一轮的 init 之前；附件等第一条消息才写，排在它前面
	c := start()
	expect(t, "第一轮的输出", turn(c, "一"), []string{"hook:SessionStart:startup:仓库信息", "init", "result"})
	expect(t, "第一轮后的记录", recorded(t, home, "一"), []string{"hook:仓库信息", "user:一"})

	// 压缩时再跑一次，hook_response 排在压缩那一轮的 init 和压缩标记之前；同样的一段也重新写，写在压缩标记之后
	expect(t, "压缩那一轮的输出", turn(c, "/compact"), []string{"hook:SessionStart:compact:仓库信息", "init", "compact_boundary", "result"})
	afterCompact := []string{"hook:仓库信息", "user:一", "compact_boundary", "hook:仓库信息"}
	expect(t, "压缩后的记录", recorded(t, home, "一"), afterCompact)

	// 压缩后的下一轮：不再跑 hook，也不再写
	expect(t, "压缩后一轮的输出", turn(c, "二"), []string{"init", "result"})
	afterCompact = append(afterCompact, "user:二")
	expect(t, "压缩后一轮的记录", recorded(t, home, "一", "二"), afterCompact)
	session := harness.Str(harness.SystemEvents(c.Events(), "init")[0], "session_id")
	c.Close()

	// 接着会话：hook 照跑，同样的一段不再写
	c = start("--resume", session)
	expect(t, "接着会话那一轮的输出", turn(c, "三"), []string{"hook:SessionStart:resume:仓库信息", "init", "result"})
	expect(t, "接着会话后的记录", recorded(t, home, "一", "二", "三"), append(afterCompact, "user:三"))
}
