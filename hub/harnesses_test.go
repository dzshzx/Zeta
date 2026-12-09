package hub

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// newerCore 是比中枢新的核心下发的描述：默认工具没有自动压缩，多了一个中枢不认识的工具和不认识的字段，没有 agy。
const newerCore = `{"harnesses":[
	{"name":"claude","names":{"title":"Claude Code","glow":"x"},"caps":{"auto_title":true,"teleport":true},"later":[1]},
	{"name":"nova","names":{"title":"Nova"},"caps":{"auto_compact":true}}]}`

// reconnect 让设备的对话连接断开再连上：连上时问核心要描述、订阅额度。返回那条假连接。
func (f *chatFixture) reconnect(answer func() (json.RawMessage, error)) *hubtest.ChatLink {
	f.t.Helper()
	if f.hub.Remote(f.id) == nil {
		f.t.Fatal("设备没连上")
	}
	l := f.link()
	l.SetHarnesses(answer)
	l.Drop("断了")
	l.Connect()
	return l
}

// 没连上过时是中枢编进去的那份；连上后是那台核心下发的（不认识的字段丢掉，中枢不认识的工具去掉）；
// 没答成时留着上次的。额度每次连上都照编进去的那份订阅，不看核心下发的。
func TestHarnessesFromCore(t *testing.T) {
	f := newChatFixture(t)
	if got := f.hub.Harnesses("没有这台"); !reflect.DeepEqual(got, BuiltinHarnesses()) {
		t.Fatalf("没连上的设备：%+v", got)
	}
	if len(BuiltinHarnesses()) != len(harnessdef.All) || !slices.IsSortedFunc(BuiltinHarnesses(), compareTitle) {
		t.Fatalf("中枢自带的应齐全且按界面名排好：%+v", BuiltinHarnesses())
	}

	f.hub.Remote(f.id) // 连上
	start := len(f.link().QuotaWatches())
	l := f.reconnect(func() (json.RawMessage, error) { return json.RawMessage(newerCore), nil })
	got := f.hub.Harnesses(f.id)
	if len(got) != 1 || got[0].Name != "claude" || !got[0].Caps.AutoTitle || got[0].Caps.AutoCompact {
		t.Fatalf("核心下发的：%+v", got)
	}
	if nova := f.hub.Harness(f.id, "nova"); nova.Name != "" {
		t.Errorf("中枢不认识的工具应去掉：%+v", nova)
	}
	if agy := f.hub.Harness(f.id, "agy"); agy.Name != "" || agy.Caps.Sandbox {
		t.Errorf("核心没下发的工具应是零值：%+v", agy)
	}
	// 照编进去的订阅：agy、claude（默认工具不写名字）、codex 各一次；nova 不认识，不订阅（交给 WithHarness 会被当成默认工具再订阅一次）
	if watches := l.QuotaWatches()[start:]; len(watches) != 3 || watches[0].Str("harness") != "agy" || watches[1].Str("harness") != "" || watches[2].Str("harness") != "codex" {
		t.Fatalf("额度订阅：%+v", watches)
	}

	before := len(l.QuotaWatches())
	f.reconnect(func() (json.RawMessage, error) { return nil, errors.New("没有这个方法") })
	if got := f.hub.Harnesses(f.id); len(got) != 1 || got[0].Caps.AutoCompact {
		t.Fatalf("没答成时留着上次的：%+v", got)
	}
	if n := len(l.QuotaWatches()) - before; n != len(harnessdef.All) {
		t.Errorf("没答成时订阅了 %d 种工具的额度", n)
	}
}

// 核心按自己的先后下发（默认工具在最前），中枢存的时候按界面名排好，各端照着画。
func TestHarnessesSortedByTitle(t *testing.T) {
	f := newChatFixture(t)
	f.hub.Remote(f.id)
	f.reconnect(func() (json.RawMessage, error) {
		return json.RawMessage(`{"harnesses":[
			{"name":"claude","names":{"title":"Claude Code"}},
			{"name":"codex","names":{"title":"Codex"}},
			{"name":"agy","names":{"title":"Antigravity"}}]}`), nil
	})
	var names []string
	for _, h := range f.hub.Harnesses(f.id) {
		names = append(names, h.Name)
	}
	if want := []string{"agy", "claude", "codex"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("先后 = %v，想要 %v", names, want)
	}
}

// 起进程时自动压缩的环境变量照那台核心下发的描述：没有自动压缩的工具不带。
func TestOptionsFollowHarnessCaps(t *testing.T) {
	f := newChatFixture(t)
	dev := claudecfg.DeviceSettings(f.hub.Settings().Store(), f.id)
	if err := dev.SetCompactPercent(70); err != nil {
		t.Fatal(err)
	}
	if o := f.hub.options(f.id, ""); o.CompactPercent != 70 || o.Env["CLAUDE_AUTOCOMPACT_PCT_OVERRIDE"] != "70" {
		t.Fatalf("自带的描述里 Claude Code 有自动压缩：%+v", o)
	}
	if o := f.hub.options(f.id, "agy"); o.CompactPercent != 0 || o.Env != nil {
		t.Fatalf("Antigravity 没有自动压缩：%+v", o)
	}
	f.reconnect(func() (json.RawMessage, error) { return json.RawMessage(newerCore), nil })
	if o := f.hub.options(f.id, ""); o.CompactPercent != 0 || o.Env != nil {
		t.Fatalf("核心说默认工具没有自动压缩：%+v", o)
	}
}
