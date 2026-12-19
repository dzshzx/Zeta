package harness

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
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
)

type claudeHarness struct{ harnessdef.Harness }

type claudeAccounts struct {
	*accounts.Host
	e *Env
}

func (a claudeAccounts) LoginStart(ctx context.Context) (any, error) {
	return a.e.ClaudeLogin.Start(ctx, acctrpc.ClaudeLoginHooks(a.e.Home, a.Host), clilogin.Timeouts{})
}
func (a claudeAccounts) LoginSubmit(ctx context.Context, code string) (any, error) {
	return a.e.ClaudeLogin.Submit(ctx, code)
}
func (a claudeAccounts) LoginCancel() { a.e.ClaudeLogin.Stop() }

func (claudeHarness) LoginFlow(e *Env) *clilogin.Flow { return e.ClaudeLogin }
func (a claudeAccounts) LoginActive() bool {
	return a.e != nil && a.e.ClaudeLogin.Active()
}
func (a claudeAccounts) Logout(ctx context.Context) error {
	return acctrpc.LogoutClaude(ctx, a.e.Home)
}

func (claudeHarness) Accounts(e *Env, lang string) acctrpc.Host {
	return claudeAccounts{&accounts.Host{
		Home:    e.Tilde(),
		Lang:    lang,
		Package: e.Name,
		Gate:    e.AccountGate,
		EndIdle: func() { e.EndIdleHosted() },
	}, e}
}

func (h claudeHarness) Quota(e *Env) acctrpc.QuotaBackend {
	home := e.Tilde()
	store := accounts.QuotaStore{Home: home}
	b := acctrpc.NewQuotaBackend(
		h.Name(),
		store,
		func() string { return accounts.CurrentRelay(home) },
		func() bool { return acctrpc.ClaudeLoginEnded(home) },
		func(ctx context.Context) (json.RawMessage, error) { return accounts.QueryUsage(ctx, home, e.Name) },
	)
	b.RefreshBalance = func(ctx context.Context) (accounts.Snapshot, bool, error) {
		return store.RefreshPrepaid(ctx, time.Now())
	}
	return b
}

func (claudeHarness) Launch(e *Env, args []string, env map[string]string) ([]string, map[string]string) {
	return LaunchClaudeArgs(e.Tilde(), args), env
}

// LaunchClaudeArgs 在使用中转时为 claude 参数加上 --settings。
func LaunchClaudeArgs(home string, args []string) []string {
	if s := accounts.Settings(home); s != "" {
		return append([]string{"--settings", s}, args...)
	}
	return args
}

func (claudeHarness) RelayOps(home string) claudecfg.RelayOps {
	return relayOpsFor(accounts.ClaudeRelayProvider(), home)
}

func (h claudeHarness) Conversation(e *Env, quotaChanged func()) *conv.Harness {
	agentTree := e.claudeAgentTree()
	return &conv.Harness{
		DefaultMode: (&SettingCache[string]{Path: e.Claude + "/settings.json", Parse: ClaudeDefaultMode}).Get,
		Quota:       acctrpc.NewQuotaSink(h.Quota(e), quotaChanged),
		AgentTree: func(session string, includeMessages bool) *sessionproto.AgentTreeSnapshot {
			if includeMessages {
				return agentTree.Read(e.Root, session)
			}
			return agentTree.ReadSummary(e.Root, session)
		},
		ReadAgentTreeMessage: func(sessions []string, nodeID, messageID string) (sessionproto.AgentTreeMessageContent, error) {
			return agentTree.ReadMessageContent(e.Root, sessions, nodeID, messageID)
		},
	}
}

func (claudeHarness) DebugLogs(e *Env) (string, string) {
	return claudestore.DebugLogsDir(e.Claude), ""
}

var claudeCLI = sysops.CLITool{
	Script:          harnessdef.ShellPath + `exec ` + harnessdef.ClaudeBin + ` "$@"`,
	Argv0:           "zeta-claude",
	CLIName:         "Claude Code",
	Command:         "claude",
	InstallURL:      "https://claude.ai/install.sh",
	BusyErr:         func() error { return locales.Err("errClaudeUpdating") },
	InstallNoBinMsg: locales.M("errClaudeInstallVerify"),
	ParseVersion: func(out string) string {
		version, _, _ := strings.Cut(out, " ")
		return version
	},
	EnrichStatus: sysops.EnrichClaudeStatus,
}

func (claudeHarness) CLI() *sysops.CLITool { return &claudeCLI }

func (claudeHarness) SessionStart(input fsutil.Obj) (SessionStartInfo, bool) {
	sid := fsutil.AsString(input["session_id"])
	if !fsutil.IsSessionID(sid) {
		return SessionStartInfo{}, false
	}
	src := fsutil.AsString(input["source"])
	return SessionStartInfo{
		Harness:   sessionproto.HarnessClaude,
		ID:        sid,
		Source:    src,
		Release:   src == "resume",
		ResumeCmd: "claude --resume",
		BusyReply: func(msg string) fsutil.Obj { return fsutil.Obj{"systemMessage": msg} },
	}, true
}

func (claudeHarness) FindSubagent(e *Env, toolUse, hint string, sessions []string) (SubagentFound, bool, error) {
	f, ok, err := e.claudeAgentTree().FindSubagent(e.Root, toolUse, hint, sessions)
	return SubagentFound{Path: f.Path, Meta: f.Meta}, ok, err
}

func claudePlanInput(ctx *storage.Ctx, p *storage.Plan) claudestore.StorageScanInput {
	return claudestore.StorageScanInput{
		ClaudeDir:   ctx.Paths.Claude,
		ProjectsDir: ctx.Paths.Root,
		Now:         ctx.Now,
		FreshSecs:   storage.FreshSeconds,
		Keep:        ctx.Keep,
		Transcripts: ctx.Transcripts,
		MaybeLive:   ctx.MaybeLive,
		Count: func(path string) (int64, int64, float64) {
			u := p.Count(path)
			return u.Bytes, u.Files, u.Newest
		},
		Add: p.Add,
	}
}

func (claudeHarness) StoragePlans() []storage.PlanDef {
	return []storage.PlanDef{
		{Key: "claude-residue", Plan: func(ctx *storage.Ctx) *storage.Plan {
			p := storage.NewPlan(ctx)
			claudestore.CollectResidue(claudePlanInput(ctx, p))
			return p
		}},
		{Key: "claude-debug", Plan: func(ctx *storage.Ctx) *storage.Plan {
			p := storage.NewPlan(ctx)
			claudestore.CollectNamed(claudePlanInput(ctx, p), "debug", claudestore.DebugLogPattern, false, false)
			return p
		}},
		{Key: "claude-snapshots", Plan: func(ctx *storage.Ctx) *storage.Plan {
			p := storage.NewPlan(ctx)
			claudestore.CollectSnapshots(claudePlanInput(ctx, p))
			return p
		}},
		{Key: "claude-paste", Plan: func(ctx *storage.Ctx) *storage.Plan {
			p := storage.NewPlan(ctx)
			claudestore.CollectNamed(claudePlanInput(ctx, p), "paste-cache", claudestore.PasteCachePattern, false, true)
			return p
		}},
		{Key: "claude-image-cache", Plan: func(ctx *storage.Ctx) *storage.Plan {
			p := storage.NewPlan(ctx)
			claudestore.CollectNamed(claudePlanInput(ctx, p), "image-cache", claudestore.ImageCachePattern, true, false)
			return p
		}},
		{Key: "claude-telemetry", Plan: func(ctx *storage.Ctx) *storage.Plan {
			p := storage.NewPlan(ctx)
			claudestore.CollectNamed(claudePlanInput(ctx, p), "telemetry", claudestore.TelemetryPattern, false, false)
			return p
		}},
	}
}

func (claudeHarness) StorageProjects(ctx *storage.Ctx) []storage.Project {
	raw := claudestore.ScanProjects(ctx.Paths.Root, func(path string) (int64, int64, float64) {
		u := storage.Measure(path, ctx.Seen)
		return u.Bytes, u.Files, u.Newest
	})
	out := make([]storage.Project, len(raw))
	for i, pr := range raw {
		out[i] = storage.Project{Dir: pr.Dir, Bytes: pr.Bytes, Files: pr.Files, Sessions: pr.Sessions, Cwd: pr.Cwd}
	}
	return out
}

func (claudeHarness) StorageSessions(ctx *storage.Ctx, project string) (storage.ProjectUsage, bool, error) {
	raw, ok := claudestore.ScanProjectSessions(ctx.Paths.Root, project, ctx.Keep, func(path string) (int64, int64, float64) {
		u := storage.Measure(path, ctx.Seen)
		return u.Bytes, u.Files, u.Newest
	})
	if !ok {
		return storage.ProjectUsage{}, false, nil
	}
	u := storage.ProjectUsage{Sessions: make([]storage.SessionUsage, len(raw.Sessions)), Rest: raw.Rest}
	for i, s := range raw.Sessions {
		u.Sessions[i] = storage.SessionUsage{ID: s.ID, File: s.File, Bytes: s.Bytes, Updated: s.Updated, Live: s.Live}
	}
	return u, true, nil
}

func (claudeHarness) OpenRecord(string) (Record, bool) { return nil, false }

func (claudeHarness) DeleteUnrecorded(*Env, string) (DeletedRecord, bool, error) {
	return DeletedRecord{}, false, nil
}

func (claudeHarness) HoldsRecord(e *Env, real string) bool {
	return claudestore.HoldsRecord(e.Root, real)
}

func (claudeHarness) Records(e *Env) []string { return claudestore.Records(e.Root) }

func (claudeHarness) AppendRecordsNamed(ctx context.Context, e *Env, files map[string][]string) {
	claudestore.AppendRecordsNamed(ctx, e.Root, files)
}

func (claudeHarness) WatchDirs(e *Env) []string {
	return claudestore.WatchDirs(e.Root, e.Sessions)
}

func (claudeHarness) OwnsSession(*Env, string) bool { return false }

func (claudeHarness) Mark(*Env, string, string, bool) (bool, error) { return false, nil }

type claudeRecord struct {
	h    claudeHarness
	path string
}

func (r claudeRecord) Harness() Harness { return r.h }

func (r claudeRecord) Summarize(known *claudestore.ReplyMark) (Summary, bool, error) {
	cs, ok, err := claudestore.Summarize(r.path, known)
	if err != nil || !ok {
		return Summary{}, false, err
	}
	return Summary{
		ID:          cs.ID,
		File:        cs.File,
		Cwd:         cs.Cwd,
		Title:       cs.Title,
		TitleCustom: cs.TitleCustom,
		Preview:     cs.Preview,
		Updated:     cs.Updated,
		Created:     cs.Created,
		Replied:     cs.Replied,
		Harness:     sessionproto.HarnessClaude,
	}, true, nil
}

func (r claudeRecord) Rename(title string) error { return claudestore.Rename(r.path, title) }

func (r claudeRecord) Delete(e *Env) (DeletedRecord, error) {
	cleaned, err := claudestore.Delete(e.Root, r.path)
	if err != nil {
		return DeletedRecord{}, err
	}
	return DeletedRecord{File: r.path, Dir: cleaned}, nil
}

func (r claudeRecord) SessionID() string { return claudestore.SessionID(r.path) }

func (r claudeRecord) ReadTimeline() (*Timeline, error) {
	tl, err := claudestore.ReadTimeline(r.path)
	if err != nil {
		return nil, err
	}
	return &Timeline{
		Events:   tl.Events,
		Owners:   tl.Owners,
		Switches: tl.Switches,
		HookSeen: tl.HookSeen,
	}, nil
}

func (r claudeRecord) ExportBlocks() ([]claudestore.ExportBlock, map[string]fsutil.Obj, error) {
	return claudestore.ExportBlocks(r.path)
}

func (r claudeRecord) Search(q SearchQuery) (string, string, bool) {
	return claudestore.SearchTranscript(q.Ctx, r.path, q.Needle, q.Escaped, q.Lang)
}

func (r claudeRecord) Title() string { return claudestore.ReadTitle(r.path) }

func (r claudeRecord) TitleInfo() (string, bool) { return claudestore.ReadTitleInfo(r.path) }

func (r claudeRecord) Image(position string) (files.RecordImage, error) {
	mt, data, err := claudestore.ReadSessionImage(r.path, position)
	if err != nil {
		return files.RecordImage{}, err
	}
	return files.RecordImage{MediaType: mt, Data: data}, nil
}

func (claudeRecord) MetaStamp(map[string]map[string]string) string { return "" }

func (r claudeRecord) SubagentUsages(e *Env) SubagentUsages {
	return SubagentUsages{claudeSubagentTally{claudestore.LoadSubagentUsage(e.Root, r.path)}}
}

func (r claudeRecord) ReadSubagentChunk(_ *Env, offset, line int64, chunk int) (SubagentChunk, error) {
	return readJSONLSubagentChunk(r.path, offset, line, chunk, claudestore.SubagentChunkEvents)
}

func (r claudeRecord) FullToolResult(stepID string, maxBytes, maxLines int) (string, int, int, bool, bool, error) {
	return claudestore.ReadFullToolResult(r.path, stepID, maxBytes, maxLines)
}

func (r claudeRecord) CompactionSummary(boundaryAnchor, summaryAnchor string, maxBytes int) (string, bool, bool, error) {
	return claudestore.ReadCompactionSummary(r.path, boundaryAnchor, summaryAnchor, maxBytes)
}
