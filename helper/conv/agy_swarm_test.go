package conv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
)

func writeSwarmFixtureFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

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
	agyDir := t.TempDir()
	const (
		sid     = "51111111-1111-1111-1111-111111111111"
		alphaID = "52222222-2222-2222-2222-222222222222"
	)
	reader := agystore.NewSwarmReader(nil)
	h := newAgyHarness(t, func(d *Deps) {
		agyTool(d).Swarm = func(session string) *agystore.SwarmSnapshot {
			return reader.Read(agyDir, session)
		}
	})

	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	if h.state(1, "swarm") != nil {
		t.Fatalf("无落盘时 swarm 应为 nil：%v", h.state(1, "swarm"))
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "启动 swarm"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine(sid))

	// 发出 swarm 工具调用并在 tool_result 到达前落盘（标题故意与工具入参不同，证明来源是落盘而非旧回放）
	h.feed(c, l, `{"type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","id":"sw-1","name":"swarm","input":{"action":"title","title":"ReplayIgnored"}}]}}`)
	swarmDir := filepath.Join(agyDir, "brain", sid, ".system_generated", "swarm")
	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "swarm.json"), `{"version":1,"backend":"local","swarm_id":"`+sid+`"}`)
	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "members.json"), `{
		"title": "From Disk",
		"members": {
			"coordinator": {"conversation_id":"`+sid+`","role":"coordinator","wake_mode":"mentions"},
			"alpha": {"conversation_id":"`+alphaID+`","role":"worker","model":"gemini-4-neon-high","wake_mode":"working"}
		}
	}`)
	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "board.jsonl"), `{"seq":1,"agent":"coordinator","text":"@alpha start","time":"2026-11-30 10:00:00"}`+"\n")
	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "plan.json"), `{"goal":{"title":"Fast Field","line":"Not in conv.state"}}`)

	h.feed(c, l, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"sw-1","content":"{\"status\":\"titled\"}"}]}}`)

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
	// 快变字段不得混入 conv.state.swarm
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
	curSnap := &agystore.SwarmSnapshot{
		SessionID:    sid,
		Title:        "Live Swarm",
		WorkingCount: 2,
		Members: []agystore.SwarmMemberDetail{
			{Name: "coordinator", Role: "coordinator", Status: "waiting", ConversationID: sid},
			{Name: "alpha", Role: "worker", Status: "working", ConversationID: alphaID},
			{Name: "beta", Role: "worker", Status: "working", ConversationID: betaID},
		},
	}
	polled := make(chan struct{}, 64)
	var pollCount atomic.Int32

	h := newAgyHarness(t, func(d *Deps) {
		d.SwarmPoll = 10 * time.Millisecond
		agyTool(d).Swarm = func(session string) *agystore.SwarmSnapshot {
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

	// init + 1 个普通后台任务 + 结束本轮，此时 1 个后台任务 + 2 个工作中 swarm 成员 = 3
	h.feed(c, l,
		initLine(sid),
		`{"type":"system","subtype":"background_tasks_changed","tasks":[{"id":"t1"}]}`,
		resultOK,
	)

	act := h.activityOf(9)[sid].(map[string]any)
	if act["activity"] != "background" || act["tasks"] != float64(3) {
		t.Fatalf("应计入后台任务与 swarm 工作中成员：got %v, want background/3", act)
	}

	// 普通后台任务清零后，仅靠 swarm 的 2 个工作中成员仍保持 background 且阻止空闲回收
	h.feed(c, l, `{"type":"system","subtype":"background_tasks_changed","tasks":[]}`)
	act2 := h.activityOf(9)[sid].(map[string]any)
	if act2["activity"] != "background" || act2["tasks"] != float64(2) {
		t.Fatalf("仅 swarm 工作中时 conv.activity 不对：%v", act2)
	}

	// 客户端放开对话：无 holder，但进程存活且有 2 个工作中 swarm 成员，绝不能被空闲回收
	h.call(1, "conv.close", map[string]any{"conv": "a"})
	start := time.Now()
	releasable := func(at time.Time) bool {
		v, _ := c.Call(func() (any, error) { return c.releasable(at), nil })
		return v == true
	}
	if releasable(start) || releasable(start.Add(time.Hour)) {
		t.Fatal("有工作中 swarm 成员时不应允许空闲释放 agy 进程")
	}

	// 低频轮询仍在运行：模拟成员全部结束（WorkingCount -> 0）
	mu.Lock()
	curSnap = &agystore.SwarmSnapshot{
		SessionID:    sid,
		Title:        "Live Swarm",
		WorkingCount: 0,
		Members: []agystore.SwarmMemberDetail{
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

	// 成员全部停下后，闲置满 releaseAfter 即可正常释放进程
	if releasable(start) || releasable(start.Add(releaseAfter-time.Second)) {
		t.Fatal("未满 releaseAfter 不应释放")
	}
	if !releasable(start.Add(releaseAfter)) || !l.left {
		t.Fatalf("满 releaseAfter 后应释放进程：left=%v", l.left)
	}

	// 进程释放且无观察者后，轮询 goroutine 应立即停止
	c.bg.Wait()
}

// 有人拿着、没有成员在干活、协调者也没在回答时，落盘轮询放慢到空闲间隔；有成员干活、协调者在回答或没人拿着时回到低频间隔。
// 间隔都设得很长，定时器不会到点，只看对话排下的是哪个间隔。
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
		d.SwarmPoll = slowPoll
		d.SwarmIdlePoll = idlePoll
		agyTool(d).Swarm = func(session string) *agystore.SwarmSnapshot {
			if session != sid {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			status := "waiting"
			if working > 0 {
				status = "working"
			}
			return &agystore.SwarmSnapshot{
				SessionID:    sid,
				WorkingCount: working,
				Members: []agystore.SwarmMemberDetail{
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

	interval := func(step string, setup func()) time.Duration {
		t.Helper()
		v, err := c.Call(func() (any, error) {
			if setup != nil {
				setup()
			}
			c.refreshSwarm()
			return c.swarmWatch.interval, nil
		})
		if err != nil {
			t.Fatalf("%s：%v", step, err)
		}
		return v.(time.Duration)
	}

	if got := interval("没有成员干活", nil); got != idlePoll {
		t.Fatalf("有人拿着、没有成员干活时应排空闲间隔：got %v", got)
	}
	setWorking(1)
	if got := interval("有成员干活", nil); got != slowPoll {
		t.Fatalf("有成员干活时应回到低频间隔：got %v", got)
	}
	setWorking(0)
	if got := interval("成员都停下", nil); got != idlePoll {
		t.Fatalf("成员都停下后应再放慢：got %v", got)
	}
	if got := interval("协调者在回答", func() { c.busy = true }); got != slowPoll {
		t.Fatalf("协调者在回答时应回到低频间隔：got %v", got)
	}
	if got := interval("协调者答完", func() { c.busy = false }); got != idlePoll {
		t.Fatalf("协调者答完、没有成员干活时应放慢：got %v", got)
	}
	// 协调者开始回答时不等看板重读，当场换回低频间隔
	started, err := c.Call(func() (any, error) {
		c.setBusy()
		return c.swarmWatch.interval, nil
	})
	if err != nil || started.(time.Duration) != slowPoll {
		t.Fatalf("协调者开始回答时应当场换回低频间隔：got %v err %v", started, err)
	}
	if got := interval("协调者再答完", func() { c.busy = false }); got != idlePoll {
		t.Fatalf("协调者再答完、没有成员干活时应放慢：got %v", got)
	}

	// 没人拿着时不放慢：对话闲着满 releaseAfter 会连进程一起收掉，被唤醒的成员要赶在那之前发现
	h.call(1, "conv.close", map[string]any{"conv": "a"})
	if got := interval("没人拿着", nil); got != slowPoll {
		t.Fatalf("没人拿着、进程还在时应用低频间隔：got %v", got)
	}
}

func TestAgySwarmHistoricalSessionDoesNotBlockRelease(t *testing.T) {
	const sid = "71111111-1111-1111-1111-111111111111"
	h := newAgyHarness(t, func(d *Deps) {
		agyTool(d).Swarm = func(session string) *agystore.SwarmSnapshot {
			if session != sid {
				return nil
			}
			// 历史会话落盘上残留 working 成员，但当前并无存活进程
			return &agystore.SwarmSnapshot{
				SessionID:    sid,
				Title:        "Crashed Historical Swarm",
				WorkingCount: 1,
				Members: []agystore.SwarmMemberDetail{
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
	// 放开对话且无进程后，低频轮询应立刻停止，且闲置满 releaseAfter 可正常回收
	c.bg.Wait()
	now := time.Now()
	v1, _ := c.Call(func() (any, error) { return c.releasable(now), nil })
	v2, _ := c.Call(func() (any, error) { return c.releasable(now.Add(releaseAfter)), nil })
	if v1 == true || v2 != true {
		t.Fatalf("无进程的历史会话应可正常空闲回收：v1=%v v2=%v", v1, v2)
	}
}

func TestAgySwarmRemoteUnsupportedAndReadErrorState(t *testing.T) {
	agyDir := t.TempDir()
	const sid = "81111111-1111-1111-1111-111111111111"
	swarmDir := filepath.Join(agyDir, "brain", sid, ".system_generated", "swarm")
	writeSwarmFixtureFile(t, filepath.Join(swarmDir, "swarm.json"), `{"version":1,"backend":"remote-cluster","swarm_id":"`+sid+`"}`)

	reader := agystore.NewSwarmReader(nil)
	h := newAgyHarness(t, func(d *Deps) {
		agyTool(d).Swarm = func(session string) *agystore.SwarmSnapshot {
			return reader.Read(agyDir, session)
		}
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "cwd": "/w", "harness": "agy"})

	rawBytes, _ := json.Marshal(h.state(1, "swarm"))
	var st agystore.SwarmState
	if err := json.Unmarshal(rawBytes, &st); err != nil {
		t.Fatalf("unmarshal swarm state: %v", err)
	}
	if !st.RemoteUnsupported || st.Backend != "remote-cluster" {
		t.Fatalf("远端不支持标记缺失：%+v", st)
	}
}
