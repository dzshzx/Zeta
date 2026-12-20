package cfgtest_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/harnesscfg/cfgtest"
)

func TestCoreAPIThroughServe(t *testing.T) {
	ctx := context.Background()
	s := cfgtest.Start(t)
	s.Write(t, ".gemini/antigravity-cli/settings.json", `{"toolPermission":"ask"}`)
	s.Write(t, ".gemini/config/rules/AGENTS.md", "回答用中文\n")
	cl := coreapi.New(s).WithHarness(sessionproto.HarnessAgy)

	if d, err := cl.SetDefaultPermissionMode(ctx, "auto"); err != nil || d.PermissionMode != "auto" {
		t.Errorf("mode: %+v %v", d, err)
	}

	m, err := cl.Memory(ctx, "", "")
	if err != nil || !m.Instructions.Exists {
		t.Fatalf("memory %+v %v", m, err)
	}
	doc, err := cl.ReadMemoryFile(ctx, m.Instructions.Path)
	if err != nil || doc.Content != "回答用中文\n" {
		t.Fatal(doc, err)
	}
	if _, err := cl.WriteMemoryFile(ctx, m.Instructions.Path, "x", "stale", false); !errors.Is(err, coreapi.ErrConflict) {
		t.Errorf("conflict: %v", err)
	}
	if _, err := cl.WriteMemoryFile(ctx, m.Instructions.Path, "新的", doc.SHA, false); err != nil || s.Read(".gemini/config/rules/AGENTS.md") != "新的" {
		t.Errorf("write: %v", err)
	}

	file, err := cl.SaveAgent(ctx, nil, coreapi.SubagentDraft{Name: "rev", Description: "审查", Prompt: "p"})
	if err != nil || file != "rev.md" {
		t.Fatal(file, err)
	}
	agents, err := cl.Agents(ctx)
	if err != nil || len(agents) != 1 || agents[0].Tools != nil {
		t.Errorf("agents %+v %v", agents, err)
	}

	if servers, err := cl.McpServers(ctx, ""); err != nil || len(servers) != 0 {
		t.Errorf("mcp %v %v", servers, err)
	}
	if !slices.Contains(s.Calls(), "config.agents.save") {
		t.Error(s.Calls())
	}
}
