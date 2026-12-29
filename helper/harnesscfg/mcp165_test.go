package harnesscfg

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func writeFakeMCPNode(t *testing.T, dir, name, toolName string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`#!/bin/sh
arg="$1"
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialize"'*)
      printf '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"%s","capabilities":{}}}\n'
      ;;
    *'"method":"tools/list"'*)
      printf '{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"%s","description":"%%s"}]}}\n' "$arg"
      ;;
  esac
done
`, mcpProtocol, toolName)
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeAgyMCPConfig(t *testing.T, home, serverName, command string, args []string, binPath string) {
	t.Helper()
	cfg := map[string]any{
		"mcpServers": map[string]any{
			serverName: map[string]any{
				"command": command,
				"args":    args,
				"env": map[string]string{
					"PATH": binPath,
				},
			},
		},
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".gemini", "config", "mcp_config.json"), string(data))
}

func writeCodexMCPConfig(t *testing.T, home, serverName, command, arg, binPath string) {
	t.Helper()
	toml := fmt.Sprintf("[mcp_servers.%s]\ncommand = %q\nargs = [%q]\n\n[mcp_servers.%s.env]\nPATH = %q\n",
		serverName, command, arg, serverName, binPath)
	write(t, filepath.Join(home, ".codex", "config.toml"), toml)
}

func TestAgyStdioMCPBareAgyNodeFallback(t *testing.T) {
	ctx := context.Background()

	t.Run("agy_falls_back_to_node_when_agy_node_missing", func(t *testing.T) {
		home := t.TempDir()
		binDir := t.TempDir()
		writeFakeMCPNode(t, binDir, "node", "from_node")
		writeAgyMCPConfig(t, home, "srv", "agy-node", []string{"arg-one"}, binDir)

		s := mustHarness(New(home), "agy")
		tools, err := s.McpTools(ctx, "user", "srv", home)
		if err != nil {
			t.Fatalf("McpTools fallback failed: %v", err)
		}
		if len(tools) != 1 || tools[0].Name != "from_node" || tools[0].Description != "arg-one" {
			t.Fatalf("tools = %#v, want from_node with arg-one", tools)
		}
	})

	t.Run("agy_prefers_agy_node_when_both_exist", func(t *testing.T) {
		home := t.TempDir()
		binDir := t.TempDir()
		writeFakeMCPNode(t, binDir, "node", "from_node")
		writeFakeMCPNode(t, binDir, "agy-node", "from_agy_node")
		writeAgyMCPConfig(t, home, "srv", "agy-node", []string{"arg-two"}, binDir)

		s := mustHarness(New(home), "agy")
		tools, err := s.McpTools(ctx, "user", "srv", home)
		if err != nil {
			t.Fatalf("McpTools prefer agy-node failed: %v", err)
		}
		if len(tools) != 1 || tools[0].Name != "from_agy_node" || tools[0].Description != "arg-two" {
			t.Fatalf("tools = %#v, want from_agy_node with arg-two", tools)
		}
	})

	t.Run("agy_explicit_path_does_not_fall_back", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			cmd  string
		}{
			{"relative", "./agy-node"},
			{"absolute", "/nonexistent/agy-node"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				home := t.TempDir()
				binDir := t.TempDir()
				writeFakeMCPNode(t, binDir, "node", "from_node")
				writeAgyMCPConfig(t, home, "srv", tc.cmd, []string{"arg-three"}, binDir)

				s := mustHarness(New(home), "agy")
				if tools, err := s.McpTools(ctx, "user", "srv", home); err == nil {
					t.Fatalf("explicit path %q should not fall back to node, got tools=%#v", tc.cmd, tools)
				}
			})
		}
	})

	t.Run("codex_bare_agy_node_does_not_fall_back", func(t *testing.T) {
		home := t.TempDir()
		binDir := t.TempDir()
		writeFakeMCPNode(t, binDir, "node", "from_node")
		writeCodexMCPConfig(t, home, "srv", "agy-node", "arg-four", binDir)

		s := mustHarness(New(home), "codex")
		if tools, err := s.McpTools(ctx, "user", "srv", home); err == nil {
			t.Fatalf("codex harness should not fall back to node, got tools=%#v", tools)
		}
	})
}
