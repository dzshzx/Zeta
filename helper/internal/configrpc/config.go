package configrpc

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agybridge"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnesscfg"
	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

var (
	defaultCallTimeout = sessionproto.DefaultCoreCallTimeout
	slowCallTimeout    = sessionproto.SlowConfigCallTimeout
)

var errConfigParams = errors.New("参数不对")

// ProbeAgyModels 通过临时 ACP 会话探测 Antigravity 模型目录；测试可替换。
var ProbeAgyModels = agybridge.ProbeModels

// NewStoreFor 构造绑定指定 ZETA_NAME（正式版 zeta、测试版 zeta-dev）的 harnesscfg.Store。
func NewStoreFor(home, zetaName string, relay func(harnessdef.Harness, string) harnesscfg.RelayOps) *harnesscfg.Store {
	return harnesscfg.NewWithOptions(home, harnesscfg.Options{
		Relay:    relay,
		ZetaName: zetaName,
		ProbeAgyModels: func(ctx context.Context, home string) (agyparse.ModelCatalog, error) {
			return ProbeAgyModels(ctx, home)
		},
	})
}

func methodTimeout(method string) time.Duration {
	if sessionproto.IsSlowConfigMethod(method) {
		return slowCallTimeout
	}
	return defaultCallTimeout
}

// Handler 做核心的 config.* RPC。实现 core.ContextHandler，经 core.Mux.HandleAsync 挂载后
// 由核心按连接取消并在退出排空时中止在途请求。
type Handler struct {
	Store             *harnesscfg.Store
	OnDefaultsChanged func(harness string)
}

func (h Handler) Request(c *core.Client, r core.Request) (any, error) {
	return h.RequestContext(context.Background(), c, r)
}

func (h Handler) RequestContext(ctx context.Context, c *core.Client, r core.Request) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, methodTimeout(r.Method))
	defer cancel()
	lang := ""
	if c != nil {
		lang = c.Lang()
	}
	res, harness, err := handleWithHarness(ctx, h.Store.In(lang), r.Method, r.Raw)
	if err == nil && h.OnDefaultsChanged != nil && isConvDefaultMethod(r.Method) {
		h.OnDefaultsChanged(harness)
	}
	return res, err
}

func isConvDefaultMethod(method string) bool {
	switch method {
	case "config.defaults.setPermissionMode",
		"config.defaults.setPermissionField",
		"config.defaults.setToolPermission",
		"config.defaults.setSpeed",
		"config.agy.settings.update":
		return true
	default:
		return false
	}
}

func (Handler) Gone(*core.Client) {}

func (Handler) Idle() bool { return true }

func isHostWideConfigMethod(method string) bool {
	return strings.HasPrefix(method, "config.phone_mcp.") || strings.HasPrefix(method, "config.peer_mcp.")
}

// Handle 处理一个 config.* 请求。
// 除跨引擎全局接口（config.phone_mcp.*、config.peer_mcp.*）外，其余 config.* 必须显式携带合法 harness，缺失或未知直接报错。
func Handle(ctx context.Context, s *harnesscfg.Store, method string, params json.RawMessage) (any, error) {
	res, _, err := handleWithHarness(ctx, s, method, params)
	return res, err
}

func handleWithHarness(ctx context.Context, s *harnesscfg.Store, method string, params json.RawMessage) (any, string, error) {
	f, ok := configMethods[method]
	if !ok {
		return nil, "", errors.New("unknown method: " + method)
	}
	var harness string
	if !isHostWideConfigMethod(method) {
		var hdr struct {
			Harness string `json:"harness"`
		}
		if len(params) > 0 {
			if err := json.Unmarshal(params, &hdr); err != nil {
				return nil, "", errConfigParams
			}
		}
		sub, err := s.ForHarness(hdr.Harness)
		if err != nil {
			return nil, "", err
		}
		s = sub
		harness = sub.Harness().Name()
	}
	res, err := f(ctx, s, params)
	return res, harness, err
}

var configMethods = map[string]func(context.Context, *harnesscfg.Store, json.RawMessage) (any, error){
	"config.models.read":                  noParams(readModelCatalog),
	"config.defaults.read":                noParams(readDefaults),
	"config.defaults.setModel":            withParams(setDefaultModel),
	"config.defaults.setPermissionMode":   withParams(setDefaultPermissionMode),
	"config.defaults.setPermissionField":  withParams(setPermissionField),
	"config.defaults.setToolPermission":   withParams(setDefaultToolPermission),
	"config.defaults.setEffort":           withParams(setDefaultEffort),
	"config.defaults.setSpeed":            withParams(setDefaultSpeed),
	"config.defaults.setCompactWindow":    withParams(setCompactWindow),
	"config.defaults.setAutoCompactLimit": withParams(setAutoCompactLimit),

	"config.memory.read":      withParams(readMemory),
	"config.memory.readFile":  withParams(readMemoryFile),
	"config.memory.writeFile": withParams(writeMemoryFile),
	"config.memory.delete":    withParams(deleteMemory),

	"config.skills.list": withParams(func(_ context.Context, s *harnesscfg.Store, p struct {
		Cwd string `json:"cwd"`
	}) (any, error) {
		return s.SkillsIn(p.Cwd), nil
	}),
	"config.skills.import":     withParams(importSkill),
	"config.skills.setEnabled": withParams(setSkillEnabled),
	"config.skills.delete":     withParams(deleteSkill),

	"config.agents.list": withParams(func(_ context.Context, s *harnesscfg.Store, p struct {
		Cwd string `json:"cwd"`
	}) (any, error) {
		return s.AgentsIn(p.Cwd), nil
	}),
	"config.agents.save":   withParams(saveAgent),
	"config.agents.delete": withParams(deleteAgent),

	"config.permissions.read":    withParams(readPermissions),
	"config.permissions.setTool": withParams(setToolPermission),
	"config.permissions.add":     withParams(addPermissionRule),
	"config.permissions.remove":  withParams(removePermissionRule),
	"config.permissions.replace": withParams(replacePermissionRule),
	"config.permissions.bulk":    withParams(bulkPermission),

	"config.mcp.list":        withParams(listMcp),
	"config.mcp.status":      withParams(mcpStatus),
	"config.mcp.tools":       withParams(mcpTools),
	"config.mcp.tool_budget": withParams(mcpToolBudget),
	"config.mcp.addHttp":     withParams(addHTTPMcp),
	"config.mcp.addStdio":    withParams(addStdioMcp),
	"config.mcp.remove":      withParams(removeMcp),
	"config.mcp.setToken":    withParams(setMcpToken),

	"config.phone_mcp.status":    noParams(phoneMcpStatus),
	"config.phone_mcp.install":   withParams(installPhoneMcp),
	"config.phone_mcp.uninstall": withParams(uninstallPhoneMcp),

	"config.peer_mcp.status":    noParams(peerMcpStatus),
	"config.peer_mcp.install":   withParams(installPeerMcp),
	"config.peer_mcp.uninstall": withParams(uninstallPeerMcp),

	"config.agy.settings.read": noParams(func(ctx context.Context, s *harnesscfg.Store) (any, error) {
		return s.ReadAgySettings(ctx)
	}),
	"config.agy.settings.update": withParams(func(ctx context.Context, s *harnesscfg.Store, p struct {
		Patch harnesscfg.AgySettingsPatch  `json:"patch"`
		Draft *harnesscfg.AgySettingsDraft `json:"draft,omitempty"`
		Base  *harnesscfg.AgySettings      `json:"base,omitempty"`
	}) (any, error) {
		if p.Draft != nil && p.Base != nil {
			return s.SaveAgySettingsFrom(ctx, *p.Base, *p.Draft)
		}
		if p.Draft != nil || p.Base != nil {
			return nil, errConfigParams
		}
		return s.UpdateAgySettings(ctx, p.Patch)
	}),
	"config.plugins.list": noParams(func(ctx context.Context, s *harnesscfg.Store) (any, error) {
		return s.ListPlugins(ctx)
	}),
	"config.plugins.setEnabled": withParams(func(ctx context.Context, s *harnesscfg.Store, p struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}) (any, error) {
		return s.SetPluginEnabled(ctx, p.Name, p.Enabled)
	}),
	"config.plugins.install": withParams(func(ctx context.Context, s *harnesscfg.Store, p struct {
		Target string `json:"target"`
	}) (any, error) {
		return s.InstallPlugin(ctx, p.Target)
	}),
	"config.plugins.uninstall": withParams(func(ctx context.Context, s *harnesscfg.Store, p struct {
		Name string `json:"name"`
	}) (any, error) {
		return s.UninstallPlugin(ctx, p.Name)
	}),
	"config.plugins.update": withParams(func(ctx context.Context, s *harnesscfg.Store, p struct {
		Name string `json:"name"`
	}) (any, error) {
		return s.UpdatePlugin(ctx, p.Name)
	}),
	"config.hooks.read": withParams(func(_ context.Context, s *harnesscfg.Store, p struct {
		Cwd string `json:"cwd"`
	}) (any, error) {
		return s.ReadHooks(p.Cwd)
	}),
	"config.hooks.setEnabled": withParams(func(_ context.Context, s *harnesscfg.Store, p struct {
		Cwd     string `json:"cwd"`
		Scope   string `json:"scope"`
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}) (any, error) {
		return s.SetHookEnabled(p.Cwd, p.Scope, p.Name, p.Enabled)
	}),
	"config.hooks.save": withParams(func(_ context.Context, s *harnesscfg.Store, p struct {
		Cwd   string               `json:"cwd"`
		Draft harnesscfg.HookDraft `json:"draft"`
	}) (any, error) {
		return s.SaveHook(p.Cwd, p.Draft)
	}),
	"config.hooks.delete": withParams(func(_ context.Context, s *harnesscfg.Store, p struct {
		Cwd   string `json:"cwd"`
		Scope string `json:"scope"`
		Name  string `json:"name"`
		Rev   string `json:"rev"`
	}) (any, error) {
		return s.DeleteHook(p.Cwd, p.Scope, p.Name, p.Rev)
	}),
	"config.sidecars.list": noParams(func(_ context.Context, s *harnesscfg.Store) (any, error) {
		return s.ListSidecars()
	}),
	"config.sidecars.setEnabled": withParams(func(_ context.Context, s *harnesscfg.Store, p struct {
		ID        string  `json:"id"`
		Enabled   bool    `json:"enabled"`
		ProjectID *string `json:"projectId,omitempty"`
	}) (any, error) {
		return s.SetSidecarEnabled(p.ID, p.Enabled, p.ProjectID)
	}),
}

func noParams(f func(context.Context, *harnesscfg.Store) (any, error)) func(context.Context, *harnesscfg.Store, json.RawMessage) (any, error) {
	return func(ctx context.Context, s *harnesscfg.Store, _ json.RawMessage) (any, error) { return f(ctx, s) }
}

func withParams[P any](f func(context.Context, *harnesscfg.Store, P) (any, error)) func(context.Context, *harnesscfg.Store, json.RawMessage) (any, error) {
	return func(ctx context.Context, s *harnesscfg.Store, raw json.RawMessage) (any, error) {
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

func readModelCatalog(ctx context.Context, s *harnesscfg.Store) (any, error) {
	return s.ModelCatalog(ctx)
}

func readDefaults(ctx context.Context, s *harnesscfg.Store) (any, error) {
	return s.Defaults(ctx)
}

func setDefaultModel(ctx context.Context, s *harnesscfg.Store, p valueParams) (any, error) {
	return s.SetDefaultModel(ctx, p.Value)
}

func setDefaultPermissionMode(ctx context.Context, s *harnesscfg.Store, p valueParams) (any, error) {
	if p.Value == "" {
		return nil, errConfigParams
	}
	return s.SetDefaultPermissionMode(ctx, p.Value)
}

func setPermissionField(ctx context.Context, s *harnesscfg.Store, p struct {
	Key   string `json:"key"`
	Value string `json:"value"`
},
) (any, error) {
	return s.SetPermissionField(ctx, p.Key, p.Value)
}

func setDefaultSpeed(ctx context.Context, s *harnesscfg.Store, p valueParams) (any, error) {
	return s.SetDefaultSpeed(ctx, p.Value)
}

func setDefaultToolPermission(ctx context.Context, s *harnesscfg.Store, p valueParams) (any, error) {
	return s.SetDefaultToolPermission(ctx, p.Value)
}

func setDefaultEffort(ctx context.Context, s *harnesscfg.Store, p struct {
	Model string `json:"model"`
	Value string `json:"value"`
}) (any, error) {
	return s.SetDefaultEffort(ctx, p.Model, p.Value)
}

func setCompactWindow(ctx context.Context, s *harnesscfg.Store, p struct {
	Value int64 `json:"value"`
}) (any, error) {
	return s.SetCompactWindow(ctx, p.Value)
}

func setAutoCompactLimit(ctx context.Context, s *harnesscfg.Store, p struct {
	Percent *int    `json:"percent"`
	Scope   *string `json:"scope"`
}) (any, error) {
	return s.SetAutoCompactLimit(ctx, p.Percent, p.Scope)
}

type pathParams struct {
	Path string `json:"path"`
}

func readMemory(_ context.Context, s *harnesscfg.Store, p struct {
	Cwd     string `json:"cwd"`
	Project string `json:"project"`
}) (any, error) {
	return s.Memory(p.Cwd, p.Project), nil
}

func readMemoryFile(_ context.Context, s *harnesscfg.Store, p pathParams) (any, error) {
	return s.ReadDocument(p.Path)
}

func writeMemoryFile(_ context.Context, s *harnesscfg.Store, p struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	SHA     string `json:"sha"`
	Force   bool   `json:"force"`
}) (any, error) {
	sha, err := s.WriteDocument(p.Path, p.Content, p.SHA, p.Force)
	if err == harnesscfg.ErrConflict {
		return fsutil.Obj{"conflict": true}, nil
	}
	if err != nil {
		return nil, err
	}
	return fsutil.Obj{"sha": sha}, nil
}

func deleteMemory(_ context.Context, s *harnesscfg.Store, p pathParams) (any, error) {
	return nil, s.DeleteMemory(p.Path)
}

func importSkill(_ context.Context, s *harnesscfg.Store, p struct {
	FileName string `json:"fileName"`
	Zip      []byte `json:"zip"`
	Replace  bool   `json:"replace"`
}) (any, error) {
	return s.ImportSkill(p.FileName, p.Zip, p.Replace)
}

func setSkillEnabled(_ context.Context, s *harnesscfg.Store, p struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Enabled bool   `json:"enabled"`
}) (any, error) {
	return nil, s.SetSkillEnabled(harnesscfg.Skill{Name: p.Name, Title: p.Title}, p.Enabled)
}

func deleteSkill(_ context.Context, s *harnesscfg.Store, p struct {
	Name string `json:"name"`
}) (any, error) {
	return nil, s.DeleteSkill(p.Name)
}

func saveAgent(_ context.Context, s *harnesscfg.Store, p struct {
	Original *harnesscfg.Subagent     `json:"original"`
	Draft    harnesscfg.SubagentDraft `json:"draft"`
}) (any, error) {
	file, err := s.SaveAgent(p.Original, p.Draft)
	if err != nil {
		return nil, err
	}
	return fsutil.Obj{"file": file}, nil
}

func deleteAgent(_ context.Context, s *harnesscfg.Store, p struct {
	File string `json:"file"`
}) (any, error) {
	return nil, s.DeleteAgent(p.File)
}

type viewParams struct {
	Cwd             string   `json:"cwd"`
	Server          string   `json:"server"`
	Tools           []string `json:"tools"`
	ExpectedVersion string   `json:"expectedVersion"`
}

func (v viewParams) query() harnesscfg.PermissionsQuery {
	return harnesscfg.PermissionsQuery{
		Cwd:             v.Cwd,
		Server:          v.Server,
		Tools:           v.Tools,
		ExpectedVersion: v.ExpectedVersion,
	}
}

func readPermissions(_ context.Context, s *harnesscfg.Store, p viewParams) (any, error) {
	return s.ReadPermissionsView(p.query())
}

func setToolPermission(_ context.Context, s *harnesscfg.Store, p struct {
	viewParams
	Tool     string              `json:"tool"`
	Behavior harnesscfg.Behavior `json:"behavior"`
}) (any, error) {
	return s.SetToolPermissionView(p.query(), p.Tool, p.Behavior)
}

type ruleParams struct {
	viewParams
	harnesscfg.Rule
}

func addPermissionRule(_ context.Context, s *harnesscfg.Store, p ruleParams) (any, error) {
	return s.AddPermissionRuleView(p.query(), p.Rule)
}

func removePermissionRule(_ context.Context, s *harnesscfg.Store, p ruleParams) (any, error) {
	return s.RemovePermissionRuleView(p.query(), p.Rule)
}

func replacePermissionRule(_ context.Context, s *harnesscfg.Store, p struct {
	viewParams
	Old harnesscfg.Rule `json:"old"`
	New harnesscfg.Rule `json:"new"`
}) (any, error) {
	return s.ReplacePermissionRuleView(p.query(), p.Old, p.New)
}

func bulkPermission(_ context.Context, s *harnesscfg.Store, p struct {
	viewParams
	Group  harnesscfg.PermissionGroup `json:"group"`
	Enable bool                       `json:"enable"`
}) (any, error) {
	if len(p.Group.Tools) == 0 && p.Group.Server == "" {
		return nil, errConfigParams
	}
	return s.SetGroupPermissionView(p.query(), p.Group, p.Enable)
}

type serverParams struct {
	Cwd   string `json:"cwd"`
	Scope string `json:"scope"`
	Name  string `json:"name"`
}

func listMcp(_ context.Context, s *harnesscfg.Store, p struct {
	Cwd string `json:"cwd"`
}) (any, error) {
	return s.McpServers(p.Cwd)
}

func mcpStatus(ctx context.Context, s *harnesscfg.Store, p struct {
	Cwd string `json:"cwd"`
}) (any, error) {
	return s.McpStatus(ctx, p.Cwd)
}

func mcpTools(ctx context.Context, s *harnesscfg.Store, p serverParams) (any, error) {
	return s.McpTools(ctx, p.Scope, p.Name, p.Cwd)
}

func mcpToolBudget(ctx context.Context, s *harnesscfg.Store, p struct {
	Cwd            string `json:"cwd"`
	Refresh        bool   `json:"refresh"`
	IncludeProject bool   `json:"includeProject"`
}) (any, error) {
	return s.McpToolBudget(ctx, p.Cwd, p.Refresh, p.IncludeProject)
}

func addHTTPMcp(ctx context.Context, s *harnesscfg.Store, p struct {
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

func addStdioMcp(ctx context.Context, s *harnesscfg.Store, p struct {
	Name     string            `json:"name"`
	Command  string            `json:"command"`
	Args     []string          `json:"args"`
	ArgsText string            `json:"argsText"`
	Env      map[string]string `json:"env"`
	EnvText  string            `json:"envText"`
}) (any, error) {
	args := p.Args
	if len(args) == 0 && p.ArgsText != "" {
		args = harnesscfg.SplitMcpArgs(p.ArgsText)
	}
	env := p.Env
	if len(env) == 0 && p.EnvText != "" {
		var err error
		env, err = harnesscfg.ParseMcpEnvText(p.EnvText)
		if err != nil {
			return nil, err
		}
	}
	return nil, s.AddStdioServer(ctx, p.Name, p.Command, args, env)
}

func removeMcp(ctx context.Context, s *harnesscfg.Store, p serverParams) (any, error) {
	return nil, s.RemoveMcp(ctx, p.Scope, p.Name, p.Cwd)
}

func setMcpToken(ctx context.Context, s *harnesscfg.Store, p struct {
	serverParams
	Token string `json:"token"`
}) (any, error) {
	return nil, s.SetMcpToken(ctx, p.Scope, p.Name, p.Cwd, p.Token)
}

type phoneMcpHarnessesParams struct {
	Harnesses []string `json:"harnesses"`
}

func phoneMcpStatus(ctx context.Context, s *harnesscfg.Store) (any, error) {
	return s.PhoneMcpStatus(ctx)
}

func installPhoneMcp(ctx context.Context, s *harnesscfg.Store, p phoneMcpHarnessesParams) (any, error) {
	return s.InstallPhoneMcp(ctx, p.Harnesses)
}

func uninstallPhoneMcp(ctx context.Context, s *harnesscfg.Store, p phoneMcpHarnessesParams) (any, error) {
	return s.UninstallPhoneMcp(ctx, p.Harnesses)
}

func peerMcpStatus(ctx context.Context, s *harnesscfg.Store) (any, error) {
	return s.PeerMcpStatus(ctx)
}

func installPeerMcp(ctx context.Context, s *harnesscfg.Store, p phoneMcpHarnessesParams) (any, error) {
	return s.InstallPeerMcp(ctx, p.Harnesses)
}

func uninstallPeerMcp(ctx context.Context, s *harnesscfg.Store, p phoneMcpHarnessesParams) (any, error) {
	return s.UninstallPeerMcp(ctx, p.Harnesses)
}
