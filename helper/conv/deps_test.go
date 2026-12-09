package conv

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 编译期守卫：*host.Link 直接满足 conv.Link，不再需要 hostlink 包装层与逐进程 pump goroutine。
var _ Link = (*host.Link)(nil)

// 依赖方向守卫：helper/conv（含测试）不得反向导入任何具体引擎存储包（agystore、codexstore）。
func TestConvDoesNotImportEngineStores(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	forbidden := []string{
		"github.com/dzshzx/Zeta/helper/agystore",
		"github.com/dzshzx/Zeta/helper/codexstore",
	}
	checked := 0
	for _, de := range entries {
		name := de.Name()
		if de.IsDir() || filepath.Ext(name) != ".go" {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("解析 %s 失败：%v", name, err)
		}
		checked++
		for _, imp := range f.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			for _, bad := range forbidden {
				if path == bad || strings.HasPrefix(path, bad+"/") {
					t.Errorf("%s 禁止导入具体引擎存储包 %s", name, path)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("未扫描到任何 Go 文件")
	}
}

// 模拟 host.immediateExitLink（带缓冲已写入 Exit 并立即关闭的通道）：
// Conversation.loop 直接消费 host.Event，无需额外 goroutine，也能正确回退 blocked 并撤回未送达消息。
func TestDirectHostEventImmediateExitAndClosedChannelSafety(t *testing.T) {
	t.Run("immediate_held_elsewhere", func(t *testing.T) {
		h := newHarness(t)
		h.m.deps.Host.Start = func(o host.StartOptions) (Link, error) {
			l := &fakeLink{
				key:    o.Key,
				events: make(chan host.Event, 1),
				done:   make(chan struct{}),
			}
			l.events <- host.Exit{Code: 0, Reason: host.ReasonHeldElsewhere}
			close(l.events)
			return l, nil
		}
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "未送达"})
		c := h.conv(1, "a")
		waitFor(t, "immediate Exit 置为 blocked 且消息回退", func() bool {
			h.settle(c)
			rec, _ := h.state(1, "recalled").(map[string]any)
			return h.state(1, "blocked") == true && h.state(1, "process") == false && rec != nil && rec["text"] == "未送达"
		})
	})

	t.Run("closed_events_channel_without_exit_does_not_spin", func(t *testing.T) {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "你好"})
		c, l := h.conv(1, "a"), h.link(0)
		close(l.events)
		// 通道关闭后 loop 应自动摘除已关闭的通道并继续正常响应 Call，不忙等也不死锁。
		done := make(chan struct{})
		go func() {
			_, _ = c.Call(func() (any, error) { return c.proc != nil && c.proc.events == nil, nil })
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("events 通道关闭后 loop 未及时响应")
		}
	})
}

// 验证 swarmObserver 可通过窄接缝 swarmHost 独立工作，不依赖 Conversation 内部字段。
func TestSwarmObserverStandalone(t *testing.T) {
	const sid = "12345678-1234-1234-1234-1234567890ab"
	const memberID = "87654321-4321-4321-4321-ba0987654321"
	snap := &sessionproto.SwarmSnapshot{
		SessionID:    sid,
		Title:        "Standalone",
		WorkingCount: 1,
		Members: []sessionproto.SwarmMemberDetail{
			{Name: "alpha", Role: "worker", Status: "working", ConversationID: memberID},
		},
	}
	var changed int
	obs := newSwarmObserver(swarmHost{
		do:      func(f func()) { f() },
		bgAdd:   func(int) {},
		bgDone:  func() {},
		session: func() string { return sid },
		reader: func() func(string) *sessionproto.SwarmSnapshot {
			return func(string) *sessionproto.SwarmSnapshot { return snap }
		},
		context:   func() (bool, bool, bool, int) { return true, false, false, 1 },
		onChanged: func() { changed++ },
	})
	defer obs.stopPoll()

	obs.refresh()
	if changed != 1 || obs.workingCount() != 1 {
		t.Fatalf("refresh 后状态不对：changed=%d working=%d", changed, obs.workingCount())
	}
	if _, m, ok := obs.lookupMember(memberID); !ok || m.Name != "alpha" {
		t.Fatalf("lookupMember 失败：ok=%v m=%+v", ok, m)
	}
	if _, _, ok := obs.lookupMember("not-a-session-id"); ok {
		t.Fatal("非法会话号不应命中 lookupMember")
	}
}
