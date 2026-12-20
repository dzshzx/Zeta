package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

// 中转的整条链路：账号页经 SSH 起的真 serve 和核心（临时家目录）为 Codex 添加中转——填名称、地址、
// 密钥（没有协议或鉴权方式可选），「获取模型列表」（核心向本机的假中转要 /v1/models，带着密钥）、点一个模型、保存；再点那一行
// 换过去：核心报在用中转，账号页和设置侧栏都不再有订阅额度；在用的中转编辑页里删不了。密钥是假的。
func TestRelayThroughServe(t *testing.T) {
	const key = "sk-test-e2e-relay-0001"
	var keyed atomic.Bool
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		keyed.Store(true)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "gpt-5-e2e", "display_name": "E2E Model"}}})
	}))
	defer relay.Close()

	f := newCoreFixture(t, 1800)
	if err := os.MkdirAll(filepath.Join(f.server.Home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.click(t, "设置")
	r := f.hub.Remote(f.host.ID)
	const tool = sessionproto.HarnessCodex
	f.app.device = f.host.ID
	f.app.open(pageDevice)
	f.app.openDeviceTool(tool)
	f.app.openAccounts()
	tester.Refresh(f.tt)
	f.until(t, "读到账号", func() bool { _, ok := r.AccountsFor(tool).State(); return ok || r.AccountsFor(tool).Problem() != "" })
	f.until(t, "账号页", func() bool { return f.shows("添加中转") && !r.QuotaFor(tool).Refreshing() })

	f.click(t, "添加中转")
	f.until(t, "编辑页", func() bool { return f.shows("获取模型列表") })
	f.tt.Type("e2e")
	f.press(t, "地址")
	f.tt.Type(relay.URL)
	f.press(t, "密钥")
	f.tt.Type(key)
	f.tt.Frame()
	f.notSee(t, key) // 遮着
	if f.shows("协议") {
		t.Fatal("不该再有协议选择")
	}
	f.click(t, "获取模型列表")
	f.until(t, "拉到模型", func() bool { return f.shows("E2E Model") || f.showsPrefix("没取到模型列表") })
	if !keyed.Load() {
		t.Fatalf("没带密钥拉到模型：%q", f.tt.Texts())
	}
	f.click(t, "E2E Model")
	f.click(t, "保存")
	f.until(t, "保存好", func() bool { return f.shows("e2e") && f.shows("添加中转") && r.AccountsFor(tool).Working() == "" })
	if p := r.AccountsFor(tool).Problem(); p != "" {
		t.Fatalf("没保存成：%s", p)
	}
	f.see(t, relay.URL+" · 默认模型 gpt-5-e2e")
	stateDir := filepath.Join(f.server.Home, ".local", "state", "zeta-codex-accounts")
	if _, err := os.Stat(stateDir); err != nil {
		t.Fatalf("没写 Codex 账号状态目录：%v", err)
	}

	f.click(t, "e2e")
	f.until(t, "问换不换", func() bool { return f.shows("切换到中转 e2e？") })
	f.clickButton(t, "切换", 0)
	f.until(t, "换好", func() bool {
		st, ok := r.AccountsFor(tool).State()
		return ok && r.AccountsFor(tool).Working() == "" && st.CurrentRelay() != nil && !r.QuotaFor(tool).Refreshing()
	})
	if p := r.AccountsFor(tool).Problem(); p != "" {
		t.Fatalf("没换成：%s", p)
	}
	r.QuotaFor(tool).Refresh(true) // 核心的 quota.get 报在用中转
	f.until(t, "读完额度", func() bool { return !r.QuotaFor(tool).Refreshing() })
	if r.QuotaFor(tool).Relay() != "e2e" || r.QuotaFor(tool).Shown() {
		t.Fatalf("在用中转：relay %q，显示额度 %v", r.QuotaFor(tool).Relay(), r.QuotaFor(tool).Shown())
	}
	f.see(t, "当前")
	if f.shows("订阅额度") || f.shows("刷新") {
		t.Fatalf("在用中转还显示额度：%q", f.tt.Texts())
	}

	f.clickButton(t, "编辑", 0)
	f.until(t, "编辑页", func() bool { return f.shows("获取模型列表") })
	f.see(t, "当前正在使用该中转：修改仅对新启动的对话进程生效。如需删除，请先切换至其他账号或中转。")
	if a, ok := f.tt.AccessByRole(ui.RoleButton, "删除"); ok && !a.Disabled {
		t.Fatal("在用的中转不该能删")
	}
}
