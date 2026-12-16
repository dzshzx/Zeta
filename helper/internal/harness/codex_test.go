package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCodexAutoApprovesFollowsConfig(t *testing.T) {
	home := t.TempDir()
	cfg := filepath.Join(home, ".codex", "config.toml")
	if err := os.Mkdir(filepath.Dir(cfg), 0700); err != nil {
		t.Fatal(err)
	}
	auto := For("codex").Conversation(&Env{Home: home}, func() {}).AutoApproves
	if !auto("config") {
		t.Fatal("没有配置时是完全访问，应算自动放行")
	}
	if err := os.WriteFile(cfg, []byte("approval_policy = 'on-request'\nsandbox_mode = 'workspace-write'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[string]bool{
		"config":                          false,
		"approvals_reviewer=auto_review":  true,
		"sandbox_mode=danger-full-access": true,
		"sandbox_mode=read-only":          false,
	} {
		if auto(mode) != want {
			t.Errorf("AutoApproves(%q) = %v", mode, !want)
		}
	}
}

func TestCodexModeCapabilitiesBeforeFirstTurn(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".codex")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := `{"models":[{"slug":"astra","visibility":"list","display_name":"Astra","default_reasoning_level":"medium","supported_reasoning_levels":[{"effort":"medium"},{"effort":"ultra"},{"effort":"persistent"}],"service_tiers":[{"id":"priority"}]}]}`
	if err := os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	h := For("codex").Conversation(&Env{Home: home}, func() {})
	var list []struct {
		Value, DefaultEffort              string
		SupportedEffortLevels, SpeedTiers []string
	}
	if err := json.Unmarshal(h.CachedModels(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Value != "astra" || list[0].DefaultEffort != "medium" || !slices.Equal(list[0].SupportedEffortLevels, []string{"medium", "ultra", "persistent"}) || !slices.Equal(list[0].SpeedTiers, []string{"priority"}) {
		t.Fatal(list)
	}
}
