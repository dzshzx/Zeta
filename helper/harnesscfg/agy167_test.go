package harnesscfg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/locales"
)

func TestAgyHooksRejectPathManifestKeys(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	store := New(home)

	userHooks := filepath.Join(agyConfigDir(home), "hooks.json")
	if err := os.MkdirAll(filepath.Dir(userHooks), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestJSON := `{"entries":[{"path":"./shared.json"}],"exclude":["a"],"inherits":true}`
	if err := os.WriteFile(userHooks, []byte(manifestJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := store.ReadHooks(repo); err == nil {
		t.Fatal("ReadHooks should reject hooks.json with top-level entries/exclude/inherits")
	} else if le, ok := errors.AsType[*locales.Error](err); !ok || le.Key != "cfgHookManifestUnsupported" {
		t.Fatalf("ReadHooks error = %v (%T), want cfgHookManifestUnsupported", err, err)
	} else if gotKeys, _ := le.Args["keys"].(string); gotKeys != "entries, exclude, inherits" {
		t.Fatalf("cfgHookManifestUnsupported keys = %q, want %q", gotKeys, "entries, exclude, inherits")
	}

	if _, err := store.SaveHook(repo, HookDraft{
		Name: "valid", Scope: "user", Enabled: true, Event: "Stop", Command: "echo ok",
	}); err == nil {
		t.Fatal("SaveHook should refuse mutating a manifest-shaped hooks.json")
	}
	after, err := os.ReadFile(userHooks)
	if err != nil || string(after) != manifestJSON {
		t.Fatalf("manifest hooks.json should not be overwritten: got=%q err=%v", after, err)
	}

	// 清空后尝试保存保留键名作为 hook 名必须被拒绝。
	if err := os.Remove(userHooks); err != nil {
		t.Fatal(err)
	}
	for _, reserved := range []string{"entries", "exclude", "inherits"} {
		_, err := store.SaveHook(repo, HookDraft{
			Name: reserved, Scope: "user", Enabled: true, Event: "Stop", Command: "echo bad",
		})
		if le, ok := errors.AsType[*locales.Error](err); !ok || le.Key != "cfgHookReservedName" {
			t.Fatalf("SaveHook(%q) error = %v, want cfgHookReservedName", reserved, err)
		}
	}

	// 插件 hooks.json 含顶层路径清单键时跳过整份文件，不影响其他正常插件。
	badPlug := filepath.Join(agyConfigDir(home), "plugins", "bad-manifest", "hooks.json")
	goodPlug := filepath.Join(agyConfigDir(home), "plugins", "good-plug", "hooks.json")
	for p, body := range map[string]string{
		badPlug:  `{"inherits":true,"real-hook":{"enabled":true,"Stop":[{"type":"command","command":"echo skip"}]}}`,
		goodPlug: `{"ok-hook":{"enabled":true,"Stop":[{"type":"command","command":"echo ok"}]}}`,
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	view, err := store.ReadHooks(repo)
	if err != nil {
		t.Fatalf("ReadHooks with bad plugin manifest: %v", err)
	}
	if len(view.Hooks) != 1 || view.Hooks[0].Plugin != "good-plug" || view.Hooks[0].Name != "ok-hook" {
		t.Fatalf("expected only good-plug hook loaded, got %+v", view.Hooks)
	}
}

func TestAgySettingsAndHooksLeadingUTF8BOM(t *testing.T) {
	home := t.TempDir()
	store := New(home)
	const bom = "\xEF\xBB\xBF"

	settingsPath := agyparse.SettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, []byte(bom+`{"agentMode":"plan","toolPermission":"ask","enableTerminalSandbox":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := store.ReadAgySettings(context.Background())
	if err != nil || got.ToolPermission != "ask" || !got.EnableTerminalSandbox {
		t.Fatalf("ReadAgySettings(single BOM) = (%+v, %v)", got, err)
	}
	if d, err := store.Defaults(context.Background()); err != nil || d.PermissionMode != "plan" {
		t.Fatalf("Defaults(single BOM) = (%+v, %v)", d, err)
	}
	if err := agyparse.EnsureReadOnlySettings(home, "zeta-ro"); err != nil {
		t.Fatalf("EnsureReadOnlySettings(single BOM): %v", err)
	}

	// 单 BOM 的 hooks.json 与 BOM-only 文件均应正常读取。
	hooksPath := filepath.Join(agyConfigDir(home), "hooks.json")
	if err := os.MkdirAll(filepath.Dir(hooksPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hooksPath, []byte(bom+`{"bom-hook":{"enabled":true,"Stop":[{"type":"command","command":"echo bom"}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	hv, err := store.ReadHooks("")
	if err != nil || len(hv.Hooks) != 1 || hv.Hooks[0].Name != "bom-hook" {
		t.Fatalf("ReadHooks(single BOM) = (%+v, %v)", hv, err)
	}
	if err := os.WriteFile(hooksPath, []byte(bom), 0o644); err != nil {
		t.Fatal(err)
	}
	if hv, err := store.ReadHooks(""); err != nil || len(hv.Hooks) != 0 {
		t.Fatalf("ReadHooks(BOM-only) = (%+v, %v)", hv, err)
	}

	// 重复前导 BOM 必须拒绝（对齐 agy 1.6.7）。
	if err := os.WriteFile(hooksPath, []byte(bom+bom+`{}`), 0o644); err == nil {
		if _, rerr := store.ReadHooks(""); rerr == nil || !strings.Contains(rerr.Error(), "hooks.json") {
			t.Fatalf("ReadHooks(double BOM) = %v, want invalid settings error", rerr)
		}
	}
	if err := os.WriteFile(settingsPath, []byte(bom+bom+`{}`), 0o600); err == nil {
		if _, rerr := store.ReadAgySettings(context.Background()); rerr == nil {
			t.Fatal("ReadAgySettings(double BOM) should fail")
		}
	}
}
