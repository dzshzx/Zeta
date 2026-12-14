package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/ui"
)

func withPrepare(f *settingsFixture) func() []string {
	var mu sync.Mutex
	var methods []string
	f.devices.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			mu.Lock()
			methods = append(methods, c.Method)
			mu.Unlock()
			switch c.Method {
			case "conv.open":
				for _, line := range hubtest.Recorded("open", c.Conv()) {
					l.Push(line)
				}
				return nil, nil
			case "conv.prepare":
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","process":true,"models":` + uitest.ReportedModels + `}`)
				return nil, nil
			case "conv.end", "conv.close":
				return nil, nil
			}
			return f.answer(c)
		})
	}
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(methods)
	}
}

func TestDefaultModelUsesTheDevicesModels(t *testing.T) {
	f := newSettingsFixture(t)
	f.ensureServe(t)
	methods := withPrepare(f)
	f.serve.Write(t, ".claude/settings.json", `{"model":"sonnet"}`)
	f.withHosts(t, "box")
	f.tt.Resize(1280, 1600)
	f.click(t, "设置")
	f.clickButton(t, "box", 0)
	f.clickButton(t, "Claude Code", 0)
	f.until(t, "要到清单、读到默认", func() bool { return f.shows("Sonnet 5.5") })
	convCalls := func() []string {
		var out []string
		for _, m := range methods() {
			if m == "conv.open" || m == "conv.prepare" || m == "conv.end" || m == "conv.close" {
				out = append(out, m)
			}
		}
		return out
	}
	if want := []string{"conv.open", "conv.prepare", "conv.end", "conv.close"}; !slices.Equal(convCalls(), want) {
		t.Fatalf("要清单发的：%q，要 %q", convCalls(), want)
	}
	f.notSee(t, "正在读取该设备的模型清单。")

	f.press(t, "默认模型")
	f.see(t, "Claude Code 内置默认", "Opus 5.5", "更多模型")
	f.notSee(t, "Default (recommended)", "Opus 4.6")
	f.click(t, "更多模型")
	f.see(t, "Opus 4.6", "Sonnet 4.6") // 选旧版本、存进去在 claudecfg 的 TestDefaultModelMoreModels
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()

	f.click(t, "常规")
	f.clickButton(t, "box", 0)
	f.clickButton(t, "Claude Code", 0)
	f.until(t, "读到默认", func() bool { return f.shows("Sonnet 5.5") })
	if n := len(convCalls()); n != 4 {
		t.Fatalf("又去要了：%q", convCalls())
	}
}

func TestDefaultModelWhenTheDeviceCannotReport(t *testing.T) {
	f := newSettingsFixture(t)
	f.withHosts(t, "box")
	f.tt.Resize(1280, 1600)
	f.click(t, "设置")
	f.clickButton(t, "box", 0)
	f.clickButton(t, "Claude Code", 0)
	f.until(t, "读到新对话默认、没要到清单", func() bool {
		return f.shows("Claude Code 内置默认") && !f.tt.HasText("正在读取该设备的模型清单。")
	})
	f.press(t, "默认模型")
	f.see(t, "Opus", "Sonnet", "Haiku", "Fable")
	f.notSee(t, "更多模型")
}

func TestDefaultModelUsesActiveRelay(t *testing.T) {
	f := newSettingsFixture(t)
	f.ensureServe(t)
	methods := withPrepare(f)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":[{"id":"custom-a","display_name":"Custom A"},{"id":"custom-b","display_name":"Custom B"}]}`)
	}))
	t.Cleanup(srv.Close)
	f.serve.Write(t, ".claude/settings.json", `{"model":"sonnet"}`)
	f.serve.Write(t, ".local/state/claude-switch/current", "gw\n")
	f.serve.Write(t, ".config/claude-switch/targets/gw.json", fmt.Sprintf(`{"env":{"ANTHROPIC_BASE_URL":%q,"ANTHROPIC_API_KEY":"fixture"},"model":"custom-a"}`, srv.URL))
	f.withHosts(t, "box")
	f.tt.Resize(1280, 1600)
	f.click(t, "设置")
	f.clickButton(t, "box", 0)
	f.clickButton(t, "Claude Code", 0)
	f.until(t, "读到中转列表和默认模型", func() bool { return f.shows("Custom A") })
	f.press(t, "默认模型")
	f.see(t, "Custom B")
	f.notSee(t, "Opus 5.5", "Sonnet", "Claude Code 内置默认")
	f.click(t, "Custom B")
	f.until(t, "中转默认模型已更新", func() bool { return f.shows("Custom B") })
	if slices.Contains(methods(), "conv.prepare") {
		t.Fatal("在用中转时不该启动 Claude Code 探清单")
	}
	f.click(t, "默认思考强度")
	f.see(t, "Custom A", "Custom B")
	f.serve.Write(t, ".local/state/claude-switch/current", "claude\n")
	f.click(t, "常规")
	f.clickButton(t, "box", 0)
	f.clickButton(t, "Claude Code", 0)
	f.until(t, "换回账号后仍用原来的用户级默认", func() bool { return f.shows("Sonnet 5.5") })
}
