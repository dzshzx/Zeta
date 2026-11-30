package conv

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"
)

// agyInit 扮桥报的一行 system init（带模式和全部放行开关）。
func agyInit(session, mode string, on, locked bool) string {
	b, _ := json.Marshal(map[string]any{"type": "system", "subtype": "init", "session_id": session, "model": "gemini-fake",
		"permissionMode": mode, "allowAll": on, "allowAllLocked": locked})
	return string(b)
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

// allowAllRequests 是发给进程的 set_allow_all 里的各个值，按先后。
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

// 开关只管这个对话：开了以后起桥带 --allow-all，桥闲置收掉、再起（--resume）照样带；关掉时给在跑的桥发 set_allow_all。
// 开关记在托管目录上（新进程关着时不写）。
func TestAgyAllowAllFollowsConversationAcrossRestart(t *testing.T) {
	kept := &keptAllowAll{}
	h := newAgyHarness(t, func(d *Deps) { d.KeepAllowAll = kept.keep })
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

	// 桥闲置被收掉，下一条消息再起：接着原会话，照样开着
	l.events.Exit(Exit{Code: 0})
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
	// 关着时起的新进程不带参数
	l2.events.Exit(Exit{Code: 0})
	h.settle(c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "三"})
	if slices.Contains(h.starts[2].Args, "--allow-all") {
		t.Fatalf("关着时起桥不该带 --allow-all：%v", h.starts[2].Args)
	}
}

// 设置里已是全部放行：没进程时照 Deps.AllowAllLocked，有进程后照桥报的；锁定时关了也显示开着。
func TestAgyAllowAllLocked(t *testing.T) {
	locked := true
	var mu sync.Mutex
	h := newAgyHarness(t, func(d *Deps) {
		d.AllowAllLocked = func() bool { mu.Lock(); defer mu.Unlock(); return locked }
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	wantAllowAllState(t, h, true, true)
	h.call(1, "conv.set_allow_all", map[string]any{"conv": "a", "allow_all": false})
	wantAllowAllState(t, h, true, true)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	mu.Lock()
	locked = false // 桥会话开始时读的为准
	mu.Unlock()
	h.feed(c, l, agyInit("s1", "plan", true, true), resultOK)
	wantAllowAllState(t, h, true, true)
	h.feed(c, l, `{"type":"system","subtype":"status","permissionMode":"plan","allowAll":false,"allowAllLocked":false}`)
	wantAllowAllState(t, h, false, false)
}

// Claude Code 的对话没有这个开关：状态里是 null，开关答出错，完全放行照旧是一种模式。
func TestClaudeHasNoAllowAll(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	if v := h.state(1, "allow_all"); v != nil {
		t.Fatalf("Claude Code 对话的 allow_all 应为 null：%v", v)
	}
	if err := callConvErr(t, h, "conv.set_allow_all", map[string]any{"conv": "a", "allow_all": true}); err != errAllowAllAgyOnly {
		t.Fatalf("Claude Code 对话开关全部放行：%v", err)
	}
	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "bypassPermissions"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	if mode := h.state(1, "mode").(map[string]any); mode["user"] != "bypassPermissions" {
		t.Fatalf("Claude Code 的完全放行应照旧：%v", mode)
	}
	if slices.Contains(h.starts[0].Args, "--allow-all") || len(allowAllRequests(l)) != 0 {
		t.Fatalf("Claude Code 对话不该带全部放行：%v", h.starts[0].Args)
	}
}

// 旧值 bypassPermissions（客户端记着的对话模式、托管目录的 user_mode、后台运行带的模式）拆成 auto 加开着全部放行。
func TestAgyLegacyBypassMode(t *testing.T) {
	t.Run("客户端记着的模式", func(t *testing.T) {
		h := newAgyHarness(t, nil)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy",
			"choices": map[string]any{"mode": "bypassPermissions"}})
		if mode := h.state(1, "mode").(map[string]any); mode["user"] != "auto" {
			t.Fatalf("模式应拆成 auto：%v", mode)
		}
		wantAllowAllState(t, h, true, false)
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
		args := h.starts[0].Args
		if i := slices.Index(args, "--permission-mode"); i < 0 || args[i+1] != "auto" || !slices.Contains(args, "--allow-all") {
			t.Fatalf("起桥参数：%v", args)
		}
	})

	t.Run("托管目录的 user_mode", func(t *testing.T) {
		kept := &keptAllowAll{}
		var mu sync.Mutex
		var modes []string
		var h *harness
		h = newAgyHarness(t, func(d *Deps) {
			d.KeepAllowAll = kept.keep
			d.KeepMode = func(key, mode string) error { mu.Lock(); modes = append(modes, key+"="+mode); mu.Unlock(); return nil }
			d.Attach = func(key string, from int, ev Events) (Link, error) {
				h.mu.Lock()
				defer h.mu.Unlock()
				l := &fakeLink{key: key, events: ev}
				h.links = append(h.links, l)
				return l, nil
			}
		})
		h.m.Adopt([]Hosted{{Key: "k1", Session: "s1", Cwd: "/w", Harness: "agy", Busy: true,
			Mode: "bypassPermissions", UserMode: "bypassPermissions"}})
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w", "harness": "agy"})
		c := h.conv(1, "a")
		h.settle(c)
		mode := h.state(1, "mode").(map[string]any)
		if mode["user"] != "auto" || mode["process"] != "auto" {
			t.Fatalf("接回后的模式：%v", mode)
		}
		wantAllowAllState(t, h, true, false)
		mu.Lock()
		gotModes := slices.Clone(modes)
		mu.Unlock()
		if !slices.Equal(gotModes, []string{"k1=auto"}) || !slices.Equal(kept.get(), []string{"k1=true"}) {
			t.Fatalf("托管目录应改写成新的样子：user_mode %v，allow_all %v", gotModes, kept.get())
		}
		// 用户的下一条：模式和开关都已是这样，不用再切
		l := linkOf(t, h, "k1")
		h.feed(c, l, resultOK)
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "接着"})
		h.settle(c)
		if n := len(l.lines("control_request/set_permission_mode")); n != 0 || len(allowAllRequests(l)) != 0 {
			t.Fatalf("不该再切：set_permission_mode %d 次，set_allow_all %v", n, allowAllRequests(l))
		}
	})

	t.Run("后台运行带的模式", func(t *testing.T) {
		h := newAgyHarness(t, nil)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
		h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "plan"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, agyInit("s1", "plan", false, false), resultOK)
		// 定时任务按旧值跑：这一条切到 auto 加全部放行
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "定时任务", "mode": "bypassPermissions"})
		h.feed(c, l, agyInit("s1", "auto", true, false), resultOK)
		if req, _ := lastRequest(t, l, "set_permission_mode"); req["mode"] != "auto" {
			t.Fatalf("后台运行切的模式：%v", req)
		}
		if got := allowAllRequests(l); !slices.Equal(got, []bool{true}) {
			t.Fatalf("后台运行切的全部放行：%v", got)
		}
		wantAllowAllState(t, h, false, false) // 用户的开关不变
		// 用户自己的下一条切回用户的
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
		h.settle(c)
		if req, _ := lastRequest(t, l, "set_permission_mode"); req["mode"] != "plan" {
			t.Fatalf("切回的模式：%v", req)
		}
		if got := allowAllRequests(l); !slices.Equal(got, []bool{true, false}) {
			t.Fatalf("切回的全部放行：%v", got)
		}
	})
}
