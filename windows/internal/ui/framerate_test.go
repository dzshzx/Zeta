package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/hubfix"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// TestRuntimeFrameRates 统计整窗在流式输出、工具等待、权限等待、失焦降频四种典型场景下的真实运行帧数，
// 防止 mygo 组件内部的逐词显现、平滑滚底弹簧或漏停动画绕过静态源码扫描。
func TestRuntimeFrameRates(t *testing.T) {
	d, h := hubfix.Hub(t)
	sync := func(f func()) { f() }
	app := newTestApp(t, h, sync, sync)
	clock := now
	app.now = func() time.Time { return clock }
	win := &testWindow{front: true}
	app.Window = win
	h.Start()

	answers := map[string]string{}
	hubfix.ServeChats(d, answers)
	host := hubfix.AddHosts(t, h, d, "box")[0]
	d.Push(host.ID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Backend: host.ID, File: "/home/box/.gemini/antigravity-cli/brain/s1/transcript.jsonl", Title: "帧率测试", Cwd: "/home/box/web", Harness: "agy", Updated: at(14)},
	}})

	tt := tester.New(t, app.View, 1280, 860)
	tt.Frame()
	uitest.Click(t, tt, "帧率测试")
	link := d.Chat(host.ID)
	if link == nil {
		t.Fatal("chat link not opened")
	}

	// 填满超过一屏的历史条目，确保流式输出会触发列表跟底
	var baseItems []map[string]any
	for i := range 12 {
		baseItems = append(baseItems,
			map[string]any{"id": fmt.Sprintf("u%d", i), "kind": "user", "text": fmt.Sprintf("第 %d 轮问题", i+1)},
			map[string]any{"id": fmt.Sprintf("a%d", i), "kind": "answer", "text": fmt.Sprintf("第 %d 轮回答：\n\n- 列表一\n- 列表二\n- 列表三", i+1)},
		)
	}
	pushFull := func(extra ...map[string]any) {
		all := append(append([]map[string]any{}, baseItems...), extra...)
		raw, err := json.Marshal(map[string]any{"type": "conv.items", "conv": "w1", "full": true, "items": all})
		if err != nil {
			t.Fatal(err)
		}
		link.Push(string(raw))
	}
	pushState := func(fields string) {
		link.Push(`{"type":"conv.state","conv":"w1",` + fields + `}`)
	}

	// 1. 流式回答：核心每 100ms 推一次增量，持续 1 秒（10 次推送）。
	// 关掉逐词显现与平滑跟底后，视图重建应跟随推送节奏，不能出现 60/120 FPS 级别的动画循环。
	pushState(`"busy":true,"status":"正在回答","prompts":[]`)
	d.PushActivity(host.ID, map[string]hostlink.Activity{"s1": {State: "answering"}})
	tester.Refresh(tt)
	base := len(tt.Remakes())
	var streamBuf strings.Builder
	for i := range 10 {
		streamBuf.WriteString(fmt.Sprintf("增量片段 %d，包含 **强调** 与 `code`。\n", i+1))
		pushFull(map[string]any{"id": "a-stream", "kind": "answer", "streaming": true, "text": streamBuf.String()})
		tester.Refresh(tt)
		clock = clock.Add(100 * time.Millisecond)
		tt.Advance(100 * time.Millisecond)
	}
	if got := rebuiltFrames(tt.Remakes()[base:]); got > 22 {
		t.Fatalf("流式回答 1 秒（10 次推送）触发了 %d 次视图树重建，期望不超过 22 次（不应出现逐词显现或平滑滚底满帧循环）", got)
	}

	// 2. 工具等待：Busy=true + ToolRunning，1 秒内只允许每秒耗时刷新触发极少次视图树重建。
	pushFull(map[string]any{
		"id":   "w-run",
		"kind": "work",
		"steps": []map[string]any{
			{"id": "st1", "kind": "tool", "name": "Bash", "status": "running", "started_at": clock.UnixMilli(), "input": map[string]any{"description": "跑测试"}},
		},
	})
	pushState(`"busy":true,"status":"正在运行工具","prompts":[]`)
	d.PushActivity(host.ID, map[string]hostlink.Activity{"s1": {State: "answering"}})
	tester.Refresh(tt)
	base = len(tt.Remakes())
	clock = clock.Add(time.Second)
	tt.Advance(time.Second)
	if got := rebuiltFrames(tt.Remakes()[base:]); got > 3 {
		t.Fatalf("工具等待 1 秒内触发了 %d 次视图树重建，期望不超过 3 次", got)
	}

	// 3. 权限等待：Busy=true + ToolRunning + Prompts 非空。
	// 流尾状态行转圈、侧栏旋转态与待批工具呼吸/计时均应停止，不再挂着任何待画帧。
	pushState(`"busy":true,"status":"等待确认","prompts":[{"request_id":"req1","kind":"permission","tool":"Bash","detail":"go test ./..."}]`)
	d.PushActivity(host.ID, map[string]hostlink.Activity{"s1": {State: "waiting"}})
	tester.Refresh(tt)
	tt.Frame() // 消费状态切换引起的一次布局稳定帧
	if tt.FrameRequested() {
		t.Fatal("权限确认等待期间仍在排下一帧绘制动画")
	}
	base = len(tt.Remakes())
	clock = clock.Add(2 * time.Second)
	tt.Advance(2 * time.Second)
	if got := rebuiltFrames(tt.Remakes()[base:]); got != 0 {
		t.Fatalf("权限确认等待 2 秒内触发了 %d 次视图树重建，期望 0 次", got)
	}

	// 4. 诊断页状态追踪：仅诊断页打开时 DiagOpen 返回 true（用于收窄 runLog.OnChange）。
	if app.DiagOpen() {
		t.Fatal("聊天页上 DiagOpen 应为 false")
	}
	app.open(pageDiag)
	tester.Refresh(tt)
	if !app.DiagOpen() {
		t.Fatal("打开诊断页后 DiagOpen 应为 true")
	}
	app.open(pageHome)
	tester.Refresh(tt)
	if app.DiagOpen() {
		t.Fatal("离开诊断页后 DiagOpen 应回到 false")
	}
}

// 同一帧内多个组件重建只计一次，首次挂载不计入重建次数。
func rebuiltFrames(remakes []ui.Remake) int {
	n, last := 0, -1
	for _, remake := range remakes {
		if remake.Remade() && remake.Frame != last {
			n++
			last = remake.Frame
		}
	}
	return n
}

func TestUnfocusedSlowsIndicators(t *testing.T) {
	widget.SetAnimationsPaused(false)
	widget.SetAnimationsSlow(true)
	t.Cleanup(func() {
		widget.SetAnimationsPaused(false)
		widget.SetAnimationsSlow(false)
	})

	tt := tester.New(t, func() {
		statusMark(hub.Status{Activity: hub.Answering}, widget.SpinnerSM)
	}, 40, 40)
	tt.Frame()
	// 2 秒按 400ms 步进约 5 次（允许首尾边界误差 ±1），远低于聚焦时的 20 次
	if got := countVisualSteps(tt, 2*time.Second, 50*time.Millisecond); got < 4 || got > 6 {
		t.Fatalf("失焦状态下 2 秒重画了 %d 次，期望约 5 次（SlowStepTick=%v）", got, widget.SlowStepTick)
	}
}
