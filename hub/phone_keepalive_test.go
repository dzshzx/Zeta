package hub

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
)

func TestDefaultAwayParkDelayIsTwoMinutes(t *testing.T) {
	if defaultAwayParkDelay != 2*time.Minute {
		t.Fatalf("defaultAwayParkDelay = %v, want 2m", defaultAwayParkDelay)
	}
}

func TestPhoneKeepAliveLeaseProtectsChatConnWithoutWatching(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()

	h.SetPhoneProvider(PhoneProviderConfig{
		Enabled:      true,
		KeepAlive:    true,
		Tools:        []json.RawMessage{json.RawMessage(`{"name":"screen"}`)},
		Instructions: "keep alive",
		Device:       "Phone",
		DeviceID:     "dev-ka",
	})
	link := f.link()
	if link == nil || link.Closed() {
		t.Fatal("启用 PhoneKeepAlive 后应主动建连 chatConn")
	}

	waitUntil(t, 5*time.Second, "phone.register 已发送", func() bool {
		for _, c := range link.Took() {
			if c.Method == "phone.register" {
				return true
			}
		}
		return false
	})

	// 锁屏且无宽限：WatchSessions 必须断开，但 chatConn 必须因 LeasePhoneKeepAlive 保持存活。
	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	if slices.Contains(d.Watching(), id) {
		t.Fatal("锁屏下即使开启 PhoneKeepAlive 也不得恢复 WatchSessions")
	}
	if h.shouldWatchHost(id) {
		t.Fatal("锁屏下 shouldWatchHost 必须仍为 false")
	}
	if !h.HostLeases(id).Has(LeasePhoneKeepAlive) {
		t.Fatalf("HostLeases=%08b 应包含 LeasePhoneKeepAlive", h.HostLeases(id))
	}
	if link.Closed() {
		t.Fatal("锁屏下启用 PhoneKeepAlive 时不得关闭 chatConn")
	}
	for _, batch := range d.IdleDropped() {
		if slices.Contains(batch, id) {
			t.Fatalf("锁屏下启用 PhoneKeepAlive 时不得 DropIdle: %v", batch)
		}
	}

	// 即使在有活跃对话停泊时，chatConn 依然保留（仅关 conv，不关整条连接）。
	h.SetPresence(false, boolPtr(false), boolPtr(false), boolPtr(false))
	h.OpenSession(hostlink.Session{Backend: id, ID: "s-1", Cwd: "/w"})
	h.SetPresence(true, boolPtr(false), boolPtr(true), boolPtr(false))
	if link.Closed() {
		t.Fatal("停泊空闲对话时启用 PhoneKeepAlive 不得关闭 chatConn")
	}
	if len(d.IdleDropped()) != 0 {
		t.Fatalf("停泊空闲对话时启用 PhoneKeepAlive 不得 DropIdle: %v", d.IdleDropped())
	}

	// 关闭 KeepAlive：无其他租约的连接在息屏/后台应立即干净回收。
	h.SetPhoneProvider(PhoneProviderConfig{
		Enabled:   true,
		KeepAlive: false,
	})
	if h.HostLeases(id).Has(LeasePhoneKeepAlive) {
		t.Fatalf("关闭 KeepAlive 后不应再持有 LeasePhoneKeepAlive: %08b", h.HostLeases(id))
	}
	if !link.Closed() {
		t.Fatal("关闭 KeepAlive 后息屏空闲 chatConn 应立即关闭")
	}
	if len(d.IdleDropped()) == 0 {
		t.Fatal("关闭 KeepAlive 后息屏应触发 DropIdle")
	}
}

func TestPhoneKeepAliveOnlyEffectiveWhenEnabledAndOnNewHosts(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()

	// Enabled=false, KeepAlive=true 不得生效。
	h.SetPhoneProvider(PhoneProviderConfig{
		Enabled:   false,
		KeepAlive: true,
	})
	if h.HostLeases(id).Has(LeasePhoneKeepAlive) {
		t.Fatal("Enabled=false 时 KeepAlive 不得生效")
	}
	if d.Chat(id) != nil {
		t.Fatal("Enabled=false 时不得主动建连 chatConn")
	}

	// 先断开主机，再开启 Enabled+KeepAlive，不应给 Off 主机建连。
	if err := h.SetConnected(id, false); err != nil {
		t.Fatal(err)
	}
	h.SetPhoneProvider(PhoneProviderConfig{
		Enabled:   true,
		KeepAlive: true,
	})
	if d.Chat(id) != nil {
		t.Fatal("Off 主机不应建立 keepAlive chatConn")
	}
	if h.HostLeases(id).Has(LeasePhoneKeepAlive) {
		t.Fatal("Off 主机不应持有 LeasePhoneKeepAlive")
	}

	// SetConnected(id, true) 后应自动拉起 chatConn。
	if err := h.SetConnected(id, true); err != nil {
		t.Fatal(err)
	}
	if d.Chat(id) == nil || d.Chat(id).Closed() {
		t.Fatal("SetConnected(true) 后应自动拉起 keepAlive chatConn")
	}

	// AddHost 新增主机后也应自动拉起 chatConn。
	added, err := h.AddHost("second-box", "", d.Found("second-box"))
	if err != nil {
		t.Fatal(err)
	}
	if d.Chat(added.ID) == nil || d.Chat(added.ID).Closed() {
		t.Fatal("AddHost 后在 keepAlive 模式下应自动拉起 chatConn")
	}

	// UpdateHost 更换目标后在 keepAlive 模式下应自动重建 chatConn。
	oldLink := d.Chat(added.ID)
	cur, _ := h.Host(added.ID)
	cur.Target = "second-box-renamed"
	if err := h.UpdateHost(cur); err != nil {
		t.Fatal(err)
	}
	newLink := d.Chat(added.ID)
	if newLink == nil || newLink == oldLink || newLink.Closed() {
		t.Fatal("UpdateHost 更换目标后在 keepAlive 模式下应自动重建 chatConn")
	}
}

func TestSetPhoneProviderKeepAliveFlipDoesNotReregister(t *testing.T) {
	f := newChatFixture(t)
	h := f.hub
	h.Start()
	h.OpenSession(hostlink.Session{Backend: f.id, ID: "s-flip", Cwd: "/w"})

	cfg := PhoneProviderConfig{
		Enabled:      true,
		KeepAlive:    false,
		Tools:        []json.RawMessage{json.RawMessage(`{"name":"screen"}`)},
		Instructions: "same instructions",
		Device:       "Phone",
		DeviceID:     "dev-flip",
	}
	h.SetPhoneProvider(cfg)
	link := f.link()
	if link == nil {
		t.Fatal("expected connected chatConn")
	}
	var registers int
	countRegisters := func() int {
		for _, c := range link.Took() {
			if c.Method == "phone.register" {
				registers++
			}
		}
		return registers
	}
	waitUntil(t, 5*time.Second, "initial phone.register sent", func() bool {
		return countRegisters() == 1
	})

	// 仅翻转 KeepAlive（注册字段未变）不应重复发送 phone.register。
	cfg.KeepAlive = true
	h.SetPhoneProvider(cfg)
	time.Sleep(50 * time.Millisecond)
	if got := countRegisters(); got != 1 {
		t.Fatalf("KeepAlive false->true sent %d phone.register calls, want 1", got)
	}

	cfg.KeepAlive = false
	h.SetPhoneProvider(cfg)
	time.Sleep(50 * time.Millisecond)
	if got := countRegisters(); got != 1 {
		t.Fatalf("KeepAlive true->false sent %d phone.register calls, want 1", got)
	}
}
