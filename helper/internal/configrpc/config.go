package configrpc

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/agybridge"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

var (
	defaultCallTimeout = 60 * time.Second
	slowCallTimeout    = 3 * time.Minute
)

var errConfigParams = errors.New("参数不对")

// ProbeAgyModels 通过临时 ACP 会话探测 Antigravity 模型目录；测试可替换。
var ProbeAgyModels = agybridge.ProbeModels

// NewStoreFor 构造绑定指定 ZETA_NAME（正式版 zeta、测试版 zeta-dev）的 claudecfg.Store。
func NewStoreFor(home, zetaName string, relay func(harnessdef.Harness, string) claudecfg.RelayOps) *claudecfg.Store {
	return claudecfg.NewWithOptions(home, claudecfg.Options{
		Relay:    relay,
		ZetaName: zetaName,
		ProbeAgyModels: func(ctx context.Context, home string) (agystore.ModelCatalog, error) {
			return ProbeAgyModels(ctx, home)
		},
	})
}

type reqTracker struct {
	mu       sync.Mutex
	draining bool
	nextID   uint64
	byClient map[*core.Client]map[uint64]context.CancelFunc
	all      map[uint64]context.CancelFunc
}

func newReqTracker() *reqTracker {
	return &reqTracker{
		byClient: map[*core.Client]map[uint64]context.CancelFunc{},
		all:      map[uint64]context.CancelFunc{},
	}
}

func (t *reqTracker) track(c *core.Client, cancel context.CancelFunc) (uint64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.draining {
		return 0, false
	}
	t.nextID++
	id := t.nextID
	t.all[id] = cancel
	if c != nil {
		m := t.byClient[c]
		if m == nil {
			m = map[uint64]context.CancelFunc{}
			t.byClient[c] = m
		}
		m[id] = cancel
	}
	return id, true
}

func (t *reqTracker) untrack(c *core.Client, id uint64) {
	t.mu.Lock()
	delete(t.all, id)
	if c != nil {
		if m := t.byClient[c]; m != nil {
			delete(m, id)
			if len(m) == 0 {
				delete(t.byClient, c)
			}
		}
	}
	t.mu.Unlock()
}

func (t *reqTracker) cancelClient(c *core.Client) {
	if c == nil {
		return
	}
	t.mu.Lock()
	m := t.byClient[c]
	delete(t.byClient, c)
	cancels := make([]context.CancelFunc, 0, len(m))
	for id, fn := range m {
		delete(t.all, id)
		cancels = append(cancels, fn)
	}
	t.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (t *reqTracker) drain() {
	t.mu.Lock()
	t.draining = true
	cancels := make([]context.CancelFunc, 0, len(t.all))
	for _, fn := range t.all {
		cancels = append(cancels, fn)
	}
	clear(t.all)
	clear(t.byClient)
	t.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (t *reqTracker) idle() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.all) == 0
}

func methodTimeout(method string) time.Duration {
	switch {
	case strings.HasPrefix(method, "config.plugins."),
		strings.HasPrefix(method, "config.mcp."),
		method == "config.skills.import",
		strings.HasPrefix(method, "config.phone_mcp."),
		strings.HasPrefix(method, "config.peer_mcp."),
		method == "config.models.read",
		strings.HasPrefix(method, "config.agy.settings."):
		return slowCallTimeout
	default:
		return defaultCallTimeout
	}
}

// Handler 做核心的 config.* RPC。
type Handler struct {
	Store   *claudecfg.Store
	tracker *reqTracker
}

// NewHandler 构造带在途请求跟踪（客户端断开与退出排空时取消关联上下文）的 config.* 处理器。
func NewHandler(store *claudecfg.Store) Handler {
	return Handler{Store: store, tracker: newReqTracker()}
}

func (h Handler) Request(c *core.Client, r core.Request) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), methodTimeout(r.Method))
	defer cancel()
	if h.tracker != nil {
		id, ok := h.tracker.track(c, cancel)
		if !ok {
			cancel()
			return nil, context.Canceled
		}
		defer h.tracker.untrack(c, id)
	}
	lang := ""
	if c != nil {
		lang = c.Lang()
	}
	return Handle(ctx, h.Store.In(lang), r.Method, r.Raw)
}

func (h Handler) Gone(c *core.Client) {
	if h.tracker != nil {
		h.tracker.cancelClient(c)
	}
}

func (h Handler) Drain() {
	if h.tracker != nil {
		h.tracker.drain()
	}
}

func (h Handler) Idle() bool {
	if h.tracker != nil {
		return h.tracker.idle()
	}
	return true
}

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
	"config.models.read":                  noParams(readModelCatalog),
	"config.defaults.read":                noParams(readDefaults),
	"config.defaults.setModel":            withParams(setDefaultModel),
	"config.defaults.setPermissionMode":   withParams(setDefaultPermissionMode),
	"config.defaults.setPermissionField":  withParams(setPermissionField),
	"config.defaults.setToolPermission":   withParams(setDefaultToolPermission),
	"config.defaults.setEffort":           withParams(setDefaultEffort),
	"config.defaults.setSpeed":            withParams(setDefaultSpeed),
	"config.defaults.setCompactWindow":    withParams(setCompactWindow),
	"config.defaults.setAutoCompact":      withParams(setAutoCompact),
	"config.defaults.setAutoCompactLimit": withParams(setAutoCompactLimit),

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

	"config.phone_mcp.status":    noParams(phoneMcpStatus),
	"config.phone_mcp.install":   withParams(installPhoneMcp),
	"config.phone_mcp.uninstall": withParams(uninstallPhoneMcp),

	"config.peer_mcp.status":    noParams(peerMcpStatus),
	"config.peer_mcp.install":   withParams(installPeerMcp),
	"config.peer_mcp.uninstall": withParams(uninstallPeerMcp),

	"config.agy.settings.read": noParams(func(ctx context.Context, s *claudecfg.Store) (any, error) {
		return s.ReadAgySettings(ctx)
	}),
	"config.agy.settings.update": withParams(func(ctx context.Context, s *claudecfg.Store, p struct {
		Patch claudecfg.AgySettingsPatch  `json:"patch"`
		Draft *claudecfg.AgySettingsDraft `json:"draft,omitempty"`
		Base  *claudecfg.AgySettings      `json:"base,omitempty"`
	}) (any, error) {
		if p.Draft != nil && p.Base != nil {
			return s.SaveAgySettingsFrom(ctx, *p.Base, *p.Draft)
		}
		if p.Draft != nil || p.Base != nil {
			return nil, errConfigParams
		}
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

func setPermissionField(ctx context.Context, s *claudecfg.Store, p struct {
	Key   string `json:"key"`
	Value string `json:"value"`
},
) (any, error) {
	return s.SetPermissionField(ctx, p.Key, p.Value)
}

func setDefaultSpeed(ctx context.Context, s *claudecfg.Store, p valueParams) (any, error) {
	return s.SetDefaultSpeed(ctx, p.Value)
}

func setDefaultToolPermission(ctx context.Context, s *claudecfg.Store, p valueParams) (any, error) {
	return s.SetDefaultToolPermission(ctx, p.Value)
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

func setAutoCompactLimit(ctx context.Context, s *claudecfg.Store, p struct {
	Percent *int    `json:"percent"`
	Scope   *string `json:"scope"`
}) (any, error) {
	return s.SetAutoCompactLimit(ctx, p.Percent, p.Scope)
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
	Cwd             string   `json:"cwd"`
	Server          string   `json:"server"`
	Tools           []string `json:"tools"`
	ExpectedVersion string   `json:"expectedVersion"`
}

func (v viewParams) query() claudecfg.PermissionsQuery {
	return claudecfg.PermissionsQuery{
		Cwd:             v.Cwd,
		Server:          v.Server,
		Tools:           v.Tools,
		ExpectedVersion: v.ExpectedVersion,
	}
}

func readPermissions(_ context.Context, s *claudecfg.Store, p viewParams) (any, error) {
	return s.ReadPermissionsView(p.query())
}

func setToolPermission(_ context.Context, s *claudecfg.Store, p struct {
	viewParams
	Tool     string             `json:"tool"`
	Behavior claudecfg.Behavior `json:"behavior"`
}) (any, error) {
	return s.SetToolPermissionView(p.query(), p.Tool, p.Behavior)
}

type ruleParams struct {
	viewParams
	claudecfg.Rule
}

func addPermissionRule(_ context.Context, s *claudecfg.Store, p ruleParams) (any, error) {
	return s.AddPermissionRuleView(p.query(), p.Rule)
}

func removePermissionRule(_ context.Context, s *claudecfg.Store, p ruleParams) (any, error) {
	return s.RemovePermissionRuleView(p.query(), p.Rule)
}

func replacePermissionRule(_ context.Context, s *claudecfg.Store, p struct {
	viewParams
	Old claudecfg.Rule `json:"old"`
	New claudecfg.Rule `json:"new"`
}) (any, error) {
	return s.ReplacePermissionRuleView(p.query(), p.Old, p.New)
}

func bulkPermission(_ context.Context, s *claudecfg.Store, p struct {
	viewParams
	Group  claudecfg.PermissionGroup `json:"group"`
	Enable bool                      `json:"enable"`
}) (any, error) {
	if len(p.Group.Tools) == 0 && p.Group.Server == "" {
		return nil, errConfigParams
	}
	return s.SetGroupPermissionView(p.query(), p.Group, p.Enable)
}

func setAutoMode(_ context.Context, s *claudecfg.Store, p struct {
	viewParams
	AutoMode *claudecfg.AutoModeConfig `json:"autoMode"`
}) (any, error) {
	return s.SetAutoModeView(p.query(), p.AutoMode)
}

func setAdditionalDirectories(_ context.Context, s *claudecfg.Store, p struct {
	viewParams
	Directories []string `json:"directories"`
}) (any, error) {
	return s.SetAdditionalDirectoriesView(p.query(), p.Directories)
}

func setDisableBypassPermissions(_ context.Context, s *claudecfg.Store, p struct {
	viewParams
	Value string `json:"value"`
}) (any, error) {
	return s.SetDisableBypassPermissionsModeView(p.query(), p.Value)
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
	Name     string            `json:"name"`
	Command  string            `json:"command"`
	Args     []string          `json:"args"`
	ArgsText string            `json:"argsText"`
	Env      map[string]string `json:"env"`
	EnvText  string            `json:"envText"`
}) (any, error) {
	args := p.Args
	if len(args) == 0 && p.ArgsText != "" {
		args = claudecfg.SplitMcpArgs(p.ArgsText)
	}
	env := p.Env
	if len(env) == 0 && p.EnvText != "" {
		var err error
		env, err = claudecfg.ParseMcpEnvText(p.EnvText)
		if err != nil {
			return nil, err
		}
	}
	return nil, s.AddStdioServer(ctx, p.Name, p.Command, args, env)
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

type phoneMcpHarnessesParams struct {
	Harnesses []string `json:"harnesses"`
}

func phoneMcpStatus(ctx context.Context, s *claudecfg.Store) (any, error) {
	return s.PhoneMcpStatus(ctx)
}

func installPhoneMcp(ctx context.Context, s *claudecfg.Store, p phoneMcpHarnessesParams) (any, error) {
	return s.InstallPhoneMcp(ctx, p.Harnesses)
}

func uninstallPhoneMcp(ctx context.Context, s *claudecfg.Store, p phoneMcpHarnessesParams) (any, error) {
	return s.UninstallPhoneMcp(ctx, p.Harnesses)
}

func peerMcpStatus(ctx context.Context, s *claudecfg.Store) (any, error) {
	return s.PeerMcpStatus(ctx)
}

func installPeerMcp(ctx context.Context, s *claudecfg.Store, p phoneMcpHarnessesParams) (any, error) {
	return s.InstallPeerMcp(ctx, p.Harnesses)
}

func uninstallPeerMcp(ctx context.Context, s *claudecfg.Store, p phoneMcpHarnessesParams) (any, error) {
	return s.UninstallPeerMcp(ctx, p.Harnesses)
}
