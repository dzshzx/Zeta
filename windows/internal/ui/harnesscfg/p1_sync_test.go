package harnesscfg

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type stubP1Core struct {
	mu           sync.Mutex
	phoneStatus  coreapi.PhoneMcpStatus
	installCalls int
	removeCalls  int
	budget       coreapi.McpToolBudget
	budgetAfter  coreapi.McpToolBudget
	budgetCalls  []bool
}

func (s *stubP1Core) Call(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch method {
	case "system.settings":
		return json.RawMessage(`{"default_harness":"codex","auto_title":true,"idle_minutes":10}`), nil
	case "config.defaults.read":
		return json.RawMessage(`{"model":"o3","efforts":[]}`), nil
	case "system.cli":
		return json.RawMessage(`{"installed":true,"version":"0.1.0"}`), nil
	case "config.peer_mcp.status":
		return json.RawMessage(`{"command":"/bin/zeta-peers","binaryReady":true,"harnesses":[]}`), nil
	case "config.phone_mcp.status":
		b, _ := json.Marshal(s.phoneStatus)
		return b, nil
	case "config.phone_mcp.install":
		s.installCalls++
		for i := range s.phoneStatus.Harnesses {
			s.phoneStatus.Harnesses[i].Configured = true
			s.phoneStatus.Harnesses[i].UpToDate = true
		}
		s.phoneStatus.BinaryReady = true
		b, _ := json.Marshal(s.phoneStatus)
		return b, nil
	case "config.phone_mcp.uninstall":
		s.removeCalls++
		for i := range s.phoneStatus.Harnesses {
			s.phoneStatus.Harnesses[i].Configured = false
		}
		b, _ := json.Marshal(s.phoneStatus)
		return b, nil
	case "config.mcp.list":
		return json.RawMessage(`[{"name":"zeta-phone-use","scope":"user","type":"stdio","command":"/bin/zeta-phone-use","args":[]}]`), nil
	case "config.mcp.status":
		return json.RawMessage(`{"servers":{"user/zeta-phone-use":{"state":"connected"}}}`), nil
	case "config.mcp.tool_budget":
		refresh, _ := params["refresh"].(bool)
		s.budgetCalls = append(s.budgetCalls, refresh)
		cur := s.budget
		if refresh && s.budgetAfter.Limit > 0 {
			cur = s.budgetAfter
		}
		b, _ := json.Marshal(cur)
		return b, nil
	default:
		return json.RawMessage(`{}`), nil
	}
}

func TestHostPhoneMcpRowRenderUpdateAndToggle(t *testing.T) {
	stub := &stubP1Core{
		phoneStatus: coreapi.PhoneMcpStatus{
			Command:     "/home/me/.cache/zeta/bin/zeta-phone-use",
			BinaryReady: true,
			CachedTools: 14,
			Harnesses: []coreapi.PhoneMcpHarnessStatus{
				{Harness: sessionproto.HarnessAgy, CLIInstalled: true, Configured: true, UpToDate: false},
				{Harness: sessionproto.HarnessCodex, CLIInstalled: true, Configured: false, UpToDate: false},
			},
		},
	}
	var tt *ui.Tester
	run := func(fn func()) { fn() }
	post := func(fn func()) {
		fn()
		if tt != nil {
			tester.Post(tt, func() {})
		}
	}
	host := NewHost(coreapi.New(stub), run, post)
	host.Load()
	tt = tester.New(t, func() {
		ui.Column().Style(style.Padding(24), style.Gap(20)).Children(func() {
			host.Group("", "")
			host.Dialogs()
		})
	}, 960, 800)
	tt.Frame()

	press := func(name string) {
		t.Helper()
		tester.Refresh(tt)
		for _, a := range tt.AccessAll() {
			if a.Name == name && a.Role != ui.RoleText {
				tt.ClickAt(a.Bounds.Center())
				tt.Frame()
				return
			}
		}
		t.Fatalf("missing control %q; texts=%q", name, tt.Texts())
	}
	see := func(texts ...string) {
		t.Helper()
		tester.Refresh(tt)
		for _, text := range texts {
			if !tt.HasText(text) {
				t.Fatalf("missing text %q; texts=%q", text, tt.Texts())
			}
		}
	}

	// Renders title, installed count + needs update + cached tools count, and Update button.
	wantSummary := locales.HarnesscfgPhoneMcpCachedTools(locales.HarnesscfgPhoneMcpInstalledNeedsUpdate(1, 2), 14)
	see(locales.HarnesscfgPhoneMcp(), wantSummary, locales.HarnesscfgCliUpdate())

	// Clicking Update triggers InstallPhoneMcp and refreshes summary to 2/2 up to date.
	press(locales.HarnesscfgCliUpdate())
	wantUpdated := locales.HarnesscfgPhoneMcpCachedTools(locales.HarnesscfgPhoneMcpInstalled(2, 2), 14)
	see(wantUpdated)
	if stub.installCalls != 1 {
		t.Fatalf("installCalls = %d, want 1", stub.installCalls)
	}

	// Toggling the phone-mcp switch off calls UninstallPhoneMcp.
	press(locales.HarnesscfgPhoneMcp())
	wantOff := locales.HarnesscfgPhoneMcpCachedTools(locales.HarnesscfgPhoneMcpNotInstalled(), 14)
	see(wantOff)
	if stub.removeCalls != 1 {
		t.Fatalf("removeCalls = %d, want 1", stub.removeCalls)
	}
}

func TestMcpPageCodexToolBudgetWarningCardAndRefresh(t *testing.T) {
	stub := &stubP1Core{
		budget: coreapi.McpToolBudget{
			Harness:        sessionproto.HarnessCodex,
			Limit:          128,
			CautionAt:      96,
			WarningAt:      115,
			TotalTools:     118,
			UnknownServers: 2,
			Level:          "warning",
		},
		budgetAfter: coreapi.McpToolBudget{
			Harness:        sessionproto.HarnessCodex,
			Limit:          128,
			CautionAt:      96,
			WarningAt:      115,
			TotalTools:     130,
			UnknownServers: 0,
			Level:          "exceeded",
		},
	}
	f := newMemFixture(t, Options{Core: coreapi.New(stub), Harness: sessionproto.HarnessCodex, Cwd: "/work"})
	f.page.push(viewMcp)
	f.page.openMcp()
	f.refresh()

	f.see(
		locales.HarnesscfgMcpBudgetTitle(),
		locales.HarnesscfgMcpBudgetCount(118, 128),
		locales.HarnesscfgMcpBudgetLevelWarning(),
		locales.HarnesscfgMcpBudgetUnknown(2),
		locales.HarnesscfgMcpBudgetRefresh(),
	)

	// Clicking refresh invokes config.mcp.tool_budget with refresh=true and updates card to exceeded.
	f.press(locales.HarnesscfgMcpBudgetRefresh())
	f.see(
		locales.HarnesscfgMcpBudgetCount(130, 128),
		locales.HarnesscfgMcpBudgetLevelExceeded(),
	)
	if len(stub.budgetCalls) != 2 || stub.budgetCalls[0] != false || stub.budgetCalls[1] != true {
		t.Fatalf("budgetCalls = %v, want [false true]", stub.budgetCalls)
	}

	// Harness without a tool cap (core returns Limit=0) does NOT show the Codex budget card.
	agyStub := &stubP1Core{
		budget: coreapi.McpToolBudget{
			Harness: sessionproto.HarnessAgy,
			Limit:   0,
			Level:   "ok",
		},
	}
	fAgy := newMemFixture(t, Options{Core: coreapi.New(agyStub), Harness: sessionproto.HarnessAgy, Cwd: "/work"})
	fAgy.page.push(viewMcp)
	fAgy.page.openMcp()
	fAgy.refresh()
	if fAgy.tt.HasText(locales.HarnesscfgMcpBudgetTitle()) {
		t.Fatal("agy MCP page should not show Codex tool budget card when Limit=0")
	}
}
