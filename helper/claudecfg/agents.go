package claudecfg

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ~/.claude/agents 下的 Subagent 文件：前言写 name、description、model、effort、tools，正文是系统提示词。改写时只重写这几个键，
// 界面不管的键（color、permissionMode、skills……）按原文行留着。Codex 在 TOML 里用 model_reasoning_effort。实测 agy 1.5.20 的
// 自定义代理前言（AgentFrontmatter）只解析 name、description、model、tools、subagent 等字段，不解析 effort，
// define_subagent / invoke_subagent 入参也不含 effort（--effort 仅用于主会话），故 Antigravity（~/.gemini/config/agents）
// 沿用 ExtraKeys 原样留着。

// Subagent 是一个 Subagent 文件。
type Subagent struct {
	File        string   `json:"file"` // 相对 ~/.claude/agents 的路径
	Scope       string   `json:"scope,omitempty"`
	ReadOnly    bool     `json:"readOnly,omitempty"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Model       string   `json:"model"`
	Effort      string   `json:"effort"` // 前言里 effort 的原值，没写为空；不在 sessionproto.EffortLevels 里的也照原样带出来；Antigravity 下总为空
	Tools       []string `json:"tools"`  // null 是没写 tools，可以用全部工具
	// ToolLabels 是 Tools 各自给人看的叫法（同下标，按发请求的客户端的语言，见 sessionproto.HarnessInfo.ToolLabel）
	ToolLabels []string `json:"toolLabels,omitempty"`
	Prompt     string   `json:"prompt"`
	ExtraKeys  []string `json:"extraKeys"` // 界面不管、原样留着的键
	SHA        string   `json:"sha"`       // 读到时内容的 sha256，保存前判断文件在编辑期间有没有被改过
}

// SubagentDraft 是编辑页上的内容。
type SubagentDraft struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Model       string   `json:"model"`
	Effort      string   `json:"effort"` // 空是不写，Subagent 用主对话的模型时沿用会话的思考强度；Antigravity 下不用
	Tools       []string `json:"tools"`  // null 是全部工具
	Prompt      string   `json:"prompt"`
}

var (
	agentKnown       = []string{"name", "description", "model", "effort", "tools"}
	agyAgentKnown    = []string{"name", "description", "model", "tools"}
	agentNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
)

// agentExt 是这个工具的 Subagent 文件扩展名（Codex 为 .toml，其余为 .md）。
func (s *Store) agentExt() string {
	if s.spec.paths.tomlAgents {
		return ".toml"
	}
	return ".md"
}

// ValidAgentName：小写字母、数字和连字符，以字母或数字开头，最长 64。
func ValidAgentName(name string) bool { return agentNamePattern.MatchString(name) }

func (s *Store) agentsRoot() string { return s.spec.paths.agentsDir(s.Home()) }

// Agents 列出用户目录下的 Subagent（含子目录，跟着符号链接走），按路径排。
func (s *Store) Agents() []Subagent { return s.AgentsIn("") }

// AgentsIn 列出 Subagent；若传入 cwd，则一并列出工作区下的项目级 Subagent（标为只读）。
func (s *Store) AgentsIn(cwd string) []Subagent {
	dir := s.agentsRoot()
	out := s.readAgentDir(dir, "", "user", false)
	if cwd != "" && s.spec.paths.workspaceRoot != nil && s.spec.paths.workspaceAgentsRel != "" {
		wsRoot := s.spec.paths.workspaceRoot(cwd, s.Home())
		if wsRoot != "" && wsRoot != s.Home() {
			seen := map[string]bool{}
			for _, a := range out {
				seen[a.Name] = true
			}
			rel := s.spec.paths.workspaceAgentsRel
			for _, a := range s.readAgentDir(wsRoot+"/"+rel, rel+"/", "project", true) {
				if !seen[a.Name] {
					out = append(out, a)
				}
			}
		}
	}
	var info *sessionproto.HarnessInfo // 有 Subagent 写了工具时才按语言说一遍描述
	for i, a := range out {
		if len(a.Tools) == 0 {
			continue
		}
		if info == nil {
			said := s.spec.Info().In(s.lang)
			info = &said
		}
		out[i].ToolLabels = make([]string, len(a.Tools))
		for j, t := range a.Tools {
			out[i].ToolLabels[j] = info.ToolLabel(t)
		}
	}
	return out
}

func (s *Store) decodeAgent(file string, data []byte) Subagent {
	paths := s.spec.paths
	if paths.tomlAgents {
		return parseTOMLAgent(file, data, paths.agentKeys)
	}
	return parseAgent(file, string(data), paths.agentKeys)
}

func (s *Store) readAgentDir(dir, filePrefix, scope string, readOnly bool) []Subagent {
	out := []Subagent{}
	for _, rel := range agentFilesExt(dir, "", 0, s.agentExt()) {
		data, size, ok := readHead(dir+"/"+rel, MaxText+1)
		if !ok || size > MaxText {
			continue
		}
		a := s.decodeAgent(filePrefix+rel, data)
		// Codex 通过省略 model 继承模型。中转可以提供名为 inherit 的真实模型。
		if s.spec.paths.tomlAgents && a.Model == "inherit" && !s.relayActive() {
			a.Model = ""
		}
		a.Scope = scope
		a.ReadOnly = readOnly
		a.SHA = sha256Hex(data)
		out = append(out, a)
	}
	return out
}

// agentFiles 是 dir/rel 下的 .md（相对 dir），排好序；最多往下 8 层（防符号链接成环）。
func agentFiles(dir, rel string, depth int) []string {
	return agentFilesExt(dir, rel, depth, ".md")
}

func agentFilesExt(dir, rel string, depth int, ext string) []string {
	if depth > 8 {
		return nil
	}
	entries, _ := os.ReadDir(filepath.Join(dir, rel))
	var out []string
	for _, e := range entries {
		name := path.Join(rel, e.Name())
		st, err := os.Stat(filepath.Join(dir, name))
		switch {
		case err != nil:
		case st.IsDir():
			out = append(out, agentFilesExt(dir, name, depth+1, ext)...)
		case st.Mode().IsRegular() && strings.HasSuffix(name, ext):
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// parseTOMLAgent 读取 Codex 的 .toml 子代理定义：映射标准字段，保留其余未知 TOML 键到 ExtraKeys。
func parseTOMLAgent(file string, data []byte, known []string) Subagent {
	o, err := parseTOMLObject(data)
	if err != nil {
		return Subagent{File: file}
	}
	a := Subagent{
		File:        file,
		Name:        nonBlank(o, "name"),
		Description: nonBlank(o, "description"),
		Model:       nonBlank(o, "model"),
		Effort:      nonBlank(o, "model_reasoning_effort"),
		Prompt:      strings.Trim(nonBlank(o, "developer_instructions"), "\n"),
	}
	for _, k := range o.keys {
		if !slices.Contains(known, k) {
			a.ExtraKeys = append(a.ExtraKeys, k)
		}
	}
	return a
}

// parseAgent 读出一个 Subagent 文件；known 是这个工具改写的键，别的键进 ExtraKeys。
func parseAgent(file, text string, known []string) Subagent {
	frontText, body, _ := splitFront(text)
	meta := parseFront(frontText)
	a := Subagent{
		File: file, Name: meta.get("name"), Model: meta.get("model"), Prompt: strings.Trim(body, "\n"),
		// 有的文件把换行写成字面上的 \n
		Description: strings.ReplaceAll(meta.get("description"), `\n`, "\n"),
	}
	if slices.Contains(known, "effort") {
		a.Effort = meta.get("effort")
	}
	if v, ok := meta.values["tools"]; ok && v.fields == nil {
		a.Tools = []string{}
		if v.isList {
			a.Tools = append(a.Tools, v.items...)
		} else {
			for _, t := range strings.Split(v.text, ",") {
				if t = strings.TrimSpace(t); t != "" {
					a.Tools = append(a.Tools, t)
				}
			}
		}
	}
	for _, k := range meta.keys {
		if !slices.Contains(known, k) {
			a.ExtraKeys = append(a.ExtraKeys, k)
		}
	}
	return a
}

// draftProblem 是草稿的名字和说明的问题，tool 是说明里提到的工具名；没问题时为 nil。
func draftProblem(d SubagentDraft, tool string) error {
	switch {
	case !ValidAgentName(d.Name):
		return locales.Err("cfgAgentBadName")
	case strings.TrimSpace(d.Description) == "":
		return locales.Err("cfgAgentNoDescription", "tool", tool)
	}
	return nil
}

// relativeProblemFor：相对路径不出 agents 目录、以指定扩展名（.md 或 .toml）结尾才能动。
func relativeProblemFor(file, ext string) error {
	bad := file == "" || strings.HasPrefix(file, "/") || !strings.HasSuffix(file, ext) || hasControl(file)
	for _, p := range strings.Split(file, "/") {
		if p == "" || p == "." || p == ".." || strings.HasPrefix(p, ".") {
			bad = true
		}
	}
	if bad {
		return locales.Err("cfgAgentNotEditable")
	}
	return nil
}

// agentTargetFor：编辑时放在原文件所在的子目录里，文件名跟着名字走；新建放在 agents 目录下。
func agentTargetFor(original, name, ext string) string {
	if i := strings.LastIndexByte(original, '/'); i > 0 {
		return original[:i] + "/" + name + ext
	}
	return name + ext
}

// effortProblem：思考强度只能不写或是合法档位；文件里原来写的别的值没改动时照原样留着。
func (s *Store) effortProblem(effort, originalText string) error {
	if effort == "" || !s.spec.Caps().SubagentEffort || sessionproto.ValidAgentEffort(s.spec.Name(), effort) {
		return nil
	}
	if s.decodeAgent("", []byte(originalText)).Effort == effort {
		return nil
	}
	return locales.Err("cfgAgentBadEffort", "value", effort)
}

// renderTOMLAgent 按草稿更新 Codex 的 .toml 子代理定义，保留原文件中的未知键（如 sandbox_mode）。
func renderTOMLAgent(d SubagentDraft, original string) ([]byte, error) {
	if strings.TrimSpace(d.Prompt) == "" {
		return nil, locales.Err("cfgAgentNoPrompt")
	}
	o, err := parseTOMLObject([]byte(original))
	if err != nil {
		return nil, locales.Err("cfgAgentInvalidToml")
	}
	o.set("name", strings.TrimSpace(d.Name))
	o.set("description", strings.TrimSpace(d.Description))
	setOrDelete(o, "model", optional(strings.TrimSpace(d.Model)))
	setOrDelete(o, "model_reasoning_effort", optional(strings.TrimSpace(d.Effort)))
	o.set("developer_instructions", strings.Trim(d.Prompt, "\n"))
	return renderTOML(o)
}

// renderAgent 拼出文件内容，从原文件保留不认识的键。
func renderAgent(d SubagentDraft, original string, paths harnessPaths) string {
	known := paths.agentKeys
	lines := []string{"---", "name: " + strings.TrimSpace(d.Name), "description: " + yamlValue(strings.TrimSpace(d.Description))}
	if m := strings.TrimSpace(d.Model); m != "" {
		lines = append(lines, "model: "+yamlValue(m))
	}
	if e := strings.TrimSpace(d.Effort); e != "" && slices.Contains(known, "effort") {
		lines = append(lines, "effort: "+yamlValue(e))
	}
	if d.Tools != nil {
		var cleaned []string
		for _, t := range d.Tools {
			if t = strings.TrimSpace(t); t != "" {
				cleaned = append(cleaned, t)
			}
		}
		if len(cleaned) == 0 {
			lines = append(lines, "tools: []")
		} else if paths.agentToolsList {
			lines = append(lines, "tools:")
			for _, tool := range cleaned {
				lines = append(lines, "  - "+yamlValue(tool))
			}
		} else {
			lines = append(lines, "tools: "+yamlValue(strings.Join(cleaned, ", ")))
		}
	}
	if frontText, _, ok := splitFront(original); ok {
		for _, b := range frontBlocks(frontText) {
			if b.key == "tools" && paths.agentToolsList {
				// 编辑工具列表时保留独立注释，包括附在列表末尾的文件说明。
				for _, line := range b.lines[1:] {
					if strings.HasPrefix(strings.TrimSpace(line), "#") {
						lines = append(lines, line)
					}
				}
			} else if !slices.Contains(known, b.key) && strings.TrimSpace(strings.Join(b.lines, "")) != "" {
				lines = append(lines, b.lines...)
			}
		}
	}
	lines = append(lines, "---")
	return strings.Join(lines, "\n") + "\n\n" + strings.Trim(d.Prompt, "\n") + "\n"
}

// SaveAgent 保存一个 Subagent，original 为 nil 是新建；改了名字时旧文件删掉。返回保存后的文件（相对用户 agents 目录）。
func (s *Store) SaveAgent(original *Subagent, d SubagentDraft) (string, error) {
	d.Name, d.Effort = strings.TrimSpace(d.Name), strings.TrimSpace(d.Effort)
	if err := draftProblem(d, s.spec.DisplayName()); err != nil {
		return "", err
	}
	ext := s.agentExt()
	if original != nil {
		if original.ReadOnly {
			return "", locales.Err("cfgAgentNotEditable")
		}
		if err := relativeProblemFor(original.File, ext); err != nil {
			return "", err
		}
	}
	dir := s.agentsRoot()
	target := agentTargetFor("", d.Name, ext)
	storeMu.Lock()
	defer storeMu.Unlock()
	var originalText string
	expected, removeAfter := "-", ""
	if original != nil {
		target = agentTargetFor(original.File, d.Name, ext)
		doc, err := load(dir+"/"+original.File, MaxText)
		if err != nil {
			return "", err
		}
		if !doc.Exists || original.SHA != "" && doc.SHA != original.SHA {
			return "", locales.Err("cfgAgentChanged", "tool", s.spec.DisplayName())
		}
		originalText = doc.Content
		if target == original.File {
			expected = doc.SHA
		} else {
			removeAfter = dir + "/" + original.File
		}
	}
	if err := s.effortProblem(d.Effort, originalText); err != nil {
		return "", err
	}
	var payload []byte
	if s.spec.paths.tomlAgents {
		var err error
		payload, err = renderTOMLAgent(d, originalText)
		if err != nil {
			return "", err
		}
	} else {
		payload = []byte(renderAgent(d, originalText, s.spec.paths))
	}
	_, err := storeFileLocked(dir+"/"+target, payload, expected, removeAfter, false)
	if err == ErrConflict {
		if expected != "-" {
			return "", locales.Err("cfgAgentChanged", "tool", s.spec.DisplayName())
		}
		return "", locales.Err("cfgAgentExists", "name", d.Name)
	}
	return target, err
}

// DeleteAgent 删掉一个 Subagent 文件。
func (s *Store) DeleteAgent(file string) error {
	if err := relativeProblemFor(file, s.agentExt()); err != nil {
		return err
	}
	storeMu.Lock()
	defer storeMu.Unlock()
	if err := os.Remove(s.agentsRoot() + "/" + file); err != nil && !os.IsNotExist(err) {
		return locales.Err("cfgDeleteFailed", "reason", pathReason(err))
	}
	return nil
}
