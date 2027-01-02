package configrpc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnesscfg"
	"github.com/dzshzx/Zeta/helper/internal/phonehub"
)

func TestConfigRPCMcpToolBudget(t *testing.T) {
	home := t.TempDir()
	coreDir := filepath.Join(home, ".cache", "zeta", "core")
	if err := phonehub.WriteCache(phonehub.CachePath(coreDir), phonehub.ToolCache{
		Tools: []json.RawMessage{
			json.RawMessage(`{"name":"screen"}`),
			json.RawMessage(`{"name":"tap"}`),
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("[mcp_servers.zeta-phone-use]\ncommand = \"/bin/false\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	store := harnesscfg.NewWithOptions(home, harnesscfg.Options{ZetaName: "zeta", CoreDir: coreDir})
	rawParams, _ := json.Marshal(map[string]any{
		"harness":        "codex",
		"cwd":            home,
		"refresh":        false,
		"includeProject": false,
	})
	res, err := (Handler{Store: store}).RequestContext(context.Background(), nil, core.Request{Method: "config.mcp.tool_budget", Raw: rawParams})
	if err != nil {
		t.Fatalf("config.mcp.tool_budget: %v", err)
	}
	budget, ok := res.(harnesscfg.McpToolBudget)
	if !ok {
		t.Fatalf("unexpected result type %T", res)
	}
	if budget.Harness != "codex" || budget.Limit != 128 || budget.TotalTools != 2 || budget.Level != "ok" {
		t.Fatalf("unexpected budget: %+v", budget)
	}
}
