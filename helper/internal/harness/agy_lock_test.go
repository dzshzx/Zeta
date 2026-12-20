package harness

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/harnesscfg"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

func mustCfgHarness(t *testing.T, s *harnesscfg.Store, name string) *harnesscfg.Store {
	t.Helper()
	sub, err := s.ForHarness(name)
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func TestAgyRelayOpsProvidesWithModelLockAndNoNestingDeadlock(t *testing.T) {
	home := t.TempDir()
	ops := Of(harnessdef.Agy).RelayOps(home)
	if ops.WithModelLock == nil {
		t.Fatal("agyHarness.RelayOps 必须提供 WithModelLock")
	}

	// 同 goroutine 持有 WithModelLock 时调用 ensureAgySessionStartHook 与 UpdateAgySettings 不得死锁。
	cfgStore := mustCfgHarness(t, harnesscfg.NewWithOptions(home, harnesscfg.Options{
		Relay: func(h harnessdef.Harness, targetHome string) harnesscfg.RelayOps {
			return Of(h).RelayOps(targetHome)
		},
	}), "agy")

	sandbox := true
	if err := ops.WithModelLock(func() error {
		if err := ensureAgySessionStartHook(home); err != nil {
			return err
		}
		_, err := cfgStore.UpdateAgySettings(context.Background(), harnesscfg.AgySettingsPatch{
			EnableTerminalSandbox: &sandbox,
		})
		return err
	}); err != nil {
		t.Fatalf("WithModelLock 内更新 settings.json 失败：%v", err)
	}

	// WithModelLock 确实阻塞同家的并发 SetDefaultModel 直到锁释放。
	entered := make(chan struct{})
	release := make(chan struct{})
	lockDone := make(chan error, 1)
	go func() {
		lockDone <- ops.WithModelLock(func() error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered

	setDone := make(chan error, 1)
	go func() {
		_, err := cfgStore.SetDefaultModel(context.Background(), "gemini-4-neon")
		setDone <- err
	}()

	select {
	case err := <-setDone:
		t.Fatalf("WithModelLock 持有期间 SetDefaultModel 不应提前完成：%v", err)
	case <-time.After(40 * time.Millisecond):
	}

	close(release)
	if err := <-lockDone; err != nil {
		t.Fatalf("WithModelLock: %v", err)
	}
	if err := <-setDone; err != nil {
		t.Fatalf("SetDefaultModel: %v", err)
	}
}

func TestAgyModelLockSerializesRelaySwitchAndSetDefaultModel(t *testing.T) {
	for range 8 {
		home := t.TempDir()
		ctx := context.Background()

		tokenPath := filepath.Join(agy.AgyDir(home), "antigravity-oauth-token")
		if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tokenPath, []byte(`{"id_token_email":"u@example.com","access_token":"tok"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		host := agy.NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
		host.Wait = 50 * time.Millisecond
		if _, err := host.Save(ctx); err != nil {
			t.Fatalf("Save: %v", err)
		}
		if err := host.SaveRelay(ctx, accounts.RelayInput{
			Name:    "r1",
			BaseURL: "https://relay.example.com",
			Key:     "test-relay-key",
			Model:   "relay-model",
			Create:  true,
		}); err != nil {
			t.Fatalf("SaveRelay: %v", err)
		}

		wiredStore := mustCfgHarness(t, harnesscfg.NewWithOptions(home, harnesscfg.Options{
			Relay: func(h harnessdef.Harness, targetHome string) harnesscfg.RelayOps {
				return Of(h).RelayOps(targetHome)
			},
		}), "agy")

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			if err := host.Switch(ctx, "r1"); err != nil {
				t.Errorf("Switch r1: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			<-start
			_, err := wiredStore.SetDefaultModel(ctx, "local-model")
			if err != nil && !errors.Is(err, harnesscfg.ErrConflict) {
				t.Errorf("SetDefaultModel: %v", err)
			}
		}()
		close(start)
		wg.Wait()

		d, err := wiredStore.Defaults(ctx)
		if err != nil {
			t.Fatalf("Defaults: %v", err)
		}
		raw, err := os.ReadFile(agystore.SettingsPath(agy.AgyDir(home)))
		if err != nil {
			t.Fatal(err)
		}
		var file map[string]any
		if err := json.Unmarshal(raw, &file); err != nil {
			t.Fatal(err)
		}
		if file["modelProvider"] != "gemini" || file["model"] != d.Model {
			t.Fatalf("切换中转与设默认模型并发后状态不一致：defaults=%+v file=%v", d, file)
		}
	}
}

func TestAgySettingsConcurrentWritesAcrossAccountsClaudecfgAndHooks(t *testing.T) {
	home := t.TempDir()
	ctx := context.Background()

	// 准备已登录的 agy 账号、初始 settings.json（含其他 hook 和未知键）以及一个中转。
	tokenPath := filepath.Join(agy.AgyDir(home), "antigravity-oauth-token")
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, []byte(`{"id_token_email":"u@example.com","access_token":"tok"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	host := agy.NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	host.Wait = 50 * time.Millisecond
	if _, err := host.Save(ctx); err != nil {
		t.Fatalf("Save account: %v", err)
	}
	if err := host.SaveRelay(ctx, accounts.RelayInput{
		Name:    "r1",
		BaseURL: "https://relay.example.com",
		Key:     "test-relay-key",
		Model:   "gemini-2.5-pro",
		Create:  true,
	}); err != nil {
		t.Fatalf("SaveRelay: %v", err)
	}

	settingsPath := agystore.SettingsPath(agy.AgyDir(home))
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := `{
  "keepKey": "keep-val",
  "hooks": {
    "PreToolUse": [{"hooks": [{"type": "command", "command": "guard"}]}]
  }
}
`
	if err := os.WriteFile(settingsPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	wiredStore := mustCfgHarness(t, harnesscfg.NewWithOptions(home, harnesscfg.Options{
		Relay: func(h harnessdef.Harness, targetHome string) harnesscfg.RelayOps {
			return Of(h).RelayOps(targetHome)
		},
	}), "agy")
	bareStore := mustCfgHarness(t, harnesscfg.New(home), "agy")

	start := make(chan struct{})
	var wg sync.WaitGroup
	run := func(name string, fn func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if err := fn(); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}()
	}

	run("accounts_switch_relay", func() error {
		return host.Switch(ctx, "r1")
	})
	run("wired_set_permission_mode", func() error {
		_, err := wiredStore.SetDefaultPermissionMode(ctx, "acceptEdits")
		return err
	})
	run("bare_set_tool_permission", func() error {
		_, err := bareStore.SetDefaultToolPermission(ctx, harnessdef.AgyToolProceedInSandbox)
		return err
	})
	run("wired_update_agy_settings", func() error {
		sandbox := true
		ws := []string{"/w/alpha", "/w/beta"}
		_, err := wiredStore.UpdateAgySettings(ctx, harnesscfg.AgySettingsPatch{
			EnableTerminalSandbox: &sandbox,
			TrustedWorkspaces:     &ws,
			GCP:                   &harnesscfg.AgyGCP{Project: "gcp-proj", Location: "asia-east1"},
		})
		return err
	})
	run("bare_update_agy_settings", func() error {
		policy := harnessdef.AgyReviewProceed
		_, err := bareStore.UpdateAgySettings(ctx, harnesscfg.AgySettingsPatch{
			ArtifactReviewPolicy: &policy,
		})
		return err
	})
	run("bare_add_permission_rule", func() error {
		_, err := bareStore.AddPermissionRuleView(harnesscfg.PermissionsQuery{}, harnesscfg.Rule{
			Behavior: harnesscfg.Allow,
			Text:     "command(git status)",
		})
		return err
	})
	run("harness_session_start_hook", func() error {
		return ensureAgySessionStartHook(home)
	})

	close(start)
	wg.Wait()

	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("settings.json 不是合法 JSON：%v\n%s", err, raw)
	}

	if got["keepKey"] != "keep-val" {
		t.Errorf("keepKey = %v", got["keepKey"])
	}
	if got["modelProvider"] != "gemini" {
		t.Errorf("modelProvider = %v, want gemini", got["modelProvider"])
	}
	if got["model"] != "gemini-2.5-pro" {
		t.Errorf("model = %v, want gemini-2.5-pro", got["model"])
	}
	if got["agentMode"] != "accept-edits" {
		t.Errorf("agentMode = %v, want accept-edits", got["agentMode"])
	}
	if got["toolPermission"] != harnessdef.AgyToolProceedInSandbox {
		t.Errorf("toolPermission = %v", got["toolPermission"])
	}
	if got["enableTerminalSandbox"] != true {
		t.Errorf("enableTerminalSandbox = %v", got["enableTerminalSandbox"])
	}
	if got["artifactReviewPolicy"] != harnessdef.AgyReviewProceed {
		t.Errorf("artifactReviewPolicy = %v", got["artifactReviewPolicy"])
	}
	gcp, _ := got["gcp"].(map[string]any)
	if gcp["project"] != "gcp-proj" || gcp["location"] != "asia-east1" {
		t.Errorf("gcp = %v", got["gcp"])
	}
	var ws []string
	for _, it := range got["trustedWorkspaces"].([]any) {
		ws = append(ws, it.(string))
	}
	if !slices.Equal(ws, []string{"/w/alpha", "/w/beta"}) {
		t.Errorf("trustedWorkspaces = %v", ws)
	}
	perms, _ := got["permissions"].(map[string]any)
	allow, _ := perms["allow"].([]any)
	if len(allow) != 1 || allow[0] != "command(git status)" {
		t.Errorf("permissions = %v", got["permissions"])
	}
	hooks, _ := got["hooks"].(map[string]any)
	if pre, _ := hooks["PreToolUse"].([]any); len(pre) != 1 {
		t.Errorf("PreToolUse lost: %v", hooks["PreToolUse"])
	}
	if _, groups := readSessionStartCommands(t, settingsPath); len(groups) != 1 || groups[0][0] != agySessionStartHookCmd {
		t.Errorf("SessionStart hook lost: %#v", groups)
	}
}
