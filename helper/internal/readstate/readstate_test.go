package readstate

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	testSession1 = "11111111-1111-4111-8111-111111111111"
	testSession2 = "22222222-2222-4222-8222-222222222222"
)

func TestRecordTurnFinishMonotonicAndFilters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "read_state.json")
	s := New(path)
	if !s.Idle() {
		t.Fatal("Idle 应恒为 true")
	}

	// 非法会话号、空结局、stopped 均应忽略。
	if _, ok := s.RecordTurnFinish("../bad", 1000, sessionproto.TurnOutcomeDone, "bad"); ok {
		t.Fatal("非法会话号不应记录")
	}
	if _, ok := s.RecordTurnFinish(testSession1, 1000, "", "empty"); ok {
		t.Fatal("空结局不应记录")
	}
	if _, ok := s.RecordTurnFinish(testSession1, 1000, sessionproto.TurnOutcomeStopped, "stopped"); ok {
		t.Fatal("stopped 回合不应记录未读")
	}

	// 首轮完成。
	e1, ok := s.RecordTurnFinish(testSession1, 5000, sessionproto.TurnOutcomeDone, "first reply")
	if !ok || e1.TurnEnd != 5000 || !e1.IsUnread() || e1.TurnPreview != "first reply" {
		t.Fatalf("首轮记录不符：ok=%v entry=%+v", ok, e1)
	}

	// 同毫秒再次完成：严格递增到 5001。
	e2, ok := s.RecordTurnFinish(testSession1, 5000, sessionproto.TurnOutcomeDone, "same ms")
	if !ok || e2.TurnEnd != 5001 || e2.TurnPreview != "same ms" || !e2.IsUnread() {
		t.Fatalf("同毫秒回合未严格递增：ok=%v entry=%+v", ok, e2)
	}

	// 模拟 NTP 时钟回拨：nowMs 远小于当前 TurnEnd。
	e3, ok := s.RecordTurnFinish(testSession1, 1000, sessionproto.TurnOutcomeFailed, "ntp back")
	if !ok || e3.TurnEnd != 5002 || e3.TurnOutcome != sessionproto.TurnOutcomeFailed || !e3.IsUnread() {
		t.Fatalf("时钟回拨后未保持单调递增：ok=%v entry=%+v", ok, e3)
	}

	// 已读到 5002 后，即便时钟仍落后，新回合 TurnEnd 必须 > SeenAt。
	if readEntry, changed := s.MarkRead(testSession1, 5002); !changed || readEntry.IsUnread() || readEntry.TurnPreview != "" {
		t.Fatalf("标记已读后状态不符：changed=%v entry=%+v", changed, readEntry)
	}
	e4, ok := s.RecordTurnFinish(testSession1, 500, sessionproto.TurnOutcomeDone, "after read")
	if !ok || e4.TurnEnd != 5003 || e4.SeenAt != 5002 || !e4.IsUnread() {
		t.Fatalf("已读后时钟回拨未保持 TurnEnd > SeenAt：ok=%v entry=%+v", ok, e4)
	}
}

func TestMarkReadClampIdempotentAndDelayedRace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "read_state.json")
	s := New(path)

	// 无受跟踪回合时 MarkRead 为空操作。
	if e, changed := s.MarkRead(testSession1, 9999); changed || !e.Empty() {
		t.Fatalf("未知会话 MarkRead 应为空操作：changed=%v entry=%+v", changed, e)
	}

	// Turn 1 (T1) -> Turn 2 (T2) -> 迟到的 MarkRead(T1) 必须保留 Turn 2 为未读。
	t1Entry, ok := s.RecordTurnFinish(testSession1, 1000, sessionproto.TurnOutcomeDone, "turn 1")
	if !ok {
		t.Fatal("记录 Turn 1 失败")
	}
	t2Entry, ok := s.RecordTurnFinish(testSession1, 2000, sessionproto.TurnOutcomeDone, "turn 2")
	if !ok || t2Entry.TurnEnd <= t1Entry.TurnEnd {
		t.Fatalf("Turn 2 应晚于 Turn 1：t1=%+v t2=%+v", t1Entry, t2Entry)
	}

	afterDelayed, changed := s.MarkRead(testSession1, t1Entry.TurnEnd)
	if !changed || afterDelayed.SeenAt != t1Entry.TurnEnd || afterDelayed.TurnEnd != t2Entry.TurnEnd || !afterDelayed.IsUnread() || afterDelayed.TurnPreview != "turn 2" {
		t.Fatalf("迟到 MarkRead(T1) 误清了 Turn 2 未读：changed=%v entry=%+v", changed, afterDelayed)
	}

	// 幂等性与 upTo <= 0 空操作。
	if e, ch := s.MarkRead(testSession1, t1Entry.TurnEnd); ch || e != afterDelayed {
		t.Fatalf("重复 MarkRead(T1) 不应变更：changed=%v entry=%+v", ch, e)
	}
	if e, ch := s.MarkRead(testSession1, 0); ch || e != afterDelayed {
		t.Fatalf("upTo=0 应为空操作：changed=%v entry=%+v", ch, e)
	}

	// 钳制：upTo > TurnEnd 时不得越过主机已知 TurnEnd。
	clamped, changed := s.MarkRead(testSession1, 999999)
	if !changed || clamped.SeenAt != t2Entry.TurnEnd || clamped.IsUnread() || clamped.TurnPreview != "" {
		t.Fatalf("MarkRead 未钳制到 TurnEnd：changed=%v entry=%+v", changed, clamped)
	}

	// 再次标记更小值或同样最大值均为幂等空操作。
	if e, ch := s.MarkRead(testSession1, t2Entry.TurnEnd); ch || e != clamped {
		t.Fatalf("幂等 MarkRead(T2) 不应变更：changed=%v entry=%+v", ch, e)
	}
}

func TestArchiveForgetPersistenceAndNoResurrection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "read_state.json")
	s1 := New(path)
	s2 := New(path)

	// 两个实例共享 read_state.json（模拟核心重启/交班及并发写入）。
	if _, ok := s1.RecordTurnFinish(testSession1, 1000, sessionproto.TurnOutcomeDone, "hello"); !ok {
		t.Fatal("s1 写入 s1 失败")
	}
	if _, ok := s1.RecordTurnFinish(testSession2, 2000, sessionproto.TurnOutcomeDone, "world"); !ok {
		t.Fatal("s1 写入 s2 失败")
	}

	// 归档清除未读与预览。
	s2.MarkArchived(testSession1)
	if got := s2.Get(testSession1); got.IsUnread() || got.SeenAt != 1000 || got.TurnPreview != "" {
		t.Fatalf("MarkArchived 未清除未读：%+v", got)
	}

	// 先让 s1 在内存中看到旧的 s2 条目，再由 s2 删除 s2，随后 s1 写 s1，不得复活 s2。
	s1.MarkRead(testSession1, 1000)
	s2.Forget(testSession2)
	if got := s2.Get(testSession2); !got.Empty() {
		t.Fatalf("s2 Forget 后内存仍残留：%+v", got)
	}
	if _, ok := s1.RecordTurnFinish(testSession1, 3000, sessionproto.TurnOutcomeDone, "new turn"); !ok {
		t.Fatal("s1 后续写入失败")
	}
	if got := s1.Get(testSession2); !got.Empty() {
		t.Fatalf("s1 写入其他会话后不应复活已删除的 s2：%+v", got)
	}

	reloaded := New(path)
	if got := reloaded.Get(testSession1); got.TurnEnd != 3000 || got.SeenAt != 1000 || !got.IsUnread() || got.TurnPreview != "new turn" {
		t.Fatalf("重载后 s1 不符：%+v", got)
	}
	if got := reloaded.Get(testSession2); !got.Empty() {
		t.Fatalf("重载后 s2 不应复活：%+v", got)
	}

	// 校验文件权限与损坏保护：损坏 JSON 后不应被静默覆写。
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("read_state.json 权限 = %o，期望 0600", perm)
	}
	if err := os.WriteFile(path, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	corruptStore := New(path)
	if _, ok := corruptStore.RecordTurnFinish(testSession1, 4000, sessionproto.TurnOutcomeDone, "should fail"); ok {
		t.Fatal("磁盘文件损坏时写入不应静默覆盖成功")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "{corrupt" {
		t.Fatalf("磁盘损坏文件不应被覆写：raw=%q err=%v", string(raw), err)
	}
}

func TestConcurrentRecordAndMarkRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "read_state.json")
	s := New(path)

	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := range 10 {
				ts := int64(1000 + n*10 + j)
				entry, ok := s.RecordTurnFinish(testSession1, ts, sessionproto.TurnOutcomeDone, "msg")
				if !ok {
					t.Errorf("并发 RecordTurnFinish 失败")
					return
				}
				if entry.TurnEnd <= entry.SeenAt {
					t.Errorf("并发 RecordTurnFinish 违反 TurnEnd > SeenAt: %+v", entry)
					return
				}
				if j%2 == 0 {
					s.MarkRead(testSession1, ts)
				}
			}
		}(i)
	}
	wg.Wait()

	final := s.Get(testSession1)
	if final.TurnEnd == 0 || final.SeenAt > final.TurnEnd {
		t.Fatalf("并发结束水位非法：%+v", final)
	}
}

func TestWatchUnwatchAndMultiClientFanout(t *testing.T) {
	dir := t.TempDir()
	store := New(filepath.Join(dir, "read_state.json"))
	store.RecordTurnFinish(testSession1, 1500, sessionproto.TurnOutcomeDone, "initial")

	sock := filepath.Join(dir, "core.sock")
	lock := filepath.Join(dir, "core.lock")
	srv, err := core.Listen(core.Paths{Socket: sock, Lock: lock}, core.Info{Protocol: core.Protocol})
	if err != nil {
		t.Fatal(err)
	}
	var mux core.Mux
	mux.Handle("readstate.", store)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, &mux, time.Minute) }()
	defer func() {
		cancel()
		<-done
	}()

	dial := func() (func(map[string]any), func(string, func(map[string]any) bool) map[string]any, func()) {
		conn, err := net.Dial("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		sc := bufio.NewScanner(conn)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		send := func(v map[string]any) {
			t.Helper()
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := conn.Write(append(b, '\n')); err != nil {
				t.Fatal(err)
			}
		}
		readUntil := func(desc string, pred func(map[string]any) bool) map[string]any {
			t.Helper()
			for sc.Scan() {
				var msg map[string]any
				if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
					t.Fatalf("解析消息失败（%s）：%v", desc, err)
				}
				if pred(msg) {
					return msg
				}
			}
			t.Fatalf("等待 %s 失败：%v", desc, sc.Err())
			return nil
		}
		readUntil("core_hello", func(m map[string]any) bool { return m["type"] == "core_hello" })
		send(map[string]any{"id": 1, "method": "core.client", "protocol": core.Protocol})
		readUntil("core.client", func(m map[string]any) bool { return m["type"] == "zeta_reply" && m["id"] == float64(1) })
		return send, readUntil, func() { _ = conn.Close() }
	}

	sendA, readA, closeA := dial()
	defer closeA()
	sendB, readB, closeB := dial()
	defer closeB()

	// B 订阅后立即收到 full=true 的初始快照。
	sendB(map[string]any{"id": 2, "method": "readstate.watch"})
	fullMsg := readB("B 初始全量", func(m map[string]any) bool { return m["type"] == "readstate.update" })
	if fullMsg["full"] != true {
		t.Fatalf("首推应为 full=true：%v", fullMsg)
	}
	entries := fullMsg["entries"].(map[string]any)
	if _, ok := entries[testSession1]; !ok {
		t.Fatalf("首推缺少 testSession1：%v", fullMsg)
	}
	readB("B watch reply", func(m map[string]any) bool { return m["type"] == "zeta_reply" && m["id"] == float64(2) })

	// A 传非法 session ID 必须报错。
	sendA(map[string]any{"id": 2, "method": "readstate.mark_read", "session": "../bad", "up_to": 1500})
	badReply := readA("非法 session 应答", func(m map[string]any) bool { return m["type"] == "zeta_reply" && m["id"] == float64(2) })
	if badReply["ok"] != false {
		t.Fatalf("非法 session 应返回 ok=false：%v", badReply)
	}

	// A 标记已读 -> B 立即收到增量 delta（full 为 false/omitted）。
	sendA(map[string]any{"id": 3, "method": "readstate.mark_read", "session": testSession1, "up_to": 1500})
	replyA := readA("A mark_read reply", func(m map[string]any) bool { return m["type"] == "zeta_reply" && m["id"] == float64(3) })
	if replyA["ok"] != true {
		t.Fatalf("A mark_read 失败：%v", replyA)
	}
	deltaB := readB("B mark_read delta", func(m map[string]any) bool { return m["type"] == "readstate.update" })
	if deltaB["full"] == true {
		t.Fatalf("增量推送不应为 full=true：%v", deltaB)
	}
	bEntry := deltaB["entries"].(map[string]any)[testSession1].(map[string]any)
	if bEntry["seen_at"] != float64(1500) || bEntry["turn_end"] != float64(1500) {
		t.Fatalf("B 收到的增量不符：%v", deltaB)
	}

	// Forget 触发 remove 增量。
	store.Forget(testSession1)
	remB := readB("B forget delta", func(m map[string]any) bool { return m["type"] == "readstate.update" })
	rawRem, _ := json.Marshal(remB["remove"])
	var removed []string
	_ = json.Unmarshal(rawRem, &removed)
	if !slices.Equal(removed, []string{testSession1}) {
		t.Fatalf("remove 增量不符：%v", remB)
	}

	// unwatch 后不再收到推送，但再次发送 mark_read 后新订阅的 A 仍能看到最新全量。
	sendB(map[string]any{"id": 3, "method": "readstate.unwatch"})
	readB("B unwatch reply", func(m map[string]any) bool { return m["type"] == "zeta_reply" && m["id"] == float64(3) })
	store.RecordTurnFinish(testSession2, 2500, sessionproto.TurnOutcomeDone, "after unwatch")

	sendA(map[string]any{"id": 4, "method": "readstate.watch"})
	fullA := readA("A 初始全量", func(m map[string]any) bool { return m["type"] == "readstate.update" })
	entriesA := fullA["entries"].(map[string]any)
	if _, ok := entriesA[testSession2]; !ok {
		t.Fatalf("新订阅方 A 缺少 testSession2：%v", fullA)
	}
	if _, ok := entriesA[testSession1]; ok {
		t.Fatalf("已删除的 testSession1 不应出现在全量快照：%v", fullA)
	}
	readA("A watch reply", func(m map[string]any) bool { return m["type"] == "zeta_reply" && m["id"] == float64(4) })
}
