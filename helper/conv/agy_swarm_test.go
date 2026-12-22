package conv

import (
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func waitForCondition(t *testing.T, ch <-chan struct{}, cond func() bool, desc string) {
	t.Helper()
	if cond() {
		return
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ch:
			if cond() {
				return
			}
		case <-timer.C:
			t.Fatalf("等待条件超时：%s", desc)
		}
	}
}

func TestAgySwarmDiskStateAndToolRefresh(t *testing.T) {
	const (
		sid     = "51111111-1111-1111-1111-111111111111"
		alphaID = "52222222-2222-2222-2222-222222222222"
	)
	var (
		mu   sync.Mutex
		snap *sessionproto.SwarmSnapshot
	)
	h := newAgyHarness(t, func(d *Deps) {
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != sid {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			return snap
		}
	})

	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	if h.state(1, "swarm") != nil {
		t.Fatalf("无落盘时 swarm 应为 nil：%v", h.state(1, "swarm"))
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "启动 swarm"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine(sid))

	h.feed(c, l, busOut("agy", bridgeproto.ToolCallBody{ToolCallID: "sw-1", Name: "swarm", RawInput: json.RawMessage(`{"action":"title","title":"ReplayIgnored"}`)}))
	mu.Lock()
	snap = &sessionproto.SwarmSnapshot{
		SessionID:    sid,
		SwarmID:      sid,
		Title:        "From Disk",
		Backend:      "local",
		Head:         1,
		WorkingCount: 1,
		Members: []sessionproto.SwarmMemberDetail{
			{Name: "coordinator", Role: "coordinator", Status: "waiting", ConversationID: sid},
			{Name: "alpha", Role: "worker", Model: "gemini-4-neon-high", Status: "working", ConversationID: alphaID},
		},
		Messages: []sessionproto.SwarmMessage{
			{Seq: 1, Agent: "coordinator", Text: "@alpha start", Time: "2026-11-30 10:00:00"},
		},
		Plan: &sessionproto.SwarmPlan{
			Goal: &sessionproto.SwarmPlanGoal{Title: "Fast Field", Line: "Not in conv.state"},
		},
	}
	mu.Unlock()

	h.feed(c, l, busOut("agy", bridgeproto.ToolResultBody{ToolCallID: "sw-1", Status: bridgeproto.ToolCompleted, Text: `{"status":"titled"}`}))

	sw, ok := h.state(1, "swarm").(map[string]any)
	if !ok {
		t.Fatalf("tool_result 后应立即读到落盘 swarm：%v", h.state(1, "swarm"))
	}
	if sw["title"] != "From Disk" {
		t.Fatalf("swarm.title = %v, want From Disk", sw["title"])
	}
	if sw["workingCount"] != float64(1) {
		t.Fatalf("swarm.workingCount = %v, want 1", sw["workingCount"])
	}
	for _, forbidden := range []string{"messages", "plan", "channels", "alerts"} {
		if _, exists := sw[forbidden]; exists {
			t.Fatalf("conv.state.swarm 不应包含快变字段 %q：%v", forbidden, sw)
		}
	}
}

func TestAgySwarmActivePreventsReleaseAndCountsActivity(t *testing.T) {
	const (
		sid     = "61111111-1111-1111-1111-111111111111"
		alphaID = "62222222-2222-2222-2222-222222222222"
		betaID  = "63333333-3333-3333-3333-333333333333"
	)

	var mu sync.Mutex
	curSnap := &sessionproto.SwarmSnapshot{
		SessionID:    sid,
		Title:        "Live Swarm",
		WorkingCount: 2,
		Members: []sessionproto.SwarmMemberDetail{
			{Name: "coordinator", Role: "coordinator", Status: "waiting", ConversationID: sid},
			{Name: "alpha", Role: "worker", Status: "working", ConversationID: alphaID},
			{Name: "beta", Role: "worker", Status: "working", ConversationID: betaID},
		},
	}
	polled := make(chan struct{}, 64)
	var pollCount atomic.Int32

	h := newAgyHarness(t, func(d *Deps) {
		d.Poll.Swarm = 10 * time.Millisecond
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != sid {
				return nil
			}
			pollCount.Add(1)
			select {
			case polled <- struct{}{}:
			default:
			}
			mu.Lock()
			defer mu.Unlock()
			return curSnap
		}
	})

	h.call(9, "conv.activity", map[string]any{})
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开始"})
	c, l := h.conv(1, "a"), h.link(0)

	h.feed(c, l,
		initLine(sid),
		busOut("agy", bridgeproto.BackgroundTasksChangedBody{Tasks: []bridgeproto.BackgroundTaskSummary{{TaskID: "t1", TaskType: bridgeproto.TaskTypeLocalBash}}}),
		resultOK,
	)

	act := h.activityOf(9)[sid].(map[string]any)
	if act["activity"] != "background" || act["tasks"] != float64(3) {
		t.Fatalf("应计入后台任务与 swarm 工作中成员：got %v, want background/3", act)
	}

	h.feed(c, l, busOut("agy", bridgeproto.BackgroundTasksChangedBody{Tasks: []bridgeproto.BackgroundTaskSummary{}}))
	act2 := h.activityOf(9)[sid].(map[string]any)
	if act2["activity"] != "background" || act2["tasks"] != float64(2) {
		t.Fatalf("仅 swarm 工作中时 conv.activity 不对：%v", act2)
	}

	h.call(1, "conv.close", map[string]any{"conv": "a"})
	start := time.Now()
	releasable := func(at time.Time) bool {
		v, _ := c.Call(func() (any, error) { return c.releasable(at), nil })
		return v == true
	}
	if releasable(start) || releasable(start.Add(time.Hour)) {
		t.Fatal("有工作中 swarm 成员时不应允许空闲释放 agy 进程")
	}

	mu.Lock()
	curSnap = &sessionproto.SwarmSnapshot{
		SessionID:    sid,
		Title:        "Live Swarm",
		WorkingCount: 0,
		Members: []sessionproto.SwarmMemberDetail{
			{Name: "coordinator", Role: "coordinator", Status: "waiting", ConversationID: sid},
			{Name: "alpha", Role: "worker", Status: "waiting", ConversationID: alphaID},
			{Name: "beta", Role: "worker", Status: "killed", ConversationID: betaID},
		},
	}
	mu.Unlock()

	waitForCondition(t, polled, func() bool {
		h.settle(c)
		entry, _ := h.activityOf(9)[sid].(map[string]any)
		return entry != nil && entry["activity"] == "idle" && entry["tasks"] == nil
	}, "轮询更新 swarm 完成后 conv.activity 切回 idle")

	if releasable(start) || releasable(start.Add(releaseAfter-time.Second)) {
		t.Fatal("未满 releaseAfter 不应释放")
	}
	if !releasable(start.Add(releaseAfter)) || !l.left {
		t.Fatalf("满 releaseAfter 后应释放进程：left=%v", l.left)
	}

	c.bg.Wait()
}

func TestAgySwarmIdlePollSlowsWhenNoMemberWorks(t *testing.T) {
	const (
		sid      = "7a111111-1111-1111-1111-111111111111"
		alphaID  = "7a222222-2222-2222-2222-222222222222"
		slowPoll = time.Hour
		idlePoll = 2 * time.Hour
	)
	var mu sync.Mutex
	working := 0
	h := newAgyHarness(t, func(d *Deps) {
		d.Poll.Swarm = slowPoll
		d.Poll.SwarmIdle = idlePoll
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != sid {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			status := "waiting"
			if working > 0 {
				status = "working"
			}
			return &sessionproto.SwarmSnapshot{
				SessionID:    sid,
				WorkingCount: working,
				Members: []sessionproto.SwarmMemberDetail{
					{Name: "coordinator", Role: "coordinator", Status: "waiting", ConversationID: sid},
					{Name: "alpha", Role: "worker", Status: status, ConversationID: alphaID},
				},
			}
		}
	})
	setWorking := func(n int) {
		mu.Lock()
		working = n
		mu.Unlock()
	}

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开始"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine(sid), resultOK)

	scheduled := func(step string, reread bool) time.Duration {
		t.Helper()
		v, err := c.Call(func() (any, error) {
			if reread {
				c.swarm.refresh()
			}
			return c.swarm.interval, nil
		})
		if err != nil {
			t.Fatalf("%s：%v", step, err)
		}
		return v.(time.Duration)
	}
	interval := func(step string) time.Duration { t.Helper(); return scheduled(step, true) }

	if got := interval("没有成员干活"); got != idlePoll {
		t.Fatalf("有人拿着、没有成员干活时应排空闲间隔：got %v", got)
	}
	setWorking(1)
	if got := interval("有成员干活"); got != slowPoll {
		t.Fatalf("有成员干活时应回到低频间隔：got %v", got)
	}
	setWorking(0)
	if got := interval("成员都停下"); got != idlePoll {
		t.Fatalf("成员都停下后应再放慢：got %v", got)
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "接着"})
	if got := scheduled("协调者开始回答", false); got != slowPoll {
		t.Fatalf("协调者开始回答时应当场换回低频间隔：got %v", got)
	}
	if got := interval("协调者在回答"); got != slowPoll {
		t.Fatalf("协调者在回答时应保持低频间隔：got %v", got)
	}
	h.feed(c, l, resultOK)
	if got := interval("协调者答完"); got != idlePoll {
		t.Fatalf("协调者答完、没有成员干活时应放慢：got %v", got)
	}

	h.call(1, "conv.close", map[string]any{"conv": "a"})
	if got := interval("没人拿着"); got != slowPoll {
		t.Fatalf("没人拿着、进程还在时应用低频间隔：got %v", got)
	}
}

func TestAgySwarmHistoricalSessionDoesNotBlockRelease(t *testing.T) {
	const sid = "71111111-1111-1111-1111-111111111111"
	h := newAgyHarness(t, func(d *Deps) {
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != sid {
				return nil
			}
			return &sessionproto.SwarmSnapshot{
				SessionID:    sid,
				Title:        "Crashed Historical Swarm",
				WorkingCount: 1,
				Members: []sessionproto.SwarmMemberDetail{
					{Name: "alpha", Role: "worker", Status: "working"},
				},
			}
		}
	})

	h.call(9, "conv.activity", map[string]any{})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "cwd": "/w", "harness": "agy"})
	c := h.conv(1, "a")

	sw, ok := h.state(1, "swarm").(map[string]any)
	if !ok || sw["title"] != "Crashed Historical Swarm" || sw["workingCount"] != float64(1) {
		t.Fatalf("历史会话仍应展示落盘 swarm 状态：%v", h.state(1, "swarm"))
	}
	if _, exists := h.activityOf(9)[sid]; exists {
		t.Fatalf("无存活进程的历史会话不应报 conv.activity：%v", h.activityOf(9))
	}

	h.call(1, "conv.close", map[string]any{"conv": "a"})
	c.bg.Wait()
	now := time.Now()
	v1, _ := c.Call(func() (any, error) { return c.releasable(now), nil })
	v2, _ := c.Call(func() (any, error) { return c.releasable(now.Add(releaseAfter)), nil })
	if v1 == true || v2 != true {
		t.Fatalf("无进程的历史会话应可正常空闲回收：v1=%v v2=%v", v1, v2)
	}
}

func TestAgySwarmRemoteUnsupportedAndReadErrorState(t *testing.T) {
	const sid = "81111111-1111-1111-1111-111111111111"
	h := newAgyHarness(t, func(d *Deps) {
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != sid {
				return nil
			}
			return &sessionproto.SwarmSnapshot{
				SessionID:         sid,
				SwarmID:           sid,
				Backend:           "remote-cluster",
				RemoteUnsupported: true,
				Members:           []sessionproto.SwarmMemberDetail{},
				Messages:          []sessionproto.SwarmMessage{},
			}
		}
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "cwd": "/w", "harness": "agy"})

	rawBytes, _ := json.Marshal(h.state(1, "swarm"))
	var st sessionproto.SwarmState
	if err := json.Unmarshal(rawBytes, &st); err != nil {
		t.Fatalf("unmarshal swarm state: %v", err)
	}
	if !st.RemoteUnsupported || st.Backend != "remote-cluster" {
		t.Fatalf("远端不支持标记缺失：%+v", st)
	}
}

func TestAgySwarmToolUpdateRegistersLateSwarmToolName(t *testing.T) {
	const sid = "82222222-2222-2222-2222-222222222222"
	reads := 0
	h := newAgyHarness(t, func(d *Deps) {
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != sid {
				return nil
			}
			reads++
			return &sessionproto.SwarmSnapshot{
				SessionID: sid,
				SwarmID:   sid,
				Title:     fmt.Sprintf("Board #%d", reads),
				Members:   []sessionproto.SwarmMemberDetail{},
				Messages:  []sessionproto.SwarmMessage{},
			}
		}
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "go"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine(sid))
	before := reads

	// 首帧工具名尚未解析（"tool"），随后 ToolUpdateBody 补全为 "post_message"
	h.feed(c, l,
		busOut(bridgeproto.HarnessAgy, bridgeproto.ToolCallBody{
			ToolCallID: "tc-sw-late",
			Name:       "tool",
			Status:     bridgeproto.ToolInProgress,
		}),
		busOut(bridgeproto.HarnessAgy, bridgeproto.ToolUpdateBody{
			ToolCallID: "tc-sw-late",
			Name:       "post_message",
			Status:     bridgeproto.ToolInProgress,
		}),
		busOut(bridgeproto.HarnessAgy, bridgeproto.ToolResultBody{
			ToolCallID: "tc-sw-late",
			Name:       "post_message",
			Status:     bridgeproto.ToolCompleted,
			Text:       "posted",
		}),
	)
	if reads <= before {
		t.Fatalf("ToolUpdateBody 补全 swarm 工具名后，ToolResultBody 应触发看板刷新：before=%d after=%d", before, reads)
	}
}
