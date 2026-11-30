package agystore

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	swarmStepErrorSettle = 60 * time.Second
	swarmStuckThreshold  = 10 * time.Minute
)

var swarmQuotaRe = regexp.MustCompile(`(?i)RESOURCE_EXHAUSTED|quota|\b429\b|exhausted your capacity|rate.?limit`)

// IsSwarmTool 判断工具名是否为 Antigravity 原生 swarm 协调工具。
func IsSwarmTool(name string) bool {
	switch name {
	case "swarm", "post_message", "read_board", "swarm_wait":
		return true
	}
	return false
}

// SwarmMember 是 Antigravity 协同工作板（swarm）中的一位成员（慢变字段，随 conv.state.swarm 推送）。
type SwarmMember struct {
	Name           string `json:"name"`
	Model          string `json:"model,omitempty"`
	Role           string `json:"role,omitempty"`
	Status         string `json:"status"` // "working" | "waiting" | "killed"
	ConversationID string `json:"conversationId,omitempty"`
}

// SwarmState 是当前对话的协同工作板慢变状态（随 conv.state.swarm 推送）。
type SwarmState struct {
	Title             string        `json:"title,omitempty"`
	Members           []SwarmMember `json:"members"`
	WorkingCount      int           `json:"workingCount,omitempty"`
	AlertCount        int           `json:"alertCount,omitempty"`
	RemoteUnsupported bool          `json:"remoteUnsupported,omitempty"`
	Backend           string        `json:"backend,omitempty"`
	ReadError         string        `json:"readError,omitempty"`
}

// CloneSwarm 深拷贝 SwarmState，避免对外发布时发生并发修改。
func CloneSwarm(s *SwarmState) *SwarmState {
	if s == nil {
		return nil
	}
	return &SwarmState{
		Title:             s.Title,
		Members:           slices.Clone(s.Members),
		WorkingCount:      s.WorkingCount,
		AlertCount:        s.AlertCount,
		RemoteUnsupported: s.RemoteUnsupported,
		Backend:           s.Backend,
		ReadError:         s.ReadError,
	}
}

// SwarmControl 是 board.jsonl 中频道变更控制消息的结构。
type SwarmControl struct {
	Op      string               `json:"op,omitempty"`
	Channel string               `json:"channel,omitempty"`
	Topic   string               `json:"topic,omitempty"`
	Members []string             `json:"members,omitempty"`
	Prev    map[string]*[]string `json:"prev,omitempty"`
	Next    map[string]*[]string `json:"next,omitempty"`
}

// SwarmMessage 是共享消息板上的一条帖子，携带解析好的提及与引用结果。
type SwarmMessage struct {
	Seq             int           `json:"seq"`
	Agent           string        `json:"agent"`
	Text            string        `json:"text"`
	Time            string        `json:"time,omitempty"`
	Timestamp       int64         `json:"timestamp,omitempty"`
	Kind            string        `json:"kind,omitempty"`
	RequestID       string        `json:"requestId,omitempty"`
	Channel         string        `json:"channel,omitempty"`
	Control         *SwarmControl `json:"control,omitempty"`
	Mentions        []string      `json:"mentions,omitempty"`
	All             bool          `json:"all,omitempty"`
	ChannelMentions []string      `json:"channelMentions,omitempty"`
	ViaChannel      []string      `json:"viaChannel,omitempty"`
	SeqRefs         []int         `json:"seqRefs,omitempty"`
}

// SwarmChannel 是共享消息板的频道元信息。
type SwarmChannel struct {
	Name      string `json:"name"`
	Topic     string `json:"topic,omitempty"`
	CreatedBy string `json:"createdBy,omitempty"`
	Archived  bool   `json:"archived,omitempty"`
}

// SwarmEdge 是成员间的提及关系边（用于后续关系图）。
type SwarmEdge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Count  int    `json:"count"`
	Direct int    `json:"direct"`
	ViaAll int    `json:"viaAll"`
}

// SwarmPlanGoal 是 plan.json 中的总体目标。
type SwarmPlanGoal struct {
	Title string `json:"title,omitempty"`
	Line  string `json:"line,omitempty"`
}

// SwarmPlanThread 是 plan.json 中的一条任务线。
type SwarmPlanThread struct {
	ID    string   `json:"id,omitempty"`
	Title string   `json:"title,omitempty"`
	Goal  string   `json:"goal,omitempty"`
	Tasks []string `json:"tasks,omitempty"`
}

// SwarmPlan 是协调者写入的 plan.json 概览计划。
type SwarmPlan struct {
	Goal    *SwarmPlanGoal    `json:"goal,omitempty"`
	Tasks   map[string]string `json:"tasks,omitempty"`
	Threads []SwarmPlanThread `json:"threads,omitempty"`
}

// SwarmFailure 是成员最后一步出错的归类结果。
type SwarmFailure struct {
	Kind string `json:"kind"` // "error" | "quota"
	Text string `json:"text"`
}

// SwarmAlert 是基于名册与成员 transcript 推导的系统告警项。
type SwarmAlert struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"` // "error" | "quota" | "stuck"
	Member         string `json:"member"`
	ConversationID string `json:"conversationId,omitempty"`
	Detail         string `json:"detail,omitempty"`
	Since          int64  `json:"since,omitempty"`
}

// SwarmMemberDetail 是单个 swarm 成员的完整动态视图。
type SwarmMemberDetail struct {
	Name               string        `json:"name"`
	ConversationID     string        `json:"conversationId,omitempty"`
	Role               string        `json:"role,omitempty"`
	Model              string        `json:"model,omitempty"`
	DesiredModel       string        `json:"desiredModel,omitempty"`
	AppliedModel       string        `json:"appliedModel,omitempty"`
	Phase              string        `json:"phase,omitempty"`
	DesiredState       string        `json:"desiredState,omitempty"`
	WorkspaceMode      string        `json:"workspaceMode,omitempty"`
	Workspace          string        `json:"workspace,omitempty"`
	WakeMode           string        `json:"wakeMode,omitempty"`
	Status             string        `json:"status"` // "working" | "waiting" | "killed"
	Killed             bool          `json:"killed,omitempty"`
	IsRoleWorker       bool          `json:"isRoleWorker,omitempty"`
	WaitSince          int           `json:"waitSince,omitempty"`
	LastReadSeq        int           `json:"lastReadSeq,omitempty"`
	LastNudgedSeq      int           `json:"lastNudgedSeq,omitempty"`
	LastParkBlockedSeq int           `json:"lastParkBlockedSeq,omitempty"`
	Channels           []string      `json:"channels,omitempty"`
	Steps              int           `json:"steps,omitempty"`
	Activity           string        `json:"activity,omitempty"`
	ActivityKind       string        `json:"activityKind,omitempty"`
	Posts              int           `json:"posts,omitempty"`
	LastPostSeq        int           `json:"lastPostSeq,omitempty"`
	LastPostTime       string        `json:"lastPostTime,omitempty"`
	LastPostTs         int64         `json:"lastPostTs,omitempty"`
	Unread             int           `json:"unread,omitempty"`
	Failure            *SwarmFailure `json:"failure,omitempty"`
	TranscriptMtime    int64         `json:"transcriptMtime,omitempty"`
}

// SwarmSnapshot 是单个 swarm 的完整落盘快照（供看板订阅与慢变状态投影复用）。
// Read 返回的快照及其内部切片、映射与指针均为只读不可变数据，调用方不得就地修改。
type SwarmSnapshot struct {
	SessionID         string              `json:"sessionId"`
	SwarmID           string              `json:"swarmId,omitempty"`
	Title             string              `json:"title,omitempty"`
	Backend           string              `json:"backend,omitempty"`
	RemoteUnsupported bool                `json:"remoteUnsupported,omitempty"`
	Head              int                 `json:"head"`
	BoardEpoch        int                 `json:"boardEpoch,omitempty"`
	Members           []SwarmMemberDetail `json:"members"`
	Messages          []SwarmMessage      `json:"messages"`
	Channels          []SwarmChannel      `json:"channels,omitempty"`
	Edges             []SwarmEdge         `json:"edges,omitempty"`
	Plan              *SwarmPlan          `json:"plan,omitempty"`
	Alerts            []SwarmAlert        `json:"alerts,omitempty"`
	WorkingCount      int                 `json:"workingCount,omitempty"`
	AlertCount        int                 `json:"alertCount,omitempty"`
	ReadError         string              `json:"readError,omitempty"`
	Stale             bool                `json:"stale,omitempty"`
}

// State 投影出适合随 conv.state.swarm 推送的慢变摘要。
func (s *SwarmSnapshot) State() *SwarmState {
	if s == nil {
		return nil
	}
	members := make([]SwarmMember, len(s.Members))
	for i, m := range s.Members {
		members[i] = SwarmMember{
			Name:           m.Name,
			Model:          m.Model,
			Role:           m.Role,
			Status:         m.Status,
			ConversationID: m.ConversationID,
		}
	}
	return &SwarmState{
		Title:             s.Title,
		Members:           members,
		WorkingCount:      s.WorkingCount,
		AlertCount:        s.AlertCount,
		RemoteUnsupported: s.RemoteUnsupported,
		Backend:           s.Backend,
		ReadError:         s.ReadError,
	}
}

// MemberByConversationID 按成员会话号在名册中查找成员。
func (s *SwarmSnapshot) MemberByConversationID(convID string) (SwarmMemberDetail, bool) {
	if s == nil || convID == "" {
		return SwarmMemberDetail{}, false
	}
	for _, m := range s.Members {
		if m.ConversationID == convID {
			return m, true
		}
	}
	return SwarmMemberDetail{}, false
}

// ---------------------------------------------------------------------------
// 落盘 JSON 解析结构与缓存
// ---------------------------------------------------------------------------

type rawSwarmAnchor struct {
	Version   int    `json:"version"`
	Backend   string `json:"backend"`
	SwarmID   string `json:"swarm_id"`
	DB        string `json:"db"`
	CreatedAt string `json:"created_at"`
}

type rawSwarmMember struct {
	ConversationID     string    `json:"conversation_id"`
	Role               string    `json:"role"`
	Model              string    `json:"model"`
	AppliedModel       string    `json:"applied_model"`
	DesiredModel       string    `json:"desired_model"`
	Phase              string    `json:"phase"`
	DesiredState       string    `json:"desired_state"`
	WorkspaceMode      string    `json:"workspace_mode"`
	Workspace          string    `json:"workspace"`
	WakeMode           string    `json:"wake_mode"`
	WaitSince          int       `json:"wait_since"`
	LastReadSeq        int       `json:"last_read_seq"`
	LastNudgedSeq      int       `json:"last_nudged_seq"`
	LastParkBlockedSeq int       `json:"last_park_blocked_seq"`
	Killed             bool      `json:"killed"`
	Channels           *[]string `json:"channels"`
}

type rawSwarmRoster struct {
	Title   string                     `json:"title"`
	Members map[string]*rawSwarmMember `json:"members"`
}

type memberPostStats struct {
	posts        int
	lastPostSeq  int
	lastPostTime string
	lastPostTs   int64
}

type derivedBoardState struct {
	boardStat  fileStat
	boardEpoch int
	rosterKey  string
	msgCount   int
	messages   []SwarmMessage
	channels   []SwarmChannel
	posts      map[string]memberPostStats
	edges      map[string]SwarmEdge
	edgeList   []SwarmEdge
}

type swarmCacheEntry struct {
	anchorStat  fileStat
	anchorValid bool
	anchor      rawSwarmAnchor

	membersStat  fileStat
	membersValid bool
	roster       rawSwarmRoster

	planStat  fileStat
	planValid bool
	plan      *SwarmPlan

	lastGoodBoard []rawBoardMsg
	lastGoodEpoch int
	derived       *derivedBoardState

	lastGood            *SwarmSnapshot
	lastGoodAnchorStat  fileStat
	lastGoodMembersStat fileStat
	lastGoodPlanStat    fileStat
	lastGoodDerived     *derivedBoardState
	lastGoodTranscripts []*transcriptSummary
	lastGoodNow         time.Time
	nextAlertAt         time.Time
}

func (e *swarmCacheEntry) canReuseLastGood(
	anchorStat, membersStat, planStat fileStat,
	derived *derivedBoardState,
	trs []*transcriptSummary,
	now time.Time,
) bool {
	if e.lastGood == nil || e.lastGood.RemoteUnsupported {
		return false
	}
	if e.lastGoodAnchorStat != anchorStat || e.lastGoodMembersStat != membersStat ||
		e.lastGoodPlanStat != planStat || e.lastGoodDerived != derived {
		return false
	}
	if !slices.Equal(e.lastGoodTranscripts, trs) {
		return false
	}
	if now.Before(e.lastGoodNow) {
		return false
	}
	if !e.nextAlertAt.IsZero() && !now.Before(e.nextAlertAt) {
		return false
	}
	return true
}

type swarmReaderMetrics struct {
	anchorParses     int
	membersParses    int
	planParses       int
	boardFullReads   int
	boardAppendReads int
	boardCacheHits   int
	transcriptParses int
	derivedRebuilds  int
}

// SwarmReader 是 Antigravity 原生 swarm 落盘状态的只读读取器。并发安全。
type SwarmReader struct {
	mu              sync.Mutex
	now             func() time.Time
	maxAnchorBytes  int64
	maxMembersBytes int64
	maxPlanBytes    int64
	maxBoardBytes   int64
	smallFiles      map[string]*smallFileEntry
	boards          map[string]*boardFileEntry
	transcripts     map[string]*transcriptCacheEntry
	swarms          map[string]*swarmCacheEntry
	nextEpoch       int
	metrics         swarmReaderMetrics
}

// NewSwarmReader 构造只读 swarm 读取器；now 为 nil 时使用 time.Now。
func NewSwarmReader(now func() time.Time) *SwarmReader {
	if now == nil {
		now = time.Now
	}
	return &SwarmReader{
		now:             now,
		maxAnchorBytes:  maxSwarmAnchorBytes,
		maxMembersBytes: maxSwarmMembersBytes,
		maxPlanBytes:    maxSwarmPlanBytes,
		maxBoardBytes:   maxSwarmBoardBytes,
		smallFiles:      map[string]*smallFileEntry{},
		boards:          map[string]*boardFileEntry{},
		transcripts:     map[string]*transcriptCacheEntry{},
		swarms:          map[string]*swarmCacheEntry{},
	}
}

func (r *SwarmReader) stats() swarmReaderMetrics {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.metrics
}

// Forget 清理指定会话在读取器中的缓存。
func (r *SwarmReader) Forget(agyDir, sessionID string) {
	if agyDir == "" || !IsSessionID(sessionID) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := filepath.Clean(agyDir) + "\x00" + sessionID
	delete(r.swarms, key)
	dir := swarmDirPath(agyDir, sessionID)
	delete(r.smallFiles, filepath.Join(dir, "swarm.json"))
	delete(r.smallFiles, filepath.Join(dir, "members.json"))
	delete(r.smallFiles, filepath.Join(dir, "plan.json"))
	delete(r.boards, filepath.Join(dir, "board.jsonl"))
}

// State 读取会话 sessionID 的慢变 SwarmState（供 conv.state.swarm）；无 swarm 时返回 nil。
func (r *SwarmReader) State(agyDir, sessionID string) *SwarmState {
	return r.Read(agyDir, sessionID).State()
}

// Read 读取会话 sessionID 的完整 swarm 快照；无 swarm 或 sessionID 不合法时返回 nil。
func (r *SwarmReader) Read(agyDir, sessionID string) *SwarmSnapshot {
	if agyDir == "" || !IsSessionID(sessionID) {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	key := filepath.Clean(agyDir) + "\x00" + sessionID
	dir := swarmDirPath(agyDir, sessionID)
	anchorRes := readSmallFileCached(r.smallFiles, filepath.Join(dir, "swarm.json"), r.maxAnchorBytes)
	membersRes := readSmallFileCached(r.smallFiles, filepath.Join(dir, "members.json"), r.maxMembersBytes)

	if !anchorRes.stat.exists && !membersRes.stat.exists {
		r.clearSwarmEntry(key, dir)
		return nil
	}
	entry := r.ensureEntry(key)

	var errs []string
	addErr := func(msg string) {
		if msg != "" {
			errs = append(errs, msg)
		}
	}

	anchor, anchorErr := r.loadAnchor(entry, anchorRes)
	addErr(anchorErr)
	if anchor.Backend != "" && anchor.Backend != "local" {
		return buildRemoteSnapshot(entry, sessionID, anchor, errs)
	}

	if !membersRes.stat.exists {
		if len(errs) > 0 {
			return staleSnapshot(entry.lastGood, sessionID, anchor, strings.Join(errs, "; "))
		}
		r.clearSwarmEntry(key, dir)
		return nil
	}

	roster, rosterErr := r.loadRoster(entry, membersRes)
	if rosterErr != "" {
		addErr(rosterErr)
		return staleSnapshot(entry.lastGood, sessionID, anchor, strings.Join(errs, "; "))
	}

	rawMsgs, boardStat, boardEpoch, boardErr := r.loadBoard(entry, filepath.Join(dir, "board.jsonl"))
	addErr(boardErr)

	plan, planErr := r.loadPlan(entry, filepath.Join(dir, "plan.json"))
	addErr(planErr)

	names := sortedRosterNames(roster)
	derived := r.computeDerivedBoard(entry, roster, names, rawMsgs, boardStat, boardEpoch)
	trs := r.readMemberTranscripts(agyDir, roster, names)
	now := r.now()
	if len(errs) == 0 && entry.canReuseLastGood(anchorRes.stat, membersRes.stat, entry.planStat, derived, trs, now) {
		return entry.lastGood
	}

	head := boardHeadSeq(rawMsgs)
	members, alerts, workingCount, nextAlertAt := buildMemberDetails(roster, names, rawMsgs, derived, trs, head, now)

	snap := &SwarmSnapshot{
		SessionID:    sessionID,
		SwarmID:      anchor.SwarmID,
		Title:        roster.Title,
		Backend:      anchor.Backend,
		Head:         head,
		BoardEpoch:   boardEpoch,
		Members:      members,
		Messages:     derived.messages,
		Channels:     derived.channels,
		Edges:        derived.edgeList,
		Plan:         plan,
		Alerts:       alerts,
		WorkingCount: workingCount,
		AlertCount:   len(alerts),
	}
	if len(errs) > 0 {
		snap.ReadError = strings.Join(errs, "; ")
		snap.Stale = true
		return snap
	}
	entry.lastGood = snap
	entry.lastGoodAnchorStat = anchorRes.stat
	entry.lastGoodMembersStat = membersRes.stat
	entry.lastGoodPlanStat = entry.planStat
	entry.lastGoodDerived = derived
	entry.lastGoodTranscripts = trs
	entry.lastGoodNow = now
	entry.nextAlertAt = nextAlertAt
	return snap
}

func (r *SwarmReader) ensureEntry(key string) *swarmCacheEntry {
	if entry := r.swarms[key]; entry != nil {
		return entry
	}
	entry := &swarmCacheEntry{}
	r.swarms[key] = entry
	return entry
}

func (r *SwarmReader) clearSwarmEntry(key, dir string) {
	delete(r.swarms, key)
	delete(r.boards, filepath.Join(dir, "board.jsonl"))
	delete(r.smallFiles, filepath.Join(dir, "plan.json"))
}

func (r *SwarmReader) loadAnchor(entry *swarmCacheEntry, res smallFileResult) (rawSwarmAnchor, string) {
	if !res.stat.exists {
		entry.anchorValid = false
		entry.anchorStat = fileStat{}
		entry.anchor = rawSwarmAnchor{}
		return rawSwarmAnchor{}, ""
	}
	if res.readErr != "" {
		return entry.anchor, "swarm.json: " + res.readErr
	}
	if entry.anchorValid && entry.anchorStat == res.stat {
		return entry.anchor, ""
	}
	r.metrics.anchorParses++
	parsed, err := parseSwarmAnchor(res.data)
	if err != nil {
		return entry.anchor, "swarm.json: " + err.Error()
	}
	entry.anchor = parsed
	entry.anchorStat = res.stat
	entry.anchorValid = true
	return parsed, ""
}

func buildRemoteSnapshot(entry *swarmCacheEntry, sessionID string, anchor rawSwarmAnchor, errs []string) *SwarmSnapshot {
	snap := &SwarmSnapshot{
		SessionID:         sessionID,
		SwarmID:           anchor.SwarmID,
		Backend:           anchor.Backend,
		RemoteUnsupported: true,
		Members:           []SwarmMemberDetail{},
		Messages:          []SwarmMessage{},
	}
	if len(errs) > 0 {
		snap.ReadError = strings.Join(errs, "; ")
		snap.Stale = true
		return snap
	}
	entry.lastGood = snap
	return snap
}

func (r *SwarmReader) loadRoster(entry *swarmCacheEntry, res smallFileResult) (rawSwarmRoster, string) {
	if res.readErr != "" {
		return rawSwarmRoster{}, "members.json: " + res.readErr
	}
	if entry.membersValid && entry.membersStat == res.stat {
		return entry.roster, ""
	}
	r.metrics.membersParses++
	parsed, err := parseSwarmRoster(res.data)
	if err != nil {
		return rawSwarmRoster{}, "members.json: " + err.Error()
	}
	entry.roster = parsed
	entry.membersStat = res.stat
	entry.membersValid = true
	return parsed, ""
}

func (r *SwarmReader) loadBoard(entry *swarmCacheEntry, path string) ([]rawBoardMsg, fileStat, int, string) {
	res := r.readBoardCached(path)
	if res.readErr != "" {
		st := res.stat
		if entry.derived != nil {
			st = entry.derived.boardStat
		}
		return entry.lastGoodBoard, st, entry.lastGoodEpoch, res.readErr
	}
	entry.lastGoodBoard = res.msgs
	entry.lastGoodEpoch = res.epoch
	return res.msgs, res.stat, res.epoch, ""
}

func (r *SwarmReader) loadPlan(entry *swarmCacheEntry, path string) (*SwarmPlan, string) {
	res := readSmallFileCached(r.smallFiles, path, r.maxPlanBytes)
	if !res.stat.exists {
		entry.planValid = false
		entry.planStat = fileStat{}
		entry.plan = nil
		return nil, ""
	}
	if res.readErr != "" {
		return entry.plan, "plan.json: " + res.readErr
	}
	if entry.planValid && entry.planStat == res.stat {
		return entry.plan, ""
	}
	r.metrics.planParses++
	parsed, err := parseSwarmPlan(res.data)
	if err != nil {
		return entry.plan, "plan.json: " + err.Error()
	}
	entry.plan = parsed
	entry.planStat = res.stat
	entry.planValid = true
	return parsed, ""
}

func boardHeadSeq(msgs []rawBoardMsg) int {
	if len(msgs) == 0 {
		return 0
	}
	if head := msgs[len(msgs)-1].Seq; head > 0 {
		return head
	}
	return len(msgs)
}

func (r *SwarmReader) readMemberTranscripts(agyDir string, roster rawSwarmRoster, names []string) []*transcriptSummary {
	trs := make([]*transcriptSummary, len(names))
	for i, name := range names {
		if m := roster.Members[name]; m != nil && IsSessionID(m.ConversationID) {
			trs[i] = r.readTranscriptSummary(agyDir, m.ConversationID)
		}
	}
	return trs
}

func buildMemberDetails(
	roster rawSwarmRoster,
	names []string,
	rawMsgs []rawBoardMsg,
	derived *derivedBoardState,
	trs []*transcriptSummary,
	head int,
	now time.Time,
) ([]SwarmMemberDetail, []SwarmAlert, int, time.Time) {
	members := make([]SwarmMemberDetail, 0, len(names))
	var alerts []SwarmAlert
	workingCount := 0
	var nextAlertAt time.Time
	recordNext := func(t time.Time) {
		if nextAlertAt.IsZero() || t.Before(nextAlertAt) {
			nextAlertAt = t
		}
	}
	for i, name := range names {
		m := roster.Members[name]
		if m == nil {
			continue
		}
		tr := trs[i]
		detail, trMtimeNs := buildMemberDetail(name, m, tr, rawMsgs, derived, head, now)
		members = append(members, detail)
		if !detail.Killed && !detail.IsRoleWorker && detail.Role != "coordinator" && detail.Status == "working" {
			workingCount++
		}
		if alert, ok := memberAlertOf(detail, trMtimeNs, now); ok {
			alerts = append(alerts, alert)
		}
		if t, ok := nextMemberAlertTransition(detail, tr, trMtimeNs, now); ok {
			recordNext(t)
		}
	}
	sort.Slice(members, func(i, j int) bool {
		ci := members[i].Role == "coordinator"
		cj := members[j].Role == "coordinator"
		if ci != cj {
			return ci
		}
		return members[i].Name < members[j].Name
	})
	return members, alerts, workingCount, nextAlertAt
}

// nextMemberAlertTransition 返回成员在落盘文件未变的前提下，最早可能因时钟推进而改变 Failure 或 stuck 告警的时刻。
func nextMemberAlertTransition(detail SwarmMemberDetail, tr *transcriptSummary, trMtimeNs int64, now time.Time) (time.Time, bool) {
	var next time.Time
	consider := func(t time.Time) {
		if now.Before(t) && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	if tr != nil && tr.HasLast && tr.Last.Type != "ERROR_MESSAGE" && tr.Last.Status == "ERROR" && tr.MtimeNs > 0 {
		consider(time.Unix(0, tr.MtimeNs).Add(swarmStepErrorSettle))
	}
	if !detail.Killed && !detail.IsRoleWorker && detail.Failure == nil && detail.Status == "working" && trMtimeNs > 0 {
		// stuck 判定为严格大于 swarmStuckThreshold，+1ns 后首次满足。
		consider(time.Unix(0, trMtimeNs).Add(swarmStuckThreshold).Add(1))
	}
	return next, !next.IsZero()
}

func buildMemberDetail(
	name string,
	m *rawSwarmMember,
	tr *transcriptSummary,
	rawMsgs []rawBoardMsg,
	derived *derivedBoardState,
	head int,
	now time.Time,
) (SwarmMemberDetail, int64) {
	killed := m.Killed || m.DesiredState == "KILLED" || m.Phase == "KILLED"
	role := SwarmRoleOf(name, m.Role)
	roleWorker := IsSwarmRoleWorker(name, m.Role)
	status := memberStatusOf(killed, m.WakeMode, tr)

	unread := max(0, head-m.LastReadSeq)
	var effChannels []string
	if len(derived.channels) > 0 {
		current := currentMemberChannels(name, m.Channels, rawMsgs)
		unread = visibleUnreadCount(name, m.Role, current, derived.messages, m.LastReadSeq)
		effChannels = slices.Clone(effectiveChannels(m.Role, current, name))
	}

	steps, trMtimeNs, trMtimeMs := 0, int64(0), int64(0)
	activity, activityKind := "", ""
	if tr != nil {
		steps = tr.Steps
		trMtimeNs = tr.MtimeNs
		trMtimeMs = tr.MtimeNs / int64(time.Millisecond)
		if status == "working" {
			activity = tr.Activity
			activityKind = tr.ActivityKind
		}
	}

	ps := derived.posts[name]
	return SwarmMemberDetail{
		Name:               name,
		ConversationID:     m.ConversationID,
		Role:               role,
		Model:              cmp.Or(m.Model, m.AppliedModel, m.DesiredModel),
		DesiredModel:       m.DesiredModel,
		AppliedModel:       m.AppliedModel,
		Phase:              m.Phase,
		DesiredState:       m.DesiredState,
		WorkspaceMode:      m.WorkspaceMode,
		Workspace:          m.Workspace,
		WakeMode:           m.WakeMode,
		Status:             status,
		Killed:             killed,
		IsRoleWorker:       roleWorker,
		WaitSince:          m.WaitSince,
		LastReadSeq:        m.LastReadSeq,
		LastNudgedSeq:      m.LastNudgedSeq,
		LastParkBlockedSeq: m.LastParkBlockedSeq,
		Channels:           effChannels,
		Steps:              steps,
		Activity:           activity,
		ActivityKind:       activityKind,
		Posts:              ps.posts,
		LastPostSeq:        ps.lastPostSeq,
		LastPostTime:       ps.lastPostTime,
		LastPostTs:         ps.lastPostTs,
		Unread:             unread,
		Failure:            memberStepFailure(tr, now),
		TranscriptMtime:    trMtimeMs,
	}, trMtimeNs
}

func memberAlertOf(m SwarmMemberDetail, trMtimeNs int64, now time.Time) (SwarmAlert, bool) {
	if m.Killed || m.IsRoleWorker {
		return SwarmAlert{}, false
	}
	if m.Failure != nil {
		return SwarmAlert{
			ID:             "sys-" + m.Name + "-" + m.Failure.Kind,
			Kind:           m.Failure.Kind,
			Member:         m.Name,
			ConversationID: m.ConversationID,
			Detail:         m.Failure.Text,
		}, true
	}
	if m.Status == "working" && trMtimeNs > 0 && now.Sub(time.Unix(0, trMtimeNs)) > swarmStuckThreshold {
		return SwarmAlert{
			ID:             "sys-" + m.Name + "-stuck",
			Kind:           "stuck",
			Member:         m.Name,
			ConversationID: m.ConversationID,
			Since:          m.TranscriptMtime,
		}, true
	}
	return SwarmAlert{}, false
}

func swarmDirPath(agyDir, sessionID string) string {
	return filepath.Join(agyDir, "brain", sessionID, ".system_generated", "swarm")
}

func staleSnapshot(lastGood *SwarmSnapshot, sessionID string, anchor rawSwarmAnchor, readErr string) *SwarmSnapshot {
	if lastGood != nil {
		out := *lastGood
		out.Stale = true
		out.ReadError = readErr
		return &out
	}
	return &SwarmSnapshot{
		SessionID: sessionID,
		SwarmID:   anchor.SwarmID,
		Backend:   anchor.Backend,
		Members:   []SwarmMemberDetail{},
		Messages:  []SwarmMessage{},
		Stale:     true,
		ReadError: readErr,
	}
}

func parseSwarmJSONObject[T any](data []byte) (T, error) {
	var zero T
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return zero, fmt.Errorf("invalid JSON object")
	}
	var out T
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return zero, err
	}
	return out, nil
}

func parseSwarmAnchor(data []byte) (rawSwarmAnchor, error) {
	return parseSwarmJSONObject[rawSwarmAnchor](data)
}

func parseSwarmRoster(data []byte) (rawSwarmRoster, error) {
	r, err := parseSwarmJSONObject[rawSwarmRoster](data)
	if err != nil {
		return rawSwarmRoster{}, err
	}
	if r.Members == nil {
		r.Members = map[string]*rawSwarmMember{}
	}
	return r, nil
}

func parseSwarmPlan(data []byte) (*SwarmPlan, error) {
	p, err := parseSwarmJSONObject[SwarmPlan](data)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func sortedRosterNames(roster rawSwarmRoster) []string {
	names := make([]string, 0, len(roster.Members))
	for name, m := range roster.Members {
		if m != nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func rosterShapeKey(roster rawSwarmRoster, names []string) string {
	var b strings.Builder
	for i, n := range names {
		if i > 0 {
			b.WriteByte('\x1e')
		}
		m := roster.Members[n]
		b.WriteString(n)
		b.WriteByte('\x1f')
		b.WriteString(SwarmRoleOf(n, m.Role))
		b.WriteByte('\x1f')
		if IsSwarmRoleWorker(n, m.Role) {
			b.WriteByte('1')
		} else {
			b.WriteByte('0')
		}
		b.WriteByte('\x1f')
		if m.Channels != nil {
			b.WriteByte('[')
			b.WriteString(strings.Join(*m.Channels, ","))
			b.WriteByte(']')
		}
	}
	return b.String()
}

func (r *SwarmReader) computeDerivedBoard(
	entry *swarmCacheEntry,
	roster rawSwarmRoster,
	names []string,
	msgs []rawBoardMsg,
	boardStat fileStat,
	boardEpoch int,
) *derivedBoardState {
	rKey := rosterShapeKey(roster, names)
	prev := entry.derived
	if prev != nil && prev.boardStat == boardStat && prev.boardEpoch == boardEpoch && prev.rosterKey == rKey && prev.msgCount == len(msgs) {
		return prev
	}

	// 单频道增量快路径（同 board_cache.mjs computeDerivedBoard）
	if prev != nil && prev.boardEpoch == boardEpoch && prev.rosterKey == rKey && len(prev.channels) == 0 && len(msgs) > prev.msgCount {
		tail := msgs[prev.msgCount:]
		canAppend := true
		for _, m := range tail {
			if messageChannel(m) != SwarmMainChannel || m.Control != nil || strings.Contains(m.Text, "@#") {
				canAppend = false
				break
			}
		}
		if canAppend {
			posts := maps.Clone(prev.posts)
			edges := maps.Clone(prev.edges)
			added := processBoardSlice(roster, names, msgs, prev.msgCount, nil, posts, edges)
			messages := make([]SwarmMessage, len(prev.messages)+len(added))
			copy(messages, prev.messages)
			copy(messages[len(prev.messages):], added)
			d := &derivedBoardState{
				boardStat:  boardStat,
				boardEpoch: boardEpoch,
				rosterKey:  rKey,
				msgCount:   len(msgs),
				messages:   messages,
				channels:   prev.channels,
				posts:      posts,
				edges:      edges,
				edgeList:   sortedEdgeList(edges),
			}
			entry.derived = d
			return d
		}
	}

	r.metrics.derivedRebuilds++
	posts := map[string]memberPostStats{}
	edges := map[string]SwarmEdge{}
	channels := buildChannelRegistry(msgs)
	byChannel := buildChannelAddressees(roster, names, msgs, channels)
	messages := processBoardSlice(roster, names, msgs, 0, byChannel, posts, edges)
	d := &derivedBoardState{
		boardStat:  boardStat,
		boardEpoch: boardEpoch,
		rosterKey:  rKey,
		msgCount:   len(msgs),
		messages:   messages,
		channels:   channels,
		posts:      posts,
		edges:      edges,
		edgeList:   sortedEdgeList(edges),
	}
	entry.derived = d
	return d
}

type channelAddresseeResult struct {
	channels []string
	members  []string
}

func buildChannelAddressees(roster rawSwarmRoster, names []string, msgs []rawBoardMsg, channels []SwarmChannel) func(int, string) *channelAddresseeResult {
	if len(channels) == 0 {
		return nil
	}
	hasAtHash := false
	for _, m := range msgs {
		if strings.Contains(m.Text, "@#") {
			hasAtHash = true
			break
		}
	}
	if !hasAtHash {
		return nil
	}
	active := newChannelTimeline(channels, msgs)
	sets := make(map[string][][]string, len(names))
	for _, n := range names {
		m := roster.Members[n]
		cur := currentMemberChannels(n, m.Channels, msgs)
		at := memberChannelsAt(n, cur, msgs)
		eff := make([][]string, len(at))
		for i, s := range at {
			eff[i] = effectiveChannels(m.Role, s, n)
		}
		sets[n] = eff
	}
	return func(i int, text string) *channelAddresseeResult {
		if active == nil {
			return nil
		}
		seq := msgs[i].Seq
		var chans []string
		for _, c := range ParseSwarmChannelMentions(text) {
			if c != SwarmMainChannel && active.isActive(c, seq) {
				chans = append(chans, c)
			}
		}
		if len(chans) == 0 {
			return nil
		}
		var members []string
		for _, n := range names {
			set := sets[n][i]
			if slices.Contains(set, SwarmAllChannels) {
				members = append(members, n)
				continue
			}
			for _, c := range chans {
				if slices.Contains(set, c) {
					members = append(members, n)
					break
				}
			}
		}
		return &channelAddresseeResult{channels: chans, members: members}
	}
}

func processBoardSlice(
	roster rawSwarmRoster,
	names []string,
	msgs []rawBoardMsg,
	startIdx int,
	byChannel func(int, string) *channelAddresseeResult,
	posts map[string]memberPostStats,
	edges map[string]SwarmEdge,
) []SwarmMessage {
	out := make([]SwarmMessage, 0, len(msgs)-startIdx)
	for i := startIdx; i < len(msgs); i++ {
		out = append(out, processBoardMsg(roster, names, msgs[i], i, byChannel, posts, edges))
	}
	return out
}

func processBoardMsg(
	roster rawSwarmRoster,
	names []string,
	m rawBoardMsg,
	idx int,
	byChannel func(int, string) *channelAddresseeResult,
	posts map[string]memberPostStats,
	edges map[string]SwarmEdge,
) SwarmMessage {
	ts := parseBoardTimeMs(m.Time)
	chanField := ""
	if ch := messageChannel(m); ch != SwarmMainChannel {
		chanField = ch
	}
	if m.Control != nil {
		return SwarmMessage{
			Seq:       m.Seq,
			Agent:     m.Agent,
			Text:      m.Text,
			Time:      m.Time,
			Timestamp: ts,
			Kind:      m.Kind,
			RequestID: m.RequestID,
			Channel:   chanField,
			Control:   cloneControl(m.Control),
		}
	}
	mentions, all := ParseSwarmMentions(m.Text, names)
	chMentions, viaChannel := resolveChannelMentions(byChannel, idx, m.Agent, m.Text, mentions)
	ps := posts[m.Agent]
	ps.posts++
	ps.lastPostSeq = m.Seq
	ps.lastPostTime = m.Time
	ps.lastPostTs = ts
	posts[m.Agent] = ps

	recordMentionEdges(roster, names, m.Agent, mentions, viaChannel, all, edges)
	return SwarmMessage{
		Seq:             m.Seq,
		Agent:           m.Agent,
		Text:            m.Text,
		Time:            m.Time,
		Timestamp:       ts,
		Kind:            m.Kind,
		RequestID:       m.RequestID,
		Channel:         chanField,
		Mentions:        mentions,
		All:             all,
		ChannelMentions: chMentions,
		ViaChannel:      viaChannel,
		SeqRefs:         ParseSwarmSeqRefs(m.Text),
	}
}

func resolveChannelMentions(
	byChannel func(int, string) *channelAddresseeResult,
	idx int,
	agent, text string,
	mentions []string,
) (chMentions, viaChannel []string) {
	if byChannel == nil {
		return nil, nil
	}
	res := byChannel(idx, text)
	if res == nil || len(res.channels) == 0 {
		return nil, nil
	}
	for _, n := range res.members {
		if n != agent && !slices.Contains(mentions, n) {
			viaChannel = append(viaChannel, n)
		}
	}
	return res.channels, viaChannel
}

func rosterMemberRole(roster rawSwarmRoster, name string) string {
	if m := roster.Members[name]; m != nil {
		return m.Role
	}
	return ""
}

func recordMentionEdges(
	roster rawSwarmRoster,
	names []string,
	sender string,
	mentions, viaChannel []string,
	all bool,
	edges map[string]SwarmEdge,
) {
	if IsSwarmRoleWorker(sender, rosterMemberRole(roster, sender)) {
		return
	}
	directSet := make(map[string]bool, len(mentions)+len(viaChannel))
	for _, n := range mentions {
		directSet[n] = true
	}
	for _, n := range viaChannel {
		directSet[n] = true
	}
	targets := make(map[string]bool, len(directSet))
	if all {
		for _, n := range names {
			targets[n] = true
		}
	}
	for n := range directSet {
		targets[n] = true
	}
	delete(targets, sender)
	for to := range targets {
		if IsSwarmRoleWorker(to, rosterMemberRole(roster, to)) {
			continue
		}
		ek := sender + "\x00" + to
		e := edges[ek]
		if e.From == "" {
			e.From, e.To = sender, to
		}
		e.Count++
		if directSet[to] {
			e.Direct++
		} else {
			e.ViaAll++
		}
		edges[ek] = e
	}
}

func sortedEdgeList(edges map[string]SwarmEdge) []SwarmEdge {
	if len(edges) == 0 {
		return nil
	}
	out := make([]SwarmEdge, 0, len(edges))
	for _, e := range edges {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		return out[i].To < out[j].To
	})
	return out
}

func memberStatusOf(killed bool, wakeMode string, tr *transcriptSummary) string {
	if killed {
		return "killed"
	}
	if tr != nil {
		if tr.Idle {
			return "waiting"
		}
		return "working"
	}
	if wakeMode == "mentions" || wakeMode == "anything" {
		return "waiting"
	}
	return "working"
}

func memberStepFailure(tr *transcriptSummary, now time.Time) *SwarmFailure {
	if tr == nil || !tr.HasLast {
		return nil
	}
	modelErr := tr.Last.Type == "ERROR_MESSAGE"
	settledToolErr := tr.Last.Status == "ERROR" && tr.MtimeNs > 0 && now.Sub(time.Unix(0, tr.MtimeNs)) >= swarmStepErrorSettle
	if !modelErr && !settledToolErr {
		return nil
	}
	text := tr.Last.Error
	if text == "" {
		if modelErr {
			text = "model error"
		} else {
			text = "step failed"
		}
	}
	kind := "error"
	if swarmQuotaRe.MatchString(text) {
		kind = "quota"
	}
	return &SwarmFailure{Kind: kind, Text: text}
}

func parseBoardTimeMs(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.Local); err == nil {
		return t.UnixMilli()
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UnixMilli()
	}
	return 0
}

func cloneChannelMap(m map[string]*[]string) map[string]*[]string {
	if m == nil {
		return nil
	}
	out := make(map[string]*[]string, len(m))
	for k, v := range m {
		if v != nil {
			s := slices.Clone(*v)
			out[k] = &s
		} else {
			out[k] = nil
		}
	}
	return out
}

func cloneControl(c *SwarmControl) *SwarmControl {
	if c == nil {
		return nil
	}
	return &SwarmControl{
		Op:      c.Op,
		Channel: c.Channel,
		Topic:   c.Topic,
		Members: slices.Clone(c.Members),
		Prev:    cloneChannelMap(c.Prev),
		Next:    cloneChannelMap(c.Next),
	}
}
