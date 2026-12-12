package claudecfg

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/testfs"
)

func TestAgentsSaveKeepsUnknownKeysAndRenames(t *testing.T) {
	home, c := newHost(t)
	dir := filepath.Join(home, ".claude", "agents")
	write(t, filepath.Join(dir, "team", "reviewer.md"),
		"---\n# 注释\nname: reviewer\ndescription: 审查改动\\n逐条列出\ncolor: blue\ntools: Read, Grep\nskills:\n  - pdf\n---\n\n你是审查员。\n")
	write(t, filepath.Join(dir, "plain.md"), "没有前言\n")
	list := c.Agents()
	if len(list) != 2 || list[0].File != "plain.md" || list[1].File != "team/reviewer.md" {
		t.Fatalf("agents %+v", list)
	}
	a := list[1]
	if a.Description != "审查改动\n逐条列出" || !slices.Equal(a.Tools, []string{"Read", "Grep"}) || a.Prompt != "你是审查员。" ||
		!slices.Equal(a.ExtraKeys, []string{"color", "skills"}) || list[0].Tools != nil {
		t.Fatalf("parsed %+v", a)
	}

	// 改名：放在原来的子目录里，旧文件删掉，不认识的键和注释原样留着
	file, err := c.SaveAgent(&a, SubagentDraft{Name: "code-reviewer", Description: "审查: 改动", Model: "opus", Tools: []string{}, Prompt: "新提示词"})
	if err != nil || file != "team/code-reviewer.md" {
		t.Fatal(file, err)
	}
	want := "---\nname: code-reviewer\ndescription: \"审查: 改动\"\nmodel: opus\ntools: []\n# 注释\ncolor: blue\nskills:\n  - pdf\n---\n\n新提示词\n"
	if got := read(t, filepath.Join(dir, file)); got != want {
		t.Errorf("saved:\n%s\nwant:\n%s", got, want)
	}
	if exists(filepath.Join(dir, "team", "reviewer.md")) {
		t.Error("old file kept")
	}

	// 新建：同名的已经有了
	if _, err := c.SaveAgent(nil, SubagentDraft{Name: "plain", Description: "x"}); err == nil || !strings.Contains(err.Error(), "已存在名为 plain") {
		t.Errorf("duplicate: %v", err)
	}
	// 编辑期间被别人改过
	stale := c.Agents()[0]
	write(t, filepath.Join(dir, "plain.md"), "改过了\n")
	if _, err := c.SaveAgent(&stale, SubagentDraft{Name: "plain", Description: "x"}); err == nil || !strings.Contains(err.Error(), "已被修改") {
		t.Errorf("stale: %v", err)
	}
	for _, d := range []SubagentDraft{{Name: "Bad Name", Description: "x"}, {Name: "ok"}} {
		if _, err := c.SaveAgent(nil, d); err == nil {
			t.Errorf("draft %+v accepted", d)
		}
	}
	if err := c.DeleteAgent("plain.md"); err != nil || exists(filepath.Join(dir, "plain.md")) {
		t.Errorf("delete: %v", err)
	}
	for _, bad := range []string{"../x.md", "/etc/x.md", "a/.hidden.md", "x.txt"} {
		if err := c.DeleteAgent(bad); err == nil {
			t.Errorf("delete %q accepted", bad)
		}
	}
	if _, err := os.Stat(home); err != nil {
		t.Fatal(err)
	}
}

func TestAgentsEffort(t *testing.T) {
	home, c := newHost(t)
	dir := filepath.Join(home, ".claude", "agents")
	file := filepath.Join(dir, "fast.md")
	write(t, file, "---\nname: fast\ndescription: 快速检查\nmodel: haiku\neffort: low\ncolor: green\n---\n\n快一点。\n")
	a := c.Agents()[0]
	if a.Effort != "low" || !slices.Equal(a.ExtraKeys, []string{"color"}) {
		t.Fatalf("parsed %+v", a)
	}

	// 改档位：effort 跟在 model 后面，不认识的键照旧留着
	draft := SubagentDraft{Name: "fast", Description: "快速检查", Model: "haiku", Effort: "xhigh", Tools: nil, Prompt: "快一点。"}
	if _, err := c.SaveAgent(&a, draft); err != nil {
		t.Fatal(err)
	}
	want := "---\nname: fast\ndescription: 快速检查\nmodel: haiku\neffort: xhigh\ncolor: green\n---\n\n快一点。\n"
	if got := read(t, file); got != want {
		t.Errorf("saved:\n%s\nwant:\n%s", got, want)
	}

	// 清空：effort 那一行没了
	a = c.Agents()[0]
	draft.Effort = ""
	if _, err := c.SaveAgent(&a, draft); err != nil {
		t.Fatal(err)
	}
	want = "---\nname: fast\ndescription: 快速检查\nmodel: haiku\ncolor: green\n---\n\n快一点。\n"
	if got := read(t, file); got != want {
		t.Errorf("cleared:\n%s\nwant:\n%s", got, want)
	}

	// 不认得的档位：新填的拒绝，文件里原来就写着、没改动的照原样留着
	a = c.Agents()[0]
	draft.Effort = "turbo"
	if _, err := c.SaveAgent(&a, draft); err == nil || !strings.Contains(err.Error(), "turbo") {
		t.Errorf("bad effort: %v", err)
	}
	if _, err := c.SaveAgent(nil, SubagentDraft{Name: "other", Description: "x", Effort: "turbo"}); err == nil {
		t.Error("bad effort on new agent accepted")
	}
	write(t, file, "---\nname: fast\ndescription: 快速检查\neffort: turbo\n---\n\n快一点。\n")
	a = c.Agents()[0]
	if a.Effort != "turbo" || len(a.ExtraKeys) != 0 {
		t.Fatalf("parsed unknown effort %+v", a)
	}
	if _, err := c.SaveAgent(&a, SubagentDraft{Name: "fast", Description: "改了说明", Effort: "turbo", Prompt: "快一点。"}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, file); !strings.Contains(got, "\neffort: turbo\n") {
		t.Errorf("unknown effort not kept:\n%s", got)
	}
}

// Antigravity 的 Subagent 不管 effort：读出来算不认识的键，保存时原样留着，草稿里带了也不写。
func TestAgyAgentsLeaveEffortAlone(t *testing.T) {
	home := t.TempDir()
	c := New(home).ForHarness("agy")
	file := filepath.Join(home, ".gemini", "config", "agents", "fast.md")
	write(t, file, "---\nname: fast\ndescription: 快速检查\neffort: low\n---\n\n快一点。\n")
	a := c.Agents()[0]
	if a.Effort != "" || !slices.Equal(a.ExtraKeys, []string{"effort"}) {
		t.Fatalf("parsed %+v", a)
	}
	if _, err := c.SaveAgent(&a, SubagentDraft{Name: "fast", Description: "快速检查", Effort: "turbo", Prompt: "快一点。"}); err != nil {
		t.Fatal(err)
	}
	want := "---\nname: fast\ndescription: 快速检查\neffort: low\n---\n\n快一点。\n"
	if got := read(t, file); got != want {
		t.Errorf("saved:\n%s\nwant:\n%s", got, want)
	}
}

// 读出来的 Subagent 带着各工具给人看的叫法：描述里有的用它的叫法（按请求的语言），MCP 工具写成「服务器 · 工具」，别的照名字。
func TestAgentsCarryToolLabels(t *testing.T) {
	home, c := newHost(t)
	write(t, filepath.Join(home, ".claude", "agents", "a.md"),
		"---\nname: a\ndescription: d\ntools: Read, mcp__github__create_issue, mcp__phone, Custom\n---\n\np\n")
	if got := c.Agents()[0].ToolLabels; !slices.Equal(got, []string{"读取文件", "github · create_issue", "phone", "Custom"}) {
		t.Fatalf("叫法 %q", got)
	}
	if got := c.In("en").Agents()[0].ToolLabels; got[0] != "Read files" {
		t.Fatalf("英文的叫法 %q", got)
	}
}

func TestAgyAgentToolsUseYAMLSequence(t *testing.T) {
	home := t.TempDir()
	c := New(home).ForHarness("agy")
	draft := SubagentDraft{Name: "review", Description: "检查", Prompt: "核对", Model: "pro", Tools: []string{"read_file", "grep_search"}}
	file, err := c.SaveAgent(nil, draft)
	if err != nil {
		t.Fatal(err)
	}
	raw := read(t, filepath.Join(home, ".gemini", "config", "agents", file))
	if !strings.Contains(raw, "\ntools:\n  - read_file\n  - grep_search\n") {
		t.Fatalf("Antigravity 要求工具列表：%s", raw)
	}
	if got := c.Agents()[0]; !slices.Equal(got.Tools, draft.Tools) || got.Model != draft.Model {
		t.Fatalf("重新读取子代理：%+v", got)
	}
}

func TestCodexAgentRequiresPrompt(t *testing.T) {
	c := New(t.TempDir()).ForHarness("codex")
	draft := SubagentDraft{Name: "review", Description: "检查", Prompt: " \n "}
	if _, err := c.SaveAgent(nil, draft); err == nil || len(c.Agents()) != 0 {
		t.Fatalf("不应保存没有系统提示词的 Codex 子代理：%v", err)
	}
}

func TestCodexAgentModelAndEffort(t *testing.T) {
	c := New(t.TempDir()).ForHarness("codex")
	draft := SubagentDraft{Name: "review", Description: "检查", Prompt: "检查改动。", Model: "gpt-6.3-astra"}
	var original *Subagent
	for _, effort := range []string{"ultra", "persistent", ""} {
		draft.Effort = effort
		if effort == "" {
			draft.Model = ""
		}
		if _, err := c.SaveAgent(original, draft); err != nil {
			t.Fatal(err)
		}
		original = &c.Agents()[0]
		if original.Model != draft.Model || original.Effort != effort {
			t.Fatalf("保存后模型与强度不符：%+v", original)
		}
	}
}

func TestCodexAgentsTOML(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(home, "repo")
	testfs.PinProjectRoot(t, ws)
	userDir := filepath.Join(home, ".codex", "agents")
	projDir := filepath.Join(ws, ".codex", "agents")
	write(t, filepath.Join(userDir, "reviewer.toml"),
		"name = \"reviewer\"\ndescription = \"审查改动\"\nmodel = \"gpt-5.4\"\nmodel_reasoning_effort = \"high\"\nsandbox_mode = \"read-only\"\ndeveloper_instructions = \"只读审查。\"\n")
	// 同目录下的 .md 不应被 Codex 扫描为子代理
	write(t, filepath.Join(userDir, "ignored.md"), "---\nname: ignored\ndescription: x\n---\n")
	// 项目级 .codex/agents/*.toml 只读列出，同名不覆盖用户级
	write(t, filepath.Join(projDir, "reviewer.toml"),
		"name = \"reviewer\"\ndescription = \"项目同名\"\n")
	write(t, filepath.Join(projDir, "auditor.toml"),
		"name = \"auditor\"\ndescription = \"安全审计\"\nsandbox_mode = \"workspace-write\"\ndeveloper_instructions = \"检查安全。\"\n")

	c := New(home).ForHarness("codex")
	list := c.AgentsIn(ws)
	if len(list) != 2 {
		t.Fatalf("codex agents = %+v, want 2", list)
	}
	u := list[0]
	if u.File != "reviewer.toml" || u.Scope != "user" || u.ReadOnly ||
		u.Name != "reviewer" || u.Description != "审查改动" || u.Model != "gpt-5.4" ||
		u.Effort != "high" || u.Prompt != "只读审查。" || !slices.Equal(u.ExtraKeys, []string{"sandbox_mode"}) {
		t.Fatalf("user agent parsed wrong: %+v", u)
	}
	p := list[1]
	if p.File != ".codex/agents/auditor.toml" || p.Scope != "project" || !p.ReadOnly ||
		p.Name != "auditor" || !slices.Equal(p.ExtraKeys, []string{"sandbox_mode"}) {
		t.Fatalf("project agent parsed wrong: %+v", p)
	}

	// 编辑与改名：保留未知 TOML 键 sandbox_mode，删掉旧 .toml 文件
	savedFile, err := c.SaveAgent(&u, SubagentDraft{
		Name:        "code-reviewer",
		Description: "深度审查",
		Model:       "gpt-5.3-codex",
		Effort:      "xhigh",
		Prompt:      "给出精确结论。",
	})
	if err != nil || savedFile != "code-reviewer.toml" {
		t.Fatalf("SaveAgent = (%q, %v)", savedFile, err)
	}
	if exists(filepath.Join(userDir, "reviewer.toml")) {
		t.Fatal("old toml file kept")
	}
	raw := read(t, filepath.Join(userDir, savedFile))
	if !strings.Contains(raw, "sandbox_mode = 'read-only'") && !strings.Contains(raw, `sandbox_mode = "read-only"`) {
		t.Fatalf("sandbox_mode lost:\n%s", raw)
	}
	reloaded := c.Agents()
	if len(reloaded) != 1 || reloaded[0].Name != "code-reviewer" || reloaded[0].Effort != "xhigh" ||
		!slices.Equal(reloaded[0].ExtraKeys, []string{"sandbox_mode"}) {
		t.Fatalf("reloaded wrong: %+v", reloaded)
	}

	// 新建写出 .toml
	created, err := c.SaveAgent(nil, SubagentDraft{Name: "planner", Description: "拆解任务", Prompt: "先列计划。"})
	if err != nil || created != "planner.toml" {
		t.Fatalf("create toml agent = (%q, %v)", created, err)
	}
	if !exists(filepath.Join(userDir, "planner.toml")) {
		t.Fatal("planner.toml not created")
	}

	// 删除仅允许 .toml，拒绝 .md
	if err := c.DeleteAgent("ignored.md"); err == nil {
		t.Fatal("DeleteAgent accepted .md for codex")
	}
	if err := c.DeleteAgent("planner.toml"); err != nil || exists(filepath.Join(userDir, "planner.toml")) {
		t.Fatalf("DeleteAgent planner.toml failed: %v", err)
	}
}
