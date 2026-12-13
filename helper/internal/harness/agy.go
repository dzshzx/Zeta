package harness

import (
	"cmp"
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/agybridge"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/internal/files"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/storage"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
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

func (agyHarness) RelayOps(home string) claudecfg.RelayOps {
	return relayOpsFor(agy.RelayProvider(), home)
}

func (h agyHarness) Conversation(e *Env, quotaChanged func()) *conv.Harness {
	sharedCache, agentTree := e.agyAgentTree()
	artifacts := new(agystore.ArtifactReader)
	swarm := agystore.NewSwarmReaderWithCache(sharedCache, nil)
	liveUsage := agystore.NewUsageReaderWithTree(agentTree)
	settings := e.Agy + "/settings.json"
	toolPermission := (&DefaultModeCache{Path: settings, Parse: claudecfg.AgyToolPermissionFromSettings}).Get
	quota := h.Quota(e)
	return &conv.Harness{
		DefaultMode:    (&DefaultModeCache{Path: settings, Parse: claudecfg.AgyDefaultModeFromSettings}).Get,
		Quota:          acctrpc.NewQuotaSink(quota, quotaChanged),
		QueryQuota:     func() (json.RawMessage, error) { return quota.FetchUsage(context.Background()) },
		AllowAllLocked: func() bool { return toolPermission() == harnessdef.AgyToolAlwaysProceed },
		Artifacts:      func(session string) []sessionproto.ArtifactInfo { return artifacts.List(e.Agy, session) },
		ReadArtifact: func(session, name string) (sessionproto.ArtifactContent, error) {
			return agystore.ReadArtifact(e.Agy, session, name)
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
			return &ctxusage.ExternalUsage{
				MainTotal:       AgyTokens(u.MainTotal),
				MainLatestModel: u.MainLatestModel,
				Children:        AgyModelTokens(u.ChildModels),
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
	Script:          harnessdef.ShellPath + `exec ` + harnessdef.AgyBin + ` "$@"`,
	Argv0:           "zeta-agy",
	CLIName:         "Antigravity CLI",
	Command:         "agy",
	InstallURL:      "https://antigravity.google/cli/install.sh",
	BusyErr:         func() error { return locales.Err("errAgyUpdating") },
	InstallNoBinMsg: locales.M("errAgyInstallVerify"),
	ParseVersion:    sysops.ParseAgyVersion,
	OnSuccess:       agystore.InvalidateModelCatalog,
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

func planAgyOrphan(ctx *storage.Ctx) *storage.Plan {
	p := storage.NewPlan(ctx)
	hasBrain := func(id string) bool {
		return fsutil.IsRealDir(fsutil.JoinPath(fsutil.JoinPath(ctx.Paths.Agy, "brain"), id))
	}
	scanDir := func(sub string, pat *regexp.Regexp) {
		root := fsutil.JoinPath(ctx.Paths.Agy, sub)
		for _, name := range fsutil.Children(root) {
			m := pat.FindStringSubmatch(name)
			if m == nil || hasBrain(m[1]) {
				continue
			}
			path := fsutil.JoinPath(root, name)
			u := p.Count(path)
			if !ctx.Keep[m[1]] && ctx.Now-u.Newest >= storage.FreshSeconds {
				p.Add(root, name, fsutil.IsRealDir(path), u.Bytes, sub)
			}
		}
	}
	scanDir("conversations", agyConvFile)
	scanDir("annotations", agyAnnFile)
	scanDir("presence", agyLockFile)
	return p
}

func (agyHarness) StoragePlans() []storage.PlanDef {
	return []storage.PlanDef{
		{Key: "agy-logs", Plan: planAgyLogs},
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
	if sessions == 0 {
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

func (agyHarness) RecordsNamed(e *Env, id string) []string {
	if !agystore.IsSessionID(id) {
		return nil
	}
	if p := agystore.TranscriptPath(e.Agy, id); fsutil.Lexists(p) {
		return []string{p}
	}
	return nil
}

func (agyHarness) WatchDirs(e *Env) []string {
	brain := fsutil.JoinPath(e.Agy, "brain")
	dirs := []string{e.Agy, brain, fsutil.JoinPath(e.Agy, "annotations"), fsutil.JoinPath(e.Agy, "presence")}
	for _, d := range recentBrainDirs(brain, ListLimit) {
		dirs = append(dirs, d, fsutil.JoinPath(d, ".system_generated/logs"))
	}
	return dirs
}

func recentBrainDirs(brainRoot string, limit int) []string {
	ids := fsutil.GlobNames(brainRoot, true, nil)
	if len(ids) == 0 {
		return nil
	}
	type timed struct {
		dir   string
		mtime float64
	}
	list := make([]timed, 0, len(ids))
	for _, id := range ids {
		d := fsutil.JoinPath(brainRoot, id)
		mt := max(fsutil.MtimeFollow(d), fsutil.MtimeFollow(fsutil.JoinPath(d, ".system_generated/logs/transcript.jsonl")))
		list = append(list, timed{dir: d, mtime: mt})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mtime > list[j].mtime })
	if len(list) > limit {
		list = list[:limit]
	}
	out := make([]string, len(list))
	for i, it := range list {
		out[i] = it.dir
	}
	return out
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

func (r agyRecord) Summarize(*claudestore.ReplyMark) (Summary, bool, error) {
	as, ok, err := agystore.Summarize(r.agyDir, r.path)
	if err != nil || !ok {
		return Summary{}, false, err
	}
	preview := as.Preview
	if preview == "" && as.PreviewCode == "previewImage" {
		preview = claudestore.ImagePreview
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

func (r agyRecord) ExportBlocks() ([]claudestore.ExportBlock, map[string]fsutil.Obj, error) {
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

func (r agyRecord) ReadSubagentChunk(offset, line int64, chunk int) (claudestore.SubagentRead, error) {
	return claudestore.ReadJSONLSubagentChunk(r.path, offset, line, chunk)
}

func (r agyRecord) SubagentEvents(data []byte, line int64) ([]conv.SubagentEvent, int64) {
	return agystore.SubagentChunkEventsWithSeed(r.path, data, line)
}
