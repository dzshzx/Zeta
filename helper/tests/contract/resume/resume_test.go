package resume

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

const retiredModel = "claude-gone-4-0"

type fixture struct {
	t      *testing.T
	home   string
	server *httptest.Server

	mu         sync.Mutex
	lastModel  string
	lastEffort string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	harness.RequireClaude(t)
	f := &fixture{
		t:    t,
		home: harness.NewHome(t),
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fixture) lastRequest() (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastModel, f.lastEffort
}

func (f *fixture) serve(w http.ResponseWriter, r *http.Request) {
	if !harness.IsMessagesRequest(r) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	body, ok := harness.ParseObj(string(raw))
	if !ok {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	model := harness.Str(body, "model")
	if len(harness.Arr(body, "tools")) > 0 {
		effort := harness.Str(harness.Obj(body, "output_config"), "effort")
		f.mu.Lock()
		f.lastModel = model
		f.lastEffort = effort
		f.mu.Unlock()
	}
	if model == retiredModel {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprintf(w, `{"type":"error","error":{"type":"not_found_error","message":"model: %s"}}`, model)
		return
	}
	harness.WriteMessagesResponse(w, true, "msg_fake", model, 10, []map[string]any{harness.TextBlock("ok")}, "end_turn")
}

func (f *fixture) startClaude(args ...string) *harness.Claude {
	f.t.Helper()
	return harness.StartClaude(f.t, harness.ClaudeOptions{
		Home:    f.home,
		BaseURL: f.server.URL,
		Args:    args,
	})
}

func turnAndInit(c *harness.Claude, prompt string) (map[string]any, map[string]any) {
	c.User(prompt, "", nil)
	events := c.Until(90*time.Second, func(o map[string]any) bool {
		return harness.Str(o, "type") == "result"
	})
	var initEv map[string]any
	for _, e := range c.Events() {
		if harness.Str(e, "type") == "system" && harness.Str(e, "subtype") == "init" {
			initEv = e
		}
	}
	return events[len(events)-1], initEv
}

type runResult struct {
	session   string
	model     string
	requested string
	effort    string
	failed    bool
	result    string
}

func (f *fixture) runOnce(args ...string) runResult {
	f.t.Helper()
	c := f.startClaude(args...)
	res, initEv := turnAndInit(c, "hi")
	c.Close()
	if initEv == nil {
		f.t.Fatal("没有 system init")
	}
	reqModel, reqEffort := f.lastRequest()
	isErr, _ := harness.Bool(res, "is_error")
	return runResult{
		session:   harness.Str(initEv, "session_id"),
		model:     harness.Str(initEv, "model"),
		requested: reqModel,
		effort:    reqEffort,
		failed:    isErr,
		result:    harness.Str(res, "result"),
	}
}

func (f *fixture) findSessionFile(session string) string {
	f.t.Helper()
	var found string
	root := filepath.Join(f.home, ".claude", "projects")
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || found != "" {
			return nil
		}
		if d.Name() == session+".jsonl" {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	if found == "" {
		f.t.Fatalf("找不到会话记录：%s", session)
	}
	return found
}

func sumInputTokens(models map[string]any) int64 {
	var total int64
	for _, raw := range models {
		if m, ok := raw.(map[string]any); ok {
			if n, ok := harness.Int64(m, "inputTokens"); ok {
				total += n
			}
		}
	}
	return total
}

func (f *fixture) lastCostStateInput(session string) int64 {
	f.t.Helper()
	data, err := os.ReadFile(f.findSessionFile(session))
	if err != nil {
		f.t.Fatal(err)
	}
	var last string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, `"type":"cost-state"`) {
			last = line
		}
	}
	if last == "" {
		return 0
	}
	o, ok := harness.ParseObj(last)
	if !ok {
		return 0
	}
	return sumInputTokens(harness.Obj(o, "modelUsage"))
}

func (f *fixture) turnUsage(args ...string) (string, int64, int64) {
	f.t.Helper()
	c := f.startClaude(args...)
	res, _ := turnAndInit(c, "hi")
	c.Close()
	own, _ := harness.Int64(harness.Obj(res, "usage"), "input_tokens")
	return harness.Str(res, "session_id"), sumInputTokens(harness.Obj(res, "modelUsage")), own
}

func TestResumedCumulativeUsageContinuesFromTheLastCostState(t *testing.T) {
	f := newFixture(t)
	session, first, _ := f.turnUsage()
	if got := f.lastCostStateInput(session); got != first {
		t.Fatalf("进程退出时写下的累计=%d，应为 %d", got, first)
	}
	resumed, total, own := f.turnUsage("--resume", session)
	if resumed != session {
		t.Fatalf("resumed=%q，应为 %q", resumed, session)
	}
	if total != first+own {
		t.Fatalf("续上后累计=%d，应为 %d", total, first+own)
	}
	forked, forkTotal, forkOwn := f.turnUsage("--resume", session, "--fork-session")
	if forked == session {
		t.Fatal("分支会话 ID 不应相同")
	}
	wantFork := f.lastCostStateInput(session) + forkOwn
	if forkTotal != wantFork {
		t.Fatalf("分支累计=%d，应为 %d", forkTotal, wantFork)
	}
}

func TestResumeKeepsTheSessionModelButNotItsEffort(t *testing.T) {
	f := newFixture(t)
	fresh := f.runOnce()
	defModel := fresh.model
	sonnet := f.runOnce("--model", "sonnet", "--effort", "low")
	if sonnet.model != "claude-sonnet-5-5" || sonnet.model == defModel || sonnet.effort != "low" {
		t.Fatalf("sonnet=%+v default=%q", sonnet, defModel)
	}
	between := f.runOnce()
	if between.model != defModel || between.effort == "low" {
		t.Fatalf("between=%+v default=%q", between, defModel)
	}

	resumed := f.runOnce("--resume", sonnet.session)
	if resumed.session != sonnet.session || resumed.model != sonnet.model || resumed.requested != sonnet.model {
		t.Fatalf("resumed=%+v sonnet=%+v", resumed, sonnet)
	}
	if resumed.effort != between.effort {
		t.Fatalf("思考强度应回到默认：got=%q want=%q", resumed.effort, between.effort)
	}

	forked := f.runOnce("--resume", sonnet.session, "--fork-session")
	if forked.session == sonnet.session || forked.model != sonnet.model || forked.requested != sonnet.model {
		t.Fatalf("forked=%+v sonnet=%+v", forked, sonnet)
	}

	explicit := f.runOnce("--resume", sonnet.session, "--model", "default")
	if explicit.model != defModel || explicit.requested != defModel {
		t.Fatalf("explicit=%+v default=%q", explicit, defModel)
	}
}

func TestARetiredModelIsKeptUntilAnotherIsChosen(t *testing.T) {
	f := newFixture(t)
	made := f.runOnce("--model", "sonnet")
	record := f.findSessionFile(made.session)
	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.ReplaceAll(string(data), made.model, retiredModel)
	if err := os.WriteFile(record, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}

	c := f.startClaude("--resume", made.session)
	defer c.Close()
	failed, initEv := turnAndInit(c, "hi")
	if got := harness.Str(initEv, "model"); got != retiredModel {
		t.Fatalf("init model=%q，应为 %q", got, retiredModel)
	}
	if reqModel, _ := f.lastRequest(); reqModel != retiredModel {
		t.Fatalf("requested model=%q，应为 %q", reqModel, retiredModel)
	}
	if isErr, _ := harness.Bool(failed, "is_error"); !isErr {
		t.Fatalf("应失败：%v", failed)
	}
	if !strings.Contains(harness.Str(failed, "result"), retiredModel) {
		t.Fatalf("错误内容应包含下线模型：%v", failed["result"])
	}

	switched := c.Control(map[string]any{"subtype": "set_model", "model": "sonnet"})
	if got := harness.Str(switched, "subtype"); got != "success" {
		t.Fatalf("set_model 应成功：%v", switched)
	}
	okRes, _ := turnAndInit(c, "again")
	if isErr, _ := harness.Bool(okRes, "is_error"); isErr {
		t.Fatalf("切模型后应成功：%v", okRes)
	}
	if reqModel, _ := f.lastRequest(); reqModel != "claude-sonnet-5-5" {
		t.Fatalf("切模型后实际请求=%q", reqModel)
	}
}

func (f *fixture) slashModelLines(session, parent, name string) string {
	ids := []string{harness.RandomUUID(), harness.RandomUUID(), harness.RandomUUID()}
	contents := []string{
		"<local-command-caveat>The command below was run directly in Claude Code, not sent to you as a request, and its output goes straight to the user. It's recorded here as context for later messages.</local-command-caveat>",
		"<command-name>/model</command-name>\n            <command-message>model</command-message>\n            <command-args></command-args>",
		fmt.Sprintf("<local-command-stdout>Set model to `%s` for this session only</local-command-stdout>", name),
	}
	var sb strings.Builder
	for i, content := range contents {
		var p any
		if i == 0 {
			if parent != "" {
				p = parent
			}
		} else {
			p = ids[i-1]
		}
		entry := map[string]any{
			"parentUuid":  p,
			"isSidechain": false,
			"type":        "user",
			"message": map[string]any{
				"role":    "user",
				"content": content,
			},
			"uuid":       ids[i],
			"timestamp":  "2026-01-01T00:00:00.000Z",
			"userType":   "external",
			"entrypoint": "cli",
			"cwd":        filepath.Join(f.home, "proj"),
			"sessionId":  session,
			"version":    "2.1.330",
		}
		if i == 0 {
			entry["isMeta"] = true
		}
		sb.WriteString(harness.MustJSON(entry))
		sb.WriteByte('\n')
	}
	return sb.String()
}

func TestAModelSwitchedInTheTerminalIsNotRestored(t *testing.T) {
	f := newFixture(t)
	defModel := f.runOnce().model
	made := f.runOnce("--model", "sonnet")
	if made.model == defModel {
		t.Fatalf("made.model 不应等于默认模型 %q", defModel)
	}
	record := f.findSessionFile(made.session)
	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	var lastUUID string
	for _, line := range strings.Split(string(data), "\n") {
		if o, ok := harness.ParseObj(line); ok {
			if u := harness.Str(o, "uuid"); u != "" {
				lastUUID = u
			}
		}
	}
	if err := os.WriteFile(record, append(data, []byte(f.slashModelLines(made.session, lastUUID, "Haiku 4.5"))...), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := f.runOnce("--resume", made.session).model; got != made.model {
		t.Fatalf("有过回答应沿用最后一次回答的模型：got=%q want=%q", got, made.model)
	}

	bare := harness.RandomUUID()
	barePath := filepath.Join(filepath.Dir(record), bare+".jsonl")
	harness.WriteFile(t, barePath, f.slashModelLines(bare, "", "Haiku 4.5"), 0o644)
	resumed := f.runOnce("--resume", bare)
	if resumed.session != bare || resumed.model != defModel {
		t.Fatalf("无回答会话应恢复默认模型：resumed=%+v default=%q", resumed, defModel)
	}
}
