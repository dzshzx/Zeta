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

	if store.RecordFromMessage(sessionproto.HarnessAgy, "看 /usr/local/bin 和 /unknown", rawCmds) {
		t.Fatal("路径和未知命令不应触发记录")
	}

	store.RecordFromMessage(sessionproto.HarnessAgy, "/plan 先出方案", rawCmds)
	now = now.Add(time.Minute)
	store.RecordFromMessage(sessionproto.HarnessAgy, "/revise 检查一遍", rawCmds)
	now = now.Add(time.Minute)
	store.RecordFromMessage(sessionproto.HarnessAgy, "再 /revise 一次", rawCmds)
	now = now.Add(time.Minute)
	store.RecordFromMessage(sessionproto.HarnessAgy, "/boost 跑大任务", rawCmds)

	ranked := store.rankFor(sessionproto.HarnessAgy, rawCmds)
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

	if !store.RecordFromMessage(sessionproto.HarnessClaude, "/compact", rawCmds) {
		t.Fatal("应记录 /compact")
	}

	got := commandNamesFromJSON(t, store.rankFor(sessionproto.HarnessClaude, rawCmds))
	want := []string{"simplify", "compact", "revise", "clear"}
	if !slices.Equal(got, want) {
		t.Fatalf("Claude 排序 = %v，要 %v", got, want)
	}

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

	writeJSONFile(t, filepath.Join(codexDir, "slash_command_usage.json"), []string{"review", "review"})
	writeJSONFile(t, filepath.Join(codexDir, "mention_usage.json"), []string{pluginV1, pluginV1, pluginV1})

	store := NewCommandStore(filepath.Join(dir, "commands.json")).WithHome(home)
	rawCmds := json.RawMessage(`[` +
		`{"name":"compact","description":"c"},` +
		`{"name":"review","description":"r"},` +
		`{"name":"grill-me","kind":"skill","skillPath":` + jsonString(skillA) + `},` +
		`{"name":"plug-sk","kind":"skill","skillPath":` + jsonString(pluginV2) + `}` +
		`]`)

	ranked := store.rankFor(sessionproto.HarnessCodex, rawCmds)
	if strings.Contains(string(ranked), "skillPath") {
		t.Fatalf("对外输出不应泄露内部字段 skillPath：%s", ranked)
	}
	got := commandNamesFromJSON(t, ranked)
	want := []string{"plug-sk", "review", "compact", "grill-me"}
	if !slices.Equal(got, want) {
		t.Fatalf("Codex 初始排序 = %v，要 %v", got, want)
	}

	store.RecordFromMessage(sessionproto.HarnessCodex, "/grill-me 看看", rawCmds)
	store.RecordFromMessage(sessionproto.HarnessCodex, "$grill-me 再看下", rawCmds)
	store.RecordFromMessage(sessionproto.HarnessCodex, "/grill-me 第三次", rawCmds)
	store.RecordFromMessage(sessionproto.HarnessCodex, "/grill-me 第四次", rawCmds)
	if store.RecordFromMessage(sessionproto.HarnessCodex, "$compact 不应命中内置命令", rawCmds) {
		t.Fatal("$compact 不应匹配非技能命令")
	}
	store.RecordFromMessage(sessionproto.HarnessCodex, "/compact", rawCmds)

	mentions := readCodexUsageArray(filepath.Join(codexDir, "mention_usage.json"))
	if len(mentions) != 7 || mentions[len(mentions)-1] != skillA {
		t.Fatalf("mention_usage.json 未正确追加：%v", mentions)
	}
	slashes := readCodexUsageArray(filepath.Join(codexDir, "slash_command_usage.json"))
	if len(slashes) != 3 || slashes[2] != "compact" {
		t.Fatalf("slash_command_usage.json 未正确追加：%v", slashes)
	}

	gotAfter := commandNamesFromJSON(t, store.rankFor(sessionproto.HarnessCodex, rawCmds))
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

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/plan 定时任务", "mode": "default"})
	h.settle(c)
	if got := stateCommandNames(t, h.state(1, "commands")); !slices.Equal(got, []string{"compact", "plan", "revise"}) {
		t.Fatalf("后台消息不应改动排序：%v", got)
	}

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

	oldAt := time.Now().Add(-time.Hour).UnixMilli()
	writeJSONFile(t, filepath.Join(dir, "command-usage.json"), map[string][]usageRecord{
		sessionproto.HarnessCodex: {{Name: "compact", At: oldAt}},
	})
	slashPath := filepath.Join(codexDir, "slash_command_usage.json")
	writeJSONFile(t, slashPath, []string{"review"})

	store := NewCommandStore(filepath.Join(dir, "commands.json")).WithHome(home)
	rawCmds := json.RawMessage(`[{"name":"compact"},{"name":"review"},{"name":"clear"}]`)
	got := commandNamesFromJSON(t, store.rankFor(sessionproto.HarnessCodex, rawCmds))
	want := []string{"review", "compact", "clear"}
	if !slices.Equal(got, want) {
		t.Fatalf("同频次时更新的原生记录应排在旧回退记录前面：got=%v want=%v", got, want)
	}

	huge := strings.Repeat("a", commandUsageMaxBytes+10)
	if _, err := appendCodexUsageBatch(filepath.Join(codexDir, "huge.json"), []string{huge}); err == nil {
		t.Fatal("超限写入应返回错误，避免上层误判成功")
	}
}

func TestCommandUsageShortNameMatchAndDedup(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}

	simplifyPath := filepath.Join(codexDir, "plugins", "cache", "mp", "myplug", "v1", "skills", "simplify", "SKILL.md")
	deployAPath := filepath.Join(codexDir, "plugins", "cache", "mp", "plugA", "v1", "skills", "deploy", "SKILL.md")
	deployBPath := filepath.Join(codexDir, "plugins", "cache", "mp", "plugB", "v1", "skills", "deploy", "SKILL.md")
	plugRevPath := filepath.Join(codexDir, "plugins", "cache", "mp", "plugA", "v1", "skills", "review", "SKILL.md")

	rawCodex := json.RawMessage(`[` +
		`{"name":"compact"},` +
		`{"name":"review"},` +
		`{"name":"myplug:simplify","kind":"skill","skillPath":` + jsonString(simplifyPath) + `},` +
		`{"name":"plugA:deploy","kind":"skill","skillPath":` + jsonString(deployAPath) + `},` +
		`{"name":"plugB:deploy","kind":"skill","skillPath":` + jsonString(deployBPath) + `},` +
		`{"name":"plugA:review","kind":"skill","skillPath":` + jsonString(plugRevPath) + `}` +
		`]`)

	store := NewCommandStore(filepath.Join(dir, "commands.json")).WithHome(home)

	// 1. 歧义短名不记录
	if store.RecordFromMessage(sessionproto.HarnessCodex, "/deploy and $deploy", rawCodex) {
		t.Fatal("多插件歧义短名不应累积频次")
	}
	// 2. 全名与唯一短名同句只去重记 1 次，并写入规范全名对应的 skillPath
	if !store.RecordFromMessage(sessionproto.HarnessCodex, "/simplify and $MYPLUG:Simplify", rawCodex) {
		t.Fatal("唯一短名应命中 myplug:simplify")
	}
	if !store.RecordFromMessage(sessionproto.HarnessCodex, "$simplify 再来一次", rawCodex) {
		t.Fatal("$simplify 应命中 myplug:simplify")
	}
	mentions := readCodexUsageArray(filepath.Join(codexDir, "mention_usage.json"))
	if len(mentions) != 2 || mentions[0] != simplifyPath || mentions[1] != simplifyPath {
		t.Fatalf("mention_usage 应累计 2 次 simplifyPath，实得 %v", mentions)
	}
	gotCodex := commandNamesFromJSON(t, store.rankFor(sessionproto.HarnessCodex, rawCodex))
	if gotCodex[0] != "myplug:simplify" {
		t.Fatalf("手打短名累积后应排在首位，实际 %v", gotCodex)
	}

	// 3. 存在全名命令 review 时，/review 记入全名 review；$ 仅匹配技能命名空间，因此 $compact 不命中，$review 命中唯一技能 plugA:review
	if !store.RecordFromMessage(sessionproto.HarnessCodex, "/review", rawCodex) {
		t.Fatal("/review 应命中全名命令 review")
	}
	if store.RecordFromMessage(sessionproto.HarnessCodex, "$compact", rawCodex) {
		t.Fatal("compact 不是技能，$compact 不应命中")
	}
	if !store.RecordFromMessage(sessionproto.HarnessCodex, "$review", rawCodex) {
		t.Fatal("$review 应与 codexbridge 一致命中唯一插件技能 plugA:review")
	}
	mentions = readCodexUsageArray(filepath.Join(codexDir, "mention_usage.json"))
	if len(mentions) != 3 || mentions[2] != plugRevPath {
		t.Fatalf("$review 应将 plugRevPath 写入 mention_usage，实得 %v", mentions)
	}

	// 4. 普通 harness（如 agy）手打短名也能累计本地频次并影响排序
	rawAgy := json.RawMessage(`[{"name":"compact"},{"name":"ops:check"},{"name":"plan"}]`)
	if !store.RecordFromMessage(sessionproto.HarnessAgy, "/check 检查一下 /ops:check", rawAgy) {
		t.Fatal("agy 唯一短名 /check 应命中 ops:check")
	}
	gotAgy := commandNamesFromJSON(t, store.rankFor(sessionproto.HarnessAgy, rawAgy))
	if gotAgy[0] != "ops:check" {
		t.Fatalf("agy 短名累计后应排首位，实际 %v", gotAgy)
	}
}
