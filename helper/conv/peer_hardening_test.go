package conv

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestPeerLedgerSplitPersistErrorIdempotencyAndTwoPhaseAck(t *testing.T) {
	dir := t.TempDir()
	auditPath := filepath.Join(dir, "peer-ledger.json")
	ledger := LoadPeerLedger(auditPath)

	from := sessionproto.PeerMeta{Name: "Agy A", Session: "s-from", Harness: sessionproto.HarnessAgy, ReplyTo: "orig-0"}
	entry, dedup, err := ledger.EnqueuePending("s-to", QueuedPeerMessage{
		MsgID:          "m-1",
		IdempotencyKey: "idem-1",
		From:           from,
		Text:           "第一个问题",
		BusyMode:       sessionproto.BusySendAfterTurn,
	})
	if err != nil || dedup || entry.MsgID != "m-1" {
		t.Fatalf("首次入队应成功且非去重: entry=%+v dedup=%v err=%v", entry, dedup, err)
	}
	// 验证审计台账与投递队列拆分落盘为两个独立文件
	if _, err := os.Stat(auditPath); err != nil {
		t.Fatalf("缺少审计台账文件: %v", err)
	}
	queuePath := filepath.Join(dir, "peer-ledger.queue.json")
	if _, err := os.Stat(queuePath); err != nil {
		t.Fatalf("缺少独立投递队列文件: %v", err)
	}

	// 同幂等键重试不得重复入队
	entry2, dedup2, err := ledger.EnqueuePending("s-to", QueuedPeerMessage{
		MsgID:          "m-2",
		IdempotencyKey: "idem-1",
		From:           from,
		Text:           "重复问题",
	})
	if err != nil || !dedup2 || entry2.MsgID != "m-1" {
		t.Fatalf("同幂等键重试应返回原 msg_id 并标记去重: entry=%+v dedup=%v err=%v", entry2, dedup2, err)
	}

	// Peek 不得破坏队列，重加载后仍在；Ack 后移除
	reloaded := LoadPeerLedger(auditPath)
	peeked := reloaded.PeekPending("s-to")
	if len(peeked) != 1 || peeked[0].MsgID != "m-1" || peeked[0].From.ReplyTo != "orig-0" {
		t.Fatalf("PeekPending 应保留消息及 reply_to: %+v", peeked)
	}
	if len(reloaded.PeekPending("s-to")) != 1 {
		t.Fatalf("多次 PeekPending 不应清空队列")
	}
	if err := reloaded.AckPending("s-to", "m-1"); err != nil {
		t.Fatalf("AckPending 失败: %v", err)
	}
	if got := LoadPeerLedger(auditPath).PeekPending("s-to"); len(got) != 0 {
		t.Fatalf("AckPending 后队列应清空: %+v", got)
	}

	// 落盘错误必须显式上浮（把父路径占成普通文件制造必然写失败）
	blocker := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	badLedger := LoadPeerLedger(filepath.Join(blocker, "ledger.json"))
	if err := badLedger.Record(PeerLedgerEntry{MsgID: "m-fail", Status: PeerStatusSending}); err == nil {
		t.Fatal("写盘失败时 Record 必须返回错误，不得静默吞掉")
	}
	if _, _, err := badLedger.EnqueuePending("s-to", QueuedPeerMessage{MsgID: "m-qfail", From: from, Text: "x"}); err == nil {
		t.Fatal("写盘失败时 EnqueuePending 必须返回错误，不得静默吞掉")
	}
}

func TestDeliverPeerWaitingGuardAndAutoDrainAfterPrompt(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "peer-ledger.json")
	link := newFakeLink("hk-agy-wait")
	m := NewManager(Deps{
		Host: HostRuntime{
			Start: func(host.StartOptions) (Link, error) { return link, nil },
		},
		Store: SessionStore{PeerLedger: LoadPeerLedger(ledgerPath)},
	}, func(int, any) {})
	defer m.Release()

	const targetSid = "agy-wait-1"
	if _, err := m.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+targetSid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
		t.Fatal(err)
	}
	c := m.bySession[targetSid]
	// 启动进程并挂入一条等待用户确认的工具权限请求（waiting 态）
	_, _ = c.Call(func() (any, error) {
		p := c.authorize("", false, nil)
		if p == nil {
			t.Fatal("启动进程失败")
		}
		c.enqueuePrompt(&prompt.Prompt{
			Kind:      prompt.KindPermission,
			RequestID: "perm-1",
			ToolName:  "run_command",
		})
		return nil, nil
	})
	sentBefore := len(link.lines("user"))

	// 在 waiting 态投递对等消息：必须被守卫拦截为 queued_waiting，不得写入子进程 stdin（防撤销 Agy 挂起确认）
	res, err := m.DeliverPeer(targetSid, sessionproto.HarnessAgy, "Agy 等待态", PeerDeliveryRequest{
		From:            sessionproto.PeerMeta{Name: "Codex", Session: "codex-1", Harness: sessionproto.HarnessCodex, ReplyTo: "q-001"},
		IdempotencyKey:  "wait-guard-1",
		FromAutoApprove: true,
		Text:            "接口字段已确定",
	})
	if err != nil {
		t.Fatalf("DeliverPeer 失败: %v", err)
	}
	if res.Status != PeerStatusQueuedWaiting {
		t.Fatalf("waiting 态投递应返回 queued_waiting，实际: %+v", res)
	}
	if got := len(link.lines("user")); got != sentBefore {
		t.Fatalf("waiting 态禁止自动注入进程，got user lines=%d want=%d", got, sentBefore)
	}

	// 同幂等键重试应返回原记录且不重复入队
	dup, err := m.DeliverPeer(targetSid, sessionproto.HarnessAgy, "Agy 等待态", PeerDeliveryRequest{
		From:            sessionproto.PeerMeta{Name: "Codex", Session: "codex-1", Harness: sessionproto.HarnessCodex},
		IdempotencyKey:  "wait-guard-1",
		FromAutoApprove: true,
		Text:            "接口字段已确定",
	})
	if err != nil || !dup.Deduplicated || dup.MsgID != res.MsgID {
		t.Fatalf("重复幂等键应去重，got=%+v err=%v", dup, err)
	}

	// 用户答复完权限确认退出 waiting 态后，应自动从持久化队列两阶段补投且 Ack 清空
	if _, err := m.Request(1, "conv.answer", []byte(`{"conv":"a","request_id":"perm-1","reply":{"kind":"allow"}}`)); err != nil {
		t.Fatalf("答复权限失败: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(link.lines("user")) == sentBefore && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	userLines := link.lines("user")
	if len(userLines) != sentBefore+1 {
		t.Fatalf("退出 waiting 态后应自动补投 1 条消息，实际 %d", len(userLines)-sentBefore)
	}
	// 等待异步 InputAck 完成后 AckPending 清空队列
	deadline = time.Now().Add(2 * time.Second)
	for len(LoadPeerLedger(ledgerPath).PeekPending(targetSid)) != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if pending := LoadPeerLedger(ledgerPath).PeekPending(targetSid); len(pending) != 0 {
		t.Fatalf("补投后应 Ack 清空投递队列，残留: %+v", pending)
	}
}

func TestDeliverPeerConfirmationUnverifiedAndSendFailure(t *testing.T) {
	t.Run("disconnect_before_ack_marks_unverified", func(t *testing.T) {
		ledgerPath := filepath.Join(t.TempDir(), "peer-ledger.json")
		link := newFakeLink("hk-unverified")
		link.deferAck = true // 不自动回 InputAck，模拟发出后连接断开
		m := NewManager(Deps{
			Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
			Store: SessionStore{PeerLedger: LoadPeerLedger(ledgerPath)},
		}, func(int, any) {})
		defer m.Release()

		const sid = "unverified-1"
		if _, err := m.Request(1, "conv.open", []byte(`{"conv":"u","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
			t.Fatal(err)
		}
		go func() {
			deadline := time.Now().Add(time.Second)
			for len(link.lines("user")) == 0 && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			link.emit(host.Exit{Code: host.ExitDisconnected})
		}()

		res, err := m.DeliverPeer(sid, sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
			From:            sessionproto.PeerMeta{Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
			FromAutoApprove: true,
			Text:            "请确认",
		})
		if err != nil {
			t.Fatalf("连接断开未确认应标 unverified 而非抛错，err=%v", err)
		}
		if res.Status != PeerStatusUnverified {
			t.Fatalf("发出后未确认断开应标 unverified，实际: %+v", res)
		}
		entry, ok := LoadPeerLedger(ledgerPath).Lookup(res.MsgID)
		if !ok || entry.Status != PeerStatusUnverified {
			t.Fatalf("台账应记录 unverified，实际: ok=%v entry=%+v", ok, entry)
		}
	})

	t.Run("closed_link_fails_without_false_delivered", func(t *testing.T) {
		ledgerPath := filepath.Join(t.TempDir(), "peer-ledger.json")
		link := newFakeLink("hk-closed")
		m := NewManager(Deps{
			Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
			Store: SessionStore{PeerLedger: LoadPeerLedger(ledgerPath)},
		}, func(int, any) {})
		defer m.Release()

		const sid = "closed-1"
		if _, err := m.Request(1, "conv.open", []byte(`{"conv":"c","session":"`+sid+`","cwd":"/repo","harness":"codex"}`)); err != nil {
			t.Fatal(err)
		}
		c := m.bySession[sid]
		_, _ = c.Call(func() (any, error) {
			_ = c.authorize("", false, nil)
			return nil, nil
		})
		link.mu.Lock()
		link.sendErr = errors.New("broken pipe")
		link.mu.Unlock()

		res, err := m.DeliverPeer(sid, sessionproto.HarnessCodex, "目标", PeerDeliveryRequest{
			From:            sessionproto.PeerMeta{Name: "Agy", Session: "src-2", Harness: sessionproto.HarnessAgy},
			FromAutoApprove: true,
			Text:            "不可静默丢弃",
		})
		if err == nil {
			t.Fatalf("Link 写入失败必须报错，实际 res=%+v", res)
		}
		if res.Status == PeerStatusDelivered {
			t.Fatalf("写入失败绝不能标为 delivered: %+v", res)
		}
		entry, ok := LoadPeerLedger(ledgerPath).Lookup(res.MsgID)
		if !ok || entry.Status != PeerStatusFailed {
			t.Fatalf("台账应记录 failed，实际: ok=%v entry=%+v", ok, entry)
		}
	})
}

func TestHandoverPersistsCoreHeldPeersAndRecovers(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "peer-ledger.json")
	m1 := NewManager(Deps{
		Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return newFakeLink("hk-h1"), nil }},
		Store: SessionStore{PeerLedger: LoadPeerLedger(ledgerPath)},
	}, func(int, any) {})

	const sid = "handover-1"
	if _, err := m1.Request(1, "conv.open", []byte(`{"conv":"h","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
		t.Fatal(err)
	}
	c := m1.bySession[sid]
	_, _ = c.Call(func() (any, error) {
		c.modes.user = "auto"
		return nil, nil
	})
	held, err := m1.DeliverPeer(sid, sessionproto.HarnessAgy, "高权限目标", PeerDeliveryRequest{
		From:            sessionproto.PeerMeta{Name: "低权限源", Session: "low-1", Harness: sessionproto.HarnessCodex},
		FromAutoApprove: false,
		Text:            "交班前扣留的消息",
	})
	if err != nil || held.Status != PeerStatusHeld {
		t.Fatalf("应进入扣留: res=%+v err=%v", held, err)
	}

	// 核心交班：Release 必须把 coreHeldPeers 回写持久化投递队列
	m1.Release()

	pending := LoadPeerLedger(ledgerPath).PeekPending(sid)
	if len(pending) != 1 || pending[0].Text != "交班前扣留的消息" {
		t.Fatalf("核心交班后扣留消息必须保留在持久化队列中，got=%+v", pending)
	}
}

func TestSixWayMatrixOutOfOrderCorrelationAndNotifyWhenIdle(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "peer-ledger.json")
	var mu sync.Mutex
	links := map[string]*fakeLink{}
	m := NewManager(Deps{
		Host: HostRuntime{
			Start: func(opts host.StartOptions) (Link, error) {
				mu.Lock()
				defer mu.Unlock()
				l := newFakeLink(opts.Key)
				links[opts.Key] = l
				return l, nil
			},
		},
		Store: SessionStore{PeerLedger: LoadPeerLedger(ledgerPath)},
	}, func(int, any) {})
	defer m.Release()

	// 两家工具各开 2 个隔离会话（同工具 2 组 + 跨工具 1 组，覆盖全部双向互通）
	type sessSpec struct {
		conv    string
		sid     string
		harness string
	}
	specs := []sessSpec{
		{"x1", "codex-1", sessionproto.HarnessCodex},
		{"x2", "codex-2", sessionproto.HarnessCodex},
		{"a1", "agy-1", sessionproto.HarnessAgy},
		{"a2", "agy-2", sessionproto.HarnessAgy},
	}
	for _, s := range specs {
		raw := `{"conv":"` + s.conv + `","session":"` + s.sid + `","cwd":"/repo","harness":"` + s.harness + `"}`
		if _, err := m.Request(1, "conv.open", []byte(raw)); err != nil {
			t.Fatalf("open %s: %v", s.sid, err)
		}
	}

	// 双向矩阵：2 组同工具 + 1 组跨工具
	pairs := [][2]sessSpec{
		{specs[0], specs[1]}, // codex <-> codex
		{specs[2], specs[3]}, // agy <-> agy
		{specs[0], specs[2]}, // codex <-> agy
	}
	for _, pair := range pairs {
		for _, dir := range [][2]sessSpec{{pair[0], pair[1]}, {pair[1], pair[0]}} {
			from, to := dir[0], dir[1]
			// 并发发出两个带不同 msg_id 的问题，再倒序回复带 reply_to 验证关联
			q1, err := m.DeliverPeer(to.sid, to.harness, to.sid, PeerDeliveryRequest{
				From:            sessionproto.PeerMeta{MsgID: "q1-" + from.sid + "-" + to.sid, Name: from.sid, Session: from.sid, Harness: from.harness},
				FromAutoApprove: true,
				Text:            "问题一[TAG-1]",
			})
			if err != nil || (q1.Status != PeerStatusDelivered && q1.Status != PeerStatusQueued) {
				t.Fatalf("%s->%s q1 失败: res=%+v err=%v", from.sid, to.sid, q1, err)
			}
			q2, err := m.DeliverPeer(to.sid, to.harness, to.sid, PeerDeliveryRequest{
				From:            sessionproto.PeerMeta{MsgID: "q2-" + from.sid + "-" + to.sid, Name: from.sid, Session: from.sid, Harness: from.harness},
				FromAutoApprove: true,
				Text:            "问题二[TAG-2]",
			})
			if err != nil || (q2.Status != PeerStatusDelivered && q2.Status != PeerStatusQueued) {
				t.Fatalf("%s->%s q2 失败: res=%+v err=%v", from.sid, to.sid, q2, err)
			}
			// 倒序回复 q2，验证 reply_to 准确关联原问题
			r2, err := m.DeliverPeer(from.sid, from.harness, from.sid, PeerDeliveryRequest{
				From:            sessionproto.PeerMeta{MsgID: "r2-" + to.sid + "-" + from.sid, ReplyTo: q2.MsgID, Name: to.sid, Session: to.sid, Harness: to.harness},
				FromAutoApprove: true,
				Text:            "回复问题二",
			})
			if err != nil || (r2.Status != PeerStatusDelivered && r2.Status != PeerStatusQueued) {
				t.Fatalf("%s->%s r2 失败: res=%+v err=%v", to.sid, from.sid, r2, err)
			}
			entry, ok := LoadPeerLedger(ledgerPath).Lookup(r2.MsgID)
			if !ok || entry.ReplyTo != q2.MsgID {
				t.Fatalf("台账应记录 reply_to=%s，实际: ok=%v entry=%+v", q2.MsgID, ok, entry)
			}
		}
	}

	// 验证 notify_when_idle：对 agy-2 订阅空闲通知，目标从 answering -> idle 后源 codex-1 收到一次性空闲提醒
	resIdle, err := m.DeliverPeer("agy-2", sessionproto.HarnessAgy, "agy-2", PeerDeliveryRequest{
		From:            sessionproto.PeerMeta{MsgID: "watch-1", Name: "codex-1", Session: "codex-1", Harness: sessionproto.HarnessCodex},
		FromAutoApprove: true,
		NotifyWhenIdle:  true,
		Text:            "干完告诉我空闲",
	})
	if err != nil || !resIdle.IdleWatchRegistered {
		t.Fatalf("应成功登记 notify_when_idle: res=%+v err=%v", resIdle, err)
	}
	targetConv := m.bySession["agy-2"]
	// 模拟目标完成本轮进入 idle
	_, _ = targetConv.Call(func() (any, error) {
		targetConv.busy = false
		targetConv.turnActive = false
		targetConv.reportActivity()
		return nil, nil
	})
	// 等待一次性空闲通知投递回 codex-1 的台账
	deadline := time.Now().Add(2 * time.Second)
	var notified bool
	for time.Now().Before(deadline) {
		if e, ok := m.deps.Store.PeerLedger.LookupByIdempotency("agy-2", "codex-1", "idle-notify:watch-1:codex-1"); ok && strings.TrimSpace(e.MsgID) != "" {
			notified = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !notified {
		t.Fatal("目标进入空闲后应触发一次性 notify_when_idle 通知回源会话")
	}
}

// TestPeerLedgerScopingRequeueMigrationAndRollback 验证审查加固项：
// 1. 幂等键按 (FromSession, ToSession, IdempotencyKey) 隔离，不同会话对互不串单；
// 2. RequeuePending 在交班/退出重排时绕过 byIdem，不会把带 IdempotencyKey 的消息吞掉；
// 3. 旧版主文件 legacyPending 加载时合并并落盘到 .queue.json，清空后不再复活；
// 4. 写盘失败时内存状态完整回滚，不留脏索引。
func TestPeerLedgerScopingRequeueMigrationAndRollback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "peer.json")
	l := LoadPeerLedger(path)

	// 1. 不同 (from, to) 对使用相同 IdempotencyKey 互不冲突
	if err := l.Record(PeerLedgerEntry{MsgID: "m-ab", FromSession: "a", ToSession: "b", IdempotencyKey: "k1", Status: PeerStatusDelivered}); err != nil {
		t.Fatalf("record a->b 失败: %v", err)
	}
	if err := l.Record(PeerLedgerEntry{MsgID: "m-cd", FromSession: "c", ToSession: "d", IdempotencyKey: "k1", Status: PeerStatusDelivered}); err != nil {
		t.Fatalf("record c->d 不应与 a->b 串单: %v", err)
	}
	if e, ok := l.LookupByIdempotency("a", "b", "k1"); !ok || e.MsgID != "m-ab" {
		t.Fatalf("a->b 查回异常: ok=%v e=%+v", ok, e)
	}
	if e, ok := l.LookupByIdempotency("c", "d", "k1"); !ok || e.MsgID != "m-cd" {
		t.Fatalf("c->d 查回异常: ok=%v e=%+v", ok, e)
	}

	// 2. RequeuePending 必须允许已记录 IdempotencyKey 的消息重新入队（交班/退出重排不丢单）
	if err := l.RequeuePending("b", QueuedPeerMessage{
		MsgID:          "m-ab",
		IdempotencyKey: "k1",
		From:           sessionproto.PeerMeta{MsgID: "m-ab", Session: "a"},
		Text:           "交班重排消息",
	}); err != nil {
		t.Fatalf("RequeuePending 失败: %v", err)
	}
	if pending := l.PeekPending("b"); len(pending) != 1 || pending[0].MsgID != "m-ab" {
		t.Fatalf("RequeuePending 后队列应有 m-ab，实际=%+v", pending)
	}
	// 同一 MsgID 重复 RequeuePending 仍幂等不重复追加
	if err := l.RequeuePending("b", QueuedPeerMessage{
		MsgID:          "m-ab",
		IdempotencyKey: "k1",
		From:           sessionproto.PeerMeta{MsgID: "m-ab", Session: "a"},
		Text:           "交班重排消息",
	}); err != nil {
		t.Fatalf("重复 RequeuePending 失败: %v", err)
	}
	if pending := l.PeekPending("b"); len(pending) != 1 {
		t.Fatalf("重复 RequeuePending 不应重复入队，实际=%d", len(pending))
	}

	// 3. 旧版 pending 迁移：写入旧格式 peer-legacy.json，加载后 AckPending 再重载不再复活
	legacyPath := filepath.Join(dir, "peer-legacy.json")
	legacyJSON := `{"entries":[],"pending":{"s-leg":[{"msg_id":"leg-1","from":{"msg_id":"leg-1","session":"s-src"},"text":"旧队列消息"}]}}`
	if err := os.WriteFile(legacyPath, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	lLegacy := LoadPeerLedger(legacyPath)
	if p := lLegacy.PeekPending("s-leg"); len(p) != 1 || p[0].MsgID != "leg-1" {
		t.Fatalf("旧格式 pending 应被加载迁移，实际=%+v", p)
	}
	if err := lLegacy.AckPending("s-leg", "leg-1"); err != nil {
		t.Fatalf("AckPending 失败: %v", err)
	}
	if p := LoadPeerLedger(legacyPath).PeekPending("s-leg"); len(p) != 0 {
		t.Fatalf("AckPending 后重载不应复活旧 pending，实际=%+v", p)
	}

	// 4. 写盘失败必须回滚内存状态
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := LoadPeerLedger(filepath.Join(blocker, "peer.json"))
	if err := bad.Record(PeerLedgerEntry{MsgID: "m-fail", FromSession: "a", ToSession: "b", IdempotencyKey: "k-fail"}); err == nil {
		t.Fatal("不可写路径 Record 应报错")
	}
	if _, ok := bad.Lookup("m-fail"); ok {
		t.Fatal("写盘失败后 Lookup 不应看到脏记录")
	}
	if _, ok := bad.LookupByIdempotency("a", "b", "k-fail"); ok {
		t.Fatal("写盘失败后 byIdem 不应残留脏索引")
	}
}

func TestPeerLedgerEnqueuePendingTwoFileRollback(t *testing.T) {
	dir := t.TempDir()
	auditPath := filepath.Join(dir, "peer-ledger.json")
	queuePath := peerQueuePathFor(auditPath)
	// 把 queuePath 预先占成目录，制造 audit 写成功但 queue 必然写失败的半边故障
	if err := os.MkdirAll(queuePath, 0o700); err != nil {
		t.Fatal(err)
	}
	l := LoadPeerLedger(auditPath)
	_, _, err := l.EnqueuePending("s-target", QueuedPeerMessage{
		MsgID:          "m-half",
		IdempotencyKey: "idem-half",
		From:           sessionproto.PeerMeta{MsgID: "m-half", Session: "s-src"},
		Text:           "不应残留的半边消息",
	})
	if err == nil {
		t.Fatal("queue 写盘失败时 EnqueuePending 应返回错误")
	}
	if _, ok := l.Lookup("m-half"); ok || len(l.PeekPending("s-target")) != 0 {
		t.Fatal("内存状态应完整回滚")
	}
	// 移除故障目录后重新加载，验证磁盘 audit 文件也已回滚，不含幽灵审计记录或幂等键
	if err := os.Remove(queuePath); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadPeerLedger(auditPath)
	if _, ok := reloaded.Lookup("m-half"); ok {
		t.Fatal("queue 写盘失败后磁盘 audit 文件不应残留未入队的幽灵记录")
	}
	if _, ok := reloaded.LookupByIdempotency("s-src", "s-target", "idem-half"); ok {
		t.Fatal("queue 写盘失败后磁盘 audit 文件不应残留幂等键锁定")
	}
}

func TestDrainQueuedPeersDeduplicatesInFlightDuringAsyncAck(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "peer-ledger.json")
	ledger := LoadPeerLedger(ledgerPath)
	link := newFakeLink("hk-inflight-dedup")
	link.deferAck = true
	m := NewManager(Deps{
		Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
		Store: SessionStore{PeerLedger: ledger},
	}, func(int, any) {})
	defer m.Release()

	const sid = "inflight-dedup-1"
	if _, _, err := ledger.EnqueuePending(sid, QueuedPeerMessage{
		MsgID:           "m-dedup-1",
		IdempotencyKey:  "idem-dedup-1",
		From:            sessionproto.PeerMeta{MsgID: "m-dedup-1", Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
		FromAutoApprove: true,
		Text:            "只应投递一次的补投消息",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := m.Request(1, "conv.open", []byte(`{"conv":"d","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for len(link.lines("user")) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := len(link.lines("user")); got != 1 {
		t.Fatalf("打开会话后应首次补投 1 次，实际 %d", got)
	}

	// InputAck 尚未到达（队列项仍在 PeekPending 中）时再次触发 drainQueuedPeers，不得重复写入 stdin
	c := m.bySession[sid]
	_, _ = c.Call(func() (any, error) {
		c.drainQueuedPeers()
		return nil, nil
	})
	if got := len(link.lines("user")); got != 1 {
		t.Fatalf("异步等 InputAck 期间重入 drainQueuedPeers 不得双发，实际 user 行数=%d", got)
	}

	link.mu.Lock()
	seq := link.seq
	link.mu.Unlock()
	link.emit(host.InputAck{Seq: seq})

	deadline = time.Now().Add(time.Second)
	for len(ledger.PeekPending(sid)) != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if pending := ledger.PeekPending(sid); len(pending) != 0 {
		t.Fatalf("收到 InputAck 后应清空队列，残留=%+v", pending)
	}
}

func TestDrainQueuedPeersBusyAfterStepWaitsForInputAck(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "peer-ledger.json")
	ledger := LoadPeerLedger(ledgerPath)
	link := newFakeLink("hk-drain-step-ack")
	link.deferAck = true
	m := NewManager(Deps{
		Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
		Store: SessionStore{PeerLedger: ledger},
	}, func(int, any) {})
	defer m.Release()

	const sid = "drain-step-ack-1"
	for _, item := range []struct {
		id, text string
	}{
		{"m-drain-1", "第一条待打开消息"},
		{"m-drain-2", "第二条忙时随步排空消息"},
	} {
		if _, _, err := ledger.EnqueuePending(sid, QueuedPeerMessage{
			MsgID:           item.id,
			From:            sessionproto.PeerMeta{MsgID: item.id, Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
			FromAutoApprove: true,
			Text:            item.text,
			// 刻意留空 BusyMode，同时验证历史空值按 after_step 兜底
		}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := m.Request(1, "conv.open", []byte(`{"conv":"d","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for len(link.lines("user")) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := len(link.lines("user")); got != 2 {
		t.Fatalf("打开会话后两条消息均应写入 stdin（第 2 条走 after_step），实际 %d", got)
	}

	// InputAck 到达前，第 2 条绝对不能提前 AckPending，且台账必须记为 sending 而非 queued
	pending := ledger.PeekPending(sid)
	if len(pending) != 2 {
		t.Fatalf("未收到 InputAck 前两条队列项均应保留，实际 pending=%+v", pending)
	}
	e2, ok := ledger.Lookup("m-drain-2")
	if !ok || e2.Status != PeerStatusSending {
		t.Fatalf("忙时立即递入 stdin 的第 2 条台账应为 sending，实际 ok=%v entry=%+v", ok, e2)
	}

	// 放行两条 InputAck 后，两条队列项才全部 Ack 清空并转 delivered
	link.mu.Lock()
	maxSeq := link.seq
	link.mu.Unlock()
	for seq := uint64(1); seq <= maxSeq; seq++ {
		link.emit(host.InputAck{Seq: seq})
	}
	deadline = time.Now().Add(time.Second)
	for len(ledger.PeekPending(sid)) != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if pending := ledger.PeekPending(sid); len(pending) != 0 {
		t.Fatalf("收到全部 InputAck 后应清空队列，残留=%+v", pending)
	}
	if e2, _ := ledger.Lookup("m-drain-2"); e2.Status != PeerStatusDelivered {
		t.Fatalf("收到 InputAck 后第 2 条台账应为 delivered，实际=%+v", e2)
	}
}

func TestDeliverPeerInterruptSteerCancelLedgerAndNoRecallLeak(t *testing.T) {
	t.Run("interrupt_cancels_after_step_without_recall_leak", func(t *testing.T) {
		ledger := LoadPeerLedger(filepath.Join(t.TempDir(), "peer-ledger.json"))
		link := newFakeLink("hk-int-peer")
		m := NewManager(Deps{
			Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
			Store: SessionStore{PeerLedger: ledger},
		}, func(int, any) {})
		defer m.Release()

		const sid = "int-peer-1"
		if _, err := m.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Request(1, "conv.send", []byte(`{"conv":"a","text":"人类首轮"}`)); err != nil {
			t.Fatal(err)
		}
		peerRes, err := m.DeliverPeer(sid, sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
			From:            sessionproto.PeerMeta{MsgID: "peer-int-1", Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
			FromAutoApprove: true,
			Text:            "忙时随步对等消息",
		})
		if err != nil || peerRes.Status != PeerStatusDelivered {
			t.Fatalf("忙时默认 after_step 投递失败: res=%+v err=%v", peerRes, err)
		}
		users := link.lines("user")
		if len(users) != 2 {
			t.Fatalf("应已写入 2 条 user，实际 %d", len(users))
		}
		peerWireID := users[1]["uuid"].(string)

		// 用户点击停止：桥接取消未消费的随步注入并结束本轮
		if _, err := m.Request(1, "conv.interrupt", []byte(`{"conv":"a"}`)); err != nil {
			t.Fatal(err)
		}
		link.emit(host.Line{Data: []byte(lifecycle(peerWireID, "cancelled"))})
		link.emit(host.Line{Data: []byte(resultOK)})
		c := m.bySession[sid]
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			busyV, _ := c.Call(func() (any, error) { return c.busy, nil })
			if !busyV.(bool) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}

		// 对等消息绝不能泄漏进用户输入框，且台账应同步标为 rejected(cancelled_by_interrupt)
		recalled, err := m.Request(1, "conv.take_recalled", []byte(`{"conv":"a"}`))
		if err != nil {
			t.Fatal(err)
		}
		if recalled.(*messageView) != nil {
			t.Fatalf("停止取消的对等消息绝不能退回用户输入框，实际=%+v", recalled)
		}
		entry, ok := ledger.Lookup("peer-int-1")
		if !ok || entry.Status != PeerStatusRejected || entry.Detail != "cancelled_by_interrupt" {
			t.Fatalf("停止取消的对等消息台账应为 rejected(cancelled_by_interrupt)，实际 ok=%v entry=%+v", ok, entry)
		}
	})

	t.Run("steer_non_cancellable_handed_peer_does_not_rotate_or_double_send", func(t *testing.T) {
		ledgerPath := filepath.Join(t.TempDir(), "peer-ledger.json")
		ledger := LoadPeerLedger(ledgerPath)
		link := newFakeLink("hk-steer-peer")
		m := NewManager(Deps{
			Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
			Store: SessionStore{PeerLedger: ledger},
		}, func(int, any) {})
		defer m.Release()

		const sid = "steer-peer-1"
		if _, err := m.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Request(1, "conv.send", []byte(`{"conv":"a","text":"人类首轮"}`)); err != nil {
			t.Fatal(err)
		}
		peerRes, err := m.DeliverPeer(sid, sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
			From:            sessionproto.PeerMeta{MsgID: "peer-steer-1", Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
			FromAutoApprove: true,
			Text:            "已递入不可撤回桥接的随步对等消息",
		})
		if err != nil || peerRes.Status != PeerStatusDelivered {
			t.Fatalf("忙时默认 after_step 投递失败: res=%+v err=%v", peerRes, err)
		}

		// 1. 队内只有不可撤回的已递入对等消息时，conv.steer 不得打断销毁或轮换双发
		if _, err := m.Request(1, "conv.steer", []byte(`{"conv":"a"}`)); err != nil {
			t.Fatal(err)
		}
		if got := len(link.lines("control_request/interrupt")); got != 0 {
			t.Fatalf("仅剩不可撤回已递入对等消息时 steer 不应发 interrupt，实际=%d", got)
		}

		// 2. 用户再发一条 interrupt 消息触发 steer：不得把已递入的对等消息改回 held 轮换重发，
		// 旧轮 result 到达后应直接启动用户消息而不双发对等消息
		if _, err := m.Request(1, "conv.send", []byte(`{"conv":"a","text":"用户立即插话","busy_mode":"interrupt"}`)); err != nil {
			t.Fatal(err)
		}
		if got := len(link.lines("control_request/interrupt")); got != 1 {
			t.Fatalf("用户 interrupt 消息应触发 1 次 interrupt，实际=%d", got)
		}
		link.emit(host.Line{Data: []byte(resultOK)})
		deadline := time.Now().Add(2 * time.Second)
		for len(link.lines("user")) < 3 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		users := link.lines("user")
		if len(users) != 3 {
			t.Fatalf("应启动用户立即插话且不重发对等消息，实际 user 行数=%d", len(users))
		}
		if gotText := sentTexts(link)[2]; !strings.Contains(gotText, "用户立即插话") {
			t.Fatalf("第 3 条 user 应为用户插话而非重复的对等消息，实际=%q", gotText)
		}
		entry, ok := ledger.Lookup("peer-steer-1")
		if !ok || entry.Status != PeerStatusDelivered {
			t.Fatalf("未收到桥接 LifecycleCancelled 时对等消息台账应保持 delivered，实际 ok=%v entry=%+v", ok, entry)
		}
	})

	t.Run("steer_held_after_turn_peer_starts_in_next_turn", func(t *testing.T) {
		ledger := LoadPeerLedger(filepath.Join(t.TempDir(), "peer-ledger.json"))
		link := newFakeLink("hk-steer-held")
		m := NewManager(Deps{
			Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
			Store: SessionStore{PeerLedger: ledger},
		}, func(int, any) {})
		defer m.Release()

		const sid = "steer-held-1"
		if _, err := m.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Request(1, "conv.send", []byte(`{"conv":"a","text":"人类首轮"}`)); err != nil {
			t.Fatal(err)
		}
		peerRes, err := m.DeliverPeer(sid, sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
			From:            sessionproto.PeerMeta{MsgID: "peer-steer-held-1", Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
			FromAutoApprove: true,
			Text:            "暂扣的整轮后对等消息",
			BusyMode:        sessionproto.BusySendAfterTurn,
		})
		if err != nil || peerRes.Status != PeerStatusQueued {
			t.Fatalf("after_turn 投递失败: res=%+v err=%v", peerRes, err)
		}
		if _, err := m.Request(1, "conv.steer", []byte(`{"conv":"a"}`)); err != nil {
			t.Fatal(err)
		}
		link.emit(host.Line{Data: []byte(resultOK)})
		deadline := time.Now().Add(2 * time.Second)
		for len(link.lines("user")) < 2 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if got := len(link.lines("user")); got != 2 {
			t.Fatalf("held 对等消息经 steer 后应在下一轮发出，实际 user 行数=%d", got)
		}
		if entry, ok := ledger.Lookup("peer-steer-held-1"); !ok || entry.Status != PeerStatusDelivered {
			t.Fatalf("held 对等消息经 steer 发出后台账应为 delivered，实际 ok=%v entry=%+v", ok, entry)
		}
	})

	t.Run("steer_cancellable_handed_peer_never_requeues_on_disconnect", func(t *testing.T) {
		ledgerPath := filepath.Join(t.TempDir(), "peer-ledger.json")
		ledger := LoadPeerLedger(ledgerPath)
		link := newFakeLink("hk-steer-cancel-disc")
		m := NewManager(Deps{
			Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
			Store: SessionStore{PeerLedger: ledger},
		}, func(int, any) {})
		defer m.Release()

		const sid = "steer-cancel-disc-1"
		if _, err := m.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Request(1, "conv.send", []byte(`{"conv":"a","text":"人类首轮"}`)); err != nil {
			t.Fatal(err)
		}
		// 显式声明可撤回能力（不带 step_inject_non_cancellable_v1）
		link.emit(host.Line{Data: []byte(initLine(sid))})
		c := m.bySession[sid]
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			initedV, _ := c.Call(func() (any, error) { return c.inited, nil })
			if initedV.(bool) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		peerRes, err := m.DeliverPeer(sid, sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
			From:            sessionproto.PeerMeta{MsgID: "peer-ever-handed-1", Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
			FromAutoApprove: true,
			Text:            "可撤回引擎已写 stdin 的对等消息",
		})
		if err != nil || peerRes.Status != PeerStatusDelivered {
			t.Fatalf("after_step 投递失败: res=%+v err=%v", peerRes, err)
		}
		// steer 将其改回 held 准备轮换重发，但重发前发生断连：因为曾写入 stdin（everHanded），绝不能回写 .queue.json
		if _, err := m.Request(1, "conv.steer", []byte(`{"conv":"a"}`)); err != nil {
			t.Fatal(err)
		}
		link.emit(host.Exit{Code: host.ExitDisconnected})
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			exitedV, _ := c.Call(func() (any, error) { return c.proc == nil, nil })
			if exitedV.(bool) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if pending := LoadPeerLedger(ledgerPath).PeekPending(sid); len(pending) != 0 {
			t.Fatalf("曾写入 stdin 的对等消息经 steer 改回 held 后断连也不得重排双发，实际=%+v", pending)
		}
	})

	t.Run("cancel_held_after_turn_marks_rejected_regardless_of_recall", func(t *testing.T) {
		for _, recall := range []bool{true, false} {
			ledger := LoadPeerLedger(filepath.Join(t.TempDir(), "peer-ledger.json"))
			link := newFakeLink("hk-cancel-held")
			m := NewManager(Deps{
				Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
				Store: SessionStore{PeerLedger: ledger},
			}, func(int, any) {})
			defer m.Release()

			const sid = "cancel-held-1"
			if _, err := m.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
				t.Fatal(err)
			}
			if _, err := m.Request(1, "conv.send", []byte(`{"conv":"a","text":"人类首轮"}`)); err != nil {
				t.Fatal(err)
			}
			peerRes, err := m.DeliverPeer(sid, sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
				From:            sessionproto.PeerMeta{MsgID: "peer-held-1", Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
				FromAutoApprove: true,
				Text:            "暂扣的整轮后消息",
				BusyMode:        sessionproto.BusySendAfterTurn,
			})
			if err != nil || peerRes.Status != PeerStatusQueued {
				t.Fatalf("after_turn 投递失败: res=%+v err=%v", peerRes, err)
			}
			c := m.bySession[sid]
			qIDV, _ := c.Call(func() (any, error) { return c.queued[0].uuid, nil })
			qID := qIDV.(string)

			recallFlag := "false"
			if recall {
				recallFlag = "true"
			}
			if _, err := m.Request(1, "conv.cancel", []byte(`{"conv":"a","uuid":"`+qID+`","recall":`+recallFlag+`}`)); err != nil {
				t.Fatal(err)
			}
			recalled, _ := m.Request(1, "conv.take_recalled", []byte(`{"conv":"a"}`))
			if recalled.(*messageView) != nil {
				t.Fatalf("recall=%v 删除 held 对等消息不应退回输入框: %+v", recall, recalled)
			}
			entry, ok := ledger.Lookup("peer-held-1")
			if !ok || entry.Status != PeerStatusRejected || entry.Detail != "cancelled_by_user" {
				t.Fatalf("recall=%v 删除 held 对等消息台账应为 rejected(cancelled_by_user)，实际 ok=%v entry=%+v", recall, ok, entry)
			}
		}
	})
}

func TestNotifyWhenIdleRetainsAfterTurnWhenSenderBusy(t *testing.T) {
	ledger := LoadPeerLedger(filepath.Join(t.TempDir(), "peer-ledger.json"))
	var mu sync.Mutex
	links := map[string]*fakeLink{}
	m := NewManager(Deps{
		Host: HostRuntime{
			Start: func(opts host.StartOptions) (Link, error) {
				mu.Lock()
				defer mu.Unlock()
				l := newFakeLink(opts.Key)
				links[opts.Key] = l
				return l, nil
			},
		},
		Store: SessionStore{PeerLedger: ledger},
	}, func(int, any) {})
	defer m.Release()

	if _, err := m.Request(1, "conv.open", []byte(`{"conv":"src","session":"src-busy","cwd":"/repo","harness":"codex"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Request(1, "conv.open", []byte(`{"conv":"dst","session":"dst-work","cwd":"/repo","harness":"agy"}`)); err != nil {
		t.Fatal(err)
	}
	// 先让发信方进入忙碌状态，保证空闲通知到达时发信方仍在当前轮
	if _, err := m.Request(1, "conv.send", []byte(`{"conv":"src","text":"发信方长任务"}`)); err != nil {
		t.Fatal(err)
	}
	srcConv := m.bySession["src-busy"]
	srcHostKeyV, _ := srcConv.Call(func() (any, error) {
		srcConv.allowPeerAlways = true
		return srcConv.currentHostKey(), nil
	})
	mu.Lock()
	srcLink := links[srcHostKeyV.(string)]
	mu.Unlock()
	srcSentBefore := len(srcLink.lines("user"))

	res, err := m.DeliverPeer("dst-work", sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
		From:            sessionproto.PeerMeta{MsgID: "watch-busy-1", Name: "src-busy", Session: "src-busy", Harness: sessionproto.HarnessCodex},
		FromAutoApprove: true,
		NotifyWhenIdle:  true,
		Text:            "完成后提醒",
	})
	if err != nil || !res.IdleWatchRegistered {
		t.Fatalf("注册 notify_when_idle 失败: res=%+v err=%v", res, err)
	}
	// 目标结束进入 idle，触发 fireIdleWatches 回传给忙碌中的 src-busy
	dstConv := m.bySession["dst-work"]
	_, _ = dstConv.Call(func() (any, error) {
		dstConv.busy = false
		dstConv.turnActive = false
		dstConv.reportActivity()
		return nil, nil
	})
	deadline := time.Now().Add(2 * time.Second)
	var idleEntry PeerLedgerEntry
	var found bool
	for time.Now().Before(deadline) {
		if e, ok := ledger.LookupByIdempotency("dst-work", "src-busy", "idle-notify:watch-busy-1:src-busy"); ok {
			idleEntry = e
			found = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !found {
		t.Fatal("未收到 notify_when_idle 回传")
	}
	if idleEntry.Status != PeerStatusQueued {
		t.Fatalf("notify_when_idle 应保留 after_turn 在发信方忙碌时暂扣返回 queued，实际=%+v", idleEntry)
	}
	if got := len(srcLink.lines("user")); got != srcSentBefore {
		t.Fatalf("notify_when_idle 不应在发信方忙碌时提前写入 stdin，got=%d want=%d", got, srcSentBefore)
	}
}

func TestDisconnectDoesNotRequeueHandedAfterStepPeerMessage(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "peer-ledger.json")
	ledger := LoadPeerLedger(ledgerPath)
	link := newFakeLink("hk-disc-step")
	m := NewManager(Deps{
		Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
		Store: SessionStore{PeerLedger: ledger},
	}, func(int, any) {})
	defer m.Release()

	const sid = "disc-step-1"
	if _, err := m.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Request(1, "conv.send", []byte(`{"conv":"a","text":"人类首轮"}`)); err != nil {
		t.Fatal(err)
	}
	// 1. 默认 after_step：已写入 stdin（handed）
	rHanded, err := m.DeliverPeer(sid, sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
		From:            sessionproto.PeerMeta{MsgID: "peer-handed-1", Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
		FromAutoApprove: true,
		Text:            "已递入 stdin 的随步消息",
	})
	if err != nil || rHanded.Status != PeerStatusDelivered {
		t.Fatalf("after_step 投递失败: res=%+v err=%v", rHanded, err)
	}
	// 2. 显式 after_turn：仍暂扣在核心（held）
	rHeld, err := m.DeliverPeer(sid, sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
		From:            sessionproto.PeerMeta{MsgID: "peer-held-2", Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
		FromAutoApprove: true,
		Text:            "尚未写入 stdin 的整轮后消息",
		BusyMode:        sessionproto.BusySendAfterTurn,
	})
	if err != nil || rHeld.Status != PeerStatusQueued {
		t.Fatalf("after_turn 投递失败: res=%+v err=%v", rHeld, err)
	}

	// 连接意外断开：仅 held 消息允许回写持久化队列，已 handed 的 after_step 消息严禁回写防双发
	link.emit(host.Exit{Code: host.ExitDisconnected})
	c := m.bySession[sid]
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		exitedV, _ := c.Call(func() (any, error) { return c.proc == nil, nil })
		if exitedV.(bool) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	pending := LoadPeerLedger(ledgerPath).PeekPending(sid)
	if len(pending) != 1 || pending[0].MsgID != "peer-held-2" {
		t.Fatalf("断连后应仅回写未发出的 held 消息，绝不能重排已 handed 的 after_step 消息，实际=%+v", pending)
	}
}

func TestDeliverPeerCancelBeforeAckAndInterruptRaces(t *testing.T) {
	t.Run("cancel_before_late_ack_returns_rejected_and_skips_idle_watch", func(t *testing.T) {
		ledger := LoadPeerLedger(filepath.Join(t.TempDir(), "peer-ledger.json"))
		link := newFakeLink("hk-cancel-before-ack")
		m := NewManager(Deps{
			Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
			Store: SessionStore{PeerLedger: ledger},
		}, func(int, any) {})
		defer m.Release()

		const sid = "cancel-before-ack-1"
		if _, err := m.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Request(1, "conv.send", []byte(`{"conv":"a","text":"人类首轮"}`)); err != nil {
			t.Fatal(err)
		}
		// 延迟后续 SendTracked 的 InputAck，模拟 LifecycleCancelled 先于 InputAck 到达
		link.mu.Lock()
		link.deferAck = true
		link.mu.Unlock()

		type deliverOut struct {
			res PeerDeliveryResult
			err error
		}
		doneCh := make(chan deliverOut, 1)
		go func() {
			res, err := m.DeliverPeer(sid, sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
				From:            sessionproto.PeerMeta{MsgID: "peer-late-ack-1", Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
				FromAutoApprove: true,
				NotifyWhenIdle:  true,
				Text:            "未及 ack 即被取消的消息",
			})
			doneCh <- deliverOut{res: res, err: err}
		}()

		deadline := time.Now().Add(2 * time.Second)
		for len(link.lines("user")) < 2 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		users := link.lines("user")
		if len(users) != 2 {
			t.Fatalf("应已写入 2 条 user，实际=%d", len(users))
		}
		peerWireID := users[1]["uuid"].(string)
		link.mu.Lock()
		peerSeq := link.seq
		link.mu.Unlock()

		if _, err := m.Request(1, "conv.interrupt", []byte(`{"conv":"a"}`)); err != nil {
			t.Fatal(err)
		}
		link.emit(host.Line{Data: []byte(lifecycle(peerWireID, "cancelled"))})
		// 紧接着补发迟到的 InputAck，不能覆写台账或把调用方返回值变成 delivered
		link.emit(host.InputAck{Seq: peerSeq})
		link.emit(host.Line{Data: []byte(resultOK)})

		var got deliverOut
		select {
		case got = <-doneCh:
		case <-time.After(2 * time.Second):
			t.Fatal("等待 DeliverPeer 返回超时")
		}
		if got.err != nil {
			t.Fatalf("DeliverPeer 不应返回错误: %v", got.err)
		}
		if got.res.Status != PeerStatusRejected || got.res.Detail != "cancelled_by_interrupt" {
			t.Fatalf("取消先于迟到 ack 时返回值应为 rejected(cancelled_by_interrupt)，实际=%+v", got.res)
		}
		if got.res.IdleWatchRegistered {
			t.Fatalf("rejected 投递不应注册 notify_when_idle: %+v", got.res)
		}
		if entry, ok := ledger.Lookup("peer-late-ack-1"); !ok || entry.Status != PeerStatusRejected || entry.Detail != "cancelled_by_interrupt" {
			t.Fatalf("台账应保持 rejected(cancelled_by_interrupt)，实际 ok=%v entry=%+v", ok, entry)
		}
	})

	t.Run("interrupt_requested_holds_new_after_step_until_turn_result", func(t *testing.T) {
		ledger := LoadPeerLedger(filepath.Join(t.TempDir(), "peer-ledger.json"))
		link := newFakeLink("hk-int-hold")
		m := NewManager(Deps{
			Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
			Store: SessionStore{PeerLedger: ledger},
		}, func(int, any) {})
		defer m.Release()

		const sid = "int-hold-1"
		if _, err := m.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Request(1, "conv.send", []byte(`{"conv":"a","text":"人类首轮"}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Request(1, "conv.interrupt", []byte(`{"conv":"a"}`)); err != nil {
			t.Fatal(err)
		}

		// 中断收尾期间（TurnResult 未到）新到的 after_step 对等消息必须暂扣，不得抢写在 ControlInterrupt 之后
		res, err := m.DeliverPeer(sid, sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
			From:            sessionproto.PeerMeta{MsgID: "peer-int-hold-1", Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
			FromAutoApprove: true,
			Text:            "中断收尾期间到达的消息",
		})
		if err != nil || res.Status != PeerStatusQueued {
			t.Fatalf("interruptRequested 期间到达的 after_step 应暂扣返回 queued，实际 res=%+v err=%v", res, err)
		}
		if got := len(link.lines("user")); got != 1 {
			t.Fatalf("interruptRequested 期间不应继续写 stdin，实际 user 行数=%d", got)
		}

		link.emit(host.Line{Data: []byte(resultOK)})
		c := m.bySession[sid]
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			busyV, _ := c.Call(func() (any, error) { return c.busy, nil })
			if !busyV.(bool) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if entry, ok := ledger.Lookup("peer-int-hold-1"); !ok || entry.Status != PeerStatusRejected || entry.Detail != "cancelled_by_interrupt" {
			t.Fatalf("未写入 stdin 的暂扣消息在旧轮中断结束后应标 rejected(cancelled_by_interrupt)，实际 ok=%v entry=%+v", ok, entry)
		}
	})

	t.Run("turn_result_without_lifecycle_cancelled_keeps_handed_peer_delivered", func(t *testing.T) {
		ledger := LoadPeerLedger(filepath.Join(t.TempDir(), "peer-ledger.json"))
		link := newFakeLink("hk-int-no-cancel")
		m := NewManager(Deps{
			Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
			Store: SessionStore{PeerLedger: ledger},
		}, func(int, any) {})
		defer m.Release()

		const sid = "int-no-cancel-1"
		if _, err := m.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Request(1, "conv.send", []byte(`{"conv":"a","text":"人类首轮"}`)); err != nil {
			t.Fatal(err)
		}
		res, err := m.DeliverPeer(sid, sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
			From:            sessionproto.PeerMeta{MsgID: "peer-int-nocancel-1", Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
			FromAutoApprove: true,
			Text:            "桥接未回 cancelled 的已递入消息",
		})
		if err != nil || res.Status != PeerStatusDelivered {
			t.Fatalf("after_step 投递失败: res=%+v err=%v", res, err)
		}
		if _, err := m.Request(1, "conv.interrupt", []byte(`{"conv":"a"}`)); err != nil {
			t.Fatal(err)
		}
		// 仅回 TurnResult 不回 LifecycleCancelled（模拟自然收轮与中断竞态）
		link.emit(host.Line{Data: []byte(resultOK)})
		c := m.bySession[sid]
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			busyV, _ := c.Call(func() (any, error) { return c.busy, nil })
			if !busyV.(bool) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if busyV, _ := c.Call(func() (any, error) { return c.busy, nil }); busyV.(bool) {
			t.Fatal("收轮后对话应退出 busy，不得挂死")
		}
		if entry, ok := ledger.Lookup("peer-int-nocancel-1"); !ok || entry.Status != PeerStatusDelivered {
			t.Fatalf("桥接未发 LifecycleCancelled 时不得把已递入对等消息覆写为 rejected，实际 ok=%v entry=%+v", ok, entry)
		}
	})
}

func TestHandedAwayDoesNotRequeueHandedInFlightPeerMessage(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "peer-ledger.json")
	ledger := LoadPeerLedger(ledgerPath)
	link := newFakeLink("hk-handed-away")
	m := NewManager(Deps{
		Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link, nil }},
		Store: SessionStore{PeerLedger: ledger},
	}, func(int, any) {})
	defer m.Release()

	const sid = "handed-away-1"
	if _, err := m.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
		t.Fatal(err)
	}
	res, err := m.DeliverPeer(sid, sessionproto.HarnessAgy, "目标", PeerDeliveryRequest{
		From:            sessionproto.PeerMeta{MsgID: "peer-inflight-1", Name: "Codex", Session: "src-1", Harness: sessionproto.HarnessCodex},
		FromAutoApprove: true,
		Text:            "空闲首轮已写 stdin 的对等消息",
	})
	if err != nil || res.Status != PeerStatusDelivered {
		t.Fatalf("首轮投递失败: res=%+v err=%v", res, err)
	}

	// 在桥接回首行 host.Line 之前，终端接管会话触发 host.ReasonReleased -> handedAway
	link.emit(host.Exit{Reason: host.ReasonReleased})
	c := m.bySession[sid]
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		doneV, _ := c.Call(func() (any, error) { return c.proc == nil && c.blocked, nil })
		if doneV.(bool) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if pending := LoadPeerLedger(ledgerPath).PeekPending(sid); len(pending) != 0 {
		t.Fatalf("handedAway 不得把已写入 stdin 的 inFlight 对等消息重排进持久化队列，实际=%+v", pending)
	}
	if entry, ok := LoadPeerLedger(ledgerPath).Lookup("peer-inflight-1"); !ok || entry.Status != PeerStatusDelivered {
		t.Fatalf("handedAway 不得把已 delivered 的台账覆写为 queued_for_open，实际 ok=%v entry=%+v", ok, entry)
	}
}

func TestRequeueHeldPeerPreservesAutoApproveHopAndExpiry(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "peer-ledger.json")
	nowMs := int64(1_700_000_000_000)
	wantExp := nowMs + 5_000

	m1 := NewManager(Deps{
		Now:   func() time.Time { return time.UnixMilli(nowMs) },
		Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return newFakeLink("hk-requeue-meta-1"), nil }},
		Store: SessionStore{PeerLedger: LoadPeerLedger(ledgerPath)},
	}, func(int, any) {})

	const sid = "requeue-meta-1"
	if _, err := m1.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+sid+`","cwd":"/repo","harness":"agy"}`)); err != nil {
		t.Fatal(err)
	}
	c1 := m1.bySession[sid]
	_, _ = c1.Call(func() (any, error) {
		c1.modes.user = "auto"
		return nil, nil
	})
	if _, err := m1.Request(1, "conv.send", []byte(`{"conv":"a","text":"人类首轮"}`)); err != nil {
		t.Fatal(err)
	}
	if r, err := m1.DeliverPeer(sid, sessionproto.HarnessAgy, "高权限目标", PeerDeliveryRequest{
		From:            sessionproto.PeerMeta{MsgID: "peer-auto-keep", Name: "高权限源", Session: "src-auto", Harness: sessionproto.HarnessCodex},
		FromAutoApprove: true,
		FromHop:         3,
		Text:            "需保留自动放行与跳数的暂扣消息",
		BusyMode:        sessionproto.BusySendAfterTurn,
	}); err != nil || r.Status != PeerStatusQueued {
		t.Fatalf("投递 peer-auto-keep 失败: res=%+v err=%v", r, err)
	}
	if r, err := m1.DeliverPeer(sid, sessionproto.HarnessAgy, "高权限目标", PeerDeliveryRequest{
		From:            sessionproto.PeerMeta{MsgID: "peer-exp-keep", Name: "高权限源", Session: "src-auto", Harness: sessionproto.HarnessCodex},
		FromAutoApprove: true,
		FromHop:         1,
		ExpiresAt:       wantExp,
		Text:            "需保留过期时间的暂扣消息",
		BusyMode:        sessionproto.BusySendAfterTurn,
	}); err != nil || r.Status != PeerStatusQueued {
		t.Fatalf("投递 peer-exp-keep 失败: res=%+v err=%v", r, err)
	}

	// 热交班回写 held 队列：必须完整保留 FromAutoApprove、FromHop、ExpiresAt
	m1.Release()

	pending := LoadPeerLedger(ledgerPath).PeekPending(sid)
	if len(pending) != 2 {
		t.Fatalf("热交班后应回写 2 条暂扣消息，实际=%+v", pending)
	}
	if !pending[0].FromAutoApprove || pending[0].FromHop != 3 || pending[0].ExpiresAt != 0 {
		t.Fatalf("peer-auto-keep 元数据丢失: %+v", pending[0])
	}
	if !pending[1].FromAutoApprove || pending[1].FromHop != 1 || pending[1].ExpiresAt != wantExp {
		t.Fatalf("peer-exp-keep 元数据丢失: %+v", pending[1])
	}

	// 时钟推进超过过期时间后重新打开高权限会话：第一条应直投不误扣留，第二条应过期丢弃
	nowMs = wantExp + 1_000
	link2 := newFakeLink("hk-requeue-meta-2")
	ledger2 := LoadPeerLedger(ledgerPath)
	m2 := NewManager(Deps{
		Now:   func() time.Time { return time.UnixMilli(nowMs) },
		Host:  HostRuntime{Start: func(host.StartOptions) (Link, error) { return link2, nil }},
		Store: SessionStore{PeerLedger: ledger2},
	}, func(int, any) {})
	defer m2.Release()

	if _, err := m2.Request(1, "conv.open", []byte(`{"conv":"a","session":"`+sid+`","cwd":"/repo","harness":"agy","choices":{"mode":"auto"}}`)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(ledger2.PeekPending(sid)) != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	eAuto, _ := ledger2.Lookup("peer-auto-keep")
	if eAuto.Status != PeerStatusDelivered || eAuto.Hop != 4 {
		t.Fatalf("peer-auto-keep 恢复后应直接 delivered 且 hop=4，不得误触发 permission-mismatch，实际=%+v", eAuto)
	}
	eExp, _ := ledger2.Lookup("peer-exp-keep")
	if eExp.Status != PeerStatusExpired {
		t.Fatalf("peer-exp-keep 超时后恢复应标 expired，实际=%+v", eExp)
	}
	if got := len(link2.lines("user")); got != 1 {
		t.Fatalf("仅未过期的第一条应写入 stdin，实际=%d", got)
	}
}
