package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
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
	"github.com/dzshzx/Zeta/helper/transcript"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

const (
	MarkArchived = "archived"
	MarkPinned   = "pinned"
	ListLimit    = 100
)

// Harness 是核心对一种工具（Antigravity、Codex）在主机侧的完整实现接缝。
type Harness interface {
	harnessdef.Harness

	Accounts(e *Env, lang string) acctrpc.Host
	// LoginFlow 是这台主机上这种工具的添加账号登录状态机（核心里常驻一个）。
	LoginFlow(e *Env) *clilogin.Flow
	Quota(e *Env) acctrpc.QuotaBackend
	Launch(e *Env, args []string, env map[string]string) ([]string, map[string]string)
	RelayOps(home string) harnesscfg.RelayOps
	Conversation(e *Env, quotaChanged func()) *conv.Harness
	DebugLogs(e *Env) (dirs []string, suffix string)
	CLI() *sysops.CLITool
	SessionStart(input fsutil.Obj) (SessionStartInfo, bool)
	FindSubagent(e *Env, toolUse, hint string, sessions []string) (SubagentFound, bool, error)
	StoragePlans() []storage.PlanDef
	StorageProjects(ctx *storage.Ctx) []storage.Project
	StorageSessions(ctx *storage.Ctx, project string) (storage.ProjectUsage, bool, error)

	OpenRecord(path string) (Record, bool)
	DeleteUnrecorded(e *Env, id string) (DeletedRecord, bool, error)
	HoldsRecord(e *Env, real string) bool
	Records(e *Env) []string
	AppendRecordsNamed(ctx context.Context, e *Env, files map[string][]string)
	WatchDirs(e *Env) []string

	OwnsSession(e *Env, id string) bool
	Mark(e *Env, id, mark string, on bool) (bool, error)
}

// Record 是一份已经定位到所属工具的会话记录。
type Record interface {
	// ListFlags 合并工具原生标记，排除不单独列出的子会话。
	ListFlags(pin, archive bool) (pinned, archived, skip bool)
	// ThreadTimes 返回首次扫描的创建时间，以及本次扫描的首尾有效事件。
	ThreadTimes(context.Context, ThreadCursor) (created int64, first, last sessionproto.ThreadEvent, err error)
	Harness() Harness
	Summarize(known *sessionstore.ReplyMark) (Summary, bool, error)
	Rename(title string) error
	Delete(e *Env) (DeletedRecord, error)
	SessionID() string
	ReadTimeline() (*Timeline, error)
	ExportBlocks() ([]sessionstore.ExportBlock, map[string]fsutil.Obj, error)
	Search(q SearchQuery) (role, snip string, found bool)
	Title() string
	TitleInfo() (title string, custom bool)
	MetaStamp(dbRows map[string]map[string]string) string
	Image(position string) (files.RecordImage, error)
	SubagentUsages(e *Env) SubagentUsages
	// ReadSubagentChunk 从 offset（第 line 行）起读子代理记录的一段，普通记录一次最多 chunk 字节。
	ReadSubagentChunk(e *Env, offset, line int64, chunk int) (SubagentChunk, error)
	// FullToolResult 从原始会话记录按 stepID 回读未经截断的工具结果正文（施加 maxBytes / maxLines 硬护栏）。
	FullToolResult(stepID string, maxBytes, maxLines int) (text string, totalLines, totalBytes int, truncated, found bool, err error)
	// CompactionSummary 按唯一边界锚点/摘要锚点回读该次压缩的 Markdown 摘要正文（不超过 maxBytes 字节）。
	CompactionSummary(boundaryAnchor, summaryAnchor string, maxBytes int) (summary string, available, truncated bool, err error)
}

// SubagentChunk 是子代理记录的一段事件与下次接着读的位置。
type SubagentChunk struct {
	Events     []conv.SubagentEvent
	NextOffset int64
	NextLine   int64
	More       bool // 后面还有没读的
	Reset      bool // 没法从 offset 续读，给的是从头整份的事件
}

func readJSONLSubagentChunk(path string, offset, line int64, chunk int, parse func(data []byte, line int64) ([]conv.SubagentEvent, int64)) (SubagentChunk, error) {
	read, err := sessionstore.ReadJSONLSubagentChunk(path, offset, line, chunk)
	if err != nil {
		return SubagentChunk{}, err
	}
	events, next := parse(read.Data, read.Line)
	return SubagentChunk{Events: events, NextOffset: read.NextOffset, NextLine: next, More: read.Full && read.NextOffset > offset}, nil
}

// Summary 是会话列表里的一项概要。
type Summary struct {
	ID          string
	File        string
	Cwd         any
	Title       string
	TitleCustom bool
	Preview     string
	Updated     int64
	Created     int64
	Replied     int64
	Harness     string
	OwnMarks    bool
	Archived    bool
	Pinned      bool
	FullReply   bool
}

// PreviewCode 是 Preview 为图片占位文案时的种类码，否则为空。
func (s Summary) PreviewCode() string {
	if s.Preview == sessionstore.ImagePreview {
		return "previewImage"
	}
	return ""
}

// Timeline 是主线上的强类型事件和元数据。
type Timeline struct {
	Events     []conv.HistoryEvent
	Owners     []string
	Switches   []sessionstore.ModelSwitch
	MetaModel  string
	MetaEffort string
	MetaSpeed  string
	HookSeen   []string
	Usages     func(*Env) SubagentUsages
	FullUsage  func() (*ctxusage.Tracker, SubagentUsages)
}

// SubagentFound 是定位到的子代理记录与元信息。
type SubagentFound struct {
	Path string
	Meta conv.SubagentMeta
}

// DeletedRecord 是删掉的一份会话记录。
type DeletedRecord struct {
	File string `json:"file"`
	Dir  bool   `json:"dir"`
}

// SearchQuery 是对单份记录执行内容搜索的参数。
type SearchQuery struct {
	Ctx     context.Context
	Needle  string
	Escaped string
	Lang    string
}

// SessionStartInfo 是终端 SessionStart hook 识别出的会话归属与释放目标。
type SessionStartInfo struct {
	Harness   string
	ID        string
	Source    string
	Release   bool
	ResumeCmd string
	BusyReply func(msg string) fsutil.Obj
}

// SessionTitle 读一次会话记录里的标题。
func SessionTitle(path string) string {
	return OpenRecord(path).Title()
}

// SessionTitleInfo 读一次会话记录里的标题及其是否来自用户手动改名。
func SessionTitleInfo(path string) (string, bool) {
	return OpenRecord(path).TitleInfo()
}

// All 是核心认得的全部工具实现。
var All = []Harness{agyHarness{harnessdef.Agy}, codexHarness{harnessdef.Codex}}

func Of(d harnessdef.Harness) Harness {
	return All[slices.IndexFunc(All, func(h Harness) bool { return h.Name() == d.Name() })]
}

// DefaultNew 返回新建对话的默认工具实现（Antigravity）。
func DefaultNew() Harness { return Of(harnessdef.DefaultNew()) }

// Lookup 严格按工具名查找对应实现（仅认 agy / codex），未知或缺失时返回错误（零运行时回退）。
func Lookup(name string) (Harness, error) {
	d, err := harnessdef.Lookup(name)
	if err != nil {
		return nil, err
	}
	return Of(d), nil
}

// errUnknownRecord 是路径不属于任何受支持引擎会话目录时返回的错误。
var errUnknownRecord = errors.New("unsupported session record")

type unknownRecord struct{ path string }

func (unknownRecord) ListFlags(bool, bool) (bool, bool, bool) { return false, false, true }
func (unknownRecord) ThreadTimes(context.Context, ThreadCursor) (int64, sessionproto.ThreadEvent, sessionproto.ThreadEvent, error) {
	return 0, sessionproto.ThreadEvent{}, sessionproto.ThreadEvent{}, errUnknownRecord
}
func (unknownRecord) Harness() Harness { return nil }
func (unknownRecord) Summarize(*sessionstore.ReplyMark) (Summary, bool, error) {
	return Summary{}, false, nil
}
func (unknownRecord) Rename(string) error                { return errUnknownRecord }
func (unknownRecord) Delete(*Env) (DeletedRecord, error) { return DeletedRecord{}, errUnknownRecord }
func (unknownRecord) SessionID() string                  { return "" }
func (unknownRecord) ReadTimeline() (*Timeline, error)   { return nil, errUnknownRecord }
func (unknownRecord) ExportBlocks() ([]sessionstore.ExportBlock, map[string]fsutil.Obj, error) {
	return nil, nil, errUnknownRecord
}
func (unknownRecord) Search(SearchQuery) (string, string, bool)     { return "", "", false }
func (unknownRecord) Title() string                                 { return "" }
func (unknownRecord) TitleInfo() (string, bool)                     { return "", false }
func (unknownRecord) MetaStamp(map[string]map[string]string) string { return "" }
func (unknownRecord) Image(string) (files.RecordImage, error) {
	return files.RecordImage{}, errUnknownRecord
}
func (unknownRecord) SubagentUsages(*Env) SubagentUsages { return EmptySubagentUsages() }
func (unknownRecord) ReadSubagentChunk(*Env, int64, int64, int) (SubagentChunk, error) {
	return SubagentChunk{}, errUnknownRecord
}
func (unknownRecord) FullToolResult(string, int, int) (string, int, int, bool, bool, error) {
	return "", 0, 0, false, false, errUnknownRecord
}
func (unknownRecord) CompactionSummary(string, string, int) (string, bool, bool, error) {
	return "", false, false, errUnknownRecord
}

func OpenRecord(path string) Record {
	for _, h := range All {
		if r, ok := h.OpenRecord(path); ok {
			return r
		}
	}
	return unknownRecord{path: path}
}

func RecordHarness(path string) Harness { return OpenRecord(path).Harness() }

func SessionHarness(e *Env, id string) Harness {
	for _, h := range All {
		if h.OwnsSession(e, id) {
			return h
		}
	}
	return nil
}

func hostedSession(e *Env, harnessName, id string) bool {
	for _, snap := range e.HostManager().List() {
		if snap.Meta.Harness == harnessName && snap.Meta.Session == id {
			return true
		}
	}
	return false
}

// OwnedUnrecordedSessions 判断一批无会话记录文件的合法会话号中，哪些仍属于某个工具（如仅有 agy 批注/会话库或正由托管守护进程承载）。
// 最多调用一次 HostManager().List()，避免按会话号逐条发起阻塞式 IPC。
func OwnedUnrecordedSessions(e *Env, ids []string) map[string]bool {
	owned := make(map[string]bool, len(ids))
	var needHost []string
	for _, id := range ids {
		if agystore.HasSessionData(e.Agy, id) {
			owned[id] = true
			continue
		}
		needHost = append(needHost, id)
	}
	if len(needHost) == 0 {
		return owned
	}
	hosted := map[string]bool{}
	for _, snap := range e.HostManager().List() {
		if snap.Meta.Session != "" {
			if _, err := Lookup(snap.Meta.Harness); err == nil {
				hosted[snap.Meta.Session] = true
			}
		}
	}
	for _, id := range needHost {
		if hosted[id] {
			owned[id] = true
		}
	}
	return owned
}

func OpenHarness(e *Env, session, file string) Harness {
	if file != "" {
		if h := RecordHarness(file); h != nil {
			return h
		}
	}
	return SessionHarness(e, session)
}

func SessionIDOfPath(p string) string { return OpenRecord(p).SessionID() }

// ValidCopy 在存在同号副本时排除空文件、不完整的记录和不可用的文件。
func ValidCopy(r Record, stat fsutil.FileStat) bool {
	if !stat.Regular || stat.Size == 0 {
		return false
	}
	_, ok, err := r.Summarize(nil)
	return err == nil && ok
}

func Summarize(path string) (Summary, bool, error) { return ScanSummary(path, nil) }

func SummarizeAfter(path string, known sessionstore.ReplyMark) (Summary, bool, error) {
	return ScanSummary(path, &known)
}

func ScanSummary(path string, known *sessionstore.ReplyMark) (Summary, bool, error) {
	return OpenRecord(path).Summarize(known)
}

func RenameSession(path, title string) (string, error) {
	title = sessionproto.CleanTitle(title)
	if title == "" {
		return "", errors.New("empty title")
	}
	return title, OpenRecord(path).Rename(title)
}

func DeleteRecord(e *Env, path string) (DeletedRecord, error) {
	return OpenRecord(path).Delete(e)
}

func SessionImage(path, position string) (files.RecordImage, error) {
	return OpenRecord(path).Image(position)
}

func RecordMetaStamp(path string, dbRows map[string]map[string]string) string {
	return OpenRecord(path).MetaStamp(dbRows)
}

func AgyMetaStamp(agyDir, id string, dbRows map[string]map[string]string) string {
	rows, ok := dbRows[agyDir]
	if !ok {
		rows = agystore.SummaryRowStamps(agyDir)
		dbRows[agyDir] = rows
	}
	return strings.Join([]string{
		statStamp(agystore.AnnotationPath(agyDir, id)),
		statStamp(filepath.Join(agyDir, "brain", id, ".zeta_meta.json")),
		rows[id],
	}, "|")
}

func statStamp(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", fi.Size(), fi.ModTime().UnixNano())
}

func SessionStartTarget(input fsutil.Obj) (SessionStartInfo, bool) {
	for _, d := range harnessdef.All {
		if info, ok := Of(d).SessionStart(input); ok {
			return info, true
		}
	}
	return SessionStartInfo{}, false
}

// StorageProviders 返回按 harnessdef.All 顺序排列的存储提供者列表。
func StorageProviders() []storage.Provider {
	out := make([]storage.Provider, 0, len(harnessdef.All))
	for _, d := range harnessdef.All {
		out = append(out, Of(d))
	}
	return out
}

// QuotaBackends 返回 e 主机上所有引擎的额度后端。
func QuotaBackends(e *Env) []acctrpc.QuotaBackend {
	out := make([]acctrpc.QuotaBackend, 0, len(All))
	for _, h := range All {
		out = append(out, h.Quota(e))
	}
	return out
}

// LoginSources 返回 e 主机上各工具的登录，供账号推送（acctrpc.LoginWatch）报最近一次记下了新号的登录。
func LoginSources(e *Env) []acctrpc.LoginSource {
	out := make([]acctrpc.LoginSource, 0, len(All))
	for _, h := range All {
		out = append(out, acctrpc.LoginSource{Harness: h.Name(), Last: h.LoginFlow(e).LastSaved})
	}
	return out
}

// WatchLogins 给 e 主机上各工具的登录挂上收尾回调：记下了新号时记一条 login 切换日志，再在后台调 saved(工具名)
// 告诉客户端这次登录完成了（据此结束添加账号的对话框），接着调 changed(工具名) 推送新号的额度；都在后台，推送慢的客户端
// 不拖住贴码的应答。登录命令自己完成登录、用户没贴码时同样会调到。登录中止（登录前的号已恢复）时只调 changed。
// 每个 Env 只接一次（核心启动时），再接会换掉上一次的回调。
func WatchLogins(e *Env, saved, changed func(harness string)) {
	for _, h := range All {
		name := h.Name()
		flow := h.LoginFlow(e)
		flow.OnSaved(func(s clilogin.Saved) {
			acctrpc.RecordLoginSaved(e.Tilde(), name, s.Name, s.Before)
			go func() {
				saved(name)
				changed(name)
			}()
		})
		// 中止时登录前的号已恢复：同样推一行，免得别的客户端一直停在「登录已失效」。
		flow.OnAborted(func() { go changed(name) })
	}
}

// AccountsResolver 构造绑定到 e 的账号/额度解析器。
func AccountsResolver(e *Env) acctrpc.Resolver {
	home := ""
	if e != nil {
		home = e.Tilde()
	}
	return acctrpc.Resolver{
		Home: home,
		Accounts: func(name, lang string) acctrpc.Host {
			h, err := Lookup(name)
			if err != nil {
				return nil
			}
			return h.Accounts(e, lang)
		},
		Quota: func(name string) acctrpc.QuotaBackend {
			h, err := Lookup(name)
			if err != nil {
				return acctrpc.QuotaBackend{}
			}
			return h.Quota(e)
		},
		AnyLoginActive: func() bool {
			if e == nil {
				return false
			}
			for _, item := range All {
				if item.Accounts(e, "").LoginActive() {
					return true
				}
			}
			return false
		},
		Gate: e.AccountGate,
	}
}

func relayOpsFor(p accounts.RelayProvider, home string) harnesscfg.RelayOps {
	ops := harnesscfg.RelayOps{
		Active:          func() bool { return p.CurrentRelay(home) != "" },
		ReadCatalog:     func(ctx context.Context) (harnesscfg.ModelCatalog, error) { return p.ReadModelCatalog(ctx, home) },
		DefaultModel:    func(ctx context.Context) (string, error) { return p.RelayDefaultModel(ctx, home) },
		SetDefaultModel: func(ctx context.Context, v string) (bool, error) { return p.SetRelayDefaultModel(ctx, home, v) },
	}
	// 账号存在 slotstore 里的引擎，改模型要和换号串行。
	if l, ok := p.(interface {
		WithModelLock(home string, fn func() error) error
	}); ok {
		ops.WithModelLock = func(fn func() error) error { return l.WithModelLock(home, fn) }
	}
	return ops
}

func launchWithRelayEnv(args []string, env, relayEnv map[string]string) ([]string, map[string]string) {
	env = maps.Clone(env)
	if env == nil {
		env = map[string]string{}
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		env["ZETA_HELPER_BIN"] = exe
	}
	for k, v := range relayEnv {
		if env[k] == "" {
			env[k] = v
		}
	}
	return args, env
}

// SettingCache 按文件大小和修改时刻缓存 Parse 从设置文件 Path 读出的默认值；文件读不到时是零值。
type SettingCache[T any] struct {
	Path    string
	Parse   func([]byte) T
	Missing func() T // 文件不存在（os.ErrNotExist）时的兜底值；未设或其它读取错误返回零值

	mu    sync.Mutex
	read  bool
	size  int64
	mod   time.Time
	value T
}

func (c *SettingCache[T]) Get() T {
	c.mu.Lock()
	defer c.mu.Unlock()
	var unset T
	fi, err := os.Stat(c.Path)
	if err != nil {
		c.read = false
		if os.IsNotExist(err) && c.Missing != nil {
			return c.Missing()
		}
		return unset
	}
	if c.read && fi.Size() == c.size && fi.ModTime().Equal(c.mod) {
		return c.value
	}
	data, err := os.ReadFile(c.Path)
	if err != nil {
		c.read = false
		if os.IsNotExist(err) && c.Missing != nil {
			return c.Missing()
		}
		return unset
	}
	c.read, c.size, c.mod, c.value = true, fi.Size(), fi.ModTime(), c.Parse(data)
	return c.value
}

type SubagentUsages struct{ SubagentTally }

type SubagentTally interface {
	Has(id string) bool
	Add(id string, into map[sessionstore.UsageBucket]ctxusage.APITokens)
	UnmatchedEvent() *conv.HistoryEvent
	Baseline() *conv.HistoryUsageBaseline
}

func EmptySubagentUsages() SubagentUsages {
	return SubagentUsages{}
}

func (s SubagentUsages) Has(id string) bool {
	return s.SubagentTally != nil && s.SubagentTally.Has(id)
}

func (s SubagentUsages) Add(id string, into map[sessionstore.UsageBucket]ctxusage.APITokens) {
	if s.SubagentTally != nil {
		s.SubagentTally.Add(id, into)
	}
}

func (s SubagentUsages) UnmatchedEvent() *conv.HistoryEvent {
	if s.SubagentTally == nil {
		return nil
	}
	return s.SubagentTally.UnmatchedEvent()
}

func (s SubagentUsages) Baseline() *conv.HistoryUsageBaseline {
	if s.SubagentTally == nil {
		return nil
	}
	return s.SubagentTally.Baseline()
}

func (s SubagentUsages) Event(toolUse string) *conv.HistoryEvent {
	models := map[sessionstore.UsageBucket]ctxusage.APITokens{}
	s.Add(toolUse, models)
	return SubagentUsageEvent(toolUse, models)
}

func (s SubagentUsages) SubagentCalls(e conv.HistoryEvent) []string {
	if e.Type != "assistant" || e.Message == nil {
		return nil
	}
	var out []string
	for _, b := range e.Message.Content.Blocks {
		if b.Type == "tool_use" && b.ID != "" && s.Has(b.ID) {
			out = append(out, b.ID)
		}
	}
	return out
}

func SubagentUsageEvent(toolUse string, models map[sessionstore.UsageBucket]ctxusage.APITokens) *conv.HistoryEvent {
	if len(models) == 0 {
		return nil
	}
	keys := slices.Collect(maps.Keys(models))
	slices.SortFunc(keys, func(a, b sessionstore.UsageBucket) int {
		if a.Model != b.Model {
			return strings.Compare(a.Model, b.Model)
		}
		return strings.Compare(a.Speed, b.Speed)
	})
	list := make([]conv.SubagentUsageModel, 0, len(keys))
	for _, k := range keys {
		list = append(list, conv.SubagentUsageModel{Model: k.Model, Usage: models[k]})
	}
	raw, _ := json.Marshal(struct {
		Type      string                    `json:"type"`
		ToolUseID string                    `json:"tool_use_id"`
		Models    []conv.SubagentUsageModel `json:"models"`
	}{"subagent_usage", toolUse, list})
	return &conv.HistoryEvent{
		Type:      "subagent_usage",
		ToolUseID: toolUse,
		Models:    list,
		Raw:       raw,
	}
}

type ModelSubagents struct {
	unmatchedID    string
	byCall         map[string]map[string][3]int64
	unmatched      map[string][3]int64
	mainTotal      [3]int64
	mainCacheWrite int64
	mainThought    int64
	childModels    map[string][3]int64
	childThought   int64
}

// NewModelSubagents 把 agy 或 Codex 的历史子会话用量包装成统计接口，unmatchedID 是对不上调用的子会话用量事件所挂的标识。
func NewModelSubagents(unmatchedID string, u conv.SessionHistoryUsage) ModelSubagents {
	return ModelSubagents{
		unmatchedID:    unmatchedID,
		byCall:         u.ByCall,
		unmatched:      u.Unmatched,
		mainTotal:      u.MainTotal,
		mainCacheWrite: u.MainCacheWrite,
		mainThought:    u.MainThought,
		childModels:    u.ChildModels,
		childThought:   u.ChildThought,
	}
}

func (s ModelSubagents) Has(id string) bool { _, ok := s.byCall[id]; return ok }

func AgyTokens(v [3]int64) ctxusage.Tokens {
	return ctxusage.Tokens{Input: v[0], Output: v[1], CacheRead: v[2]}
}

func agyAPITokens(v [3]int64) ctxusage.APITokens {
	return ctxusage.APITokens{Input: v[0], Output: v[1], CacheRead: v[2]}
}

func AgyModelTokens(src map[string][3]int64) map[string]ctxusage.Tokens {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]ctxusage.Tokens, len(src))
	for m, v := range src {
		out[m] = AgyTokens(v)
	}
	return out
}

func agyModelBuckets(src map[string][3]int64) map[sessionstore.UsageBucket]ctxusage.APITokens {
	if len(src) == 0 {
		return nil
	}
	out := make(map[sessionstore.UsageBucket]ctxusage.APITokens, len(src))
	for m, v := range src {
		out[sessionstore.UsageBucket{Model: m}] = agyAPITokens(v)
	}
	return out
}

func (s ModelSubagents) Add(id string, into map[sessionstore.UsageBucket]ctxusage.APITokens) {
	for m, v := range s.byCall[id] {
		k := sessionstore.UsageBucket{Model: m}
		into[k] = into[k].Add(agyAPITokens(v))
	}
}

func (s ModelSubagents) UnmatchedEvent() *conv.HistoryEvent {
	if len(s.unmatched) == 0 {
		return nil
	}
	return SubagentUsageEvent(s.unmatchedID, agyModelBuckets(s.unmatched))
}

func (s ModelSubagents) Baseline() *conv.HistoryUsageBaseline {
	mainTok := AgyTokens(s.mainTotal)
	mainTok.CacheWrite = max(int64(0), s.mainCacheWrite)
	if mainTok.Total() <= 0 && s.mainThought <= 0 && len(s.childModels) == 0 && s.childThought <= 0 {
		return nil
	}
	return &conv.HistoryUsageBaseline{
		Main:         mainTok,
		MainThought:  max(int64(0), s.mainThought),
		Children:     AgyModelTokens(s.childModels),
		ChildThought: max(int64(0), s.childThought),
	}
}

func ExportTimelineBlocks(events []conv.HistoryEvent) ([]sessionstore.ExportBlock, map[string]fsutil.Obj) {
	var blocks []sessionstore.ExportBlock
	results := map[string]fsutil.Obj{}
	for _, ev := range events {
		switch ev.Type {
		case "system":
			if ev.Subtype == "compact_boundary" {
				blocks = append(blocks, sessionstore.ExportBlock{Kind: "notice", Notice: locales.M("noticeCompacted")})
			}
		case "user":
			blocks = appendExportUser(blocks, results, ev)
		case "assistant":
			blocks = appendExportAssistant(blocks, results, ev)
		}
	}
	return blocks, results
}

func appendExportUser(blocks []sessionstore.ExportBlock, results map[string]fsutil.Obj, ev conv.HistoryEvent) []sessionstore.ExportBlock {
	if ev.Message == nil {
		return blocks
	}
	hasResult := false
	for _, b := range ev.Message.Content.Blocks {
		if b.Type == "tool_result" {
			hasResult = true
			content := b.Content.Flatten()
			if b.IsError && content == "" && ev.ToolUseResult != nil && ev.ToolUseResult.ExitCode != nil && *ev.ToolUseResult.ExitCode != 0 {
				content = fmt.Sprintf("exit code %d", *ev.ToolUseResult.ExitCode)
			}
			results[b.ToolUseID] = fsutil.Obj{
				"is_error": b.IsError,
				"content":  content,
			}
		}
	}
	if hasResult {
		return blocks
	}
	if ev.Peer != "" {
		if body := strings.TrimSpace(ev.Message.Content.Flatten()); body != "" {
			blocks = append(blocks, sessionstore.ExportBlock{Kind: "peer", Name: ev.Peer, Text: body})
		}
		return blocks
	}
	images := 0
	for _, b := range ev.Message.Content.Blocks {
		if b.Type == "image" {
			images++
		}
	}
	text := strings.TrimSpace(ev.Message.Content.Flatten())
	if images == 0 {
		if out, handled := appendExportShell(blocks, text); handled {
			return out
		}
	}
	if text != "" || images > 0 {
		blocks = append(blocks, sessionstore.ExportBlock{Kind: "user", Text: text, Images: images})
	}
	return blocks
}

func appendExportShell(blocks []sessionstore.ExportBlock, text string) ([]sessionstore.ExportBlock, bool) {
	if cmd, rest, ok := transcript.SplitShellInput(text); ok {
		blocks = append(blocks, sessionstore.ExportBlock{Kind: "user", Text: "! " + cmd})
		return appendExportShellTail(blocks, rest), true
	}
	if strings.HasPrefix(text, "<bash-stdout>") || strings.HasPrefix(text, "<bash-stderr>") {
		if out := sessionstore.BashOutputExport(text); out != "" {
			blocks = append(blocks, sessionstore.ExportBlock{Kind: "text", Text: out})
		}
		return blocks, true
	}
	return blocks, false
}

func appendExportShellTail(blocks []sessionstore.ExportBlock, rest string) []sessionstore.ExportBlock {
	if rest == "" {
		return blocks
	}
	if strings.HasPrefix(rest, "<bash-stdout>") || strings.HasPrefix(rest, "<bash-stderr>") {
		if out := sessionstore.BashOutputExport(rest); out != "" {
			return append(blocks, sessionstore.ExportBlock{Kind: "text", Text: out})
		}
		return blocks
	}
	return append(blocks, sessionstore.ExportBlock{Kind: "user", Text: rest})
}

func appendExportAssistant(blocks []sessionstore.ExportBlock, results map[string]fsutil.Obj, ev conv.HistoryEvent) []sessionstore.ExportBlock {
	if ev.Message == nil {
		return blocks
	}
	for _, b := range ev.Message.Content.Blocks {
		switch {
		case b.Type == "text" && strings.TrimSpace(b.Text) != "":
			blocks = append(blocks, sessionstore.ExportBlock{Kind: "text", Text: strings.TrimSpace(b.Text)})
		case b.Type == "thinking" && strings.TrimSpace(b.Thinking) != "":
			blocks = append(blocks, sessionstore.ExportBlock{Kind: "thinking", Text: strings.TrimSpace(b.Thinking)})
		case b.Type == "tool_use" || b.Type == "server_tool_use":
			blocks = append(blocks, sessionstore.ExportBlock{Kind: "tool", ToolID: b.ID, Name: b.Name, Detail: toolDetailFromBlock(b)})
		case b.ToolUseID != "" && strings.HasSuffix(b.Type, "_tool_result"):
			results[b.ToolUseID] = fsutil.Obj{}
		}
	}
	return blocks
}

func toolDetailFromBlock(b transcript.Block) string {
	if len(b.Input) == 0 {
		return ""
	}
	var data fsutil.Obj
	if parsed, ok := fsutil.ParseObject(b.Input); ok {
		data = parsed
	}
	return sessionstore.ToolDetail(b.Name, data, b.Input)
}
