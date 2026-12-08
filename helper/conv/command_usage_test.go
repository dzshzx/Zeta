package conv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func commandNamesFromJSON(t *testing.T, rawList json.RawMessage) []string {
	t.Helper()
	var list []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(rawList, &list); err != nil {
		t.Fatalf("unmarshal commands %s: %v", rawList, err)
	}
	names := make([]string, len(list))
	for i, c := range list {
		names[i] = c.Name
	}
	return names
}

func TestCommandUsageAgyFrequencyAndRecency(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	store := NewCommandStore(filepath.Join(dir, "commands.json"))
	store.now = func() time.Time { return now }

	rawCmds := json.RawMessage(`[{"name":"compact"},{"name":"plan"},{"name":"revise"},{"name":"boost"}]`)
	store.RememberFor(sessionproto.HarnessAgy, "/repo-a", rawCmds)

	// 无效路径和未知命令不记入
	if store.RecordFromMessage(sessionproto.HarnessAgy, "看 /usr/local/bin 和 /unknown", rawCmds) {
		t.Fatal("路径和未知命令不应触发记录")
	}

	// plan 用 1 次，revise 用 2 次，boost 用 1 次（比 plan 更晚）
	store.RecordFromMessage(sessionproto.HarnessAgy, "/plan 先出方案", rawCmds)
	now = now.Add(time.Minute)
	store.RecordFromMessage(sessionproto.HarnessAgy, "/revise 检查一遍", rawCmds)
	now = now.Add(time.Minute)
	store.RecordFromMessage(sessionproto.HarnessAgy, "再 /revise 一次", rawCmds)
	now = now.Add(time.Minute)
	store.RecordFromMessage(sessionproto.HarnessAgy, "/boost 跑大任务", rawCmds)

	// 跨项目目录共享同一工具排序：revise(2) > boost(1, 较近) > plan(1, 较早) > compact(0)
	ranked := store.RankFor(sessionproto.HarnessAgy, rawCmds)
	got := commandNamesFromJSON(t, ranked)
	want := []string{"revise", "boost", "plan", "compact"}
	if !slices.Equal(got, want) {
		t.Fatalf("Agy 排序 = %v，要 %v", got, want)
	}
}

func TestCommandUsageClaudeNativeMergeReadOnly(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	claudeJSON := filepath.Join(home, ".claude.json")
	nativeBytes := []byte(`{"skillUsage":{"simplify":{"usageCount":20,"lastUsedAt":` +
		jsonNumber(now.Add(-2*time.Hour).UnixMilli()) +
		`},"revise":{"usageCount":2,"lastUsedAt":` +
		jsonNumber(now.Add(-30*24*time.Hour).UnixMilli()) +
		`}}}`)
	if err := os.WriteFile(claudeJSON, nativeBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	store := NewCommandStore(filepath.Join(dir, "commands.json")).WithHome(home)
	store.now = func() time.Time { return now }
	rawCmds := json.RawMessage(`[{"name":"compact"},{"name":"revise"},{"name":"simplify"},{"name":"clear"}]`)

	// 在 Zeta 里发一次内置 /compact（Claude 原生 skillUsage 不记内置命令）
	if !store.RecordFromMessage(sessionproto.HarnessClaude, "/compact", rawCmds) {
		t.Fatal("应记录 /compact")
	}

	got := commandNamesFromJSON(t, store.RankFor(sessionproto.HarnessClaude, rawCmds))
	want := []string{"simplify", "compact", "revise", "clear"}
	if !slices.Equal(got, want) {
		t.Fatalf("Claude 排序 = %v，要 %v", got, want)
	}

	// 核实只读不改写 ~/.claude.json
	after, err := os.ReadFile(claudeJSON)
	if err != nil || string(after) != string(nativeBytes) {
		t.Fatalf("~/.claude.json 被意外改写：%s", string(after))
	}
}

func TestCommandUsageCodexNativeRoundTripAndStrip(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}

	skillA := filepath.Join(home, ".codex", "skills", "grill-me", "SKILL.md")
	pluginV1 := filepath.Join(codexDir, "plugins", "cache", "mp", "myplug", "v1", "skills", "plug-sk", "SKILL.md")
	pluginV2 := filepath.Join(codexDir, "plugins", "cache", "mp", "myplug", "v2", "skills", "plug-sk", "SKILL.md")

	// 模拟终端 Codex CLI 已经记录的原生文件（含跨版本插件技能路径）
	writeJSONFile(t, filepath.Join(codexDir, "slash_command_usage.json"), []string{"review", "review"})
	writeJSONFile(t, filepath.Join(codexDir, "mention_usage.json"), []string{pluginV1, pluginV1, pluginV1})

	store := NewCommandStore(filepath.Join(dir, "commands.json")).WithHome(home)
	rawCmds := json.RawMessage(`[` +
		`{"name":"compact","description":"c"},` +
		`{"name":"review","description":"r"},` +
		`{"name":"grill-me","kind":"skill","skillPath":` + jsonString(skillA) + `},` +
		`{"name":"plug-sk","kind":"skill","skillPath":` + jsonString(pluginV2) + `}` +
		`]`)

	ranked := store.RankFor(sessionproto.HarnessCodex, rawCmds)
	if strings.Contains(string(ranked), "skillPath") {
		t.Fatalf("对外输出不应泄露内部字段 skillPath：%s", ranked)
	}
	got := commandNamesFromJSON(t, ranked)
	want := []string{"plug-sk", "review", "compact", "grill-me"}
	if !slices.Equal(got, want) {
		t.Fatalf("Codex 初始排序 = %v，要 %v", got, want)
	}

	// 在 Zeta 里发 /grill-me 和 $grill-me 与 /compact，$compact 不是技能不应记入
	store.RecordFromMessage(sessionproto.HarnessCodex, "/grill-me 看看", rawCmds)
	store.RecordFromMessage(sessionproto.HarnessCodex, "$grill-me 再看下", rawCmds)
	store.RecordFromMessage(sessionproto.HarnessCodex, "/grill-me 第三次", rawCmds)
	store.RecordFromMessage(sessionproto.HarnessCodex, "/grill-me 第四次", rawCmds)
	if store.RecordFromMessage(sessionproto.HarnessCodex, "$compact 不应命中内置命令", rawCmds) {
		t.Fatal("$compact 不应匹配非技能命令")
	}
	store.RecordFromMessage(sessionproto.HarnessCodex, "/compact", rawCmds)

	// 核实回写到 Codex 原生文件
	mentions := readCodexUsageArray(filepath.Join(codexDir, "mention_usage.json"))
	if len(mentions) != 7 || mentions[len(mentions)-1] != skillA {
		t.Fatalf("mention_usage.json 未正确追加：%v", mentions)
	}
	slashes := readCodexUsageArray(filepath.Join(codexDir, "slash_command_usage.json"))
	if len(slashes) != 3 || slashes[2] != "compact" {
		t.Fatalf("slash_command_usage.json 未正确追加：%v", slashes)
	}

	gotAfter := commandNamesFromJSON(t, store.RankFor(sessionproto.HarnessCodex, rawCmds))
	wantAfter := []string{"grill-me", "plug-sk", "review", "compact"}
	if !slices.Equal(gotAfter, wantAfter) {
		t.Fatalf("Codex 回写后排序 = %v，要 %v", gotAfter, wantAfter)
	}
}

func TestConversationReRanksOnUserSendAndIgnoresBackground(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t)
	h.m.deps.Store.Commands = NewCommandStore(filepath.Join(dir, "commands.json")).WithHome(dir)

	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessAgy})
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	initReqs := l.lines("control_request/initialize")
	if len(initReqs) != 1 {
		t.Fatalf("initialize：%v", initReqs)
	}
	id := initReqs[0]["request_id"].(string)
	h.feed(c, l, `{"type":"control_response","response":{"subtype":"success","request_id":"`+id+
		`","response":{"commands":[{"name":"compact"},{"name":"plan"},{"name":"revise"}]}}}`)

	// 后台运行（带 mode）不计入用户手工排序
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/plan 定时任务", "mode": "default"})
	h.settle(c)
	if got := stateCommandNames(t, h.state(1, "commands")); !slices.Equal(got, []string{"compact", "plan", "revise"}) {
		t.Fatalf("后台消息不应改动排序：%v", got)
	}

	// 用户手工发送 /revise 后立即置顶
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/revise 检查改动"})
	h.settle(c)
	if got := stateCommandNames(t, h.state(1, "commands")); !slices.Equal(got, []string{"revise", "compact", "plan"}) {
		t.Fatalf("手发命令后未即时重排：%v", got)
	}
}

func stateCommandNames(t *testing.T, v any) []string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return commandNamesFromJSON(t, b)
}

func writeJSONFile(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func jsonNumber(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestCodexRecencyScaleAndOversizedBatchError(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 写入较早的本地 fallback 记录（compact，1 小时前）和更新的 Codex 原生记录（review，当前时刻）
	oldAt := time.Now().Add(-time.Hour).UnixMilli()
	writeJSONFile(t, filepath.Join(dir, "command-usage.json"), map[string][]usageRecord{
		sessionproto.HarnessCodex: {{Name: "compact", At: oldAt}},
	})
	slashPath := filepath.Join(codexDir, "slash_command_usage.json")
	writeJSONFile(t, slashPath, []string{"review"})

	store := NewCommandStore(filepath.Join(dir, "commands.json")).WithHome(home)
	rawCmds := json.RawMessage(`[{"name":"compact"},{"name":"review"},{"name":"clear"}]`)
	got := commandNamesFromJSON(t, store.RankFor(sessionproto.HarnessCodex, rawCmds))
	want := []string{"review", "compact", "clear"}
	if !slices.Equal(got, want) {
		t.Fatalf("同频次时更新的原生记录应排在旧回退记录前面：got=%v want=%v", got, want)
	}

	// 超过 commandUsageMaxBytes 的追加必须返回非空 error
	huge := strings.Repeat("a", commandUsageMaxBytes+10)
	if _, err := appendCodexUsageBatch(filepath.Join(codexDir, "huge.json"), []string{huge}); err == nil {
		t.Fatal("超限写入应返回错误，避免上层误判成功")
	}
}
