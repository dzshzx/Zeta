package conv

import (
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func (h *harness) swarmPushes(client int) []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []map[string]any
	for _, m := range h.client(client).other {
		if m["type"] == coreapi.EventConvSwarm {
			out = append(out, m)
		}
	}
	return out
}

func decodeSwarmPush(t *testing.T, m map[string]any) coreapi.SwarmPush {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var p coreapi.SwarmPush
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatalf("unmarshal SwarmPush: %v (%s)", err, string(b))
	}
	return p
}

func buildSwarmMessages(startSeq, endSeq int) []sessionproto.SwarmMessage {
	out := make([]sessionproto.SwarmMessage, 0, max(0, endSeq-startSeq+1))
	for seq := startSeq; seq <= endSeq; seq++ {
		if seq%2 == 0 {
			out = append(out, sessionproto.SwarmMessage{
				Seq:     seq,
				Agent:   "alpha",
				Text:    fmt.Sprintf("@all done #%d", seq-1),
				Time:    fmt.Sprintf("2026-11-30 12:%02d:%02d", (seq/60)%60, seq%60),
				All:     true,
				SeqRefs: []int{seq - 1},
			})
		} else {
			out = append(out, sessionproto.SwarmMessage{
				Seq:      seq,
				Agent:    "coordinator",
				Text:     fmt.Sprintf("@alpha task #%d", seq),
				Time:     fmt.Sprintf("2026-11-30 12:%02d:%02d", (seq/60)%60, seq%60),
				Kind:     "brief",
				Mentions: []string{"alpha"},
				SeqRefs:  []int{seq},
			})
		}
	}
	return out
}

func assertInitialSwarmSnapshot(t *testing.T, first coreapi.SwarmPush, sid, alphaID string) {
	t.Helper()
	if !first.Full || first.ID != sid || first.Title != "Board Protocol" || first.Backend != "local" {
		t.Fatalf("首推元信息不对：%+v", first)
	}
	if first.Total != 235 || first.Omitted != 35 || len(first.Messages) != 200 || first.Head != 235 || first.BoardEpoch != 1 {
		t.Fatalf("首推分页窗口不对：total=%d omitted=%d len=%d head=%d epoch=%d",
			first.Total, first.Omitted, len(first.Messages), first.Head, first.BoardEpoch)
	}
	if first.Messages[0].Seq != 36 || first.Messages[199].Seq != 235 {
		t.Fatalf("首推起止序号不对：%d..%d", first.Messages[0].Seq, first.Messages[199].Seq)
	}
	if first.LastPostTime == "" || first.Plan == nil || first.Plan.Goal == nil || first.Plan.Goal.Title != "Ship Watch" {
		t.Fatalf("首推 lastPostTime 或 plan 缺失：lastPostTime=%q plan=%+v", first.LastPostTime, first.Plan)
	}
	if len(first.Messages[0].SeqRefs) == 0 || !first.Messages[0].All {
		t.Fatalf("帖子 36 应保留 all 与 seqRefs：%+v", first.Messages[0])
	}
	if len(first.Messages[1].Mentions) != 1 || first.Messages[1].Mentions[0] != "alpha" || first.Messages[1].Kind != "brief" {
		t.Fatalf("帖子 37 应保留 mentions 与 kind：%+v", first.Messages[1])
	}
	var alpha *coreapi.SwarmBoardMember
	for i := range first.Members {
		if first.Members[i].Name == "alpha" {
			alpha = &first.Members[i]
		}
	}
	if alpha == nil || alpha.Steps != 1 || alpha.Activity == "" || alpha.Posts == 0 || alpha.Unread != 5 || alpha.ConversationID != alphaID {
		t.Fatalf("alpha 快变成员字段不对：%+v", alpha)
	}
}

func TestConvSwarmWatchSnapshotTruncates200AndDeltaAppend(t *testing.T) {
	const (
		sid     = "91111111-1111-1111-1111-111111111111"
		alphaID = "92222222-2222-2222-2222-222222222222"
	)

	var mu sync.Mutex
	curSnap := &sessionproto.SwarmSnapshot{
		SessionID:    sid,
		SwarmID:      sid,
		Title:        "Board Protocol",
		Backend:      "local",
		Head:         235,
		BoardEpoch:   1,
		WorkingCount: 1,
		Plan: &sessionproto.SwarmPlan{
			Goal:  &sessionproto.SwarmPlanGoal{Title: "Ship Watch", Line: "Protocol layer"},
			Tasks: map[string]string{"alpha": "Implement watcher"},
		},
		Members: []sessionproto.SwarmMemberDetail{
			{Name: "coordinator", Role: "coordinator", Model: "gemini-4-pro", Status: "waiting", ConversationID: sid},
			{Name: "alpha", Role: "worker", Model: "gemini-4-neon-high", Status: "working", ConversationID: alphaID, Steps: 1, Activity: "Run tests", Posts: 117, Unread: 5},
		},
		Messages: buildSwarmMessages(1, 235),
	}

	polled := make(chan struct{}, 128)
	h := newAgyHarness(t, func(d *Deps) {
		d.Poll.SwarmWatch = 5 * time.Millisecond
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != sid {
				return nil
			}
			mu.Lock()
			snap := curSnap
			mu.Unlock()
			select {
			case polled <- struct{}{}:
			default:
			}
			return snap
		}
	})

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "cwd": "/w", "harness": "agy"})
	c := h.conv(1, "a")

	// 1. 首次订阅：同步推全量（截断为最新 200 条，omitted=35，保留已解析提及和引用与快变字段）
	h.call(1, "conv.swarm", map[string]any{"conv": "a", "watch": true})
	pushes := h.swarmPushes(1)
	if len(pushes) != 1 {
		t.Fatalf("首次订阅应收到 1 条 conv.swarm，实际 %d", len(pushes))
	}
	assertInitialSwarmSnapshot(t, decodeSwarmPush(t, pushes[0]), sid, alphaID)

	// 2. 追加 2 条新帖 -> 推增量（full: false，仅带新增 2 条，omitted 保持 35）
	mu.Lock()
	next := *curSnap
	next.Head = 237
	next.Messages = append(slices.Clone(curSnap.Messages), buildSwarmMessages(236, 237)...)
	curSnap = &next
	mu.Unlock()
	waitForCondition(t, polled, func() bool {
		h.settle(c)
		return len(h.swarmPushes(1)) >= 2
	}, "追加 2 条新帖后收到增量推送")
	pushes = h.swarmPushes(1)
	delta := decodeSwarmPush(t, pushes[len(pushes)-1])
	if delta.Full || len(delta.Messages) != 2 || delta.Messages[0].Seq != 236 || delta.Messages[1].Seq != 237 || delta.Total != 237 || delta.Omitted != 35 {
		t.Fatalf("追加新帖增量推送不对：%+v", delta)
	}

	// 3. 仅修改 plan（无新帖）-> 推增量且省略 messages 字段
	beforePlanCount := len(h.swarmPushes(1))
	mu.Lock()
	nextPlan := *curSnap
	nextPlan.Plan = &sessionproto.SwarmPlan{
		Goal:  &sessionproto.SwarmPlanGoal{Title: "Updated Goal", Line: "Phase 2"},
		Tasks: map[string]string{"alpha": "Verify"},
	}
	curSnap = &nextPlan
	mu.Unlock()
	waitForCondition(t, polled, func() bool {
		h.settle(c)
		return len(h.swarmPushes(1)) > beforePlanCount
	}, "plan 变更后收到增量推送")
	pushes = h.swarmPushes(1)
	planRaw := pushes[len(pushes)-1]
	if _, hasMessages := planRaw["messages"]; hasMessages {
		t.Fatalf("无新帖的增量推送应省略 messages 字段：%v", planRaw)
	}
	planDelta := decodeSwarmPush(t, planRaw)
	if planDelta.Full || planDelta.Plan == nil || planDelta.Plan.Goal.Title != "Updated Goal" {
		t.Fatalf("plan 增量不对：%+v", planDelta)
	}

	// 4. 追加控制消息 -> 退回全量推送（full: true）
	beforeCtrlCount := len(h.swarmPushes(1))
	mu.Lock()
	nextCtrl := *curSnap
	nextCtrl.Head = 238
	nextCtrl.Channels = []sessionproto.SwarmChannel{{Name: "design", Topic: "Architecture"}}
	nextCtrl.Messages = append(slices.Clone(curSnap.Messages), sessionproto.SwarmMessage{
		Seq:     238,
		Agent:   "coordinator",
		Text:    "created channel design",
		Time:    "2026-11-30 12:10:00",
		Control: &sessionproto.SwarmControl{Op: "create", Channel: "design", Topic: "Architecture"},
	})
	curSnap = &nextCtrl
	mu.Unlock()
	waitForCondition(t, polled, func() bool {
		h.settle(c)
		return len(h.swarmPushes(1)) > beforeCtrlCount
	}, "追加控制消息后退回全量推送")
	pushes = h.swarmPushes(1)
	ctrlPush := decodeSwarmPush(t, pushes[len(pushes)-1])
	if !ctrlPush.Full || ctrlPush.Total != 238 || ctrlPush.Omitted != 38 || len(ctrlPush.Messages) != 200 || len(ctrlPush.Channels) == 0 || ctrlPush.Channels[0].Name != "design" {
		t.Fatalf("控制消息应触发全量推送并带 channels：%+v", ctrlPush)
	}

	// 5. 文件重写/截断 -> boardEpoch 变化，退回全量推送
	beforeRewriteCount := len(h.swarmPushes(1))
	mu.Lock()
	nextRewritten := *curSnap
	nextRewritten.BoardEpoch = 2
	nextRewritten.Head = 3
	nextRewritten.Messages = buildSwarmMessages(1, 3)
	curSnap = &nextRewritten
	mu.Unlock()
	waitForCondition(t, polled, func() bool {
		h.settle(c)
		return len(h.swarmPushes(1)) > beforeRewriteCount
	}, "board 重写后退回全量推送")
	pushes = h.swarmPushes(1)
	rewritten := decodeSwarmPush(t, pushes[len(pushes)-1])
	if !rewritten.Full || rewritten.BoardEpoch <= ctrlPush.BoardEpoch || rewritten.Total != 3 || rewritten.Omitted != 0 || len(rewritten.Messages) != 3 {
		t.Fatalf("文件重写后应退回全量且 epoch 递增：prevEpoch=%d got=%+v", ctrlPush.BoardEpoch, rewritten)
	}
}

func TestConvSwarmWatchMultiClientUnwatchAndDisconnect(t *testing.T) {
	const sid = "93333333-3333-3333-3333-333333333333"
	var mu sync.Mutex
	curSnap := &sessionproto.SwarmSnapshot{
		SessionID:  sid,
		SwarmID:    sid,
		Title:      "Multi",
		Backend:    "local",
		Head:       2,
		BoardEpoch: 1,
		Members: []sessionproto.SwarmMemberDetail{
			{Name: "coordinator", Role: "coordinator", Status: "waiting", ConversationID: sid},
		},
		Messages: buildSwarmMessages(1, 2),
	}

	polled := make(chan struct{}, 128)
	h := newAgyHarness(t, func(d *Deps) {
		d.Poll.SwarmWatch = 5 * time.Millisecond
		d.Poll.Swarm = 5 * time.Millisecond
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != sid {
				return nil
			}
			mu.Lock()
			snap := curSnap
			mu.Unlock()
			select {
			case polled <- struct{}{}:
			default:
			}
			return snap
		}
	})

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "cwd": "/w", "harness": "agy"})
	h.call(2, "conv.open", map[string]any{"conv": "b", "session": sid, "cwd": "/w", "harness": "agy"})
	c := h.conv(1, "a")

	// 客户端 1 订阅 -> 收全量
	h.call(1, "conv.swarm", map[string]any{"conv": "a", "watch": true})
	if len(h.swarmPushes(1)) != 1 {
		t.Fatalf("客户端 1 应收到 1 条首推，实际 %d", len(h.swarmPushes(1)))
	}
	// 客户端 2 订阅 -> 客户端 2 收全量，客户端 1 不重复收
	h.call(2, "conv.swarm", map[string]any{"conv": "b", "watch": true})
	if len(h.swarmPushes(2)) != 1 || len(h.swarmPushes(1)) != 1 {
		t.Fatalf("客户端 2 首推不应打扰客户端 1：c1=%d c2=%d", len(h.swarmPushes(1)), len(h.swarmPushes(2)))
	}

	// 追加帖子 -> 两个客户端都收到增量
	mu.Lock()
	next3 := *curSnap
	next3.Head = 3
	next3.Messages = append(slices.Clone(curSnap.Messages), buildSwarmMessages(3, 3)...)
	curSnap = &next3
	mu.Unlock()
	waitForCondition(t, polled, func() bool {
		h.settle(c)
		return len(h.swarmPushes(1)) >= 2 && len(h.swarmPushes(2)) >= 2
	}, "两客户端同时收到增量")

	// 客户端 1 取消订阅 -> 追加帖子只推给客户端 2
	h.call(1, "conv.swarm", map[string]any{"conv": "a", "watch": false})
	c1Count := len(h.swarmPushes(1))
	c2Count := len(h.swarmPushes(2))
	mu.Lock()
	next4 := *curSnap
	next4.Head = 4
	next4.Messages = append(slices.Clone(curSnap.Messages), buildSwarmMessages(4, 4)...)
	curSnap = &next4
	mu.Unlock()
	waitForCondition(t, polled, func() bool {
		h.settle(c)
		return len(h.swarmPushes(2)) > c2Count
	}, "仅客户端 2 收到新帖")
	if len(h.swarmPushes(1)) != c1Count {
		t.Fatalf("客户端 1 取消订阅后不应再收到推送：%d -> %d", c1Count, len(h.swarmPushes(1)))
	}

	// 客户端 2 断开连接，客户端 1 放开对话 -> 轮询完全停止
	h.m.Gone(2)
	h.call(1, "conv.close", map[string]any{"conv": "a"})
	c.bg.Wait()
	v, _ := c.Call(func() (any, error) {
		return len(c.swarm.watchers) == 0 && c.swarm.timer == nil && !c.swarm.reading, nil
	})
	if v != true {
		t.Fatal("所有客户端放开/断开后，swarm 订阅与轮询应完全停掉")
	}
}

func TestConvSwarmWatchRemoteUnsupportedAndCorruptStale(t *testing.T) {
	// 1. 多机远端不支持
	const remoteSID = "94444444-4444-4444-4444-444444444444"
	hr := newAgyHarness(t, func(d *Deps) {
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != remoteSID {
				return nil
			}
			return &sessionproto.SwarmSnapshot{
				SessionID:         remoteSID,
				SwarmID:           remoteSID,
				Backend:           "remote-cluster",
				RemoteUnsupported: true,
				Members:           []sessionproto.SwarmMemberDetail{},
				Messages:          []sessionproto.SwarmMessage{},
			}
		}
	})
	hr.call(1, "conv.open", map[string]any{"conv": "a", "session": remoteSID, "cwd": "/w", "harness": "agy"})
	hr.call(1, "conv.swarm", map[string]any{"conv": "a", "watch": true})
	rp := decodeSwarmPush(t, hr.swarmPushes(1)[0])
	if !rp.Full || !rp.RemoteUnsupported || rp.Backend != "remote-cluster" {
		t.Fatalf("远端 swarm 推送不对：%+v", rp)
	}

	// 2. 损坏快照保留上一份良好内容并带 readError / stale，恢复后自动清除
	const localSID = "95555555-5555-5555-5555-555555555555"
	healthySnap := &sessionproto.SwarmSnapshot{
		SessionID:  localSID,
		SwarmID:    localSID,
		Title:      "Healthy",
		Backend:    "local",
		Head:       2,
		BoardEpoch: 1,
		Members: []sessionproto.SwarmMemberDetail{
			{Name: "coordinator", Role: "coordinator", Status: "waiting", ConversationID: localSID},
		},
		Messages: buildSwarmMessages(1, 2),
	}
	var mu sync.Mutex
	curSnap := healthySnap
	polled := make(chan struct{}, 128)
	hl := newAgyHarness(t, func(d *Deps) {
		d.Poll.SwarmWatch = 5 * time.Millisecond
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != localSID {
				return nil
			}
			mu.Lock()
			snap := curSnap
			mu.Unlock()
			select {
			case polled <- struct{}{}:
			default:
			}
			return snap
		}
	})
	hl.call(1, "conv.open", map[string]any{"conv": "a", "session": localSID, "cwd": "/w", "harness": "agy"})
	c := hl.conv(1, "a")
	hl.call(1, "conv.swarm", map[string]any{"conv": "a", "watch": true})

	// 损坏快照 -> 保留上一份成员与帖子总数，推送 readError + stale
	mu.Lock()
	staleCopy := *healthySnap
	staleCopy.Stale = true
	staleCopy.ReadError = "members.json: corrupt"
	curSnap = &staleCopy
	mu.Unlock()
	waitForCondition(t, polled, func() bool {
		hl.settle(c)
		ps := hl.swarmPushes(1)
		if len(ps) < 2 {
			return false
		}
		last := decodeSwarmPush(t, ps[len(ps)-1])
		return last.Stale && last.ReadError != ""
	}, "损坏落盘后收到 stale 与 readError 推送")

	ps := hl.swarmPushes(1)
	stalePush := decodeSwarmPush(t, ps[len(ps)-1])
	if stalePush.Title != "Healthy" || stalePush.Total != 2 || len(stalePush.Members) != 1 {
		t.Fatalf("损坏落盘未保留上一份快照：%+v", stalePush)
	}

	// 恢复健康快照 -> 清除 stale 与 readError
	mu.Lock()
	curSnap = healthySnap
	mu.Unlock()
	waitForCondition(t, polled, func() bool {
		hl.settle(c)
		ps := hl.swarmPushes(1)
		last := decodeSwarmPush(t, ps[len(ps)-1])
		return !last.Stale && last.ReadError == ""
	}, "修复落盘后清除 stale 与 readError")
}

func TestConvSwarmEarlierPaginationAndFromSeqAndStale(t *testing.T) {
	const sid = "96666666-6666-6666-6666-666666666666"
	var mu sync.Mutex
	curSnap := &sessionproto.SwarmSnapshot{
		SessionID:  sid,
		SwarmID:    sid,
		Title:      "Big Board",
		Backend:    "local",
		Head:       600,
		BoardEpoch: 1,
		Members: []sessionproto.SwarmMemberDetail{
			{Name: "coordinator", Role: "coordinator", Status: "waiting", ConversationID: sid},
		},
		Messages: buildSwarmMessages(1, 600),
	}

	h := newAgyHarness(t, func(d *Deps) {
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != sid {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			return curSnap
		}
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "cwd": "/w", "harness": "agy"})

	callEarlier := func(params map[string]any) coreapi.SwarmEarlier {
		t.Helper()
		params["conv"] = "a"
		rawRes := h.call(1, "conv.swarm_earlier", params)
		b, err := json.Marshal(rawRes)
		if err != nil {
			t.Fatal(err)
		}
		var out coreapi.SwarmEarlier
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// 1. 缺 beforeSeq 报错
	if err := callConvErr(t, h, "conv.swarm_earlier", map[string]any{"conv": "a"}); err == nil {
		t.Fatal("缺 beforeSeq 应报错")
	}

	// 2. 默认分页 limit=200
	p1 := callEarlier(map[string]any{"beforeSeq": 401})
	if len(p1.Messages) != 200 || p1.Messages[0].Seq != 201 || p1.Messages[199].Seq != 400 || p1.Omitted != 200 || p1.Total != 600 || p1.BoardEpoch != 1 || p1.Stale {
		t.Fatalf("默认分页结果不对：len=%d range=%d..%d omitted=%d total=%d epoch=%d stale=%v",
			len(p1.Messages), p1.Messages[0].Seq, p1.Messages[len(p1.Messages)-1].Seq, p1.Omitted, p1.Total, p1.BoardEpoch, p1.Stale)
	}

	// 3. 自定义 limit=50 与超上限 limit=9999（截顶到 500）
	p2 := callEarlier(map[string]any{"beforeSeq": 201, "limit": 50})
	if len(p2.Messages) != 50 || p2.Messages[0].Seq != 151 || p2.Messages[49].Seq != 200 || p2.Omitted != 150 {
		t.Fatalf("limit=50 结果不对：len=%d omitted=%d", len(p2.Messages), p2.Omitted)
	}
	p3 := callEarlier(map[string]any{"beforeSeq": 601, "limit": 9999})
	if len(p3.Messages) != 500 || p3.Messages[0].Seq != 101 || p3.Messages[499].Seq != 600 || p3.Omitted != 100 {
		t.Fatalf("limit=9999 应截顶到 500：len=%d omitted=%d", len(p3.Messages), p3.Omitted)
	}

	// 4. fromSeq 一次拉取跨 >200 条的定位区间 [120, 401)
	p4 := callEarlier(map[string]any{"beforeSeq": 401, "fromSeq": 120})
	if len(p4.Messages) != 281 || p4.Messages[0].Seq != 120 || p4.Messages[280].Seq != 400 || p4.Omitted != 119 || p4.Total != 600 {
		t.Fatalf("fromSeq 区间拉取不对：len=%d first=%d last=%d omitted=%d",
			len(p4.Messages), p4.Messages[0].Seq, p4.Messages[len(p4.Messages)-1].Seq, p4.Omitted)
	}

	// 5. 传入过期 boardEpoch（磁盘文件已重写）时返回 stale: true
	mu.Lock()
	rewritten := *curSnap
	rewritten.BoardEpoch = 2
	rewritten.Head = 5
	rewritten.Messages = buildSwarmMessages(1, 5)
	curSnap = &rewritten
	mu.Unlock()
	p5 := callEarlier(map[string]any{"beforeSeq": 5, "boardEpoch": p1.BoardEpoch})
	if !p5.Stale || p5.BoardEpoch <= p1.BoardEpoch || p5.Total != 5 || len(p5.Messages) != 4 {
		t.Fatalf("boardEpoch 失配应标记 stale：%+v", p5)
	}
}

func TestConvSubagentRecognizesSwarmMemberAndRejectsNonRoster(t *testing.T) {
	const (
		sid        = "97777777-7777-7777-7777-777777777777"
		alphaID    = "98888888-8888-8888-8888-888888888888"
		betaID     = "99999999-9999-9999-9999-999999999999"
		intruderID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	)

	var mu sync.Mutex
	snap := &sessionproto.SwarmSnapshot{
		SessionID:    sid,
		SwarmID:      sid,
		Title:        "Member Watch",
		Backend:      "local",
		WorkingCount: 1,
		Plan: &sessionproto.SwarmPlan{
			Tasks: map[string]string{"alpha": "Build watch API"},
		},
		Members: []sessionproto.SwarmMemberDetail{
			{Name: "coordinator", Role: "coordinator", Model: "gemini-4-pro", Status: "waiting", ConversationID: sid},
			{Name: "alpha", Role: "worker", Model: "gemini-4-neon-high", Status: "working", ConversationID: alphaID},
			{Name: "beta", Role: "worker", Model: "gemini-4-flash", Status: "killed", Killed: true, ConversationID: betaID},
		},
	}

	subDone := make(chan struct{}, 16)
	fake := &fakeSubagent{
		reply: func(_ int, req SubagentRequest) (SubagentResult, error) {
			defer func() {
				select {
				case subDone <- struct{}{}:
				default:
				}
			}()
			return SubagentResult{
				File:   "/tmp/" + req.AgentID + ".jsonl",
				Meta:   SubagentMeta{AgentID: req.AgentID},
				Offset: 120,
				Line:   2,
				IdleMs: 5000,
				Events: []SubagentEvent{promptEvent, reportEvent},
			}, nil
		},
	}

	h := newAgyHarness(t, func(d *Deps) {
		d.Store.Subagent = fake.run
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
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "启动"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine(sid), resultOK)
	fastPace(c)

	// 1. 拒绝不在本对话 swarm 名册里的任意会话号，且绝不调用 Deps.Store.Subagent
	if err := callConvErr(t, h, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": intruderID, "watch": true}); err == nil {
		t.Fatal("非本对话名册的会话号必须被拒绝")
	}
	if fake.count() != 0 {
		t.Fatalf("被拒绝的会话号不应触发 Deps.Store.Subagent，实际调用 %d 次", fake.count())
	}

	// 2. 命中本对话名册成员 alpha：用成员会话号增量读取，并补齐 Description（含任务）、AgentType、Model
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": alphaID, "watch": true})
	waitForCondition(t, subDone, func() bool {
		h.settle(c)
		_, last := h.subagentView(1, alphaID)
		return last != nil && last["loaded"] == true
	}, "alpha 子代理加载完成")

	callReq := fake.call(0)
	if callReq.ToolUse != alphaID || callReq.AgentID != alphaID || len(callReq.Sessions) == 0 || callReq.Sessions[0] != sid {
		t.Fatalf("传给 Deps.Store.Subagent 的请求不对：%+v", callReq)
	}
	items, last := h.subagentView(1, alphaID)
	if len(items) == 0 || last["state"] != "running" {
		t.Fatalf("alpha 状态或条目不对：items=%d state=%v", len(items), last["state"])
	}
	meta, _ := last["meta"].(map[string]any)
	if meta["description"] != "alpha · Build watch API" || meta["agent_type"] != "worker" || meta["model"] != "gemini-4-neon-high" || meta["agent_id"] != alphaID {
		t.Fatalf("alpha meta 未从名册补齐：%v", meta)
	}

	// 3. 命中无任务的已终止成员 beta：Description 仅用成员名，State 为 stopped
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": betaID, "watch": true})
	waitForCondition(t, subDone, func() bool {
		h.settle(c)
		_, last := h.subagentView(1, betaID)
		return last != nil && last["loaded"] == true
	}, "beta 子代理加载完成")
	_, betaLast := h.subagentView(1, betaID)
	betaMeta, _ := betaLast["meta"].(map[string]any)
	if betaMeta["description"] != "beta" || betaMeta["agent_type"] != "worker" || betaMeta["model"] != "gemini-4-flash" {
		t.Fatalf("beta meta 不对：%v", betaMeta)
	}
	if betaLast["state"] != "stopped" || betaLast["outcome"] != "stopped" {
		t.Fatalf("beta 已终止状态不对：state=%v outcome=%v", betaLast["state"], betaLast["outcome"])
	}

	// 4. 非 agy（Claude Code）对话传入任意会话号也必须被拒绝
	hc := newHarness(t)
	fakeClaude := &fakeSubagent{reply: fake.reply}
	hc.m.deps.Store.Subagent = fakeClaude.run
	hc.call(1, "conv.open", map[string]any{"conv": "c", "cwd": "/w", "session": "s1"})
	if err := callConvErr(t, hc, "conv.subagent", map[string]any{"conv": "c", "tool_use_id": intruderID, "watch": true}); err == nil {
		t.Fatal("Claude Code 对话传入任意 UUID 应被拒绝")
	}
	if fakeClaude.count() != 0 {
		t.Fatalf("Claude Code 对话被拒绝的 UUID 不应调用 Deps.Store.Subagent，实际调用 %d 次", fakeClaude.count())
	}
}

// swarm 成员页：指令取消息板上交给它的那一帖（成员记录里第一条是唤醒通知），状态照看板：
// 等着被唤醒时是 waiting，干活时是 running，看板状态另放在 swarm_status 里。
func TestConvSwarmMemberPageUsesBriefAndBoardStatus(t *testing.T) {
	const (
		sid     = "9b777777-7777-7777-7777-777777777777"
		alphaID = "9b888888-8888-8888-8888-888888888888"
	)
	wake := SubagentEvent{
		Type:   "user",
		Prompt: true,
		Message: transcript.Message{
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "[swarm] new board message #1"}}},
		},
	}
	var mu sync.Mutex
	alphaStatus := "waiting"
	read := make(chan struct{}, 16)
	h := newAgyHarness(t, func(d *Deps) {
		d.Poll.Swarm = time.Hour
		d.Poll.SwarmIdle = time.Hour
		d.Store.Subagent = (&fakeSubagent{reply: func(_ int, req SubagentRequest) (SubagentResult, error) {
			defer func() {
				select {
				case read <- struct{}{}:
				default:
				}
			}()
			return SubagentResult{
				File:   "/tmp/" + req.AgentID + ".jsonl",
				Meta:   SubagentMeta{AgentID: req.AgentID},
				Offset: 120,
				Line:   2,
				IdleMs: 5000,
				Events: []SubagentEvent{wake, reportEvent},
			}, nil
		}}).run
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != sid {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			working := 0
			if alphaStatus == "working" {
				working = 1
			}
			return &sessionproto.SwarmSnapshot{
				SessionID:    sid,
				WorkingCount: working,
				Members: []sessionproto.SwarmMemberDetail{
					{Name: "coordinator", Role: "coordinator", Status: "waiting", ConversationID: sid},
					{Name: "alpha", Role: "worker", Status: alphaStatus, ConversationID: alphaID},
				},
				Messages: []sessionproto.SwarmMessage{
					{Seq: 1, Agent: "coordinator", Kind: "brief", Text: "@alpha Build the watch API", Mentions: []string{"alpha"}},
					{Seq: 2, Agent: "alpha", Text: "@coordinator [done]", Mentions: []string{"coordinator"}},
				},
			}
		}
	})

	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "启动"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine(sid), resultOK)

	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": alphaID, "watch": true})
	<-read
	// 读完的结果排回对话的 goroutine 后 reading 才放下：等到它放下，推送就已经发出
	for done := false; !done; runtime.Gosched() {
		v, _ := c.Call(func() (any, error) {
			l := c.subagents.logs[alphaID]
			return l != nil && !l.reading && l.t.loaded, nil
		})
		done = v == true
	}
	h.settle(c)
	_, last := h.subagentView(1, alphaID)
	if last["prompt"] != "Build the watch API" {
		t.Fatalf("指令应取交办帖的正文，不是唤醒通知：%q", last["prompt"])
	}
	if last["state"] != "waiting" || last["swarm_status"] != "waiting" {
		t.Fatalf("等唤醒的成员状态不对：state=%v swarm_status=%v", last["state"], last["swarm_status"])
	}

	// 成员被唤醒后看板切回 working：成员页同步切到 running
	mu.Lock()
	alphaStatus = "working"
	mu.Unlock()
	if _, err := c.Call(func() (any, error) { c.swarm.refresh(); return nil, nil }); err != nil {
		t.Fatal(err)
	}
	h.settle(c)
	_, last = h.subagentView(1, alphaID)
	if last["state"] != "running" || last["swarm_status"] != "working" {
		t.Fatalf("成员唤醒后状态应同步为 running/working：state=%v swarm_status=%v", last["state"], last["swarm_status"])
	}
}

// swarm 成员报错但看板处于 waiting 时，conv.subagent 应展示 waiting 并下发 error，
// 且不被过时的 s.ended(failed) 压死；恢复 working 且清除 Failure 后 error 清空。
func TestConvSwarmMemberFailurePropagationAndStaleEndedOverride(t *testing.T) {
	const (
		sid     = "9c777777-7777-7777-7777-777777777777"
		alphaID = "9c888888-8888-8888-8888-888888888888"
	)
	var mu sync.Mutex
	alphaStatus := "waiting"
	var alphaFailure *sessionproto.SwarmFailure = &sessionproto.SwarmFailure{Kind: "quota", Text: "配额耗尽"}

	read := make(chan struct{}, 16)
	h := newAgyHarness(t, func(d *Deps) {
		d.Poll.Swarm = time.Hour
		d.Poll.SwarmIdle = time.Hour
		d.Store.Subagent = (&fakeSubagent{reply: func(_ int, req SubagentRequest) (SubagentResult, error) {
			defer func() {
				select {
				case read <- struct{}{}:
				default:
				}
			}()
			return SubagentResult{
				File:   "/tmp/" + req.AgentID + ".jsonl",
				Meta:   SubagentMeta{AgentID: req.AgentID, Failed: true},
				Offset: 80,
				Line:   1,
				IdleMs: subagentSettleMs,
				Events: []SubagentEvent{reportEvent},
			}, nil
		}}).run
		agyTool(d).Swarm = func(session string) *sessionproto.SwarmSnapshot {
			if session != sid {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			working := 0
			if alphaStatus == "working" {
				working = 1
			}
			return &sessionproto.SwarmSnapshot{
				SessionID:    sid,
				WorkingCount: working,
				Members: []sessionproto.SwarmMemberDetail{
					{Name: "coordinator", Role: "coordinator", Status: "waiting", ConversationID: sid},
					{Name: "alpha", Role: "worker", Status: alphaStatus, ConversationID: alphaID, Failure: alphaFailure},
				},
			}
		}
	})

	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "启动"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine(sid), resultOK)

	// 先注入过时的 task_notification(failed)，模拟实时流曾报错
	h.feed(c, l,
		`{"type":"system","subtype":"task_started","task_id":"`+alphaID+`","tool_use_id":"call_alpha","task_type":"local_agent"}`,
		`{"type":"system","subtype":"task_notification","task_id":"`+alphaID+`","status":"failed","summary":"旧通知报错"}`,
	)

	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": alphaID, "watch": true})
	<-read
	waitFor(t, "swarm 成员读取完成", func() bool {
		_, last := h.subagentView(1, alphaID)
		return last != nil && last["loaded"] == true
	})

	_, last := h.subagentView(1, alphaID)
	if last["state"] != sessionproto.SubagentWaiting || last["swarm_status"] != "waiting" || last["error"] != "配额耗尽" {
		t.Fatalf("waiting 成员应优先呈 waiting 并带 swarm error：state=%v swarm=%v error=%v",
			last["state"], last["swarm_status"], last["error"])
	}

	// 成员被重新唤醒且清除 Failure 后，状态切到 running 且清空 error
	mu.Lock()
	alphaStatus = "working"
	alphaFailure = nil
	mu.Unlock()
	if _, err := c.Call(func() (any, error) { c.swarm.refresh(); return nil, nil }); err != nil {
		t.Fatal(err)
	}
	h.settle(c)
	_, last = h.subagentView(1, alphaID)
	if _, hasErr := last["error"]; last["state"] != sessionproto.SubagentRunning || last["swarm_status"] != "working" || hasErr {
		t.Fatalf("恢复 working 后应切到 running 并清空 error：state=%v swarm=%v error=%v",
			last["state"], last["swarm_status"], last["error"])
	}
}
