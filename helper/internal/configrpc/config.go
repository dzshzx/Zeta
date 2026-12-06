package configrpc

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/dzshzx/Zeta/helper/agybridge"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

var errConfigParams = errors.New("参数不对")

// ProbeAgyModels 通过临时 ACP 会话探测 Antigravity 模型目录；测试可替换。
var ProbeAgyModels = agybridge.ProbeModels

// NewStore 构造带中转回调与 Antigravity 模型探测注入的 claudecfg.Store。
func NewStore(home string, relay func(harnessdef.Harness, string) claudecfg.RelayOps) *claudecfg.Store {
	return claudecfg.NewWithOptions(home, claudecfg.Options{
		Relay: relay,
		ProbeAgyModels: func(ctx context.Context, home string) (agystore.ModelCatalog, error) {
			return ProbeAgyModels(ctx, home)
		},
	})
}

// Handler 做核心的 config.* RPC。
type Handler struct{ Store *claudecfg.Store }

func (h Handler) Request(c *core.Client, r core.Request) (any, error) {
	return Handle(context.Background(), h.Store.In(c.Lang()), r.Method, r.Raw)
}

func (Handler) Gone(*core.Client) {}
func (Handler) Idle() bool        { return true }

// Handle 处理一个 config.* 请求。
func Handle(ctx context.Context, s *claudecfg.Store, method string, params json.RawMessage) (any, error) {
	f, ok := configMethods[method]
	if !ok {
		return nil, errors.New("unknown method: " + method)
	}
	if len(params) > 0 {
		var hdr struct {
			Harness string `json:"harness"`
		}
		if json.Unmarshal(params, &hdr) == nil && hdr.Harness != "" {
			s = s.ForHarness(hdr.Harness)
		}
	}
	return f(ctx, s, params)
}

var configMethods = map[string]func(context.Context, *claudecfg.Store, json.RawMessage) (any, error){
	"config.models.read":                noParams(readModelCatalog),
	"config.defaults.read":              noParams(readDefaults),
	"config.defaults.setModel":          withParams(setDefaultModel),
	"config.defaults.setPermissionMode": withParams(setDefaultPermissionMode),
	"config.defaults.setToolPermission": withParams(setDefaultToolPermission),
	"config.defaults.setApprovalPolicy": withParams(setDefaultApprovalPolicy),
	"config.defaults.setSandboxMode":    withParams(setDefaultSandboxMode),
	"config.defaults.setEffort":         withParams(setDefaultEffort),
	"config.defaults.setCompactWindow":  withParams(setCompactWindow),
	"config.defaults.setAutoCompact":    withParams(setAutoCompact),

	"config.memory.read":         withParams(readMemory),
	"config.memory.readFile":     withParams(readMemoryFile),
	"config.memory.writeFile":    withParams(writeMemoryFile),
	"config.memory.delete":       withParams(deleteMemory),
	"config.memory.setAuto":      withParams(setAutoMemory),
	"config.memory.setAutoDream": withParams(setAutoDream),

	"config.skills.list": withParams(func(_ context.Context, s *claudecfg.Store, p struct {
		Cwd string `json:"cwd"`
	}) (any, error) {
		return s.SkillsIn(p.Cwd), nil
	}),
	"config.skills.import":     withParams(importSkill),
	"config.skills.setEnabled": withParams(setSkillEnabled),
	"config.skills.delete":     withParams(deleteSkill),

	"config.agents.list": withParams(func(_ context.Context, s *claudecfg.Store, p struct {
		Cwd string `json:"cwd"`
	}) (any, error) {
		return s.AgentsIn(p.Cwd), nil
	}),
	"config.agents.save":   withParams(saveAgent),
	"config.agents.delete": withParams(deleteAgent),

	"config.permissions.read":                        withParams(readPermissions),
	"config.permissions.setTool":                     withParams(setToolPermission),
	"config.permissions.add":                         withParams(addPermissionRule),
	"config.permissions.remove":                      withParams(removePermissionRule),
	"config.permissions.replace":                     withParams(replacePermissionRule),
	"config.permissions.bulk":                        withParams(bulkPermission),
	"config.permissions.setAutoMode":                 withParams(setAutoMode),
	"config.permissions.setAdditionalDirectories":    withParams(setAdditionalDirectories),
	"config.permissions.setDisableBypassPermissions": withParams(setDisableBypassPermissions),

	"config.mcp.list":     withParams(listMcp),
	"config.mcp.status":   withParams(mcpStatus),
	"config.mcp.tools":    withParams(mcpTools),
	"config.mcp.addHttp":  withParams(addHTTPMcp),
	"config.mcp.addStdio": withParams(addStdioMcp),
	"config.mcp.remove":   withParams(removeMcp),
	"config.mcp.setToken": withParams(setMcpToken),

	"config.agy.settings.read": noParams(func(ctx context.Context, s *claudecfg.Store) (any, error) {
		return s.ReadAgySettings(ctx)
	}),
	"config.agy.settings.update": withParams(func(ctx context.Context, s *claudecfg.Store, p struct {
		Patch claudecfg.AgySettingsPatch `json:"patch"`
	}) (any, error) {
		return s.UpdateAgySettings(ctx, p.Patch)
	}),
	"config.plugins.list": noParams(func(ctx context.Context, s *claudecfg.Store) (any, error) {
		return s.ListPlugins(ctx)
	}),
	"config.plugins.setEnabled": withParams(func(ctx context.Context, s *claudecfg.Store, p struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}) (any, error) {
		return s.SetPluginEnabled(ctx, p.Name, p.Enabled)
	}),
	"config.plugins.install": withParams(func(ctx context.Context, s *claudecfg.Store, p struct {
		Target string `json:"target"`
	}) (any, error) {
		return s.InstallPlugin(ctx, p.Target)
	}),
	"config.plugins.uninstall": withParams(func(ctx context.Context, s *claudecfg.Store, p struct {
		Name string `json:"name"`
	}) (any, error) {
		return s.UninstallPlugin(ctx, p.Name)
	}),
	"config.plugins.update": withParams(func(ctx context.Context, s *claudecfg.Store, p struct {
		Name string `json:"name"`
	}) (any, error) {
		return s.UpdatePlugin(ctx, p.Name)
	}),
	"config.hooks.read": withParams(func(_ context.Context, s *claudecfg.Store, p struct {
		Cwd string `json:"cwd"`
	}) (any, error) {
		return s.ReadHooks(p.Cwd)
	}),
	"config.hooks.setEnabled": withParams(func(_ context.Context, s *claudecfg.Store, p struct {
		Cwd     string `json:"cwd"`
		Scope   string `json:"scope"`
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}) (any, error) {
		return s.SetHookEnabled(p.Cwd, p.Scope, p.Name, p.Enabled)
	}),
	"config.hooks.save": withParams(func(_ context.Context, s *claudecfg.Store, p struct {
		Cwd   string                 `json:"cwd"`
		Draft claudecfg.AgyHookDraft `json:"draft"`
	}) (any, error) {
		return s.SaveHook(p.Cwd, p.Draft)
	}),
	"config.hooks.delete": withParams(func(_ context.Context, s *claudecfg.Store, p struct {
		Cwd   string `json:"cwd"`
		Scope string `json:"scope"`
		Name  string `json:"name"`
	}) (any, error) {
		return s.DeleteHook(p.Cwd, p.Scope, p.Name)
	}),
	"config.sidecars.list": noParams(func(_ context.Context, s *claudecfg.Store) (any, error) {
		return s.ListSidecars()
	}),
	"config.sidecars.setEnabled": withParams(func(_ context.Context, s *claudecfg.Store, p struct {
		ID        string  `json:"id"`
		Enabled   bool    `json:"enabled"`
		ProjectID *string `json:"projectId,omitempty"`
	}) (any, error) {
		return s.SetSidecarEnabled(p.ID, p.Enabled, p.ProjectID)
	}),
}

func noParams(f func(context.Context, *claudecfg.Store) (any, error)) func(context.Context, *claudecfg.Store, json.RawMessage) (any, error) {
	return func(ctx context.Context, s *claudecfg.Store, _ json.RawMessage) (any, error) { return f(ctx, s) }
}

func withParams[P any](f func(context.Context, *claudecfg.Store, P) (any, error)) func(context.Context, *claudecfg.Store, json.RawMessage) (any, error) {
	return func(ctx context.Context, s *claudecfg.Store, raw json.RawMessage) (any, error) {
		var p P
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, errConfigParams
			}
		}
		return f(ctx, s, p)
	}
}

type valueParams struct {
	Value string `json:"value"`
}

func readModelCatalog(ctx context.Context, s *claudecfg.Store) (any, error) {
	return s.ModelCatalog(ctx)
}

func readDefaults(ctx context.Context, s *claudecfg.Store) (any, error) {
	return s.Defaults(ctx)
}

func setDefaultModel(ctx context.Context, s *claudecfg.Store, p valueParams) (any, error) {
	return s.SetDefaultModel(ctx, p.Value)
}

func setDefaultPermissionMode(ctx context.Context, s *claudecfg.Store, p valueParams) (any, error) {
	if p.Value == "" {
		return nil, errConfigParams
	}
	return s.SetDefaultPermissionMode(ctx, p.Value)
}

func setDefaultToolPermission(ctx context.Context, s *claudecfg.Store, p valueParams) (any, error) {
	return s.SetDefaultToolPermission(ctx, p.Value)
}

func setDefaultApprovalPolicy(ctx context.Context, s *claudecfg.Store, p valueParams) (any, error) {
	return s.SetDefaultApprovalPolicy(ctx, p.Value)
}

func setDefaultSandboxMode(ctx context.Context, s *claudecfg.Store, p valueParams) (any, error) {
	return s.SetDefaultSandboxMode(ctx, p.Value)
}

func setDefaultEffort(ctx context.Context, s *claudecfg.Store, p struct {
	Model string `json:"model"`
	Value string `json:"value"`
}) (any, error) {
	return s.SetDefaultEffort(ctx, p.Model, p.Value)
}

func setCompactWindow(ctx context.Context, s *claudecfg.Store, p struct {
	Value int64 `json:"value"`
}) (any, error) {
	return s.SetCompactWindow(ctx, p.Value)
}

func setAutoCompact(ctx context.Context, s *claudecfg.Store, p struct {
	Value bool `json:"value"`
}) (any, error) {
	return s.SetAutoCompactEnabled(ctx, p.Value)
}

type pathParams struct {
	Path string `json:"path"`
}

func readMemory(_ context.Context, s *claudecfg.Store, p struct {
	Cwd     string `json:"cwd"`
	Project string `json:"project"`
}) (any, error) {
	return s.Memory(p.Cwd, p.Project), nil
}

func readMemoryFile(_ context.Context, s *claudecfg.Store, p pathParams) (any, error) {
	return s.ReadDocument(p.Path)
}

func writeMemoryFile(_ context.Context, s *claudecfg.Store, p struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	SHA     string `json:"sha"`
	Force   bool   `json:"force"`
}) (any, error) {
	sha, err := s.WriteDocument(p.Path, p.Content, p.SHA, p.Force)
	if err == claudecfg.ErrConflict {
		return fsutil.Obj{"conflict": true}, nil
	}
	if err != nil {
		return nil, err
	}
	return fsutil.Obj{"sha": sha}, nil
}

func deleteMemory(_ context.Context, s *claudecfg.Store, p pathParams) (any, error) {
	return nil, s.DeleteMemory(p.Path)
}

func setAutoMemory(_ context.Context, s *claudecfg.Store, p struct {
	On bool `json:"on"`
}) (any, error) {
	return nil, s.SetAutoMemory(p.On)
}

func setAutoDream(_ context.Context, s *claudecfg.Store, p struct {
	On bool `json:"on"`
}) (any, error) {
	return nil, s.SetAutoDream(p.On)
}

func importSkill(_ context.Context, s *claudecfg.Store, p struct {
	FileName string `json:"fileName"`
	Zip      []byte `json:"zip"`
	Replace  bool   `json:"replace"`
}) (any, error) {
	return s.ImportSkill(p.FileName, p.Zip, p.Replace)
}

func setSkillEnabled(_ context.Context, s *claudecfg.Store, p struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Enabled bool   `json:"enabled"`
}) (any, error) {
	return nil, s.SetSkillEnabled(claudecfg.Skill{Name: p.Name, Title: p.Title}, p.Enabled)
}

func deleteSkill(_ context.Context, s *claudecfg.Store, p struct {
	Name string `json:"name"`
}) (any, error) {
	return nil, s.DeleteSkill(p.Name)
}

func saveAgent(_ context.Context, s *claudecfg.Store, p struct {
	Original *claudecfg.Subagent     `json:"original"`
	Draft    claudecfg.SubagentDraft `json:"draft"`
}) (any, error) {
	file, err := s.SaveAgent(p.Original, p.Draft)
	if err != nil {
		return nil, err
	}
	return fsutil.Obj{"file": file}, nil
}

func deleteAgent(_ context.Context, s *claudecfg.Store, p struct {
	File string `json:"file"`
}) (any, error) {
	return nil, s.DeleteAgent(p.File)
}

type viewParams struct {
	Cwd    string   `json:"cwd"`
	Server string   `json:"server"`
	Tools  []string `json:"tools"`
}

func permissionsView(s *claudecfg.Store, v viewParams, rules claudecfg.Rules, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return s.PermissionsView(rules, v.Cwd, v.Server, v.Tools), nil
}

func readPermissions(_ context.Context, s *claudecfg.Store, p viewParams) (any, error) {
	rules, err := s.Permissions()
	return permissionsView(s, p, rules, err)
}

func setToolPermission(_ context.Context, s *claudecfg.Store, p struct {
	viewParams
	Tool     string             `json:"tool"`
	Behavior claudecfg.Behavior `json:"behavior"`
}) (any, error) {
	rules, err := s.SetToolPermission(p.Tool, p.Behavior)
	return permissionsView(s, p.viewParams, rules, err)
}

type ruleParams struct {
	viewParams
	claudecfg.Rule
}

func addPermissionRule(_ context.Context, s *claudecfg.Store, p ruleParams) (any, error) {
	rules, err := s.AddPermissionRule(p.Rule)
	return permissionsView(s, p.viewParams, rules, err)
}

func removePermissionRule(_ context.Context, s *claudecfg.Store, p ruleParams) (any, error) {
	rules, err := s.RemovePermissionRule(p.Rule)
	return permissionsView(s, p.viewParams, rules, err)
}

func replacePermissionRule(_ context.Context, s *claudecfg.Store, p struct {
	viewParams
	Old claudecfg.Rule `json:"old"`
	New claudecfg.Rule `json:"new"`
}) (any, error) {
	rules, err := s.ReplacePermissionRule(p.Old, p.New)
	return permissionsView(s, p.viewParams, rules, err)
}

func bulkPermission(_ context.Context, s *claudecfg.Store, p struct {
	viewParams
	Group  claudecfg.PermissionGroup `json:"group"`
	Enable bool                      `json:"enable"`
}) (any, error) {
	if len(p.Group.Tools) == 0 && p.Group.Server == "" {
		return nil, errConfigParams
	}
	rules, err := s.SetGroupPermission(p.Group, p.Enable)
	return permissionsView(s, p.viewParams, rules, err)
}

func setAutoMode(_ context.Context, s *claudecfg.Store, p struct {
	viewParams
	AutoMode *claudecfg.AutoModeConfig `json:"autoMode"`
}) (any, error) {
	if _, err := s.SetAutoMode(p.AutoMode); err != nil {
		return nil, err
	}
	rules, err := s.Permissions()
	return permissionsView(s, p.viewParams, rules, err)
}

func setAdditionalDirectories(_ context.Context, s *claudecfg.Store, p struct {
	viewParams
	Directories []string `json:"directories"`
}) (any, error) {
	if _, err := s.SetAdditionalDirectories(p.Directories); err != nil {
		return nil, err
	}
	rules, err := s.Permissions()
	return permissionsView(s, p.viewParams, rules, err)
}

func setDisableBypassPermissions(_ context.Context, s *claudecfg.Store, p struct {
	viewParams
	Value string `json:"value"`
}) (any, error) {
	if _, err := s.SetDisableBypassPermissionsMode(p.Value); err != nil {
		return nil, err
	}
	rules, err := s.Permissions()
	return permissionsView(s, p.viewParams, rules, err)
}

type serverParams struct {
	Cwd   string `json:"cwd"`
	Scope string `json:"scope"`
	Name  string `json:"name"`
}

func listMcp(_ context.Context, s *claudecfg.Store, p struct {
	Cwd string `json:"cwd"`
}) (any, error) {
	return s.McpServers(p.Cwd)
}

func mcpStatus(ctx context.Context, s *claudecfg.Store, p struct {
	Cwd string `json:"cwd"`
}) (any, error) {
	return s.McpStatus(ctx, p.Cwd)
}

func mcpTools(ctx context.Context, s *claudecfg.Store, p serverParams) (any, error) {
	return s.McpTools(ctx, p.Scope, p.Name, p.Cwd)
}

func addHTTPMcp(ctx context.Context, s *claudecfg.Store, p struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	URL   string `json:"url"`
	Token string `json:"token"`
}) (any, error) {
	if p.Type != "http" && p.Type != "sse" {
		return nil, errConfigParams
	}
	return nil, s.AddHTTPServer(ctx, p.Name, p.Type, p.URL, p.Token)
}

func addStdioMcp(ctx context.Context, s *claudecfg.Store, p struct {
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}) (any, error) {
	return nil, s.AddStdioServer(ctx, p.Name, p.Command, p.Args, p.Env)
}

func removeMcp(ctx context.Context, s *claudecfg.Store, p serverParams) (any, error) {
	return nil, s.RemoveMcp(ctx, p.Scope, p.Name, p.Cwd)
}

func setMcpToken(ctx context.Context, s *claudecfg.Store, p struct {
	serverParams
	Token string `json:"token"`
}) (any, error) {
	return nil, s.SetMcpToken(ctx, p.Scope, p.Name, p.Cwd, p.Token)
}
