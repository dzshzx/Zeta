package conv

import (
	"slices"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
)

func agyInit(session, mode string, on, locked bool) string {
	return busOutHdr(bridgeproto.Header{Harness: "agy", SessionID: session}, bridgeproto.SessionInitBody{
		SessionID: session,
		Model:     "gemini-fake",
		Mode:      bridgeproto.ModeState{Canonical: mode, Native: bridgeproto.CanonicalModeToACP(mode), AllowAll: on, AllowAllLocked: locked},
	})
}

func allowAllState(t *testing.T, h *harness) map[string]any {
	t.Helper()
	v, _ := h.state(1, "allow_all").(map[string]any)
	if v == nil {
		t.Fatalf("Antigravity 对话的 conv.state 没有 allow_all：%v", h.state(1, "allow_all"))
	}
	return v
}

func wantAllowAllState(t *testing.T, h *harness, on, locked bool) {
	t.Helper()
	if v := allowAllState(t, h); v["on"] != on || v["locked"] != locked {
		t.Fatalf("allow_all = %v，应为 on=%v locked=%v", v, on, locked)
	}
}

func allowAllRequests(l *fakeLink) []bool {
	var out []bool
	for _, m := range l.lines("control_request/set_allow_all") {
		out = append(out, m["request"].(map[string]any)["allow_all"].(bool))
	}
	return out
}

type keptAllowAll struct {
	mu   sync.Mutex
	list []string
}

func (k *keptAllowAll) keep(key string, on bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := key + "=false"
	if on {
		s = key + "=true"
	}
	k.list = append(k.list, s)
	return nil
}

func (k *keptAllowAll) get() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.list)
}

func TestAgyAllowAllFollowsConversationAcrossRestart(t *testing.T) {
	kept := &keptAllowAll{}
	h := newAgyHarness(t, func(d *Deps) {
		d.Host.UpdateMeta = func(key string, patch host.MetaPatch) error {
			if patch.AllowAll != nil {
				return kept.keep(key, *patch.AllowAll)
			}
			return nil
		}
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	wantAllowAllState(t, h, false, false)

	h.call(1, "conv.set_allow_all", map[string]any{"conv": "a", "allow_all": true})
	wantAllowAllState(t, h, true, false)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, agyInit("s1", "default", true, false), resultOK)
	if !slices.Contains(h.starts[0].Args, "--allow-all") {
		t.Fatalf("起桥没带 --allow-all：%v", h.starts[0].Args)
	}
	if got := allowAllRequests(l); len(got) != 0 {
		t.Fatalf("起桥时已带参数，不该再发 set_allow_all：%v", got)
	}

	l.emit(host.Exit{Code: 0})
	h.settle(c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	l2 := h.link(1)
	h.feed(c, l2, agyInit("s1", "default", true, false), resultOK)
	args := h.starts[1].Args
	if !slices.Contains(args, "--allow-all") || !slices.Contains(args, "--resume") {
		t.Fatalf("再起的桥应接着会话并开着全部放行：%v", args)
	}
	wantAllowAllState(t, h, true, false)

	h.call(1, "conv.set_allow_all", map[string]any{"conv": "a", "allow_all": false})
	h.settle(c)
	wantAllowAllState(t, h, false, false)
	if got := allowAllRequests(l2); !slices.Equal(got, []bool{false}) {
		t.Fatalf("关掉时发给桥的：%v", got)
	}
	if got, want := kept.get(), []string{l.key + "=true", l2.key + "=true", l2.key + "=false"}; !slices.Equal(got, want) {
		t.Fatalf("记到托管目录的：%v，应为 %v", got, want)
	}
	l2.emit(host.Exit{Code: 0})
	h.settle(c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "三"})
	if slices.Contains(h.starts[2].Args, "--allow-all") {
		t.Fatalf("关着时起桥不该带 --allow-all：%v", h.starts[2].Args)
	}
}

func TestAgyAllowAllLocked(t *testing.T) {
	locked := true
	var mu sync.Mutex
	h := newAgyHarness(t, func(d *Deps) {
		agyTool(d).AllowAllLocked = func() bool { mu.Lock(); defer mu.Unlock(); return locked }
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	wantAllowAllState(t, h, true, true)
	h.call(1, "conv.set_allow_all", map[string]any{"conv": "a", "allow_all": false})
	wantAllowAllState(t, h, true, true)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	mu.Lock()
	locked = false
	mu.Unlock()
	h.feed(c, l, agyInit("s1", "plan", true, true), resultOK)
	wantAllowAllState(t, h, true, true)
	h.feed(c, l, busOut("agy", bridgeproto.StatusUpdateBody{
		Mode: &bridgeproto.ModeState{Canonical: "plan", Native: "plan", AllowAll: false, AllowAllLocked: false},
	}))
	wantAllowAllState(t, h, false, false)
}

func TestCodexHasNoAllowAll(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "codex"})
	if v := h.state(1, "allow_all"); v != nil {
		t.Fatalf("Codex 对话的 allow_all 应为 null：%v", v)
	}
	if err := callConvErr(t, h, "conv.set_allow_all", map[string]any{"conv": "a", "allow_all": true}); err != errAllowAllAgyOnly {
		t.Fatalf("Codex 对话开关全部放行：%v", err)
	}
	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "full-access"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	if slices.Contains(h.starts[0].Args, "--allow-all") || len(allowAllRequests(l)) != 0 {
		t.Fatalf("Codex 对话不该带全部放行：%v", h.starts[0].Args)
	}
}

func TestAgyBackgroundAllowAll(t *testing.T) {
	t.Run("进程已在跑时切换并恢复", func(t *testing.T) {
		h := newAgyHarness(t, nil)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
		h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "plan"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, agyInit("s1", "plan", false, false), resultOK)

		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "定时任务", "mode": "default", "allow_all": true})
		h.feed(c, l, agyInit("s1", "default", true, false), resultOK)
		if req, _ := lastRequest(t, l, "set_permission_mode"); req["mode"] != "default" {
			t.Fatalf("后台运行切的模式：%v", req)
		}
		if got := allowAllRequests(l); !slices.Equal(got, []bool{true}) {
			t.Fatalf("后台运行切的全部放行：%v", got)
		}
		wantAllowAllState(t, h, false, false)

		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
		h.settle(c)
		if req, _ := lastRequest(t, l, "set_permission_mode"); req["mode"] != "plan" {
			t.Fatalf("切回的模式：%v", req)
		}
		if got := allowAllRequests(l); !slices.Equal(got, []bool{true, false}) {
			t.Fatalf("切回的全部放行：%v", got)
		}
	})

	t.Run("用户开着全部放行时后台关闭并恢复", func(t *testing.T) {
		h := newAgyHarness(t, nil)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
		h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "auto"})
		h.call(1, "conv.set_allow_all", map[string]any{"conv": "a", "allow_all": true})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, agyInit("s1", "auto", true, false), resultOK)

		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "通知触发", "mode": "default"})
		h.feed(c, l, agyInit("s1", "default", false, false), resultOK)
		if got := allowAllRequests(l); !slices.Equal(got, []bool{false}) {
			t.Fatalf("后台运行应临时关闭全部放行：%v", got)
		}
		wantAllowAllState(t, h, true, false)

		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
		h.settle(c)
		if got := allowAllRequests(l); !slices.Equal(got, []bool{false, true}) {
			t.Fatalf("用户下一条应恢复全部放行：%v", got)
		}
	})

	t.Run("冷启动由后台运行起桥", func(t *testing.T) {
		h := newAgyHarness(t, nil)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "定时任务", "mode": "acceptEdits", "allow_all": true})
		c, l := h.conv(1, "a"), h.link(0)
		args := h.starts[0].Args
		if i := slices.Index(args, "--permission-mode"); i < 0 || args[i+1] != "acceptEdits" || !slices.Contains(args, "--allow-all") {
			t.Fatalf("后台冷启动参数：%v", args)
		}
		h.feed(c, l, agyInit("s1", "acceptEdits", true, false), resultOK)
		wantAllowAllState(t, h, false, false)

		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "用户消息"})
		h.settle(c)
		if got := allowAllRequests(l); !slices.Equal(got, []bool{false}) {
			t.Fatalf("用户下一条应切回 false：%v", got)
		}
	})

	t.Run("接回托管进程恢复 allow_all", func(t *testing.T) {
		var h *harness
		h = newAgyHarness(t, func(d *Deps) {
			d.Host.Attach = func(key string, from int) (Link, error) {
				h.mu.Lock()
				defer h.mu.Unlock()
				l := newFakeLink(key)
				h.links = append(h.links, l)
				return l, nil
			}
		})
		h.m.Adopt([]Hosted{{Key: "k1", Session: "s1", Cwd: "/w", Harness: "agy", Busy: true,
			Mode: "plan", UserMode: "plan", AllowAll: true}})
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w", "harness": "agy"})
		c := h.conv(1, "a")
		h.settle(c)
		wantAllowAllState(t, h, true, false)
		l := linkOf(t, h, "k1")
		h.feed(c, l, resultOK)
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "接着"})
		h.settle(c)
		if got := allowAllRequests(l); !slices.Equal(got, []bool{true}) {
			t.Fatalf("接回后用户第一条应照用户的开关发一次：%v", got)
		}
		h.feed(c, l, agyInit("s1", "plan", true, false), resultOK)
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "再来"})
		h.settle(c)
		if got := allowAllRequests(l); !slices.Equal(got, []bool{true}) {
			t.Fatalf("已切过的不该重复切：%v", got)
		}
	})

	t.Run("接回后台运行中的托管进程后用户的下一条切回关", func(t *testing.T) {
		var h *harness
		h = newAgyHarness(t, func(d *Deps) {
			d.Host.Attach = func(key string, from int) (Link, error) {
				h.mu.Lock()
				defer h.mu.Unlock()
				l := newFakeLink(key)
				h.links = append(h.links, l)
				return l, nil
			}
		})
		h.m.Adopt([]Hosted{{Key: "k1", Session: "s1", Cwd: "/w", Harness: "agy", Busy: true,
			Mode: "default", UserMode: "default", AllowAll: false}})
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w", "harness": "agy"})
		c := h.conv(1, "a")
		h.settle(c)
		wantAllowAllState(t, h, false, false)
		l := linkOf(t, h, "k1")
		h.feed(c, l, busOut("agy", bridgeproto.StatusUpdateBody{
			Mode: &bridgeproto.ModeState{Canonical: "default", Native: "default", AllowAll: true, AllowAllLocked: false},
		}), resultOK)
		wantAllowAllState(t, h, false, false)

		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "用户自己的"})
		h.settle(c)
		if got := allowAllRequests(l); !slices.Equal(got, []bool{false}) {
			t.Fatalf("用户的下一条应把进程切回关：%v", got)
		}
		if got := sentKinds(l, "control_request/set_allow_all", "user"); !slices.Equal(got, []string{"control_request/set_allow_all", "user"}) {
			t.Fatalf("发给进程的先后：%v", got)
		}
	})
}

func sentKinds(l *fakeLink, kinds ...string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, b := range l.sent {
		f, body, err := bridgeproto.DecodeLenient(b)
		if err != nil {
			continue
		}
		k := string(f.Kind)
		if k == string(bridgeproto.KindUserPrompt) {
			k = "user"
		}
		if req, ok := body.(bridgeproto.ControlRequestBody); ok {
			k = "control_request/" + string(req.Action)
		}
		if slices.Contains(kinds, k) {
			out = append(out, k)
		}
	}
	return out
}
