package settings

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/sshlink"
)

const testUpgradeFixtureDir = "testdata/upgrade-v0.7.35"

func copyUpgradeFixtureDir(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(testUpgradeFixtureDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(testUpgradeFixtureDir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func extractScheduledTasksFromFixtureXML(t *testing.T, fixtureRoot string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtureRoot, "shared_prefs", "zeta.xml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Strings []struct {
			Name  string `xml:"name,attr"`
			Value string `xml:",chardata"`
		} `xml:"string"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	for _, s := range doc.Strings {
		if s.Name == keyScheduledTasks {
			return s.Value
		}
	}
	t.Fatalf("fixture shared_prefs/zeta.xml 缺少 %s", keyScheduledTasks)
	return ""
}

// buildRichV1HubFixture 基于真实 v0.7.35 基线复制并补齐定时任务（含真实 XML 基线任务）、通知规则、
// 多宿主机配置、旧 keyRemoteClaude 与旧版遗留 .tmp，用于端到端、崩溃恢复与幂等测试。
func buildRichV1HubFixture(t *testing.T) (hubDir string, origBytes []byte) {
	t.Helper()
	root := copyUpgradeFixtureDir(t)
	hubDir = filepath.Join(root, "files", "hub")
	zetaPath := filepath.Join(hubDir, settingsFile)

	raw, err := os.ReadFile(zetaPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}

	// 从真实 v0.7.35 shared_prefs/zeta.xml 取出历史定时任务，再叠加启用中的旧 Claude / AGY / Codex 任务。
	xmlTasksRaw := extractScheduledTasksFromFixtureXML(t, root)
	var tasks []map[string]any
	if err := json.Unmarshal([]byte(xmlTasksRaw), &tasks); err != nil {
		t.Fatal(err)
	}
	tasks = append(tasks,
		map[string]any{
			"id":      "legacy-claude-implicit-enabled",
			"name":    "旧默认 Claude 任务",
			"prompt":  "check status",
			"rule":    map[string]any{"kind": "daily", "time": "09:00"},
			"enabled": true,
			"backend": "r-direct",
		},
		map[string]any{
			"id":      "legacy-claude-explicit-enabled",
			"name":    "旧显式 Claude 任务",
			"prompt":  "daily summary",
			"rule":    map[string]any{"kind": "daily", "time": "10:00"},
			"enabled": true,
			"backend": "r-direct",
			"harness": "claude",
		},
		map[string]any{
			"id":      "v2-agy-enabled",
			"name":    "AGY 定时任务",
			"prompt":  "run agy check",
			"rule":    map[string]any{"kind": "daily", "time": "11:00"},
			"enabled": true,
			"backend": "r-direct",
			"harness": "agy",
		},
		map[string]any{
			"id":      "v2-codex-enabled",
			"name":    "Codex 定时任务",
			"prompt":  "run codex check",
			"rule":    map[string]any{"kind": "daily", "time": "12:00"},
			"enabled": true,
			"backend": "r-codex",
			"harness": "codex",
		},
	)
	tasksJSON, err := marshal(tasks)
	if err != nil {
		t.Fatal(err)
	}
	doc[keyScheduledTasks], err = encodeTypedEntry(typeString, string(tasksJSON))
	if err != nil {
		t.Fatal(err)
	}

	rules := []map[string]any{
		{
			"id":         "rule-claude-implicit",
			"name":       "旧默认 Claude 通知规则",
			"package":    "com.example.mail",
			"appLabel":   "Mail",
			"prompt":     "summarize {title}",
			"enabled":    true,
			"backend":    "r-direct",
			"cooldown":   5,
			"dailyLimit": 20,
		},
		{
			"id":         "rule-claude-explicit",
			"name":       "旧显式 Claude 通知规则",
			"package":    "com.example.chat",
			"appLabel":   "Chat",
			"prompt":     "handle {text}",
			"enabled":    true,
			"backend":    "r-direct",
			"harness":    "claude",
			"cooldown":   10,
			"dailyLimit": 10,
		},
		{
			"id":         "rule-agy-keep",
			"name":       "AGY 通知规则",
			"package":    "com.example.ops",
			"appLabel":   "Ops",
			"prompt":     "triage {title}",
			"enabled":    true,
			"backend":    "r-direct",
			"harness":    "agy",
			"cooldown":   5,
			"dailyLimit": 20,
		},
		{
			"id":         "rule-codex-keep",
			"name":       "Codex 通知规则",
			"package":    "com.example.ci",
			"appLabel":   "CI",
			"prompt":     "inspect {text}",
			"enabled":    true,
			"backend":    "r-codex",
			"harness":    "codex",
			"cooldown":   15,
			"dailyLimit": 5,
		},
	}
	rulesJSON, err := marshal(rules)
	if err != nil {
		t.Fatal(err)
	}
	doc[keyNotifyRules], err = encodeTypedEntry(typeString, string(rulesJSON))
	if err != nil {
		t.Fatal(err)
	}

	// 扩展宿主机列表以覆盖：缺失 defaultHarness、显式 claude、保留 codex 与 agy。
	zeroKey := "AAAAC3NzaC1lZDI1NTE5AAAAI" + strings.Repeat("A", 43)
	var hosts []map[string]any
	var hostsStr string
	if err := decodeTypedEntry(doc[keyHosts], typeString, &hostsStr); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(hostsStr), &hosts); err != nil {
		t.Fatal(err)
	}
	hosts = append(hosts,
		map[string]any{
			"id":             "r-claude",
			"name":           "旧 Claude 主机",
			"target":         "zeta-upgrade@127.0.0.1:2",
			"home":           "/home/zeta-claude",
			"via":            "direct",
			"hostKey":        zeroKey,
			"defaultHarness": "claude",
		},
		map[string]any{
			"id":      "r-codex",
			"name":    "Codex 主机",
			"target":  "zeta-upgrade@127.0.0.1:3",
			"home":    "/home/zeta-codex",
			"via":     "direct",
			"hostKey": zeroKey,
		},
		map[string]any{
			"id":      "r-agy",
			"name":    "AGY 主机",
			"target":  "zeta-upgrade@127.0.0.1:4",
			"home":    "/home/zeta-agy",
			"via":     "direct",
			"hostKey": zeroKey,
		},
	)
	hostsJSON, err := marshal(hosts)
	if err != nil {
		t.Fatal(err)
	}
	doc[keyHosts], err = encodeTypedEntry(typeString, string(hostsJSON))
	if err != nil {
		t.Fatal(err)
	}

	// 在 remoteClaude 写入主机默认 harness 供迁移提取，随后应被清理。
	doc[keyRemoteClaude], err = encodeTypedEntry(typeSet, []string{
		"local/autoTitle=false",
		"r-upgrade/autoTitle=false",
		"r-direct/defaultHarness=claude",
		"r-codex/defaultHarness=codex",
		"r-agy/defaultHarness=agy",
	})
	if err != nil {
		t.Fatal(err)
	}
	doc[keyDefaultHarness], err = encodeTypedEntry(typeString, "claude")
	if err != nil {
		t.Fatal(err)
	}
	doc[keyAssistantHarness], err = encodeTypedEntry(typeString, "claude")
	if err != nil {
		t.Fatal(err)
	}
	doc[keyWorkspaces], err = encodeTypedEntry(typeSet, []string{
		`{"backend":"r-direct","harness":"","session":"s-old","width":0.4}`,
		`{"backend":"r-codex","harness":"codex","session":"s-codex","width":0.5}`,
	})
	if err != nil {
		t.Fatal(err)
	}

	origBytes, err = marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zetaPath, origBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	// 放一个旧版手写 writeAtomic 遗留的 .tmp，验证仅在提交后清理。
	if err := os.WriteFile(zetaPath+".tmp", []byte("stale-legacy-tmp"), 0o644); err != nil {
		t.Fatal(err)
	}
	return hubDir, origBytes
}

func readJSONObjectFile(t *testing.T, path string) map[string]json.RawMessage {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func decodeListByID(t *testing.T, raw map[string]json.RawMessage, key string) map[string]map[string]any {
	t.Helper()
	var text string
	if err := decodeTypedEntry(raw[key], typeString, &text); err != nil {
		t.Fatalf("读取 %s 失败：%v", key, err)
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(text), &items); err != nil {
		t.Fatalf("解析 %s 数组失败：%v", key, err)
	}
	byID := make(map[string]map[string]any, len(items))
	for _, it := range items {
		id, _ := it["id"].(string)
		byID[id] = it
	}
	return byID
}

// 验收 D.1：真实历史基线 testdata/upgrade-v0.7.35 端到端升级断言。
func TestMigrateV2UpgradeBaselineV0735(t *testing.T) {
	t.Run("untouched_v0_7_35_fixture", func(t *testing.T) {
		root := copyUpgradeFixtureDir(t)
		hubDir := filepath.Join(root, "files", "hub")
		zetaPath := filepath.Join(hubDir, settingsFile)
		origBytes, err := os.ReadFile(zetaPath)
		if err != nil {
			t.Fatal(err)
		}
		origSHA := sha256Hex(origBytes)

		if err := MigrateV2(hubDir); err != nil {
			t.Fatalf("MigrateV2 失败：%v", err)
		}

		// 验证不可变 .pre-v2.bak 备份存在且与原文件字节完全一致。
		bakPath := PreV2BackupPath(zetaPath)
		bakBytes, err := os.ReadFile(bakPath)
		if err != nil {
			t.Fatalf("缺少 .pre-v2.bak：%v", err)
		}
		if got := sha256Hex(bakBytes); got != origSHA {
			t.Fatalf(".pre-v2.bak SHA-256 = %s，期望 %s", got, origSHA)
		}
		if !fileExists(migrateCommitPath(zetaPath)) {
			t.Fatal("缺少提交标记文件")
		}
		if fileExists(migrateStagePath(zetaPath)) {
			t.Fatal("提交后不应残留 stage 临时文件")
		}

		raw := readJSONObjectFile(t, zetaPath)
		if _, exists := raw[keyRemoteClaude]; exists {
			t.Fatal("迁移后应清理旧键 remoteClaude")
		}
		hostsByID := decodeListByID(t, raw, keyHosts)
		if got, exists := hostsByID["r-direct"]["defaultHarness"]; exists {
			t.Errorf("r-direct defaultHarness = %v，期望删键交运行时探测", got)
		}

		// 迁移后 Load 与 OpenDrafts 应完整保留原有全部配置与草稿。
		s, err := Load(hubDir)
		if err != nil {
			t.Fatalf("迁移后 Load 失败：%v", err)
		}
		if s.SchemaVersion() != SchemaVersion {
			t.Errorf("SchemaVersion = %d，期望 %d", s.SchemaVersion(), SchemaVersion)
		}
		if got := s.Hosts(); len(got) != 1 || got[0].ID != "r-direct" || got[0].DefaultCwd != "/home/zeta-upgrade/work" {
			t.Errorf("Hosts = %+v", got)
		}
		if got := s.Pins(); !reflect.DeepEqual(got, []string{"r-direct/1b8d4f6e-2c3a-4d7b-8e9f-8a7b6c5d4e3f"}) {
			t.Errorf("Pins = %v", got)
		}
		if dark, set := s.Dark(); !dark || !set {
			t.Errorf("Dark = (%v, %v)，期望 (true, true)", dark, set)
		}
		if !s.PaneAll() || !s.AutoLoadRemoteImages() || s.AutoUpdateCheck() || s.Zoom() != 110 || s.SidebarWidth() != 280 || !s.SidebarHidden() {
			t.Error("原有界面与更新偏好在迁移后丢失")
		}
		if got := s.Prompts(); !reflect.DeepEqual(got, []SavedPrompt{{ID: "upgrade-prompt-1", Name: "升级测试指令", Text: "upgrade test prompt"}}) {
			t.Errorf("Prompts = %+v", got)
		}
		d, err := OpenDrafts(hubDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Load()) != 2 {
			t.Errorf("草稿数量 = %d，期望 2", len(d.Load()))
		}
	})

	t.Run("schedules_notify_rules_and_hosts_e2e", func(t *testing.T) {
		hubDir, origBytes := buildRichV1HubFixture(t)
		zetaPath := filepath.Join(hubDir, settingsFile)
		origSHA := sha256Hex(origBytes)

		if err := MigrateV2(hubDir); err != nil {
			t.Fatalf("MigrateV2 失败：%v", err)
		}

		// 1. 验证 .pre-v2.bak 存在、内容完全等于原 v1 文件，且提交后旧 .tmp 已清理。
		bakBytes, err := os.ReadFile(PreV2BackupPath(zetaPath))
		if err != nil {
			t.Fatalf("缺少 .pre-v2.bak：%v", err)
		}
		if sha256Hex(bakBytes) != origSHA {
			t.Fatalf(".pre-v2.bak 内容与原文件不一致")
		}
		if fileExists(zetaPath + ".tmp") {
			t.Fatal("提交后未清理遗留 zeta.json.tmp")
		}

		raw := readJSONObjectFile(t, zetaPath)
		if _, exists := raw[keyRemoteClaude]; exists {
			t.Fatal("未清理 keyRemoteClaude")
		}

		// 2. 验证定时任务：旧 Claude 任务显式标 "harness":"claude" + enabled=false + archived=true，绝不静默改 agy；
		// AGY/Codex 任务保持原样与启用状态。
		tasksByID := decodeListByID(t, raw, keyScheduledTasks)
		for _, id := range []string{"upgrade-local", "upgrade-remote", "legacy-claude-implicit-enabled", "legacy-claude-explicit-enabled"} {
			it, ok := tasksByID[id]
			if !ok {
				t.Fatalf("定时任务 %s 丢失", id)
			}
			if it["harness"] != "claude" {
				t.Errorf("定时任务 %s harness = %v，必须显式为 claude（绝不静默改为 agy）", id, it["harness"])
			}
			if it["enabled"] != false {
				t.Errorf("定时任务 %s enabled = %v，期望 false", id, it["enabled"])
			}
			if it["archived"] != true {
				t.Errorf("定时任务 %s archived = %v，期望 true", id, it["archived"])
			}
		}
		if it := tasksByID["v2-agy-enabled"]; it["harness"] != "agy" || it["enabled"] != true || it["archived"] != nil {
			t.Errorf("AGY 定时任务被错误修改：%+v", it)
		}
		if it := tasksByID["v2-codex-enabled"]; it["harness"] != "codex" || it["enabled"] != true || it["archived"] != nil {
			t.Errorf("Codex 定时任务被错误修改：%+v", it)
		}

		// 3. 验证通知规则：旧 Claude 规则显式标 "harness":"claude" + enabled=false + archived=true；
		// AGY/Codex 规则保持启用。
		rulesByID := decodeListByID(t, raw, keyNotifyRules)
		for _, id := range []string{"rule-claude-implicit", "rule-claude-explicit"} {
			it, ok := rulesByID[id]
			if !ok {
				t.Fatalf("通知规则 %s 丢失", id)
			}
			if it["harness"] != "claude" {
				t.Errorf("通知规则 %s harness = %v，必须显式为 claude（绝不静默改为 agy）", id, it["harness"])
			}
			if it["enabled"] != false {
				t.Errorf("通知规则 %s enabled = %v，期望 false", id, it["enabled"])
			}
			if it["archived"] != true {
				t.Errorf("通知规则 %s archived = %v，期望 true", id, it["archived"])
			}
		}
		if it := rulesByID["rule-agy-keep"]; it["harness"] != "agy" || it["enabled"] != true || it["archived"] != nil {
			t.Errorf("AGY 通知规则被错误修改：%+v", it)
		}
		if it := rulesByID["rule-codex-keep"]; it["harness"] != "codex" || it["enabled"] != true || it["archived"] != nil {
			t.Errorf("Codex 通知规则被错误修改：%+v", it)
		}

		// 4. 验证宿主机配置与顶层 harness：空/claude 删键交运行时探测，显式 codex/agy 保留。
		hostsByID := decodeListByID(t, raw, keyHosts)
		for _, id := range []string{"r-upgrade", "r-direct", "r-claude"} {
			if got, exists := hostsByID[id]["defaultHarness"]; exists {
				t.Errorf("主机 %s defaultHarness = %v，期望删键交运行时探测", id, got)
			}
		}
		for id, want := range map[string]string{
			"r-codex": "codex",
			"r-agy":   "agy",
		} {
			if got := hostsByID[id]["defaultHarness"]; got != want {
				t.Errorf("主机 %s defaultHarness = %v，期望 %q", id, got, want)
			}
		}
		for _, k := range []string{keyDefaultHarness, keyAssistantHarness} {
			if rawVal, exists := raw[k]; exists {
				t.Errorf("%s 应被删除交运行时探测，实际为 %s", k, rawVal)
			}
		}

		// 5. 验证 desktopWorkspaces 中空 harness 显式标为 claude，不静默改 agy。
		var wsRows []string
		if err := decodeTypedEntry(raw[keyWorkspaces], typeSet, &wsRows); err != nil {
			t.Fatal(err)
		}
		if len(wsRows) != 2 || !strings.Contains(wsRows[0], `"harness":"claude"`) || !strings.Contains(wsRows[1], `"harness":"codex"`) {
			t.Errorf("desktopWorkspaces 迁移结果异常：%v", wsRows)
		}
	})

	t.Run("whitespace_automation_lists_and_case_insensitive_default_harness", func(t *testing.T) {
		dir := t.TempDir()
		doc := map[string]json.RawMessage{}
		var err error
		if doc[keyScheduledTasks], err = encodeTypedEntry(typeString, "   \t\n  "); err != nil {
			t.Fatal(err)
		}
		if doc[keyNotifyRules], err = encodeTypedEntry(typeString, "  "); err != nil {
			t.Fatal(err)
		}
		if doc[keyDefaultHarness], err = encodeTypedEntry(typeString, "CLAUDE"); err != nil {
			t.Fatal(err)
		}
		if doc[keyAssistantHarness], err = encodeTypedEntry(typeString, "   "); err != nil {
			t.Fatal(err)
		}
		data, err := marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, settingsFile), data, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := MigrateV2(dir); err != nil {
			t.Fatalf("纯空白自动化列表与大写/空白默认引擎应正常迁移，实际错误：%v", err)
		}
		raw := readJSONObjectFile(t, filepath.Join(dir, settingsFile))
		for _, k := range []string{keyScheduledTasks, keyNotifyRules} {
			var val string
			if err := decodeTypedEntry(raw[k], typeString, &val); err != nil || val != "[]" {
				t.Errorf("%s = %q (%v)，期望规整为 \"[]\"", k, val, err)
			}
		}
		for _, k := range []string{keyDefaultHarness, keyAssistantHarness} {
			if rawVal, exists := raw[k]; exists {
				t.Errorf("%s 应被删除交运行时探测，实际为 %s", k, rawVal)
			}
		}
	})
}

// 验收 D.2：4 点崩溃注入恢复（① 备份后、② 临时文件写入后、③ 目标重命名/提交后及窗口期新写入保护、④ 提交日志前）。
func TestMigrateV2CrashInjectionRecovery(t *testing.T) {
	errInjectedCrash := errors.New("injected crash")

	// 先跑一份干净基准迁移，用于核验崩溃重启后的字节等价性。
	goldenHub, _ := buildRichV1HubFixture(t)
	if err := MigrateV2(goldenHub); err != nil {
		t.Fatalf("基准迁移失败：%v", err)
	}
	goldenZeta, err := os.ReadFile(filepath.Join(goldenHub, settingsFile))
	if err != nil {
		t.Fatal(err)
	}
	goldenCommit, err := os.ReadFile(migrateCommitPath(filepath.Join(goldenHub, settingsFile)))
	if err != nil {
		t.Fatal(err)
	}

	pinnedTime := time.Unix(1700000000, 0)

	t.Run("1_crash_after_backup", func(t *testing.T) {
		hubDir, origBytes := buildRichV1HubFixture(t)
		zetaPath := filepath.Join(hubDir, settingsFile)
		bakPath := PreV2BackupPath(zetaPath)

		err := migrateV2File(zetaPath, migrateHooks{
			onStage: func(p migrateCrashPoint) error {
				if p == crashAfterBackup {
					return errInjectedCrash
				}
				return nil
			},
		})
		if !errors.Is(err, errInjectedCrash) {
			t.Fatalf("期望注入崩溃，实际 %v", err)
		}
		// 崩溃现场核验：原文件未动、备份已写、无 stage/commit、旧 .tmp 尚未清理。
		if cur, _ := os.ReadFile(zetaPath); !bytes.Equal(cur, origBytes) {
			t.Fatal("备份后崩溃时主文件不应被修改")
		}
		if bak, err := os.ReadFile(bakPath); err != nil || !bytes.Equal(bak, origBytes) {
			t.Fatalf("备份后崩溃时 .pre-v2.bak 内容异常：%v", err)
		}
		if fileExists(migrateStagePath(zetaPath)) || fileExists(migrateCommitPath(zetaPath)) {
			t.Fatal("备份后崩溃时不应存在 stage 或 commit 文件")
		}
		if !fileExists(zetaPath + ".tmp") {
			t.Fatal("提交前不应提前清理旧版 .tmp")
		}

		// 固定 .pre-v2.bak 时间戳，验证重启恢复不会覆写不可变备份。
		if err := os.Chtimes(bakPath, pinnedTime, pinnedTime); err != nil {
			t.Fatal(err)
		}
		bakIDBefore, bakInfoBefore, err := statFileIdentity(bakPath)
		if err != nil {
			t.Fatal(err)
		}

		// 重启恢复。
		if err := MigrateV2(hubDir); err != nil {
			t.Fatalf("备份后崩溃重启恢复失败：%v", err)
		}
		gotZeta, err := os.ReadFile(zetaPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(gotZeta, goldenZeta) {
			t.Fatal("备份后崩溃重启恢复的 zeta.json 与基准迁移不等价")
		}
		gotCommit, err := os.ReadFile(migrateCommitPath(zetaPath))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(gotCommit, goldenCommit) {
			t.Fatal("备份后崩溃重启恢复的 commit 标记与基准不等价")
		}
		bakIDAfter, bakInfoAfter, err := statFileIdentity(bakPath)
		if err != nil {
			t.Fatal(err)
		}
		if bakIDAfter != bakIDBefore || !bakInfoAfter.ModTime().Equal(bakInfoBefore.ModTime()) {
			t.Fatalf(".pre-v2.bak 在恢复时被覆写：id %+v->%+v, mtime %v->%v",
				bakIDBefore, bakIDAfter, bakInfoBefore.ModTime(), bakInfoAfter.ModTime())
		}
		if fileExists(migrateStagePath(zetaPath)) || fileExists(zetaPath+".tmp") {
			t.Fatal("恢复提交后应清理 stage 与旧 .tmp")
		}
	})

	t.Run("2_crash_after_stage_write", func(t *testing.T) {
		hubDir, origBytes := buildRichV1HubFixture(t)
		zetaPath := filepath.Join(hubDir, settingsFile)
		bakPath := PreV2BackupPath(zetaPath)
		stagePath := migrateStagePath(zetaPath)

		err := migrateV2File(zetaPath, migrateHooks{
			onStage: func(p migrateCrashPoint) error {
				if p == crashAfterStageWrite {
					return errInjectedCrash
				}
				return nil
			},
		})
		if !errors.Is(err, errInjectedCrash) {
			t.Fatalf("期望注入崩溃，实际 %v", err)
		}
		if cur, _ := os.ReadFile(zetaPath); !bytes.Equal(cur, origBytes) {
			t.Fatal("临时文件写入后崩溃时主文件不应被修改")
		}
		if !fileExists(stagePath) || fileExists(migrateCommitPath(zetaPath)) {
			t.Fatal("stage 写入后崩溃现场不符合预期")
		}
		// 模拟临时文件落盘半截损坏，确认重启会从 v1 原文件重新生成并字节等价恢复。
		if err := os.WriteFile(stagePath, []byte("{truncated-stage"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(bakPath, pinnedTime, pinnedTime); err != nil {
			t.Fatal(err)
		}
		bakIDBefore, bakInfoBefore, err := statFileIdentity(bakPath)
		if err != nil {
			t.Fatal(err)
		}

		if err := MigrateV2(hubDir); err != nil {
			t.Fatalf("stage 写入后崩溃重启恢复失败：%v", err)
		}
		if gotZeta, _ := os.ReadFile(zetaPath); !bytes.Equal(gotZeta, goldenZeta) {
			t.Fatal("stage 写入后崩溃重启恢复的 zeta.json 与基准迁移不等价")
		}
		if gotCommit, _ := os.ReadFile(migrateCommitPath(zetaPath)); !bytes.Equal(gotCommit, goldenCommit) {
			t.Fatal("stage 写入后崩溃重启恢复的 commit 标记与基准不等价")
		}
		bakIDAfter, bakInfoAfter, err := statFileIdentity(bakPath)
		if err != nil {
			t.Fatal(err)
		}
		if bakIDAfter != bakIDBefore || !bakInfoAfter.ModTime().Equal(bakInfoBefore.ModTime()) {
			t.Fatal(".pre-v2.bak 在 stage 恢复时被覆写")
		}
		if fileExists(stagePath) || fileExists(zetaPath+".tmp") {
			t.Fatal("恢复提交后应清理 stage 与旧 .tmp")
		}
	})

	t.Run("3a_crash_after_target_commit_byte_equivalent", func(t *testing.T) {
		hubDir, _ := buildRichV1HubFixture(t)
		zetaPath := filepath.Join(hubDir, settingsFile)

		err := migrateV2File(zetaPath, migrateHooks{
			onStage: func(p migrateCrashPoint) error {
				if p == crashAfterTargetCommit {
					return errInjectedCrash
				}
				return nil
			},
		})
		if !errors.Is(err, errInjectedCrash) {
			t.Fatalf("期望注入崩溃，实际 %v", err)
		}
		if fileExists(migrateCommitPath(zetaPath)) {
			t.Fatal("目标提交后崩溃时 commit 标记尚不应存在")
		}
		if err := os.Chtimes(zetaPath, pinnedTime, pinnedTime); err != nil {
			t.Fatal(err)
		}
		idBefore, infoBefore, err := statFileIdentity(zetaPath)
		if err != nil {
			t.Fatal(err)
		}

		if err := MigrateV2(hubDir); err != nil {
			t.Fatalf("目标提交后崩溃重启恢复失败：%v", err)
		}
		idAfter, infoAfter, err := statFileIdentity(zetaPath)
		if err != nil {
			t.Fatal(err)
		}
		if idAfter != idBefore || !infoAfter.ModTime().Equal(infoBefore.ModTime()) {
			t.Fatal("目标已提交为 v2 后重启不应覆写主文件")
		}
		if gotZeta, _ := os.ReadFile(zetaPath); !bytes.Equal(gotZeta, goldenZeta) {
			t.Fatal("目标提交后重启恢复与基准迁移不等价")
		}
		if gotCommit, _ := os.ReadFile(migrateCommitPath(zetaPath)); !bytes.Equal(gotCommit, goldenCommit) {
			t.Fatal("目标提交后补写的 commit 标记与基准不等价")
		}
		if fileExists(migrateStagePath(zetaPath)) || fileExists(zetaPath+".tmp") {
			t.Fatal("恢复后应清理 stage 与旧 .tmp")
		}
	})

	t.Run("3b_crash_after_target_commit_preserves_window_write", func(t *testing.T) {
		hubDir, origBytes := buildRichV1HubFixture(t)
		zetaPath := filepath.Join(hubDir, settingsFile)

		err := migrateV2File(zetaPath, migrateHooks{
			onStage: func(p migrateCrashPoint) error {
				if p == crashAfterTargetCommit {
					return errInjectedCrash
				}
				return nil
			},
		})
		if !errors.Is(err, errInjectedCrash) {
			t.Fatalf("期望注入崩溃，实际 %v", err)
		}

		// 模拟崩溃窗口期新写入：应用直接打开已提交的 v2 zeta.json 并写入新配置。
		s, err := Load(hubDir)
		if err != nil {
			t.Fatalf("窗口期 Load 失败：%v", err)
		}
		if err := s.SetBackend("r-window-live"); err != nil {
			t.Fatal(err)
		}
		s.SetZoom(145)

		windowBytes, err := os.ReadFile(zetaPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(zetaPath, pinnedTime, pinnedTime); err != nil {
			t.Fatal(err)
		}
		winID, winInfo, err := statFileIdentity(zetaPath)
		if err != nil {
			t.Fatal(err)
		}

		// 重启再次运行 MigrateV2：绝不能用 .pre-v2.bak 回滚或覆盖窗口期新写入！
		if err := MigrateV2(hubDir); err != nil {
			t.Fatalf("窗口期新写入后重启恢复失败：%v", err)
		}
		afterBytes, err := os.ReadFile(zetaPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(afterBytes, windowBytes) {
			t.Fatal("崩溃窗口期新写入被回滚或覆写")
		}
		afterID, afterInfo, err := statFileIdentity(zetaPath)
		if err != nil {
			t.Fatal(err)
		}
		if afterID != winID || !afterInfo.ModTime().Equal(winInfo.ModTime()) {
			t.Fatal("重启恢复动了窗口期写入后的主文件 inode/mtime")
		}

		reloaded, err := Load(hubDir)
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.Backend() != "r-window-live" || reloaded.Zoom() != 145 || reloaded.SchemaVersion() != SchemaVersion {
			t.Fatalf("窗口期新写入未保留：backend=%q zoom=%d schema=%d",
				reloaded.Backend(), reloaded.Zoom(), reloaded.SchemaVersion())
		}
		if bakBytes, err := os.ReadFile(PreV2BackupPath(zetaPath)); err != nil || !bytes.Equal(bakBytes, origBytes) {
			t.Fatal(".pre-v2.bak 应继续保持原始 v1 内容不可变")
		}
		if !fileExists(migrateCommitPath(zetaPath)) || fileExists(migrateStagePath(zetaPath)) || fileExists(zetaPath+".tmp") {
			t.Fatal("恢复后应补写 commit 标记并清理 stage 与旧 .tmp")
		}
	})

	t.Run("4_crash_before_commit_log", func(t *testing.T) {
		hubDir, _ := buildRichV1HubFixture(t)
		zetaPath := filepath.Join(hubDir, settingsFile)

		err := migrateV2File(zetaPath, migrateHooks{
			onStage: func(p migrateCrashPoint) error {
				if p == crashBeforeCommitLog {
					return errInjectedCrash
				}
				return nil
			},
		})
		if !errors.Is(err, errInjectedCrash) {
			t.Fatalf("期望注入崩溃，实际 %v", err)
		}
		if fileExists(migrateCommitPath(zetaPath)) {
			t.Fatal("提交日志前崩溃时 commit 文件不应存在")
		}
		if err := os.Chtimes(zetaPath, pinnedTime, pinnedTime); err != nil {
			t.Fatal(err)
		}
		idBefore, infoBefore, err := statFileIdentity(zetaPath)
		if err != nil {
			t.Fatal(err)
		}

		if err := MigrateV2(hubDir); err != nil {
			t.Fatalf("提交日志前崩溃重启恢复失败：%v", err)
		}
		idAfter, infoAfter, err := statFileIdentity(zetaPath)
		if err != nil {
			t.Fatal(err)
		}
		if idAfter != idBefore || !infoAfter.ModTime().Equal(infoBefore.ModTime()) {
			t.Fatal("提交日志前崩溃恢复不应重写主文件")
		}
		if gotZeta, _ := os.ReadFile(zetaPath); !bytes.Equal(gotZeta, goldenZeta) {
			t.Fatal("提交日志前崩溃恢复的 zeta.json 与基准迁移不等价")
		}
		if gotCommit, _ := os.ReadFile(migrateCommitPath(zetaPath)); !bytes.Equal(gotCommit, goldenCommit) {
			t.Fatal("提交日志前崩溃恢复的 commit 标记与基准不等价")
		}
		if fileExists(migrateStagePath(zetaPath)) || fileExists(zetaPath+".tmp") {
			t.Fatal("恢复后应清理 stage 与旧 .tmp")
		}
	})
}

// 验收 D.3：重复运行幂等（第 2/3 次运行 0 字节差异、inode 与 mtime 完全不变）。
func TestMigrateV2IdempotentInodeAndMtimeUnchanged(t *testing.T) {
	hubDir, _ := buildRichV1HubFixture(t)
	zetaPath := filepath.Join(hubDir, settingsFile)
	bakPath := PreV2BackupPath(zetaPath)
	commitPath := migrateCommitPath(zetaPath)

	if err := MigrateV2(hubDir); err != nil {
		t.Fatalf("第 1 次迁移失败：%v", err)
	}

	pinned := time.Unix(1700000000, 0)
	for _, p := range []string{zetaPath, bakPath, commitPath} {
		if err := os.Chtimes(p, pinned, pinned); err != nil {
			t.Fatal(err)
		}
	}

	type snap struct {
		bytes []byte
		id    fileIdentity
		mtime time.Time
	}
	capture := func(p string) snap {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		id, info, err := statFileIdentity(p)
		if err != nil {
			t.Fatal(err)
		}
		return snap{bytes: b, id: id, mtime: info.ModTime()}
	}

	beforeZeta := capture(zetaPath)
	beforeBak := capture(bakPath)
	beforeCommit := capture(commitPath)

	for run := 2; run <= 3; run++ {
		if err := MigrateV2(hubDir); err != nil {
			t.Fatalf("第 %d 次运行失败：%v", run, err)
		}
		for name, pair := range map[string][2]snap{
			"zeta.json":            {beforeZeta, capture(zetaPath)},
			"zeta.json.pre-v2.bak": {beforeBak, capture(bakPath)},
			".zeta.json.v2.commit": {beforeCommit, capture(commitPath)},
		} {
			if !bytes.Equal(pair[0].bytes, pair[1].bytes) {
				t.Errorf("第 %d 次运行后 %s 出现字节差异", run, name)
			}
			if pair[0].id != pair[1].id {
				t.Errorf("第 %d 次运行后 %s inode 改变：%+v -> %+v", run, name, pair[0].id, pair[1].id)
			}
			if !pair[0].mtime.Equal(pair[1].mtime) {
				t.Errorf("第 %d 次运行后 %s mtime 改变：%v -> %v", run, name, pair[0].mtime, pair[1].mtime)
			}
		}
	}
}

// 验收 D.4：Fail-Closed 破坏输入（损坏 JSON、截断、null、只读目录 0500、高版本 v99）全报错且原始文件 SHA-256 100% 不变。
func TestMigrateV2FailClosedPreservesSHA256(t *testing.T) {
	v0735Bytes, err := os.ReadFile(filepath.Join(testUpgradeFixtureDir, "files", "hub", settingsFile))
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name      string
		payload   []byte
		wantErrIs error
	}{
		{name: "corrupt_json", payload: []byte("{not valid json"), wantErrIs: ErrCorruptSettings},
		{name: "trailing_garbage", payload: []byte(`{"dark":{"t":"b","v":true}} garbage`), wantErrIs: ErrCorruptSettings},
		{name: "extra_closing_brace", payload: []byte(`{"dark":{"t":"b","v":true}}}`), wantErrIs: ErrCorruptSettings},
		{name: "concatenated_truncated_object", payload: []byte(`{"dark":{"t":"b","v":true}}{"b":`), wantErrIs: ErrCorruptSettings},
		{name: "corrupt_scheduled_tasks", payload: []byte(`{"scheduledTasks":{"t":"s","v":"[{\"id\":\"bad\""}}`), wantErrIs: ErrCorruptSettings},
		{name: "corrupt_notify_rules", payload: []byte(`{"notifyRules":{"t":"s","v":"{\"not\":\"array\"}"}}`), wantErrIs: ErrCorruptSettings},
		{name: "corrupt_remote_hosts", payload: []byte(`{"remoteHosts":{"t":"s","v":"{broken"}}`), wantErrIs: ErrCorruptSettings},
		{name: "truncated_v0735", payload: v0735Bytes[:len(v0735Bytes)/2], wantErrIs: ErrCorruptSettings},
		{name: "empty_file", payload: []byte{}, wantErrIs: ErrCorruptSettings},
		{name: "null_top_level", payload: []byte("null"), wantErrIs: ErrCorruptSettings},
		{name: "null_scheduled_tasks", payload: []byte(`{"scheduledTasks":{"t":"s","v":"null"}}`), wantErrIs: ErrCorruptSettings},
		{name: "null_notify_rules", payload: []byte(`{"notifyRules":{"t":"s","v":"null"}}`), wantErrIs: ErrCorruptSettings},
		{name: "null_remote_hosts", payload: []byte(`{"remoteHosts":{"t":"s","v":"null"}}`), wantErrIs: ErrCorruptSettings},
		{name: "future_schema_v99", payload: []byte(`{"schemaVersion":{"t":"i","v":99},"backend":{"t":"s","v":"r-direct"}}`), wantErrIs: ErrUnsupportedSchema},
		{name: "invalid_schema_v0", payload: []byte(`{"schemaVersion":{"t":"i","v":0},"backend":{"t":"s","v":"r-direct"}}`), wantErrIs: ErrCorruptSettings},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			zetaPath := filepath.Join(dir, settingsFile)
			if err := os.WriteFile(zetaPath, tc.payload, 0o644); err != nil {
				t.Fatal(err)
			}
			beforeSHA := sha256Hex(tc.payload)

			err := MigrateV2(dir)
			if err == nil {
				t.Fatalf("破坏输入 %s 必须 fail-closed 报错", tc.name)
			}
			if tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs) {
				t.Errorf("错误类型 = %v，期望包含 %v", err, tc.wantErrIs)
			}

			afterBytes, readErr := os.ReadFile(zetaPath)
			if readErr != nil {
				t.Fatalf("原文件不可读或被移走：%v", readErr)
			}
			if afterSHA := sha256Hex(afterBytes); afterSHA != beforeSHA {
				t.Fatalf("原文件 SHA-256 被修改：%s -> %s", beforeSHA, afterSHA)
			}
			for _, artifact := range []string{
				PreV2BackupPath(zetaPath),
				migrateStagePath(zetaPath),
				migrateCommitPath(zetaPath),
			} {
				if fileExists(artifact) {
					t.Errorf("fail-closed 后不应生成迁移产物 %s", filepath.Base(artifact))
				}
			}
		})
	}

	t.Run("readonly_dir_0500", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows 不以 POSIX 0500 目录位拦截所有者创建文件")
		}
		if os.Geteuid() == 0 {
			t.Skip("root 用户会绕过 0500 目录权限检查")
		}
		dir := t.TempDir()
		zetaPath := filepath.Join(dir, settingsFile)
		if err := os.WriteFile(zetaPath, v0735Bytes, 0o644); err != nil {
			t.Fatal(err)
		}
		beforeSHA := sha256Hex(v0735Bytes)
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(dir, 0o700)

		if err := MigrateV2(dir); err == nil {
			t.Fatal("只读目录 0500 下 MigrateV2 必须 fail-closed 报错")
		}
		afterBytes, err := os.ReadFile(zetaPath)
		if err != nil {
			t.Fatal(err)
		}
		if afterSHA := sha256Hex(afterBytes); afterSHA != beforeSHA {
			t.Fatalf("只读目录失败后原文件 SHA-256 改变：%s -> %s", beforeSHA, afterSHA)
		}
		if fileExists(PreV2BackupPath(zetaPath)) || fileExists(migrateStagePath(zetaPath)) || fileExists(migrateCommitPath(zetaPath)) {
			t.Fatal("只读目录失败后不应产生任何迁移产物")
		}
	})

	t.Run("store_open_future_schema_v99_fail_closed", func(t *testing.T) {
		dir := t.TempDir()
		zetaPath := filepath.Join(dir, settingsFile)
		payload := []byte(`{"schemaVersion":{"t":"i","v":99},"backend":{"t":"s","v":"r-direct"}}`)
		if err := os.WriteFile(zetaPath, payload, 0o644); err != nil {
			t.Fatal(err)
		}
		beforeSHA := sha256Hex(payload)

		s, err := Load(dir)
		if !errors.Is(err, ErrUnsupportedSchema) {
			t.Fatalf("Load(v99) 错误 = %v，期望 ErrUnsupportedSchema", err)
		}
		if err := s.SetBackend("r-overwrite"); err == nil {
			t.Fatal("高版本设置文件被拒开后不应允许写入")
		}
		afterBytes, err := os.ReadFile(zetaPath)
		if err != nil {
			t.Fatalf("高版本设置文件被挪走或删掉了：%v", err)
		}
		if sha256Hex(afterBytes) != beforeSHA {
			t.Fatal("高版本设置文件 SHA-256 被修改")
		}
		if bads, _ := filepath.Glob(zetaPath + ".bad-*"); len(bads) != 0 {
			t.Fatalf("高版本设置文件不应被重命名为 .bad-*：%v", bads)
		}
	})
}

// 共享底座（helper/filelock + helper/atomicfile）并发安全与原子性测试。
func TestMigrateV2AndStoreConcurrency(t *testing.T) {
	t.Run("concurrent_migrate_v2", func(t *testing.T) {
		goldenHub, _ := buildRichV1HubFixture(t)
		if err := MigrateV2(goldenHub); err != nil {
			t.Fatal(err)
		}
		goldenZeta, err := os.ReadFile(filepath.Join(goldenHub, settingsFile))
		if err != nil {
			t.Fatal(err)
		}

		hubDir, origBytes := buildRichV1HubFixture(t)
		const workers = 8
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs <- MigrateV2(hubDir)
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("并发 MigrateV2 出错：%v", err)
			}
		}

		zetaPath := filepath.Join(hubDir, settingsFile)
		if got, err := os.ReadFile(zetaPath); err != nil || !bytes.Equal(got, goldenZeta) {
			t.Fatalf("并发迁移结果与基准不一致：%v", err)
		}
		if bak, err := os.ReadFile(PreV2BackupPath(zetaPath)); err != nil || !bytes.Equal(bak, origBytes) {
			t.Fatalf("并发迁移后 .pre-v2.bak 内容异常：%v", err)
		}
	})

	t.Run("concurrent_store_and_drafts_writes", func(t *testing.T) {
		dir := t.TempDir()
		const workers = 6
		var wg sync.WaitGroup
		errs := make(chan error, workers*2)
		for i := range workers {
			wg.Add(2)
			go func(idx int) {
				defer wg.Done()
				s, err := Load(dir)
				if err != nil {
					errs <- err
					return
				}
				errs <- s.SetHosts([]sshlink.Host{{
					ID:      "r-1",
					Target:  "u@box",
					Home:    "/home/u",
					HostKey: "AAAAC3NzaC1lZDI1NTE5AAAAI" + strings.Repeat("A", 43),
				}})
				_ = idx
			}(i)
			go func(idx int) {
				defer wg.Done()
				d, err := OpenDrafts(dir)
				if err != nil {
					errs <- err
					return
				}
				errs <- d.Save([]drafts.Draft{{
					Key:    "s1",
					Text:   "hello",
					Images: []drafts.Image{{ID: "img-1", Type: "image/png", Bytes: 3}},
				}}, func(string) []byte { return []byte("png") })
				_ = idx
			}(i)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("并发写 Store/Drafts 失败：%v", err)
			}
		}
		if _, err := Load(dir); err != nil {
			t.Fatalf("并发写后重新 Load 失败：%v", err)
		}
		d, err := OpenDrafts(dir)
		if err != nil {
			t.Fatalf("并发写后 OpenDrafts 失败：%v", err)
		}
		if data, err := d.Image("img-1"); err != nil || string(data) != "png" {
			t.Fatalf("并发写后草稿图片异常：%q %v", data, err)
		}
	})
}
