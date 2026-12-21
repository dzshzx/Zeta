package harness

import (
	"cmp"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/agybridge"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnesscfg"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/files"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/storage"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/sessionstore"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

const AgyStorageProjectDir = "__agy__"

var (
	agyConvFile = regexp.MustCompile(`^(` + storage.UUIDText + `)(?:\.db(?:-wal|-shm)?|\.pb|\.lock)$`)
	agyAnnFile  = regexp.MustCompile(`^(` + storage.UUIDText + `)\.pbtxt$`)
	agyLockFile = regexp.MustCompile(`^(` + storage.UUIDText + `)\.lock$`)
)

type agyHarness struct{ harnessdef.Harness }

func (agyHarness) LoginFlow(e *Env) *clilogin.Flow { return e.AgyLogin.Flow() }

func (agyHarness) Accounts(e *Env, lang string) acctrpc.Host {
	h := agy.NewHost(e.Tilde(), lang, e.Name, e.AccountGate, e.AgyLogin, func() { e.EndIdleHosted() })
	h.ProbePlan = agybridge.ProbeTier
	return h
}

func (h agyHarness) Quota(e *Env) acctrpc.QuotaBackend {
	home := e.Tilde()
	return acctrpc.NewQuotaBackend(
		h.Name(),
		agy.NewQuotaStore(home),
		func() string { return agy.CurrentRelay(home) },
		nil,
		func(ctx context.Context) (json.RawMessage, error) { return agy.QueryUsageJSON(ctx, home) },
	)
}

func (agyHarness) Launch(e *Env, args []string, env map[string]string) ([]string, map[string]string) {
	return launchWithRelayEnv(args, env, agy.ActiveRelayEnv(e.Tilde()))
}

func (agyHarness) RelayOps(home string) harnesscfg.RelayOps {
	return relayOpsFor(agy.RelayProvider(), home)
}

func (h agyHarness) Conversation(e *Env, quotaChanged func()) *conv.Harness {
	sharedCache, agentTree := e.agyAgentTree()
	artifacts := new(agystore.ArtifactReader)
	swarm := agystore.NewSwarmReaderWithCache(sharedCache, nil)
	liveUsage := agystore.NewUsageReaderWithTree(agentTree)
	settings := e.Agy + "/settings.json"
	toolPermission := (&SettingCache[string]{Path: settings, Parse: harnesscfg.AgyToolPermissionFromSettings}).Get
	quota := h.Quota(e)
	return &conv.Harness{
		DefaultMode:    (&SettingCache[string]{Path: settings, Parse: harnesscfg.AgyDefaultModeFromSettings}).Get,
		Quota:          acctrpc.NewQuotaSink(quota, quotaChanged),
		QueryQuota:     func() (json.RawMessage, error) { return quota.FetchUsage(context.Background()) },
		AllowAllLocked: func() bool { return toolPermission() == harnessdef.AgyToolAlwaysProceed },
		Artifacts:      func(session string) []sessionproto.ArtifactInfo { return artifacts.List(e.Agy, session) },
		ReadArtifact: func(session, name, cwd, home string) (sessionproto.ArtifactContent, error) {
			return agystore.ReadArtifactWithContext(e.Agy, session, name, cwd, home)
		},
		Swarm: func(session string) *sessionproto.SwarmSnapshot { return swarm.Read(e.Agy, session) },
		AgentTree: func(session string, includeMessages bool) *sessionproto.AgentTreeSnapshot {
			if includeMessages {
				return agentTree.Read(e.Agy, session)
			}
			return agentTree.ReadSummary(e.Agy, session)
		},
		ReadAgentTreeMessage: func(sessions []string, nodeID, messageID string) (sessionproto.AgentTreeMessageContent, error) {
			return agentTree.ReadMessageContent(e.Agy, sessions, nodeID, messageID)
		},
		LiveUsage: func(session string) *ctxusage.ExternalUsage {
			u := liveUsage.ReadSession(e.Agy, session)
			if u == nil {
				return nil
			}
			mainTok := AgyTokens(u.MainTotal)
			mainTok.CacheWrite = max(int64(0), u.MainCacheWrite)
			return &ctxusage.ExternalUsage{
				MainTotal:          mainTok,
				MainThoughtTokens:  u.MainThoughtTokens,
				MainLatestModel:    u.MainLatestModel,
				Children:           AgyModelTokens(u.ChildModels),
				ChildThoughtTokens: u.ChildThoughtTokens,
			}
		},
		CachedModels: func() json.RawMessage { return agyCachedModelsJSON(e.Home) },
	}
}

func agyCachedModelsJSON(home string) json.RawMessage {
	cat, ok := agystore.LoadModelCatalog(home, 0)
	if !ok || len(cat.Models) == 0 {
		return nil
	}
	type modelEntry struct {
		Value                 string   `json:"value"`
		DisplayName           string   `json:"displayName"`
		SupportsEffort        bool     `json:"supportsEffort"`
		DefaultEffort         string   `json:"defaultEffort,omitempty"`
		SupportedEffortLevels []string `json:"supportedEffortLevels,omitempty"`
	}
	models := make([]modelEntry, len(cat.Models))
	for i, m := range cat.Models {
		models[i] = modelEntry{
			Value:                 m.ID,
			DisplayName:           cmp.Or(m.DisplayName, m.ID),
			SupportsEffort:        len(m.SupportedEffortLevels) > 0,
			SupportedEffortLevels: m.SupportedEffortLevels, DefaultEffort: m.DefaultEffort,
		}
	}
	raw, err := json.Marshal(models)
	if err != nil {
		return nil
	}
	return raw
}

func (agyHarness) DebugLogs(e *Env) (string, string) { return e.Agy + "/log", ".log" }

var agyCLI = sysops.CLITool{
	Script:           harnessdef.ShellPath + `exec ` + harnessdef.AgyBin + ` "$@"`,
	Argv0:            "zeta-agy",
	CLIName:          "Antigravity CLI",
	Command:          "agy",
	InstallURL:       "https://antigravity.google/cli/install.sh",
	BusyErr:          func() error { return locales.Err("errAgyUpdating") },
	InstallNoBinMsg:  locales.M("errAgyInstallVerify"),
	ParseVersion:     sysops.ParseAgyVersion,
	OnSuccess:        agystore.InvalidateModelCatalog,
	OnInstallSuccess: ensureAgySessionStartHook,
}

func (agyHarness) CLI() *sysops.CLITool { return &agyCLI }

func (agyHarness) SessionStart(input fsutil.Obj) (SessionStartInfo, bool) {
	cid := cmp.Or(fsutil.AsString(input["conversationId"]), fsutil.AsString(input["conversation_id"]))
	if !fsutil.IsSessionID(cid) {
		return SessionStartInfo{}, false
	}
	src := fsutil.AsString(input["source"])
	return SessionStartInfo{
		Harness:   sessionproto.HarnessAgy,
		ID:        cid,
		Source:    src,
		Release:   src == "" || src == "resume",
		ResumeCmd: "agy --conversation",
		BusyReply: func(msg string) fsutil.Obj {
			return fsutil.Obj{"injectSteps": []fsutil.Obj{{"systemMessage": fsutil.Obj{"systemMessage": msg}}}}
		},
	}, true
}

func (agyHarness) FindSubagent(e *Env, toolUse, hint string, sessions []string) (SubagentFound, bool, error) {
	_, agentTree := e.agyAgentTree()
	if f, ok := agentTree.FindSubagent(e.Agy, toolUse, hint, sessions); ok {
		return SubagentFound{Path: f.Path, Meta: f.Meta}, true, nil
	}
	return SubagentFound{}, false, nil
}

func planAgyLogs(ctx *storage.Ctx) *storage.Plan {
	return storage.PlanLogDir(ctx, fsutil.JoinPath(ctx.Paths.Agy, "log"))
}

var agyCacheDirs = []string{"cache", "scratch", "crashes"}

// planAgyCache 扫描并清理 ~/.gemini/antigravity-cli/{cache,scratch,crashes} 中的非符号链接旧条目（跳过 10 分钟内新鲜文件）。
// 严禁触碰 antigravity-oauth-token、settings.json、mcp*、plugin_data 或会话目录。
func planAgyCache(ctx *storage.Ctx) *storage.Plan {
	p := storage.NewPlan(ctx)
	for _, sub := range agyCacheDirs {
		root := fsutil.JoinPath(ctx.Paths.Agy, sub)
		if !fsutil.IsRealDir(root) {
			continue
		}
		for _, name := range fsutil.Children(root) {
			path := fsutil.JoinPath(root, name)
			fi, err := os.Lstat(path)
			if err != nil || fi.Mode()&fs.ModeSymlink != 0 {
				continue
			}
			u := p.Count(path)
			if u.Special || ctx.Now-u.Newest < storage.FreshSeconds {
				continue
			}
			p.Add(root, name, fi.IsDir(), u.Bytes, sub)
		}
	}
	return p
}

// planAgyOrphan 双向扫描 Antigravity 残留：
// 1. conversations / annotations / presence 中没有对应 brain/<id> 的孤立文件；
// 2. brain/<id> 中既无 conversations/<id>.{pb,db} 又无有效 transcript.jsonl 的孤立/空目录。
// 均跳过活跃会话（ctx.Keep）、子代理目录及 10 分钟内新鲜文件，并按来源目录拆分 parts。
func planAgyOrphan(ctx *storage.Ctx) *storage.Plan {
	p := storage.NewPlan(ctx)
	brainRoot := fsutil.JoinPath(ctx.Paths.Agy, "brain")
	convRoot := fsutil.JoinPath(ctx.Paths.Agy, "conversations")
	hasBrain := func(id string) bool {
		return fsutil.IsRealDir(fsutil.JoinPath(brainRoot, id))
	}
	hasConv := func(id string) bool {
		for _, ext := range []string{".pb", ".db"} {
			if fsutil.Lexists(fsutil.JoinPath(convRoot, id+ext)) {
				return true
			}
		}
		return false
	}
	hasTranscript := func(id string) bool {
		fi, err := os.Lstat(agystore.TranscriptPath(ctx.Paths.Agy, id))
		return err == nil && fi.Mode().IsRegular() && fi.Size() > 0
	}
	scanDir := func(sub string, pat *regexp.Regexp) {
		root := fsutil.JoinPath(ctx.Paths.Agy, sub)
		for _, name := range fsutil.Children(root) {
			m := pat.FindStringSubmatch(name)
			if m == nil || hasBrain(m[1]) {
				continue
			}
			path := fsutil.JoinPath(root, name)
			fi, err := os.Lstat(path)
			if err != nil || fi.Mode()&fs.ModeSymlink != 0 {
				continue
			}
			u := p.Count(path)
			if u.Special {
				continue
			}
			if !ctx.Keep[m[1]] && ctx.Now-u.Newest >= storage.FreshSeconds {
				p.Add(root, name, fi.IsDir(), u.Bytes, sub)
			}
		}
	}
	scanDir("conversations", agyConvFile)
	scanDir("annotations", agyAnnFile)
	scanDir("presence", agyLockFile)

	subagents := agystore.SubagentSessionIDs(ctx.Paths.Agy)
	for _, id := range fsutil.Children(brainRoot) {
		if !agystore.IsSessionID(id) || subagents[id] {
			continue
		}
		dir := fsutil.JoinPath(brainRoot, id)
		if !fsutil.IsRealDir(dir) {
			continue
		}
		if hasConv(id) || hasTranscript(id) {
			continue
		}
		u := p.Count(dir)
		if u.Special {
			continue
		}
		if !ctx.Keep[id] && ctx.Now-u.Newest >= storage.FreshSeconds {
			p.Add(brainRoot, id, true, u.Bytes, "brain")
		}
	}
	return p
}

func agySharedIndexUsage(ctx *storage.Ctx) storage.Usage {
	var total storage.Usage
	candidates := []string{
		fsutil.JoinPath(ctx.Paths.Agy, "conversation_summaries.db"),
		fsutil.JoinPath(ctx.Paths.Agy, "conversation_summaries.db-wal"),
		fsutil.JoinPath(ctx.Paths.Agy, "conversation_summaries.db-shm"),
		fsutil.JoinPath(ctx.Paths.Agy, "jetbox_summaries_proto.pb"),
		fsutil.JoinPath(fsutil.JoinPath(ctx.Paths.Agy, "conversations"), "jetbox_summaries_proto.pb"),
	}
	for _, path := range candidates {
		u := storage.Measure(path, ctx.Seen)
		total.Bytes += u.Bytes
		total.Files += u.Files
	}
	return total
}

func (agyHarness) StoragePlans() []storage.PlanDef {
	return []storage.PlanDef{
		{Key: "agy-logs", Plan: planAgyLogs},
		{Key: "agy-cache", Plan: planAgyCache},
		{Key: "agy-orphan", Plan: planAgyOrphan},
	}
}

func (agyHarness) StorageProjects(ctx *storage.Ctx) []storage.Project {
	brainRoot := fsutil.JoinPath(ctx.Paths.Agy, "brain")
	convRoot := fsutil.JoinPath(ctx.Paths.Agy, "conversations")
	subagents := agystore.SubagentSessionIDs(ctx.Paths.Agy)
	var totalBytes, totalFiles int64
	sessions := 0
	for _, id := range fsutil.Children(brainRoot) {
		if !agystore.IsSessionID(id) || subagents[id] {
			continue
		}
		path := fsutil.JoinPath(brainRoot, id)
		if !fsutil.IsRealDir(path) {
			continue
		}
		sessions++
		u := storage.Measure(path, ctx.Seen)
		totalBytes += u.Bytes
		totalFiles += u.Files
		for _, suffix := range []string{".db", ".db-wal", ".db-shm", ".pb", ".lock"} {
			if cu := storage.Measure(fsutil.JoinPath(convRoot, id+suffix), ctx.Seen); cu.Bytes > 0 || cu.Files > 0 {
				totalBytes += cu.Bytes
				totalFiles += cu.Files
			}
		}
	}
	shared := agySharedIndexUsage(ctx)
	totalBytes += shared.Bytes
	totalFiles += shared.Files
	if sessions == 0 && totalBytes == 0 {
		return nil
	}
	return []storage.Project{{Dir: AgyStorageProjectDir, Bytes: totalBytes, Files: totalFiles, Sessions: sessions, Cwd: "Antigravity"}}
}

func (agyHarness) StorageSessions(ctx *storage.Ctx, project string) (storage.ProjectUsage, bool, error) {
	if project != AgyStorageProjectDir {
		return storage.ProjectUsage{}, false, nil
	}
	brainRoot := fsutil.JoinPath(ctx.Paths.Agy, "brain")
	convRoot := fsutil.JoinPath(ctx.Paths.Agy, "conversations")
	subagents := agystore.SubagentSessionIDs(ctx.Paths.Agy)
	u := storage.ProjectUsage{Sessions: []storage.SessionUsage{}}
	for _, id := range fsutil.Children(brainRoot) {
		if !agystore.IsSessionID(id) || subagents[id] {
			continue
		}
		dir := fsutil.JoinPath(brainRoot, id)
		if !fsutil.IsRealDir(dir) {
			continue
		}
		m := storage.Measure(dir, ctx.Seen)
		size := m.Bytes
		for _, suffix := range []string{".db", ".db-wal", ".db-shm", ".pb", ".lock"} {
			size += storage.Measure(fsutil.JoinPath(convRoot, id+suffix), ctx.Seen).Bytes
		}
		file := agystore.TranscriptPath(ctx.Paths.Agy, id)
		updated := int64(m.Newest * 1000)
		if fsutil.Lexists(file) {
			updated = fsutil.Millis(fsutil.MtimeFollow(file))
		}
		u.Sessions = append(u.Sessions, storage.SessionUsage{
			ID:      id,
			File:    file,
			Bytes:   size,
			Updated: updated,
			Live:    ctx.Keep[id],
		})
	}
	u.Rest = agySharedIndexUsage(ctx).Bytes
	return u, true, nil
}

func (h agyHarness) OpenRecord(path string) (Record, bool) {
	agyDir, id, ok := agystore.ParseTranscriptPath(path)
	if !ok {
		return nil, false
	}
	return agyRecord{h: h, path: path, agyDir: agyDir, id: id}, true
}

func (h agyHarness) DeleteUnrecorded(e *Env, id string) (DeletedRecord, bool, error) {
	if !agystore.HasSessionData(e.Agy, id) {
		return DeletedRecord{}, false, nil
	}
	d, err := agyRecord{h: h, path: agystore.TranscriptPath(e.Agy, id), agyDir: e.Agy, id: id}.Delete(e)
	return d, true, err
}

func (agyHarness) HoldsRecord(e *Env, real string) bool {
	_, ok := agystore.SessionIDFromTranscript(fsutil.RealPath(e.Agy), real)
	return ok
}

func (agyHarness) Records(e *Env) []string { return agystore.ListedTranscriptFiles(e.Agy) }

func (agyHarness) AppendRecordsNamed(ctx context.Context, e *Env, files map[string][]string) {
	for id := range files {
		if ctx.Err() != nil {
			return
		}
		if agystore.IsSessionID(id) {
			if p := agystore.TranscriptPath(e.Agy, id); fsutil.Lexists(p) {
				files[id] = append(files[id], p)
			}
		}
	}
}

func (agyHarness) WatchDirs(e *Env) []string {
	brain := fsutil.JoinPath(e.Agy, "brain")
	dirs := []string{e.Agy, brain, fsutil.JoinPath(e.Agy, "annotations"), fsutil.JoinPath(e.Agy, "presence")}
	for _, id := range fsutil.GlobNames(brain, true, nil) {
		d := fsutil.JoinPath(brain, id)
		dirs = append(dirs, d, fsutil.JoinPath(d, ".system_generated/logs"))
	}
	return dirs
}

func (agyHarness) OwnsSession(e *Env, id string) bool {
	if agystore.HasSessionData(e.Agy, id) {
		return true
	}
	for _, snap := range e.HostManager().List() {
		if snap.Meta.Harness == sessionproto.HarnessAgy && snap.Meta.Session == id {
			return true
		}
	}
	return false
}

func (agyHarness) Mark(e *Env, id, mark string, on bool) (bool, error) {
	if !agystore.IsSessionID(id) || !agystore.HasSessionData(e.Agy, id) {
		return false, nil
	}
	if mark == MarkPinned {
		return true, agystore.SetAnnotationPinned(e.Agy, id, on)
	}
	return true, agystore.SetAnnotationArchived(e.Agy, id, on)
}

type agyRecord struct {
	h      agyHarness
	path   string
	agyDir string
	id     string
}

func (r agyRecord) Harness() Harness { return r.h }

func (r agyRecord) Summarize(*sessionstore.ReplyMark) (Summary, bool, error) {
	as, ok, err := agystore.Summarize(r.agyDir, r.path)
	if err != nil || !ok {
		return Summary{}, false, err
	}
	preview := as.Preview
	if preview == "" && as.PreviewCode == "previewImage" {
		preview = sessionstore.ImagePreview
	}
	return Summary{
		ID:        as.ID,
		File:      as.File,
		Cwd:       as.Cwd,
		Title:     as.Title,
		Preview:   preview,
		Updated:   as.Updated,
		Created:   as.Created,
		Replied:   as.Replied,
		Harness:   sessionproto.HarnessAgy,
		OwnMarks:  true,
		Archived:  as.Archived,
		Pinned:    as.Pinned,
		FullReply: true,
	}, true, nil
}

func (r agyRecord) Rename(title string) error { return agystore.Rename(r.agyDir, r.id, title) }

func (r agyRecord) Delete(e *Env) (DeletedRecord, error) {
	had, err := agystore.Delete(e.Agy, r.id)
	return DeletedRecord{File: r.path, Dir: had}, err
}

func (r agyRecord) SessionID() string { return r.id }

func (r agyRecord) ReadTimeline() (*Timeline, error) {
	tl, err := agystore.ReadTimeline(r.path)
	if err != nil {
		return nil, err
	}
	return &Timeline{
		Events:     tl.Events,
		Owners:     tl.Owners,
		MetaModel:  tl.Model,
		MetaEffort: tl.Effort,
		Usages: func(*Env) SubagentUsages {
			return SubagentUsages{NewModelSubagents("agy-children", tl.HistoryUsage(r.agyDir, r.path))}
		},
	}, nil
}

func (r agyRecord) ExportBlocks() ([]sessionstore.ExportBlock, map[string]fsutil.Obj, error) {
	tl, err := agystore.ReadTimeline(r.path)
	if err != nil {
		return nil, nil, err
	}
	blocks, results := ExportTimelineBlocks(tl.Events)
	return blocks, results, nil
}

func (r agyRecord) Search(q SearchQuery) (string, string, bool) {
	role, text, ok := agystore.SearchTranscript(q.Ctx, r.path, q.Needle)
	if !ok || text == "" {
		return "", "", false
	}
	lower := strings.ToLower(text)
	at := max(0, strings.Index(lower, q.Needle))
	return role, fsutil.Snippet(text, utf8.RuneCountInString(lower[:at]), fsutil.RuneLen(q.Needle)), true
}

func (r agyRecord) Title() string { return agystore.ReadTitle(r.agyDir, r.id) }

func (r agyRecord) TitleInfo() (string, bool) { return agystore.ReadTitle(r.agyDir, r.id), false }

func (r agyRecord) Image(position string) (files.RecordImage, error) {
	mt, data, err := agystore.ReadSessionImage(r.agyDir, r.id, position)
	if err != nil {
		return files.RecordImage{}, err
	}
	return files.RecordImage{MediaType: mt, Data: data}, nil
}

func (r agyRecord) MetaStamp(dbRows map[string]map[string]string) string {
	return AgyMetaStamp(r.agyDir, r.id, dbRows)
}

func (r agyRecord) SubagentUsages(*Env) SubagentUsages {
	return SubagentUsages{NewModelSubagents("agy-children", agystore.HistoryUsage(r.agyDir, r.path))}
}

func (r agyRecord) ReadSubagentChunk(_ *Env, offset, line int64, chunk int) (SubagentChunk, error) {
	return readJSONLSubagentChunk(r.path, offset, line, chunk, func(data []byte, line int64) ([]conv.SubagentEvent, int64) {
		return agystore.SubagentChunkEventsWithSeed(r.path, data, line)
	})
}

func (r agyRecord) FullToolResult(stepID string, maxBytes, maxLines int) (string, int, int, bool, bool, error) {
	return agystore.ReadFullToolResult(r.path, stepID, maxBytes, maxLines)
}

func (r agyRecord) CompactionSummary(_, _ string, _ int) (string, bool, bool, error) {
	return "", false, false, nil
}
