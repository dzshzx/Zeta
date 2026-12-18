package harness

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/files"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/storage"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

const CodexStorageProjectDir = "__codex__"

type codexHarness struct{ harnessdef.Harness }

func (codexHarness) LoginFlow(e *Env) *clilogin.Flow { return e.CodexLogin.Flow() }

func (codexHarness) Accounts(e *Env, lang string) acctrpc.Host {
	return codex.NewHost(e.Tilde(), lang, e.Name, e.AccountGate, e.CodexLogin, func() { e.EndIdleHosted() })
}

func (h codexHarness) Quota(e *Env) acctrpc.QuotaBackend {
	home := e.Tilde()
	b := acctrpc.NewQuotaBackend(
		h.Name(),
		codex.NewQuotaStore(home),
		func() string { return codex.CurrentRelay(home) },
		nil,
		func(ctx context.Context) (json.RawMessage, error) { return codex.QueryUsageJSON(ctx, home) },
	)
	b.ConsumeResetCredit = func(ctx context.Context, key string) (string, error) {
		return codex.ConsumeResetCredit(ctx, home, key)
	}
	return b
}

func (codexHarness) Launch(e *Env, args []string, env map[string]string) ([]string, map[string]string) {
	return launchWithRelayEnv(args, env, codex.ActiveRelayEnv(e.Tilde()))
}

func (codexHarness) RelayOps(home string) claudecfg.RelayOps {
	ops := relayOpsFor(codex.RelayProvider(), home)
	ops.WithModelLock = func(fn func() error) error { return codex.WithModelLock(home, fn) }
	return ops
}

func (h codexHarness) Conversation(e *Env, quotaChanged func()) *conv.Harness {
	quota := h.Quota(e)
	codexDir := codexstore.Dir(e.Home)
	cfgPath := codexDir + "/config.toml"
	agentTree := e.codexAgentTree()
	defaultSpeed := &SettingCache[string]{Path: cfgPath, Parse: claudecfg.CodexDefaultSpeedFromConfig}
	permissions := &SettingCache[map[string]string]{Path: cfgPath, Parse: claudecfg.CodexPermissionsFromConfig}
	return &conv.Harness{
		DefaultMode:  func() string { return harnessdef.CodexModeConfig },
		DefaultSpeed: defaultSpeed.Get,
		AutoApproves: func(mode string, configPerms map[string]string) bool {
			fields := maps.Clone(harnessdef.CodexPermissionDefaults)
			if len(configPerms) > 0 {
				maps.Copy(fields, configPerms)
			} else {
				maps.Copy(fields, permissions.Get())
			}
			picks, _ := h.Info().PermissionPicks(mode)
			maps.Copy(fields, picks)
			return harnessdef.CodexAutoApproves(fields)
		},
		CachedModels: func() json.RawMessage {
			if codex.CurrentRelay(e.Tilde()) != "" {
				return nil
			}
			models := claudecfg.CodexCachedModels(e.Home)
			if len(models) == 0 {
				return nil
			}
			type option struct {
				Value string `json:"value"`
				sessionproto.RelayModel
			}
			list := make([]option, len(models))
			for i, m := range models {
				list[i] = option{m.ID, m}
			}
			raw, _ := json.Marshal(list)
			return raw
		},
		Quota:      acctrpc.NewQuotaSink(quota, quotaChanged),
		QueryQuota: func() (json.RawMessage, error) { return quota.FetchUsage(context.Background()) },
		AgentTree: func(session string, includeMessages bool) *sessionproto.AgentTreeSnapshot {
			if includeMessages {
				return agentTree.Read(codexDir, session)
			}
			return agentTree.ReadSummary(codexDir, session)
		},
		ReadAgentTreeMessage: func(sessions []string, nodeID, messageID string) (sessionproto.AgentTreeMessageContent, error) {
			return agentTree.ReadMessageContent(codexDir, sessions, nodeID, messageID)
		},
	}
}

func (codexHarness) DebugLogs(e *Env) (string, string) {
	return codexstore.Dir(e.Home) + "/log", ".log"
}

var codexCLI = sysops.CLITool{
	Script:          harnessdef.ShellPath + `exec ` + harnessdef.CodexBin + ` "$@"`,
	Argv0:           "zeta-codex",
	CLIName:         "Codex CLI",
	Command:         "codex",
	InstallURL:      "https://chatgpt.com/codex/install.sh",
	InstallEnv:      []string{"CODEX_NON_INTERACTIVE=1"},
	BusyErr:         func() error { return locales.Err("errCodexUpdating") },
	InstallNoBinMsg: locales.M("errCodexInstallVerify"),
	ParseVersion:    sysops.ParseAgyVersion,
}

func (codexHarness) CLI() *sysops.CLITool { return &codexCLI }

func (codexHarness) SessionStart(input fsutil.Obj) (SessionStartInfo, bool) {
	tid := cmp.Or(fsutil.AsString(input["thread_id"]), fsutil.AsString(input["threadId"]))
	if !fsutil.IsSessionID(tid) {
		return SessionStartInfo{}, false
	}
	src := fsutil.AsString(input["source"])
	return SessionStartInfo{
		Harness:   sessionproto.HarnessCodex,
		ID:        tid,
		Source:    src,
		Release:   src == "" || src == "resume",
		ResumeCmd: "codex resume",
		BusyReply: func(msg string) fsutil.Obj { return fsutil.Obj{"systemMessage": msg} },
	}, true
}

func (codexHarness) FindSubagent(e *Env, toolUse, hint string, sessions []string) (SubagentFound, bool, error) {
	if f, ok := e.codexAgentTree().FindSubagent(codexstore.Dir(e.Home), toolUse, hint, sessions); ok {
		return SubagentFound{Path: f.Path, Meta: f.Meta}, true, nil
	}
	return SubagentFound{}, false, nil
}

func planCodexLogs(ctx *storage.Ctx) *storage.Plan {
	return storage.PlanLogDir(ctx, fsutil.JoinPath(ctx.Paths.Home, ".codex/log"))
}

func (codexHarness) StoragePlans() []storage.PlanDef {
	return []storage.PlanDef{{Key: "codex-logs", Plan: planCodexLogs}}
}

func (codexHarness) StorageProjects(ctx *storage.Ctx) []storage.Project {
	filesList := codexstore.ListedTranscriptFiles(codexstore.Dir(ctx.Paths.Home))
	if len(filesList) == 0 {
		return nil
	}
	var totalBytes, totalFiles int64
	for _, f := range filesList {
		u := storage.Measure(f, ctx.Seen)
		totalBytes += u.Bytes
		totalFiles += u.Files
	}
	return []storage.Project{{Dir: CodexStorageProjectDir, Bytes: totalBytes, Files: totalFiles, Sessions: len(filesList), Cwd: "Codex"}}
}

func (codexHarness) StorageSessions(ctx *storage.Ctx, project string) (storage.ProjectUsage, bool, error) {
	if project != CodexStorageProjectDir {
		return storage.ProjectUsage{}, false, nil
	}
	filesList := codexstore.ListedTranscriptFiles(codexstore.Dir(ctx.Paths.Home))
	u := storage.ProjectUsage{Sessions: []storage.SessionUsage{}}
	for _, f := range filesList {
		_, id, ok := codexstore.ParseTranscriptPath(f)
		if !ok {
			continue
		}
		m := storage.Measure(f, ctx.Seen)
		u.Sessions = append(u.Sessions, storage.SessionUsage{
			ID:      id,
			File:    f,
			Bytes:   m.Bytes,
			Updated: fsutil.Millis(fsutil.MtimeFollow(f)),
			Live:    ctx.Keep[id],
		})
	}
	return u, true, nil
}

func (h codexHarness) OpenRecord(path string) (Record, bool) {
	codexDir, id, ok := codexstore.ParseTranscriptPath(path)
	if !ok {
		return nil, false
	}
	return codexRecord{h: h, path: path, codexDir: codexDir, id: id}, true
}

func (codexHarness) DeleteUnrecorded(e *Env, id string) (DeletedRecord, bool, error) {
	if e == nil || !codexstore.IsSessionID(id) {
		return DeletedRecord{}, false, nil
	}
	dir := codexstore.Dir(e.Home)
	filesList := codexstore.RecordsNamed(dir, id)
	paths := e.prepareCodexSessionInvalidation(dir, id, "")
	if len(filesList) == 0 {
		return DeletedRecord{}, false, nil
	}
	had, err := codexstore.Delete(dir, id)
	e.invalidateCodexPaths(paths)
	return DeletedRecord{File: filesList[0], Dir: had}, true, err
}

func (codexHarness) HoldsRecord(e *Env, real string) bool {
	_, ok := codexstore.SessionIDFromTranscript(fsutil.RealPath(codexstore.Dir(e.Home)), real)
	return ok
}

// IsSubagentRecord 报告记录 path 是不是子代理的会话：它从派出它的对话里看，不单独列出。只有 Codex 把它们和主会话存在一起。
func IsSubagentRecord(path string) bool {
	r, ok := OpenRecord(path).(codexRecord)
	return ok && codexstore.IsSubagentRecord(r.path)
}

func (codexHarness) Records(e *Env) []string {
	return codexstore.ListedTranscriptFiles(codexstore.Dir(e.Home))
}

func (codexHarness) AppendRecordsNamed(ctx context.Context, e *Env, files map[string][]string) {
	codexstore.AppendRecordsNamed(ctx, codexstore.Dir(e.Home), files)
}

func (codexHarness) WatchDirs(e *Env) []string {
	return codexstore.WatchDirs(codexstore.Dir(e.Home), math.MaxInt)
}

func (codexHarness) OwnsSession(e *Env, id string) bool {
	if codexstore.HasRecordNamed(codexstore.Dir(e.Home), id) {
		return true
	}
	for _, snap := range e.HostManager().List() {
		if snap.Meta.Harness == sessionproto.HarnessCodex && snap.Meta.Session == id {
			return true
		}
	}
	return false
}

func (codexHarness) Mark(*Env, string, string, bool) (bool, error) { return false, nil }

type codexRecord struct {
	h        codexHarness
	path     string
	codexDir string
	id       string
}

func (r codexRecord) Harness() Harness { return r.h }

func (r codexRecord) Summarize(*claudestore.ReplyMark) (Summary, bool, error) {
	cs, ok, err := codexstore.Summarize(r.codexDir, r.path)
	if err != nil || !ok {
		return Summary{}, false, err
	}
	return Summary{
		ID:        cs.ID,
		File:      cs.File,
		Cwd:       cs.Cwd,
		Title:     cs.Title,
		Preview:   cs.Preview,
		Updated:   cs.Updated,
		Created:   cs.Created,
		Replied:   cs.Replied,
		Harness:   sessionproto.HarnessCodex,
		FullReply: true,
	}, true, nil
}

func (r codexRecord) Rename(title string) error {
	return codexstore.Rename(r.codexDir, r.id, title)
}

func (r codexRecord) Delete(e *Env) (DeletedRecord, error) {
	dir := r.codexDir
	if dir == "" && e != nil && (e.Home != "" || e.trees != nil) {
		dir = codexstore.Dir(e.Home)
	}
	if r.id == "" || dir == "" {
		paths := collectCodexPathVariants(r.path)
		e.invalidateCodexPaths(paths)
		return DeletedRecord{File: r.path}, nil
	}
	paths := e.prepareCodexSessionInvalidation(dir, r.id, r.path)
	had, err := codexstore.Delete(dir, r.id)
	e.invalidateCodexPaths(paths)
	return DeletedRecord{File: r.path, Dir: had}, err
}

func collectCodexPathVariants(p string) []string {
	if p == "" {
		return nil
	}
	clean := filepath.Clean(p)
	real := fsutil.RealPath(p)
	if real != "" && real != clean {
		return []string{clean, real}
	}
	return []string{clean}
}

func (e *Env) prepareCodexSessionInvalidation(codexDir, sessionID, extraPath string) []string {
	seen := map[string]bool{}
	var paths []string
	add := func(p string) {
		for _, cand := range collectCodexPathVariants(p) {
			if !seen[cand] {
				seen[cand] = true
				paths = append(paths, cand)
			}
		}
	}
	add(extraPath)
	if e == nil {
		return paths
	}
	var dirs []string
	addDir := func(d string) {
		if d == "" {
			return
		}
		clean := filepath.Clean(d)
		if !slices.Contains(dirs, clean) {
			dirs = append(dirs, clean)
		}
	}
	addDir(codexDir)
	if e.Home != "" || e.trees != nil {
		addDir(codexstore.Dir(e.Home))
	}

	tree := e.peekCodexAgentTree()
	subCache := e.peekCodexSubagentCache()
	cachedPaths := subCache.CachedPaths()
	if tree == nil && len(cachedPaths) == 0 {
		return paths
	}
	for _, d := range dirs {
		var seedPaths []string
		if codexstore.IsSessionID(sessionID) {
			seedPaths = codexstore.RecordsNamed(d, sessionID)
			for _, p := range seedPaths {
				add(p)
			}
		}
		if tree != nil {
			treePaths, _ := tree.InvalidateSession(d, sessionID)
			for _, p := range treePaths {
				add(p)
			}
		}
		if len(cachedPaths) > 0 {
			var remaining []string
			for _, p := range cachedPaths {
				if !seen[p] {
					remaining = append(remaining, p)
				}
			}
			if len(remaining) > 0 {
				seeds := slices.Clone(seedPaths)
				if extraPath != "" && !slices.Contains(seeds, extraPath) {
					seeds = append(seeds, extraPath)
				}
				for _, p := range codexstore.DiscoverCachedTreePaths(d, sessionID, seeds, paths, remaining) {
					add(p)
				}
			}
		}
	}
	if subCache != nil && len(paths) > 0 {
		subCache.Invalidate(paths...)
	}
	return paths
}

func (e *Env) invalidateCodexPaths(paths []string) {
	if e == nil || len(paths) == 0 {
		return
	}
	if subCache := e.peekCodexSubagentCache(); subCache != nil {
		subCache.Invalidate(paths...)
	}
}

func (r codexRecord) SessionID() string { return r.id }

func (r codexRecord) ReadTimeline() (*Timeline, error) {
	tl, err := codexstore.ReadTimeline(r.path)
	if err != nil {
		return nil, err
	}
	return &Timeline{
		Events:     tl.Events,
		Owners:     tl.Owners,
		MetaModel:  tl.Model,
		MetaEffort: tl.Effort,
		MetaSpeed:  tl.Speed,
		FullUsage: func() (*usage.Tracker, SubagentUsages) {
			tracker, u := tl.ConversationUsage(r.codexDir)
			return tracker, SubagentUsages{NewModelSubagents("codex-children", u)}
		},
	}, nil
}

func (r codexRecord) ExportBlocks() ([]claudestore.ExportBlock, map[string]fsutil.Obj, error) {
	tl, err := codexstore.ReadTimeline(r.path)
	if err != nil {
		return nil, nil, err
	}
	blocks, results := ExportTimelineBlocks(tl.Events)
	return blocks, results, nil
}

func (r codexRecord) Search(q SearchQuery) (string, string, bool) {
	role, text, ok := codexstore.SearchTranscript(q.Ctx, r.path, q.Needle)
	if !ok || text == "" {
		return "", "", false
	}
	lower := strings.ToLower(text)
	at := max(0, strings.Index(lower, q.Needle))
	return role, fsutil.Snippet(text, utf8.RuneCountInString(lower[:at]), fsutil.RuneLen(q.Needle)), true
}

func (r codexRecord) Title() string {
	return codexstore.ReadTitle(r.codexDir, r.id)
}

func (r codexRecord) TitleInfo() (string, bool) {
	return codexstore.ReadTitle(r.codexDir, r.id), false
}

func (r codexRecord) MetaStamp(dbRows map[string]map[string]string) string {
	rows, ok := dbRows[r.codexDir]
	if !ok {
		rows = codexstore.ReadIndex(r.codexDir)
		dbRows[r.codexDir] = rows
	}
	return rows[r.id]
}

func (r codexRecord) Image(position string) (files.RecordImage, error) {
	mt, data, err := codexstore.ReadSessionImage(r.path, position)
	if err != nil {
		return files.RecordImage{}, err
	}
	return files.RecordImage{MediaType: mt, Data: data}, nil
}

func (r codexRecord) SubagentUsages(*Env) SubagentUsages {
	return SubagentUsages{NewModelSubagents("codex-children", codexstore.HistoryUsage(r.codexDir, r.path))}
}

func (r codexRecord) ReadSubagentChunk(e *Env, offset, line int64, chunk int) (claudestore.SubagentRead, error) {
	if !strings.HasSuffix(r.path, ".zst") {
		return claudestore.ReadJSONLSubagentChunk(r.path, offset, line, chunk)
	}
	fi, err := os.Stat(r.path)
	if err != nil {
		return claudestore.SubagentRead{}, err
	}
	if offset == fi.Size() {
		return claudestore.SubagentRead{Offset: offset, NextOffset: offset, Line: line}, nil
	}
	data, st, err := e.codexSubagentCache().ReadSubagentZstStat(r.path)
	if err != nil {
		return claudestore.SubagentRead{}, err
	}
	return claudestore.SubagentRead{Data: data, Offset: 0, NextOffset: st.Size, Line: 0, Reset: offset > 0}, nil
}

func (r codexRecord) SubagentEvents(e *Env, data []byte, line int64) ([]conv.SubagentEvent, int64) {
	return e.codexSubagentCache().SubagentChunkEvents(r.path, data, line)
}
