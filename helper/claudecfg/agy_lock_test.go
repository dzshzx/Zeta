package claudecfg

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/agycfg"
)

func TestAgySettingsConcurrentWritesPreserveAllFields(t *testing.T) {
	for _, withModelLock := range []bool{false, true} {
		name := "standalone"
		if withModelLock {
			name = "with_model_lock"
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			path := agySettingsPath(home)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(`{"existingUnknown":"keep-me"}`+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			cat := sampleAgyCatalog()
			var modelMu sync.Mutex
			opts := Options{
				ProbeAgyModels: func(context.Context, string) (agystore.ModelCatalog, error) { return cat, nil },
			}
			if withModelLock {
				opts.Relay = func(harnessdef.Harness, string) RelayOps {
					return RelayOps{
						WithModelLock: func(fn func() error) error {
							modelMu.Lock()
							defer modelMu.Unlock()
							return fn()
						},
					}
				}
			}

			s := NewWithOptions(home, opts).ForHarness("agy")
			ctx := context.Background()

			// 分别通过 claudecfg 的所有 Agy settings.json 写路径并发修改不同字段。
			tasks := []func() error{
				func() error {
					_, err := s.SetDefaultModel(ctx, "gemini-4-neon")
					return err
				},
				func() error {
					_, err := s.SetDefaultPermissionMode(ctx, "plan")
					return err
				},
				func() error {
					_, err := s.SetDefaultToolPermission(ctx, harnessdef.AgyToolStrict)
					return err
				},
				func() error {
					sandbox := true
					ws := []string{"/workspace/a", "/workspace/b"}
					_, err := s.UpdateAgySettings(ctx, AgySettingsPatch{
						EnableTerminalSandbox: &sandbox,
						TrustedWorkspaces:     &ws,
					})
					return err
				},
				func() error {
					policy := harnessdef.AgyReviewAgent
					_, err := s.UpdateAgySettings(ctx, AgySettingsPatch{
						ArtifactReviewPolicy: &policy,
						GCP:                  &AgyGCP{Project: "proj-1", Location: "us-central1"},
					})
					return err
				},
				func() error {
					base := AgySettings{}
					draft := AgySettingsDraft{
						AllowNonWorkspaceAccess: true,
						CustomModelsConfig:      "~/custom.json",
					}
					_, err := s.SaveAgySettingsFrom(ctx, base, draft)
					return err
				},
				func() error {
					_, err := s.SetToolPermissionView(PermissionsQuery{}, "command", Allow)
					return err
				},
				func() error {
					_, err := s.AddPermissionRuleView(PermissionsQuery{}, Rule{Behavior: Deny, Text: "read_file(/etc/shadow)"})
					return err
				},
				func() error {
					return agycfg.WithSettingsLock(home, func() error {
						raw, err := os.ReadFile(path)
						if err != nil {
							return err
						}
						m := map[string]any{}
						if err := json.Unmarshal(raw, &m); err != nil {
							return err
						}
						m["externalField"] = "kept"
						buf, err := json.MarshalIndent(m, "", "  ")
						if err != nil {
							return err
						}
						return os.WriteFile(path, append(buf, '\n'), 0o600)
					})
				},
			}

			start := make(chan struct{})
			var wg sync.WaitGroup
			for i, task := range tasks {
				wg.Add(1)
				go func(idx int, fn func() error) {
					defer wg.Done()
					<-start
					if err := fn(); err != nil {
						t.Errorf("task %d failed: %v", idx, err)
					}
				}(i, task)
			}
			close(start)
			wg.Wait()

			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("invalid json written: %v\n%s", err, raw)
			}

			if got["existingUnknown"] != "keep-me" {
				t.Errorf("existingUnknown = %v", got["existingUnknown"])
			}
			if got["externalField"] != "kept" {
				t.Errorf("externalField = %v", got["externalField"])
			}
			if got["model"] != "Gemini 4 Neon (High)" {
				t.Errorf("model = %v", got["model"])
			}
			if got["agentMode"] != "plan" {
				t.Errorf("agentMode = %v", got["agentMode"])
			}
			if got["toolPermission"] != harnessdef.AgyToolStrict {
				t.Errorf("toolPermission = %v", got["toolPermission"])
			}
			if got["enableTerminalSandbox"] != true {
				t.Errorf("enableTerminalSandbox = %v", got["enableTerminalSandbox"])
			}
			if got["allowNonWorkspaceAccess"] != true {
				t.Errorf("allowNonWorkspaceAccess = %v", got["allowNonWorkspaceAccess"])
			}
			if got["artifactReviewPolicy"] != harnessdef.AgyReviewAgent {
				t.Errorf("artifactReviewPolicy = %v", got["artifactReviewPolicy"])
			}
			if got["customModelsConfig"] != "~/custom.json" {
				t.Errorf("customModelsConfig = %v", got["customModelsConfig"])
			}
			gcp := subMap(got, "gcp")
			if gcp == nil || gcp["project"] != "proj-1" || gcp["location"] != "us-central1" {
				t.Errorf("gcp = %v", got["gcp"])
			}
			wsGot := mapStringSlice(got, "trustedWorkspaces")
			if !slices.Equal(wsGot, []string{"/workspace/a", "/workspace/b"}) {
				t.Errorf("trustedWorkspaces = %v", wsGot)
			}
			perms := subMap(got, "permissions")
			if perms == nil || !slices.Equal(mapStringSlice(perms, "allow"), []string{"command(*)"}) ||
				!slices.Equal(mapStringSlice(perms, "deny"), []string{"read_file(/etc/shadow)"}) {
				t.Errorf("permissions = %v", got["permissions"])
			}
		})
	}
}

// 探测模型目录可能要等很久，不能占着账号锁做；失败了也不在锁里重试。
func TestAgyDefaultsProbesCatalogOutsideModelLock(t *testing.T) {
	home := t.TempDir()
	write(t, agySettingsPath(home), `{"model":"Gemini 4 Neon (High)"}`)
	locked, probes := false, 0
	s := NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agystore.ModelCatalog, error) {
			probes++
			if locked {
				t.Error("占着账号锁探测模型目录")
			}
			return agystore.ModelCatalog{}, rawError("offline")
		},
		Relay: func(harnessdef.Harness, string) RelayOps {
			return RelayOps{WithModelLock: func(fn func() error) error {
				locked = true
				defer func() { locked = false }()
				return fn()
			}}
		},
	}).ForHarness("agy")
	if _, err := s.Defaults(context.Background()); err != nil {
		t.Fatal(err)
	}
	if probes != 1 {
		t.Fatalf("探测了 %d 次", probes)
	}
}
