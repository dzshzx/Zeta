package conv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/usage"
)

func writeFile(t *testing.T, name string, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func costStateRecord(t *testing.T) string {
	return writeFile(t, "s1.jsonl",
		`{"type":"cost-state","totalCostUSD":0.1,"modelUsage":{"m":{"inputTokens":10}}}`,
		`{"type":"user","message":{"content":"hi"}}`,
		`{"type":"cost-state","totalCostUSD":0.3,"modelUsage":{"m":{"inputTokens":30}}}`)
}

func result(input, cost string) string {
	return `{"type":"result","subtype":"success","is_error":false,"result":"ok","total_cost_usd":` + cost +
		`,"usage":{"input_tokens":2},"modelUsage":{"m":{"inputTokens":` + input + `}}}`
}

func hostLog(t *testing.T) string {
	return writeFile(t, "out.jsonl", initLine("s1"), result("40", "0.45"))
}

func lastTurn(t *testing.T, c *Conversation) usage.Turn {
	t.Helper()
	v, _ := c.Call(func() (any, error) { return c.usageView(), nil })
	turns := v.(usage.Usage).Turns
	if len(turns) == 0 {
		t.Fatal("没有这一轮的用量")
	}
	return turns[len(turns)-1]
}

func resumeOneTurn(t *testing.T, log string, attached host.Attached, final string) usage.Turn {
	t.Helper()
	h := newHarness(t)
	record := costStateRecord(t)
	h.m.deps.Store.SessionFile = func(string) string { return record }
	h.m.deps.Host.OutputPath = func(string) string { return log }
	h.history = HistoryResult{}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "接着"})
	l := h.link(0)
	l.emit(attached)
	h.feed(c, l, initLine("s1"), final)
	return lastTurn(t, c)
}

func TestFirstTurnBaselineFollowsTheAttachedProcess(t *testing.T) {
	empty := writeFile(t, "empty.jsonl", initLine("s1"))
	if turn := resumeOneTurn(t, empty, host.Attached{Key: "k", From: 1}, result("40", "0.45")); turn.Tokens.Input != 10 ||
		turn.CostUSD == nil || *turn.CostUSD < 0.1499 || *turn.CostUSD > 0.1501 || turn.CostEstimated {
		t.Fatalf("起了新进程：%+v", turn)
	}
	if turn := resumeOneTurn(t, hostLog(t), host.Attached{Key: "running", From: 3, Joined: true}, result("55", "0.5")); turn.Tokens.Input != 15 ||
		turn.CostUSD == nil || *turn.CostUSD < 0.0499 || *turn.CostUSD > 0.0501 {
		t.Fatalf("接上跑完过一轮的进程：%+v", turn)
	}
	if turn := resumeOneTurn(t, empty, host.Attached{Key: "running", From: 2, Joined: true}, result("40", "0.45")); turn.Tokens.Input != 2 {
		t.Fatalf("接上还一轮没跑完的进程：%+v", turn)
	}
}

func TestReopenedConversationContinuesTheRunningProcess(t *testing.T) {
	h := newHarness(t)
	log := hostLog(t)
	h.m.deps.Host.OutputPath = func(key string) string {
		if key != "run" {
			t.Errorf("托管标识：%s", key)
		}
		return log
	}
	h.history = HistoryResult{}
	h.m.Adopt([]Hosted{{Key: "run", Session: "s1", Cwd: "/w", Lines: 2, Busy: true}})
	waitAttachCount(t, h, 1)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	c := h.conv(1, "a")
	l := linkOf(t, h, "run")
	l.emit(host.Attached{Key: "run", From: 3})
	h.feed(c, l, result("55", "0.5"))
	if turn := lastTurn(t, c); turn.Tokens.Input != 15 || turn.CostUSD == nil || *turn.CostUSD < 0.0499 || *turn.CostUSD > 0.0501 {
		t.Fatalf("接回后台进程的那一轮：%+v", turn)
	}
}

func TestCarriedUsagePicksTheResumedRecord(t *testing.T) {
	record := costStateRecord(t)
	var asked []string
	c := &Conversation{deps: Deps{Store: SessionStore{SessionFile: func(s string) string {
		asked = append(asked, s)
		if s == "missing" {
			return ""
		}
		return record
	}}}}
	if got := c.carriedUsage(); got == nil || *got != (usage.Carried{}) {
		t.Fatalf("新对话：%+v", got)
	}
	c.forkSource = "src"
	if got := c.carriedUsage(); got == nil || got.Tokens.Input != 30 || asked[len(asked)-1] != "src" {
		t.Fatalf("分支：%+v %v", got, asked)
	}
	c.session = "s1"
	if got := c.carriedUsage(); got == nil || asked[len(asked)-1] != "s1" {
		t.Fatalf("续上会话：%+v %v", got, asked)
	}
	c.session = "missing"
	if got := c.carriedUsage(); got != nil {
		t.Fatalf("找不到记录：%+v", got)
	}
}
