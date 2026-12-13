package hub

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

const newerCore = `{"harnesses":[
	{"name":"claude","names":{"title":"Claude Code","glow":"x"},"caps":{"auto_title":true,"teleport":true},"later":[1]},
	{"name":"nova","names":{"title":"Nova"},"caps":{"auto_compact":true}}]}`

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

func TestHarnessesFromCore(t *testing.T) {
	f := newChatFixture(t)
	if got := f.hub.Harnesses("没有这台"); !reflect.DeepEqual(got, BuiltinHarnesses()) {
		t.Fatalf("没连上的设备：%+v", got)
	}
	if len(BuiltinHarnesses()) != len(harnessdef.All) || !reflect.DeepEqual(BuiltinHarnesses(), harnessdef.Infos()) {
		t.Fatalf("中枢自带的应和核心编进去的一样：%+v", BuiltinHarnesses())
	}

	f.hub.Remote(f.id)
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
