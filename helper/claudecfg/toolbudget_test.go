package claudecfg

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/phonehub"
)

func startFakeMcpHTTPServer(t *testing.T, toolNames []string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusOK)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"%s","capabilities":{}}}`, req.ID, mcpProtocol)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			hits.Add(1)
			tools := make([]map[string]string, len(toolNames))
			for i, name := range toolNames {
				tools[i] = map[string]string{"name": name, "description": "desc " + name}
			}
			b, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"tools": tools},
			})
			_, _ = w.Write(b)
		default:
			http.Error(w, "unknown", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestMcpToolBudgetCodexFeaturesAndFingerprintCache(t *testing.T) {
	home := t.TempDir()
	coreDir := filepath.Join(home, ".cache", "zeta", "core")
	if err := phonehub.WriteCache(phonehub.CachePath(coreDir), phonehub.ToolCache{
		Tools: []json.RawMessage{
			json.RawMessage(`{"name":"screen"}`),
			json.RawMessage(`{"name":"tap"}`),
			json.RawMessage(`{"name":"release_gui"}`),
			json.RawMessage(`{"name":"shell"}`),
		},
		Instructions: "ok",
	}); err != nil {
		t.Fatal(err)
	}

	httpSrv, hits := startFakeMcpHTTPServer(t, []string{"t1", "t2", "t3", "t4", "t5"})

	codexCfg := fmt.Sprintf(`
[mcp_servers.zeta-phone-use]
command = "/bin/false"
disabled_tools = ["shell"]

[mcp_servers.disabled_srv]
command = "/bin/false"
enabled = false

[mcp_servers.filtered_only]
command = "/bin/false"
enabled_tools = ["a", "b", "c", "overlap"]
disabled_tools = ["overlap"]

[mcp_servers.remote_http]
url = %q
http_headers = { Authorization = "Bearer super-secret-token-value-999" }
disabled_tools = ["t5"]
`, httpSrv.URL)

	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte(codexCfg), 0o600); err != nil {
		t.Fatal(err)
	}

	st := NewWithOptions(home, Options{ZetaName: "zeta", CoreDir: coreDir}).ForHarness("codex")
	ctx := context.Background()

	// 1. Passive read (refresh=false): zero HTTP hits, phone_cache=3 (4-1), disabled=0, filtered_only=3 (enabled_tools), remote_http=unknown.
	b1, err := st.McpToolBudget(ctx, home, false, false)
	if err != nil {
		t.Fatalf("McpToolBudget(refresh=false): %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("passive budget must not probe remote server, got %d hits", hits.Load())
	}
	if b1.Harness != "codex" || b1.Limit != 128 || b1.CautionAt != 96 || b1.WarningAt != 115 || b1.Level != "ok" {
		t.Fatalf("unexpected header: %+v", b1)
	}
	if b1.TotalTools != 6 || b1.UnknownServers != 1 {
		t.Fatalf("TotalTools=%d UnknownServers=%d, want 6 and 1; servers=%+v", b1.TotalTools, b1.UnknownServers, b1.Servers)
	}
	byName := map[string]McpServerBudget{}
	for _, s := range b1.Servers {
		byName[s.Name] = s
	}
	if s := byName["zeta-phone-use"]; !s.Enabled || !s.Known || s.Source != "phone_cache" || s.RawCount != 4 || s.EffectiveCount != 3 {
		t.Fatalf("zeta-phone-use budget = %+v", s)
	}
	if s := byName["disabled_srv"]; s.Enabled || !s.Known || s.Source != "disabled" || s.EffectiveCount != 0 {
		t.Fatalf("disabled_srv budget = %+v", s)
	}
	if s := byName["filtered_only"]; !s.Enabled || !s.Known || s.Source != "enabled_tools" || s.EffectiveCount != 3 {
		t.Fatalf("filtered_only budget = %+v", s)
	}
	if s := byName["remote_http"]; !s.Enabled || s.Known || s.Source != "unknown" {
		t.Fatalf("remote_http budget = %+v", s)
	}

	// 2. Refresh (refresh=true): probes remote_http, writes fingerprint cache (0600) with NO secrets!
	b2, err := st.McpToolBudget(ctx, home, true, false)
	if err != nil {
		t.Fatalf("McpToolBudget(refresh=true): %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 probe hit, got %d", hits.Load())
	}
	if b2.TotalTools != 10 || b2.UnknownServers != 0 {
		t.Fatalf("after probe: TotalTools=%d UnknownServers=%d, want 10 and 0; servers=%+v", b2.TotalTools, b2.UnknownServers, b2.Servers)
	}
	for _, s := range b2.Servers {
		if s.Name == "remote_http" {
			if s.Source != "probe" || s.RawCount != 5 || s.EffectiveCount != 4 || !s.Known {
				t.Fatalf("probed remote_http = %+v", s)
			}
		}
	}

	cacheFile := st.mcpToolCountsCachePath()
	info, err := os.Stat(cacheFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("cache file %s mode=%v err=%v, want 0600", cacheFile, info, err)
	}
	cacheBytes, err := os.ReadFile(cacheFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(cacheBytes), "super-secret-token-value-999") {
		t.Fatalf("fingerprint cache leaked secret value: %s", cacheBytes)
	}

	// 3. Subsequent passive read hits fingerprint cache (zero new HTTP calls).
	b3, err := st.McpToolBudget(ctx, home, false, false)
	if err != nil {
		t.Fatalf("McpToolBudget(cache hit): %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("cache hit should not re-probe, got %d hits", hits.Load())
	}
	if b3.TotalTools != 10 || b3.UnknownServers != 0 {
		t.Fatalf("cache hit budget = %+v", b3)
	}
	for _, s := range b3.Servers {
		if s.Name == "remote_http" && s.Source != "cache" {
			t.Fatalf("expected remote_http source=cache, got %+v", s)
		}
	}

	// 4. Changing remote_http header invalidates fingerprint cache.
	codexCfgChanged := strings.ReplaceAll(codexCfg, "super-secret-token-value-999", "rotated-token-value-111")
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte(codexCfgChanged), 0o600); err != nil {
		t.Fatal(err)
	}
	b4, err := st.McpToolBudget(ctx, home, false, false)
	if err != nil {
		t.Fatalf("McpToolBudget(after change): %v", err)
	}
	if b4.UnknownServers != 1 || b4.TotalTools != 6 {
		t.Fatalf("config change should invalidate fingerprint cache, got %+v", b4)
	}
}

func TestMcpToolBudgetProjectSkipAndShadowing(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "repo")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}

	srvUser, _ := startFakeMcpHTTPServer(t, []string{"u1"})
	srvLocal, _ := startFakeMcpHTTPServer(t, []string{"l1", "l2"})
	srvProj, _ := startFakeMcpHTTPServer(t, []string{"p1", "p2", "p3"})

	claudeJSON := fmt.Sprintf(`{
		"mcpServers": {
			"shared": {"type": "http", "url": %q}
		},
		"projects": {
			%q: {
				"mcpServers": {
					"shared": {"type": "http", "url": %q}
				}
			}
		}
	}`, srvUser.URL, proj, srvLocal.URL)
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(claudeJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	mcpJSON := fmt.Sprintf(`{"mcpServers":{"proj_only":{"type":"http","url":%q}}}`, srvProj.URL)
	if err := os.WriteFile(filepath.Join(proj, ".mcp.json"), []byte(mcpJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	st := NewWithOptions(home, Options{ZetaName: "zeta"}).ForHarness("claude")
	ctx := context.Background()

	// Default includeProject=false skips proj_only AND skips shadowed user/shared (only local/shared counts).
	bDefault, err := st.McpToolBudget(ctx, proj, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if bDefault.Limit != 0 || bDefault.Level != "ok" {
		t.Fatalf("claude limit/level = (%d, %q), want (0, ok)", bDefault.Limit, bDefault.Level)
	}
	if len(bDefault.Servers) != 1 || bDefault.Servers[0].Scope != "local" || bDefault.Servers[0].Name != "shared" || bDefault.TotalTools != 2 {
		t.Fatalf("unexpected default project budget: %+v", bDefault)
	}

	// includeProject=true includes proj_only.
	bWithProj, err := st.McpToolBudget(ctx, proj, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(bWithProj.Servers) != 2 || bWithProj.TotalTools != 5 {
		t.Fatalf("unexpected includeProject budget: %+v", bWithProj)
	}
}

func TestMcpToolBudgetCodexTiers(t *testing.T) {
	tiers := []struct {
		count int
		want  string
	}{
		{95, "ok"},
		{96, "caution"},
		{114, "caution"},
		{115, "warning"},
		{127, "warning"},
		{128, "exceeded"},
		{135, "exceeded"},
	}
	for _, tc := range tiers {
		t.Run(fmt.Sprintf("%d_%s", tc.count, tc.want), func(t *testing.T) {
			home := t.TempDir()
			coreDir := filepath.Join(home, ".cache", "zeta", "core")
			tools := make([]json.RawMessage, tc.count)
			for i := range tc.count {
				tools[i] = json.RawMessage(fmt.Sprintf(`{"name":"tool_%d"}`, i))
			}
			if err := phonehub.WriteCache(phonehub.CachePath(coreDir), phonehub.ToolCache{Tools: tools}); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("[mcp_servers.zeta-phone-use]\ncommand = \"/bin/false\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			st := NewWithOptions(home, Options{ZetaName: "zeta", CoreDir: coreDir}).ForHarness("codex")
			b, err := st.McpToolBudget(context.Background(), home, false, false)
			if err != nil {
				t.Fatal(err)
			}
			if b.TotalTools != tc.count || b.Level != tc.want {
				t.Fatalf("count=%d got (total=%d, level=%q), want (%d, %q)", tc.count, b.TotalTools, b.Level, tc.count, tc.want)
			}
		})
	}
}
