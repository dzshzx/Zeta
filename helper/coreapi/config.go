package coreapi

import (
	"context"
	"errors"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 这一组是 config.* 方法：读写那台主机上 Claude Code 自己的配置（~/.claude、~/.claude.json），
// 逻辑在 helper/claudecfg，结果类型照它的 JSON。要按工作目录找的（记忆的默认项目、MCP 的本地配置、权限页列的 MCP 服务器）
// 由调用方给 cwd（设备的默认工作目录），空串是那边的家目录。标「慢」的要跑 claude 或连 MCP 服务器，十几秒到一分钟。

// ModelCatalog 是生效中转和它的默认模型、模型列表。没有生效中转时三个字段都为空。
type ModelCatalog = sessionproto.ModelCatalog

// ModelCatalog 读生效中转的模型目录（config.models.read）。拉取失败时仍返回中转和默认模型。
func (cl *Client) ModelCatalog(ctx context.Context) (ModelCatalog, error) {
	return get[ModelCatalog](ctx, cl.c, "config.models.read", nil)
}

// Defaults 是一台主机上新对话的默认值，生效中转的模型优先于 ~/.claude/settings.json 的模型。
type Defaults struct {
	Model              string        `json:"model"`                        // 空是 Claude Code 内置的默认模型
	PermissionMode     string        `json:"permissionMode"`               // 空是逐项确认；Antigravity 是 default、acceptEdits、plan、auto 之一
	Efforts            []ModelEffort `json:"efforts"`                      // 按模型存的思考强度
	Effort             string        `json:"effort"`                       // 没单独设的模型用的那一档
	CompactWindow      int64         `json:"compactWindow"`                // 上下文窗口（token 数），0 是按模型的
	AutoCompactEnabled *bool         `json:"autoCompactEnabled,omitempty"` // settings.json 的 autoCompactEnabled；nil 表示未显式设置
	// ToolPermission 只有 Antigravity 有：默认工具放行（request-review、proceed-in-sandbox、always-proceed、strict），
	// Claude Code 为空。是 always-proceed 时各对话的「本对话全部放行」开着且关不掉
	ToolPermission string `json:"toolPermission,omitempty"`
	// AutoCompactTokenLimit 与 AutoCompactTokenLimitScope 只有 Codex CLI 有。
	AutoCompactTokenLimit      int64  `json:"autoCompactTokenLimit,omitempty"`
	AutoCompactTokenLimitScope string `json:"autoCompactTokenLimitScope,omitempty"`

	// 仅 Codex 使用。比例为 0 时使用默认阈值或外部指定的固定值。
	CompactWindowMin   int64                            `json:"compactWindowMin,omitempty"`
	AutoCompactPercent int                              `json:"autoCompactPercent,omitempty"`
	AutoCompactChoices []sessionproto.AutoCompactChoice `json:"autoCompactChoices,omitempty"`
	// PermissionFields 是 HarnessInfo.PermissionFields 各项现在的值，没设的是 Zeta 用的默认值
	PermissionFields map[string]string `json:"permissionFields,omitempty"`
	// Speed 只有 Codex CLI 有：默认速度档（sessionproto.SpeedStandard 等），没设时为空。
	Speed string `json:"speed,omitempty"`
}

// ModelEffort 是按模型存的一档思考强度。
type ModelEffort struct {
	Model string `json:"model"`
	Level string `json:"level"`
}

// MinCompactWindow 是 Claude Code 肯认的最小上下文窗口，核心不写比它小的（helper/claudecfg.MinCompactWindow）。
const MinCompactWindow = 100_000

// Defaults 读新对话的默认值（config.defaults.read）。
func (cl *Client) Defaults(ctx context.Context) (Defaults, error) {
	return get[Defaults](ctx, cl.c, "config.defaults.read", nil)
}

// SetDefaultModel 设默认模型（config.defaults.setModel）。有生效中转时只改中转，空值继承用户级默认。
func (cl *Client) SetDefaultModel(ctx context.Context, model string) (Defaults, error) {
	return get[Defaults](ctx, cl.c, "config.defaults.setModel", params{"value": model})
}

// SetDefaultPermissionMode 设默认权限模式（config.defaults.setPermissionMode）。
func (cl *Client) SetDefaultPermissionMode(ctx context.Context, mode string) (Defaults, error) {
	return get[Defaults](ctx, cl.c, "config.defaults.setPermissionMode", params{"value": mode})
}

// SetPermissionField 设工具描述里 permission_fields 的一项（config.defaults.setPermissionField）。
func (cl *Client) SetPermissionField(ctx context.Context, key, value string) (Defaults, error) {
	return get[Defaults](ctx, cl.c, "config.defaults.setPermissionField", params{"key": key, "value": value})
}

// SetDefaultToolPermission 设 Antigravity 的默认工具放行（config.defaults.setToolPermission）；Claude Code 答出错。
func (cl *Client) SetDefaultToolPermission(ctx context.Context, value string) (Defaults, error) {
	return get[Defaults](ctx, cl.c, "config.defaults.setToolPermission", params{"value": value})
}

// SetDefaultEffort 设默认思考强度：model 是完整模型 ID，空是没单独设的模型共用的那一档；level 空是删掉（config.defaults.setEffort）。
func (cl *Client) SetDefaultEffort(ctx context.Context, model, level string) (Defaults, error) {
	return get[Defaults](ctx, cl.c, "config.defaults.setEffort", params{"model": model, "value": level})
}

// SetDefaultSpeed 设 Codex 的默认速度档（config.defaults.setSpeed）；空是删掉，按标准。
func (cl *Client) SetDefaultSpeed(ctx context.Context, value string) (Defaults, error) {
	return get[Defaults](ctx, cl.c, "config.defaults.setSpeed", params{"value": value})
}

// SetCompactWindow 设上下文窗口（token 数）；0 是按模型的（config.defaults.setCompactWindow）。
func (cl *Client) SetCompactWindow(ctx context.Context, tokens int64) (Defaults, error) {
	return get[Defaults](ctx, cl.c, "config.defaults.setCompactWindow", params{"value": tokens})
}

// SetAutoCompactEnabled 写入远端 settings.json 的 autoCompactEnabled（config.defaults.setAutoCompact）。
func (cl *Client) SetAutoCompactEnabled(ctx context.Context, enabled bool) (Defaults, error) {
	return get[Defaults](ctx, cl.c, "config.defaults.setAutoCompact", params{"value": enabled})
}

// SetAutoCompactLimit 设置自动压缩比例，0 表示恢复默认。
func (cl *Client) SetAutoCompactLimit(ctx context.Context, percent int) (Defaults, error) {
	return get[Defaults](ctx, cl.c, "config.defaults.setAutoCompactLimit", params{"percent": percent})
}

// SetAutoCompactScope 只更新计数范围。
func (cl *Client) SetAutoCompactScope(ctx context.Context, scope string) (Defaults, error) {
	return get[Defaults](ctx, cl.c, "config.defaults.setAutoCompactLimit", params{"scope": scope})
}

// ConfigFile 是一个配置文件在不在、多大。
type ConfigFile struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	Size   int64  `json:"size"`
}

// MemoryProject 是记忆页上可选的一个项目。
type MemoryProject struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Count   int    `json:"count"`
	Default bool   `json:"default"`
}

// MemoryEntry 是一条自动记忆。
type MemoryEntry struct {
	Path        string `json:"path"`
	FileName    string `json:"fileName"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Type        string `json:"type"`
	Size        int64  `json:"size"`
}

// Memory 是记忆页的内容。
type Memory struct {
	AutoMemory   bool            `json:"autoMemory"`
	AutoDream    bool            `json:"autoDream,omitempty"`
	ForcedOff    bool            `json:"forcedOff"`
	CustomDir    string          `json:"customDir"`
	Instructions ConfigFile      `json:"instructions"`
	Projects     []MemoryProject `json:"projects"`
	Selected     string          `json:"selected"`
	Dir          string          `json:"dir"`
	Index        *ConfigFile     `json:"index"`
	Files        []MemoryEntry   `json:"files"`
}

// Memory 读记忆页：cwd 是默认工作目录，project 空是它所在的项目（config.memory.read）。
func (cl *Client) Memory(ctx context.Context, cwd, project string) (Memory, error) {
	return get[Memory](ctx, cl.c, "config.memory.read", params{"cwd": cwd, "project": project})
}

// Document 是读到的一个文本文件；SHA 是读到时的版本。
type Document struct {
	Content string `json:"content"`
	SHA     string `json:"sha"`
	Exists  bool   `json:"exists"`
}

// MaxMemoryFile 是记忆页上的文件能写多大，核心不写更大的（helper/claudecfg.MaxText）。
const MaxMemoryFile = 1 << 20

// ReadMemoryFile 读记忆页上的一个文件：只认 CLAUDE.md 和记忆目录里的 .md（config.memory.readFile）。
func (cl *Client) ReadMemoryFile(ctx context.Context, path string) (Document, error) {
	return get[Document](ctx, cl.c, "config.memory.readFile", params{"path": path})
}

// ErrConflict：文件在编辑期间被别人改过了（多半是 Claude 在对话里改的），这次没写。
var ErrConflict = errors.New("文件在编辑期间被改过了")

// WriteMemoryFile 写记忆页上的一个文件，返回新版本。sha 是读到时的版本（原来不存在时为空）；force 时不比对直接覆盖。
// 被别人改过时返回 ErrConflict，什么都没写（config.memory.writeFile）。
func (cl *Client) WriteMemoryFile(ctx context.Context, path, content, sha string, force bool) (string, error) {
	r, err := get[struct {
		SHA      string `json:"sha"`
		Conflict bool   `json:"conflict"`
	}](ctx, cl.c, "config.memory.writeFile", params{"path": path, "content": content, "sha": sha, "force": force})
	if err != nil {
		return "", err
	}
	if r.Conflict {
		return "", ErrConflict
	}
	return r.SHA, nil
}

// DeleteMemory 删一条记忆，连同 MEMORY.md 里指向它的那一行（config.memory.delete）。
func (cl *Client) DeleteMemory(ctx context.Context, path string) error {
	return call(ctx, cl.c, "config.memory.delete", params{"path": path})
}

// SetAutoMemory 打开或关掉自动记忆（config.memory.setAuto）。
func (cl *Client) SetAutoMemory(ctx context.Context, on bool) error {
	return call(ctx, cl.c, "config.memory.setAuto", params{"on": on})
}

// SetAutoDream 打开或关掉自动整理记忆（config.memory.setAutoDream）。
func (cl *Client) SetAutoDream(ctx context.Context, on bool) error {
	return call(ctx, cl.c, "config.memory.setAutoDream", params{"on": on})
}

// Skill 是用户装的一个 Skill。
type Skill struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	Valid       bool   `json:"valid"`
}

// SyncedSkill 是账号同步的一个 Skill。
type SyncedSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

// Skills 是 Skills 页的内容。
type Skills struct {
	User   []Skill       `json:"user"`
	Synced []SyncedSkill `json:"synced"`
}

// SkillImport 是装 Skill 的结果；Exists 时什么都没装，要用户确认替换。
type SkillImport struct {
	Name                string `json:"name"`
	Exists              bool   `json:"exists"`
	ExistingDescription string `json:"existingDescription"`
	Replaced            bool   `json:"replaced"`
	Enabled             bool   `json:"enabled"`
}

// MaxSkillZip 是能导入的 ZIP 的上限：经 serve 的一行最长 64 MiB，base64 以后要放得下。
const MaxSkillZip = 45 << 20

// Skills 读 Skills 页（config.skills.list）。
func (cl *Client) Skills(ctx context.Context) (Skills, error) {
	return get[Skills](ctx, cl.c, "config.skills.list", nil)
}

// ImportSkill 从 ZIP 装一个 Skill；replace 时替换同名的（config.skills.import）。超过 MaxSkillZip 的不发。
func (cl *Client) ImportSkill(ctx context.Context, fileName string, zip []byte, replace bool) (SkillImport, error) {
	if len(zip) > MaxSkillZip {
		return SkillImport{}, locales.Err("errSkillZipTooBig")
	}
	return get[SkillImport](ctx, cl.c, "config.skills.import", params{"fileName": fileName, "zip": zip, "replace": replace})
}

// SetSkillEnabled 启用或停用一个 Skill（写 skillOverrides，和 Claude Code 里 /skills 一样；config.skills.setEnabled）。
func (cl *Client) SetSkillEnabled(ctx context.Context, s Skill, enabled bool) error {
	return call(ctx, cl.c, "config.skills.setEnabled", params{"name": s.Name, "title": s.Title, "enabled": enabled})
}

// DeleteSkill 删掉一个 Skill 的文件夹（config.skills.delete）。
func (cl *Client) DeleteSkill(ctx context.Context, name string) error {
	return call(ctx, cl.c, "config.skills.delete", params{"name": name})
}

// Subagent 是 ~/.claude/agents 下的一个 Subagent 文件。
type Subagent struct {
	File        string   `json:"file"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Model       string   `json:"model"`
	Effort      string   `json:"effort"` // 前言里 effort 的原值，没写为空
	Tools       []string `json:"tools"`  // nil 是全部工具
	// ToolLabels 是 Tools 各自给人看的叫法（同下标），核心按这条连接的语言给
	ToolLabels []string `json:"toolLabels,omitempty"`
	Prompt     string   `json:"prompt"`
	ExtraKeys  []string `json:"extraKeys"`
	SHA        string   `json:"sha"`
}

// SubagentDraft 是编辑页上的内容。
type SubagentDraft struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Model       string   `json:"model"`
	Effort      string   `json:"effort"` // 空是不写
	Tools       []string `json:"tools"`  // nil 是全部工具
	Prompt      string   `json:"prompt"`
}

// Agents 列出 ~/.claude/agents 下的 Subagent（config.agents.list）。
func (cl *Client) Agents(ctx context.Context) ([]Subagent, error) {
	return get[[]Subagent](ctx, cl.c, "config.agents.list", nil)
}

// SaveAgent 保存；original 是编辑前读到的那一项，nil 是新建。返回保存后的文件（config.agents.save）。
func (cl *Client) SaveAgent(ctx context.Context, original *Subagent, d SubagentDraft) (string, error) {
	r, err := get[struct {
		File string `json:"file"`
	}](ctx, cl.c, "config.agents.save", params{"original": original, "draft": d})
	return r.File, err
}

// DeleteAgent 删掉一个 Subagent 文件（config.agents.delete）。
func (cl *Client) DeleteAgent(ctx context.Context, file string) error {
	return call(ctx, cl.c, "config.agents.delete", params{"file": file})
}

// Behavior 是规则所在的表：allow、ask、deny；空是没设（按权限模式走）。
type Behavior string

const (
	Allow Behavior = "allow"
	Ask   Behavior = "ask"
	Deny  Behavior = "deny"
)

// Rule 是一条规则和它所在的表。
type Rule struct {
	Behavior Behavior `json:"behavior"`
	Text     string   `json:"rule"`
}

// RuleView 是页面上的一条规则；Malformed 是括号不配对，Claude Code 认不出。
type RuleView struct {
	Rule
	Malformed bool `json:"malformed"`
}

// ToolState 是一个工具（或一个 MCP 服务器）的状态。
type ToolState struct {
	Behavior  Behavior `json:"behavior"`
	Inherited bool     `json:"inherited"` // 来自整个 MCP 服务器的规则
	Specific  []Rule   `json:"specific"`  // 带参数的规则
}

// ToolView 是一个工具一行；More 的收在“更多内置工具”里。State 是生效的状态（MCP 工具算上整个服务器的设置），Own 是它
// 自己那条规则（下拉里显示的），改的时候把 Rule 交给 SetToolPermission。
type ToolView struct {
	Name    string    `json:"name"`
	Label   string    `json:"label"`
	Example string    `json:"example"`
	Rule    string    `json:"rule"`
	Own     Behavior  `json:"own"`
	More    bool      `json:"more"`
	State   ToolState `json:"state"`
}

// BulkChange 是一键开启或关闭会加、删的规则以及核心按客户端语言生成的确认弹窗摘要。
type BulkChange struct {
	Add     []Rule `json:"add"`
	Remove  []Rule `json:"remove"`
	Summary string `json:"summary,omitempty"`
}

// Empty：已经全是那个状态。
func (c BulkChange) Empty() bool { return len(c.Add) == 0 && len(c.Remove) == 0 }

// BulkPair 是一组工具开启、关闭各会怎么改。
type BulkPair struct {
	Enable  BulkChange `json:"enable"`
	Disable BulkChange `json:"disable"`
}

// ServerView 是一个 MCP 服务器整体的设置。
type ServerView struct {
	Name  string    `json:"name"`
	Rule  string    `json:"rule"` // 整个服务器的规则名 mcp__服务器，设整个服务器时交给 SetToolPermission
	Scope string    `json:"scope"`
	OAuth bool      `json:"oauth"`
	State ToolState `json:"state"`
	Bulk  BulkPair  `json:"bulk"`
}

// AutoModeConfig 是 Claude Code settings.json 顶层的 autoMode 规则集。
type AutoModeConfig struct {
	Allow       []string `json:"allow,omitempty"`
	Environment []string `json:"environment,omitempty"`
	HardDeny    []string `json:"hard_deny,omitempty"`
	SoftDeny    []string `json:"soft_deny,omitempty"`
}

// Permissions 是工具权限页，由核心按规则算好。
type Permissions struct {
	Version                      string          `json:"version,omitempty"` // 持久化权限配置内容哈希
	Rules                        []RuleView      `json:"rules"`
	Builtin                      []ToolView      `json:"builtin"`
	BuiltinBulk                  BulkPair        `json:"builtinBulk"`
	Servers                      []ServerView    `json:"servers"`
	ServerTools                  []ToolView      `json:"serverTools"`
	Focus                        *ServerView     `json:"focus"` // 给了 Server 时它整体的设置；不在配置里的服务器也有
	AutoMode                     *AutoModeConfig `json:"autoMode,omitempty"`
	AdditionalDirectories        []string        `json:"additionalDirectories,omitempty"`
	DisableBypassPermissionsMode string          `json:"disableBypassPermissionsMode,omitempty"`
}

// PermissionGroup 是一键开关的一组：内置工具（Tools）或一个 MCP 服务器（Server）。
type PermissionGroup struct {
	Tools  []string `json:"tools,omitempty"`
	Server string   `json:"server,omitempty"`
}

// BuiltinGroup 是页面上的全部内置工具。
func (p Permissions) BuiltinGroup() PermissionGroup {
	var names []string
	for _, t := range p.Builtin {
		names = append(names, t.Name)
	}
	return PermissionGroup{Tools: names}
}

// PermissionView 是权限方法都带的、决定返回的页面怎么算：按 Cwd 列 MCP 服务器；Server 不空时另算它的 Tools 的状态；
// ExpectedVersion 不空时要求持久化权限内容版本一致才写入。
type PermissionView struct {
	Cwd             string
	Server          string
	Tools           []string
	ExpectedVersion string
}

func (v PermissionView) params(p params) params {
	p["cwd"], p["server"], p["tools"] = v.Cwd, v.Server, v.Tools
	if v.ExpectedVersion != "" {
		p["expectedVersion"] = v.ExpectedVersion
	}
	return p
}

// Permissions 读工具权限页（config.permissions.read）。
func (cl *Client) Permissions(ctx context.Context, v PermissionView) (Permissions, error) {
	return get[Permissions](ctx, cl.c, "config.permissions.read", v.params(params{}))
}

// SetToolPermission 把整个工具（或整个 MCP 服务器 mcp__xxx）设成 b，空是去掉（config.permissions.setTool）。
func (cl *Client) SetToolPermission(ctx context.Context, v PermissionView, tool string, b Behavior) (Permissions, error) {
	return get[Permissions](ctx, cl.c, "config.permissions.setTool", v.params(params{"tool": tool, "behavior": b}))
}

// AddPermissionRule 加一条规则（config.permissions.add）。
func (cl *Client) AddPermissionRule(ctx context.Context, v PermissionView, r Rule) (Permissions, error) {
	return get[Permissions](ctx, cl.c, "config.permissions.add", v.params(params{"behavior": r.Behavior, "rule": r.Text}))
}

// RemovePermissionRule 删一条规则（config.permissions.remove）。
func (cl *Client) RemovePermissionRule(ctx context.Context, v PermissionView, r Rule) (Permissions, error) {
	return get[Permissions](ctx, cl.c, "config.permissions.remove", v.params(params{"behavior": r.Behavior, "rule": r.Text}))
}

// ReplacePermissionRule 把 old 换成 nw；old 已经不在了时出错（config.permissions.replace）。
func (cl *Client) ReplacePermissionRule(ctx context.Context, v PermissionView, old, nw Rule) (Permissions, error) {
	return get[Permissions](ctx, cl.c, "config.permissions.replace", v.params(params{"old": old, "new": nw}))
}

// SetPermissionGroup 一键开启或关闭一组工具（config.permissions.bulk）。
func (cl *Client) SetPermissionGroup(ctx context.Context, v PermissionView, g PermissionGroup, enable bool) (Permissions, error) {
	return get[Permissions](ctx, cl.c, "config.permissions.bulk", v.params(params{"group": g, "enable": enable}))
}

// SetAutoMode 更新 Claude Code 的 autoMode 规则集（config.permissions.setAutoMode）。
func (cl *Client) SetAutoMode(ctx context.Context, v PermissionView, cfg *AutoModeConfig) (Permissions, error) {
	return get[Permissions](ctx, cl.c, "config.permissions.setAutoMode", v.params(params{"autoMode": cfg}))
}

// SetAdditionalDirectories 更新 Claude Code 的 permissions.additionalDirectories（config.permissions.setAdditionalDirectories）。
func (cl *Client) SetAdditionalDirectories(ctx context.Context, v PermissionView, dirs []string) (Permissions, error) {
	return get[Permissions](ctx, cl.c, "config.permissions.setAdditionalDirectories", v.params(params{"directories": dirs}))
}

// SetDisableBypassPermissions 更新 Claude Code 的 permissions.disableBypassPermissionsMode（config.permissions.setDisableBypassPermissions）。
func (cl *Client) SetDisableBypassPermissions(ctx context.Context, v PermissionView, value string) (Permissions, error) {
	return get[Permissions](ctx, cl.c, "config.permissions.setDisableBypassPermissions", v.params(params{"value": value}))
}

// McpServer 是配置里的一个 MCP 服务器：密钥都只说有没有。
type McpServer struct {
	Name       string    `json:"name"`
	Scope      string    `json:"scope"` // user、local、project
	Type       string    `json:"type"`  // http、sse、stdio…
	URL        string    `json:"url"`
	Command    string    `json:"command"`
	Args       []string  `json:"args"`
	EnvKeys    []string  `json:"envKeys"`
	HeaderKeys []string  `json:"headerKeys"`
	Bearer     bool      `json:"bearer"`
	AuthHeader bool      `json:"authHeader"`
	OAuth      bool      `json:"oauth"`
	ShadowedBy string    `json:"shadowedBy"` // 被优先级更高的范围里的同名服务器盖住
	Disabled   bool      `json:"disabled,omitempty"`
	State      *McpState `json:"state,omitempty"` // 配置层已确定的展示终态（如 shadowed）
}

// Key 是它在 McpStatus.Servers 里的键。
func (s McpServer) Key() string { return s.Scope + "/" + s.Name }

// McpState 是健康检查报的状态。
type McpState struct {
	State string `json:"state"`
	Issue string `json:"issue"`
}

// McpConnector 是 Claude 账号的连接器：Name 是原名（claude.ai Gmail），Label 是给人看的（Gmail）。
type McpConnector struct {
	Name  string   `json:"name"`
	Label string   `json:"label"`
	State McpState `json:"state"`
}

// McpStatus 是健康检查的结果。
type McpStatus struct {
	Servers    map[string]McpState `json:"servers"`
	Connectors []McpConnector      `json:"connectors"`
}

// McpTool 是 MCP 服务器的一个工具。
type McpTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// McpServerBudget 是单个 MCP 服务器对当前工具数预算的贡献（config.mcp.tool_budget）。
type McpServerBudget struct {
	Name           string `json:"name"`
	Scope          string `json:"scope"`
	Enabled        bool   `json:"enabled"`
	RawCount       int    `json:"rawCount"`
	EffectiveCount int    `json:"effectiveCount"`
	Known          bool   `json:"known"`
	Source         string `json:"source"`
	Error          string `json:"error,omitempty"`
}

// McpToolBudget 是当前工具（尤其 Codex 的 128 上限）下各 MCP 服务器工具总数的预算统计（config.mcp.tool_budget）。
type McpToolBudget struct {
	Harness        string            `json:"harness"`
	Limit          int               `json:"limit"`
	CautionAt      int               `json:"cautionAt"`
	WarningAt      int               `json:"warningAt"`
	TotalTools     int               `json:"totalTools"`
	UnknownServers int               `json:"unknownServers"`
	Level          string            `json:"level"`
	Servers        []McpServerBudget `json:"servers"`
}

// McpServers 列出 cwd 下看得到的服务器（config.mcp.list）。
func (cl *Client) McpServers(ctx context.Context, cwd string) ([]McpServer, error) {
	return get[[]McpServer](ctx, cl.c, "config.mcp.list", params{"cwd": cwd})
}

// McpToolBudget 查询当前工具下已配置 MCP 服务器的工具数预算统计（config.mcp.tool_budget）。
func (cl *Client) McpToolBudget(ctx context.Context, cwd string, refresh bool) (McpToolBudget, error) {
	p := params{"cwd": cwd}
	if refresh {
		p["refresh"] = true
	}
	return get[McpToolBudget](ctx, cl.c, "config.mcp.tool_budget", p)
}

// McpStatus 逐个连接做健康检查（慢；config.mcp.status）。
func (cl *Client) McpStatus(ctx context.Context, cwd string) (McpStatus, error) {
	return get[McpStatus](ctx, cl.c, "config.mcp.status", params{"cwd": cwd})
}

func serverParams(cwd string, s McpServer) params {
	return params{"cwd": cwd, "scope": s.Scope, "name": s.Name}
}

// McpTools 连上服务器 s 取工具清单（慢；config.mcp.tools）。
func (cl *Client) McpTools(ctx context.Context, cwd string, s McpServer) ([]McpTool, error) {
	return get[[]McpTool](ctx, cl.c, "config.mcp.tools", serverParams(cwd, s))
}

// HTTPMcp 是要加的一个 HTTP 或 SSE 服务器。
type HTTPMcp struct {
	Name  string
	Type  string // http、sse
	URL   string
	Token string // Bearer Token，可以为空
}

// AddHTTPMcp 加一个 HTTP 或 SSE 服务器到用户配置（慢；config.mcp.addHttp）。
func (cl *Client) AddHTTPMcp(ctx context.Context, s HTTPMcp) error {
	return call(ctx, cl.c, "config.mcp.addHttp", params{"name": s.Name, "type": s.Type, "url": s.URL, "token": s.Token})
}

// StdioMcp 是要加的一个命令行服务器。支持结构化 Args/Env，或直接传原始命令行参数串 ArgsText 与多行环境变量文本 EnvText 交由核心解析校验。
type StdioMcp struct {
	Name     string
	Command  string
	Args     []string
	ArgsText string
	Env      map[string]string
	EnvText  string
}

// AddStdioMcp 加一个命令行服务器到用户配置（慢；config.mcp.addStdio）。
func (cl *Client) AddStdioMcp(ctx context.Context, s StdioMcp) error {
	p := params{"name": s.Name, "command": s.Command}
	if len(s.Args) > 0 {
		p["args"] = s.Args
	}
	if s.ArgsText != "" {
		p["argsText"] = s.ArgsText
	}
	if len(s.Env) > 0 {
		p["env"] = s.Env
	}
	if s.EnvText != "" {
		p["envText"] = s.EnvText
	}
	return call(ctx, cl.c, "config.mcp.addStdio", p)
}

// RemoveMcp 删掉服务器 s（慢；config.mcp.remove）。
func (cl *Client) RemoveMcp(ctx context.Context, cwd string, s McpServer) error {
	return call(ctx, cl.c, "config.mcp.remove", serverParams(cwd, s))
}

// SetMcpToken 换掉服务器 s 的 Bearer Token，空是去掉身份认证；只认 user、local 范围（慢；config.mcp.setToken）。
func (cl *Client) SetMcpToken(ctx context.Context, cwd string, s McpServer, token string) error {
	p := serverParams(cwd, s)
	p["token"] = token
	return call(ctx, cl.c, "config.mcp.setToken", p)
}

// PhoneMcpHarnessStatus 是单个工具上独立手机工具 MCP（zeta-phone-use）的配置与安装状态。
type PhoneMcpHarnessStatus struct {
	Harness          string `json:"harness"`
	CLIInstalled     bool   `json:"cliInstalled"`
	Configured       bool   `json:"configured"`
	Command          string `json:"command,omitempty"`
	UpToDate         bool   `json:"upToDate"`
	LegacyRulesCount int    `json:"legacyRulesCount,omitempty"`
	Action           string `json:"action,omitempty"`
	Error            string `json:"error,omitempty"`
}

// PhoneMcpStatus 是主机级 zeta-phone-use 安装与配置总览（config.phone_mcp.*）。
type PhoneMcpStatus struct {
	Command     string                  `json:"command"`
	BinaryReady bool                    `json:"binaryReady"`
	CachedTools int                     `json:"cachedTools"`
	Harnesses   []PhoneMcpHarnessStatus `json:"harnesses"`
	ToolBudgets []McpToolBudget         `json:"toolBudgets,omitempty"`
}

// PhoneMcpStatus 查询这台主机上 zeta-phone-use 的软链接、缓存工具数及各工具配置状态（config.phone_mcp.status）。
func (cl *Client) PhoneMcpStatus(ctx context.Context) (PhoneMcpStatus, error) {
	return get[PhoneMcpStatus](ctx, cl.c, "config.phone_mcp.status", nil)
}

// InstallPhoneMcp 在指定（或全部已安装）的工具用户级配置中幂等安装 zeta-phone-use（慢；config.phone_mcp.install）。
func (cl *Client) InstallPhoneMcp(ctx context.Context, harnesses []string) (PhoneMcpStatus, error) {
	p := params{}
	if len(harnesses) > 0 {
		p["harnesses"] = harnesses
	}
	return get[PhoneMcpStatus](ctx, cl.c, "config.phone_mcp.install", p)
}

// UninstallPhoneMcp 从指定（或全部已配置）的工具用户级配置中幂等移除 zeta-phone-use（慢；config.phone_mcp.uninstall）。
func (cl *Client) UninstallPhoneMcp(ctx context.Context, harnesses []string) (PhoneMcpStatus, error) {
	p := params{}
	if len(harnesses) > 0 {
		p["harnesses"] = harnesses
	}
	return get[PhoneMcpStatus](ctx, cl.c, "config.phone_mcp.uninstall", p)
}

// PeerMcpHarnessStatus 是单个工具上跨对话互通 MCP（zeta-peers）的配置与安装状态。
type PeerMcpHarnessStatus struct {
	Harness      string `json:"harness"`
	CLIInstalled bool   `json:"cliInstalled"`
	Configured   bool   `json:"configured"`
	Command      string `json:"command,omitempty"`
	UpToDate     bool   `json:"upToDate"`
	Action       string `json:"action,omitempty"`
	Error        string `json:"error,omitempty"`
}

// PeerMcpStatus 是主机级 zeta-peers 安装与配置总览（config.peer_mcp.*）。
type PeerMcpStatus struct {
	Command     string                 `json:"command"`
	BinaryReady bool                   `json:"binaryReady"`
	Harnesses   []PeerMcpHarnessStatus `json:"harnesses"`
}

// PeerMcpStatus 查询这台主机上 zeta-peers 的软链接及各工具配置状态（config.peer_mcp.status）。
func (cl *Client) PeerMcpStatus(ctx context.Context) (PeerMcpStatus, error) {
	return get[PeerMcpStatus](ctx, cl.c, "config.peer_mcp.status", nil)
}

// InstallPeerMcp 在指定（或全部已安装）的工具用户级配置中幂等安装 zeta-peers（慢；config.peer_mcp.install）。
func (cl *Client) InstallPeerMcp(ctx context.Context, harnesses []string) (PeerMcpStatus, error) {
	p := params{}
	if len(harnesses) > 0 {
		p["harnesses"] = harnesses
	}
	return get[PeerMcpStatus](ctx, cl.c, "config.peer_mcp.install", p)
}

// UninstallPeerMcp 从指定（或全部已配置）的工具用户级配置中幂等移除 zeta-peers（慢；config.peer_mcp.uninstall）。
func (cl *Client) UninstallPeerMcp(ctx context.Context, harnesses []string) (PeerMcpStatus, error) {
	p := params{}
	if len(harnesses) > 0 {
		p["harnesses"] = harnesses
	}
	return get[PeerMcpStatus](ctx, cl.c, "config.peer_mcp.uninstall", p)
}

// AgyOrchestrator 是 Antigravity 规划/执行双模型设置。
type AgyOrchestrator struct {
	Planner        string `json:"planner"`
	Executor       string `json:"executor"`
	PlannerModel   string `json:"plannerModel,omitempty"`
	PlannerEffort  string `json:"plannerEffort,omitempty"`
	ExecutorModel  string `json:"executorModel,omitempty"`
	ExecutorEffort string `json:"executorEffort,omitempty"`
}

// AgyOrchestratorPatch 用于局部更新规划/执行双模型。
type AgyOrchestratorPatch struct {
	Planner        *string `json:"planner,omitempty"`
	Executor       *string `json:"executor,omitempty"`
	PlannerModel   *string `json:"plannerModel,omitempty"`
	PlannerEffort  *string `json:"plannerEffort,omitempty"`
	ExecutorModel  *string `json:"executorModel,omitempty"`
	ExecutorEffort *string `json:"executorEffort,omitempty"`
}

// AgySandboxProxy 是终端沙箱代理配置；读取不含密码明文。
type AgySandboxProxy struct {
	HTTP        string `json:"http"`
	HTTPS       string `json:"https"`
	NoProxy     string `json:"noProxy"`
	Username    string `json:"username"`
	HasPassword bool   `json:"hasPassword"`
}

// AgyGCP 是 Antigravity GCP 项目与区域配置。
type AgyGCP struct {
	Project  string `json:"project"`
	Location string `json:"location"`
}

// AgySettings 是 ~/.gemini/antigravity-cli/settings.json 的 Antigravity 专有设置视图。
type AgySettings struct {
	ToolPermission          string          `json:"toolPermission"`
	EnableTerminalSandbox   bool            `json:"enableTerminalSandbox"`
	AllowNonWorkspaceAccess bool            `json:"allowNonWorkspaceAccess"`
	ArtifactReviewPolicy    string          `json:"artifactReviewPolicy"`
	UseG1Credits            bool            `json:"useG1Credits"`
	Orchestrator            AgyOrchestrator `json:"orchestrator"`
	SandboxProxy            AgySandboxProxy `json:"sandboxProxy"`
	TrustedWorkspaces       []string        `json:"trustedWorkspaces"`
	CustomModelsConfig      string          `json:"customModelsConfig"`
	GCP                     AgyGCP          `json:"gcp"`
}

// AgySandboxProxyPatch 用于局部更新沙箱代理配置。
type AgySandboxProxyPatch struct {
	HTTP          *string `json:"http,omitempty"`
	HTTPS         *string `json:"https,omitempty"`
	NoProxy       *string `json:"noProxy,omitempty"`
	Username      *string `json:"username,omitempty"`
	Password      *string `json:"password,omitempty"`
	ClearPassword bool    `json:"clearPassword,omitempty"`
}

// AgySettingsPatch 用于局部更新 Antigravity 专有设置。
type AgySettingsPatch struct {
	ToolPermission          *string               `json:"toolPermission,omitempty"`
	EnableTerminalSandbox   *bool                 `json:"enableTerminalSandbox,omitempty"`
	AllowNonWorkspaceAccess *bool                 `json:"allowNonWorkspaceAccess,omitempty"`
	ArtifactReviewPolicy    *string               `json:"artifactReviewPolicy,omitempty"`
	UseG1Credits            *bool                 `json:"useG1Credits,omitempty"`
	Orchestrator            *AgyOrchestratorPatch `json:"orchestrator,omitempty"`
	SandboxProxy            *AgySandboxProxyPatch `json:"sandboxProxy,omitempty"`
	TrustedWorkspaces       *[]string             `json:"trustedWorkspaces,omitempty"`
	CustomModelsConfig      *string               `json:"customModelsConfig,omitempty"`
	GCP                     *AgyGCP               `json:"gcp,omitempty"`
}

// AgyOrchestratorDraft 是整页草稿提交中的双模型编排配置。
type AgyOrchestratorDraft struct {
	PlannerModel   string `json:"plannerModel"`
	PlannerEffort  string `json:"plannerEffort"`
	ExecutorModel  string `json:"executorModel"`
	ExecutorEffort string `json:"executorEffort"`
}

// AgySandboxProxyDraft 是整页草稿提交中的沙箱代理配置。
type AgySandboxProxyDraft struct {
	HTTP          string `json:"http"`
	HTTPS         string `json:"https"`
	NoProxy       string `json:"noProxy"`
	Username      string `json:"username"`
	Password      string `json:"password,omitempty"`
	ClearPassword bool   `json:"clearPassword,omitempty"`
}

// AgySettingsDraft 是设置页的整页结构化草稿，和打开时读到的 AgySettings 一起提交（见 SaveAgySettings）。
type AgySettingsDraft struct {
	ToolPermission          *string              `json:"toolPermission,omitempty"`
	EnableTerminalSandbox   bool                 `json:"enableTerminalSandbox"`
	AllowNonWorkspaceAccess bool                 `json:"allowNonWorkspaceAccess"`
	ArtifactReviewPolicy    string               `json:"artifactReviewPolicy"`
	UseG1Credits            bool                 `json:"useG1Credits"`
	Orchestrator            AgyOrchestratorDraft `json:"orchestrator"`
	SandboxProxy            AgySandboxProxyDraft `json:"sandboxProxy"`
	TrustedWorkspaces       []string             `json:"trustedWorkspaces"`
	CustomModelsConfig      string               `json:"customModelsConfig"`
	GCP                     AgyGCP               `json:"gcp"`
}

// AgySettings 读取 Antigravity 专有设置（config.agy.settings.read）。
func (cl *Client) AgySettings(ctx context.Context) (AgySettings, error) {
	return get[AgySettings](ctx, cl.c, "config.agy.settings.read", nil)
}

// UpdateAgySettings 局部更新 Antigravity 专有设置（config.agy.settings.update）。
func (cl *Client) UpdateAgySettings(ctx context.Context, patch AgySettingsPatch) (AgySettings, error) {
	return get[AgySettings](ctx, cl.c, "config.agy.settings.update", params{"patch": patch})
}

// SaveAgySettings 保存设置页的整页草稿（config.agy.settings.update）：核心只写 draft 相对 base（打开设置页
// 或上次保存后读到的设置）改过的字段，页面打开期间别处对 settings.json 的修改不被盖掉。
func (cl *Client) SaveAgySettings(ctx context.Context, base AgySettings, draft AgySettingsDraft) (AgySettings, error) {
	return get[AgySettings](ctx, cl.c, "config.agy.settings.update", params{"base": base, "draft": draft})
}

// AgyPlugin 是一条已安装的插件摘要。
type AgyPlugin struct {
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	Source      string `json:"source,omitempty"`
	Updatable   *bool  `json:"updatable,omitempty"`
}

// CanUpdate 报告插件是否支持更新；旧版核心未下发 updatable 字段（nil）时默认视为可更新。
func (p AgyPlugin) CanUpdate() bool {
	return p.Updatable == nil || *p.Updatable
}

// Plugins 列出已安装的 Antigravity 插件（config.plugins.list）。
func (cl *Client) Plugins(ctx context.Context) ([]AgyPlugin, error) {
	return get[[]AgyPlugin](ctx, cl.c, "config.plugins.list", nil)
}

// SetPluginEnabled 启停插件（config.plugins.setEnabled）。
func (cl *Client) SetPluginEnabled(ctx context.Context, name string, enabled bool) ([]AgyPlugin, error) {
	return get[[]AgyPlugin](ctx, cl.c, "config.plugins.setEnabled", params{"name": name, "enabled": enabled})
}

// InstallPlugin 安装插件（慢；config.plugins.install）。
func (cl *Client) InstallPlugin(ctx context.Context, target string) ([]AgyPlugin, error) {
	return get[[]AgyPlugin](ctx, cl.c, "config.plugins.install", params{"target": target})
}

// UninstallPlugin 卸载插件（慢；config.plugins.uninstall）。
func (cl *Client) UninstallPlugin(ctx context.Context, name string) ([]AgyPlugin, error) {
	return get[[]AgyPlugin](ctx, cl.c, "config.plugins.uninstall", params{"name": name})
}

// UpdatePlugin 更新插件（慢；config.plugins.update）。
func (cl *Client) UpdatePlugin(ctx context.Context, name string) ([]AgyPlugin, error) {
	return get[[]AgyPlugin](ctx, cl.c, "config.plugins.update", params{"name": name})
}

// AgyHookEntry 是 hooks.json 中的一个命名钩子条目。
type AgyHookEntry struct {
	Name         string   `json:"name"`
	Scope        string   `json:"scope"`
	Plugin       string   `json:"plugin,omitempty"`
	ReadOnly     bool     `json:"readOnly,omitempty"`
	Enabled      bool     `json:"enabled"`
	Event        string   `json:"event"`
	Matcher      string   `json:"matcher,omitempty"`
	Command      string   `json:"command"`
	Timeout      int      `json:"timeout,omitempty"`
	Events       []string `json:"events,omitempty"`
	CommandCount int      `json:"commandCount"`
	Rev          string   `json:"rev"` // 内容校验值，编辑和删除时原样带回
}

// AgyHookDraft 用于新建或更新钩子。
type AgyHookDraft struct {
	OriginalName string `json:"originalName,omitempty"`
	OriginalRev  string `json:"originalRev,omitempty"`
	Name         string `json:"name"`
	Scope        string `json:"scope"`
	Enabled      bool   `json:"enabled"`
	Event        string `json:"event"`
	Matcher      string `json:"matcher,omitempty"`
	Command      string `json:"command"`
	Timeout      int    `json:"timeout,omitempty"`
}

// AgyHooksView 是聚合读取的钩子视图。
type AgyHooksView struct {
	UserPath    string         `json:"userPath"`
	ProjectPath string         `json:"projectPath,omitempty"`
	Disabled    bool           `json:"disabled,omitempty"`
	Hooks       []AgyHookEntry `json:"hooks"`
}

// Hooks 读取用户/项目/插件钩子（config.hooks.read）。
func (cl *Client) Hooks(ctx context.Context, cwd string) (AgyHooksView, error) {
	return get[AgyHooksView](ctx, cl.c, "config.hooks.read", params{"cwd": cwd})
}

// SetHookEnabled 切换钩子开关（config.hooks.setEnabled）。
func (cl *Client) SetHookEnabled(ctx context.Context, cwd, scope, name string, enabled bool) (AgyHooksView, error) {
	return get[AgyHooksView](ctx, cl.c, "config.hooks.setEnabled", params{"cwd": cwd, "scope": scope, "name": name, "enabled": enabled})
}

// SaveHook 新建或修改钩子（config.hooks.save）。
func (cl *Client) SaveHook(ctx context.Context, cwd string, draft AgyHookDraft) (AgyHooksView, error) {
	return get[AgyHooksView](ctx, cl.c, "config.hooks.save", params{"cwd": cwd, "draft": draft})
}

// DeleteHook 删除钩子（config.hooks.delete）；rev 是列出时的 AgyHookEntry.Rev。
func (cl *Client) DeleteHook(ctx context.Context, cwd, scope, name, rev string) (AgyHooksView, error) {
	return get[AgyHooksView](ctx, cl.c, "config.hooks.delete", params{"cwd": cwd, "scope": scope, "name": name, "rev": rev})
}

// AgySidecar 是一个后台 Sidecar 服务及其开关状态。
type AgySidecar struct {
	ID            string   `json:"id"`
	DisplayName   string   `json:"displayName"`
	Description   string   `json:"description,omitempty"`
	Command       string   `json:"command,omitempty"`
	Builtin       string   `json:"builtin,omitempty"`
	Args          []string `json:"args,omitempty"`
	RestartPolicy string   `json:"restartPolicy,omitempty"`
	Plugin        string   `json:"plugin,omitempty"`
	Enabled       bool     `json:"enabled"`
	ProjectID     string   `json:"projectId,omitempty"`
}

// Sidecars 列出发现的 Sidecar 服务（config.sidecars.list）。
func (cl *Client) Sidecars(ctx context.Context) ([]AgySidecar, error) {
	return get[[]AgySidecar](ctx, cl.c, "config.sidecars.list", nil)
}

// SetSidecarEnabled 启停 Sidecar 服务（config.sidecars.setEnabled）。
func (cl *Client) SetSidecarEnabled(ctx context.Context, id string, enabled bool, projectID *string) ([]AgySidecar, error) {
	p := params{"id": id, "enabled": enabled}
	if projectID != nil {
		p["projectId"] = *projectID
	}
	return get[[]AgySidecar](ctx, cl.c, "config.sidecars.setEnabled", p)
}
