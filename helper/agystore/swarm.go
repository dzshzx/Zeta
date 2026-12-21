package agystore

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	swarmStepErrorSettle = 60 * time.Second
	swarmStuckThreshold  = 10 * time.Minute
)

// IsSwarmTool 判断工具名是否为 Antigravity 原生 swarm 协调工具。
func IsSwarmTool(name string) bool { return harnessdef.IsSwarmTool(name) }

// 协同工作板协议视图类型与 helper/sessionproto 共用。
type (
	SwarmMember       = sessionproto.SwarmMember
	SwarmState        = sessionproto.SwarmState
	SwarmControl      = sessionproto.SwarmControl
	SwarmMessage      = sessionproto.SwarmMessage
	SwarmChannel      = sessionproto.SwarmChannel
	SwarmPlanGoal     = sessionproto.SwarmPlanGoal
	SwarmPlanThread   = sessionproto.SwarmPlanThread
	SwarmPlan         = sessionproto.SwarmPlan
	SwarmFailure      = sessionproto.SwarmFailure
	SwarmAlert        = sessionproto.SwarmAlert
	SwarmMemberDetail = sessionproto.SwarmMemberDetail
	SwarmSnapshot     = sessionproto.SwarmSnapshot
)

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
	boardStat  fsutil.FileStat
	boardEpoch int
	rosterKey  string
	msgCount   int
	messages   []SwarmMessage
	channels   []SwarmChannel
	posts      map[string]memberPostStats
}

type swarmExternalStat struct {
	db     fsutil.FileStat
	wal    fsutil.FileStat
	parent fsutil.FileStat
	msgDir fsutil.FileStat
	subDir fsutil.FileStat
}

func readSwarmExternalStat(agyDir, sessionID string) swarmExternalStat {
	dbPath := filepath.Join(agyDir, "conversation_summaries.db")
	return swarmExternalStat{
		db:     fsutil.StatFile(dbPath),
		wal:    fsutil.StatFile(dbPath + "-wal"),
		parent: fsutil.StatFile(TranscriptPath(agyDir, sessionID)),
		msgDir: fsutil.StatDir(messagesDirPath(agyDir, sessionID)),
		subDir: fsutil.StatDir(subagentsDirPath(agyDir, sessionID)),
	}
}

type swarmCacheEntry struct {
	anchorStat  fsutil.FileStat
	anchorValid bool
	anchor      rawSwarmAnchor

	membersStat  fsutil.FileStat
	membersValid bool
	roster       rawSwarmRoster

	planStat  fsutil.FileStat
	planValid bool
	plan      *SwarmPlan

	lastGoodBoard []rawBoardMsg
	lastGoodEpoch int
	derived       *derivedBoardState

	lastGood             *SwarmSnapshot
	lastGoodAnchorStat   fsutil.FileStat
	lastGoodMembersStat  fsutil.FileStat
	lastGoodPlanStat     fsutil.FileStat
	lastGoodExternalStat swarmExternalStat
	lastGoodDerived      *derivedBoardState
	lastGoodTranscripts  []*transcriptSummary
	lastGoodConvDBStats  map[string]fsutil.FileStat
	lastGoodNow          time.Time
	nextAlertAt          time.Time
}

func (e *swarmCacheEntry) canReuseLastGood(
	anchorStat, membersStat, planStat fsutil.FileStat,
	extStat swarmExternalStat,
	derived *derivedBoardState,
	trs []*transcriptSummary,
	now time.Time,
) bool {
	if e.lastGood == nil || e.lastGood.RemoteUnsupported {
		return false
	}
	if e.lastGoodAnchorStat != anchorStat || e.lastGoodMembersStat != membersStat ||
		e.lastGoodPlanStat != planStat || e.lastGoodExternalStat != extStat || e.lastGoodDerived != derived {
		return false
	}
	if !slices.Equal(e.lastGoodTranscripts, trs) {
		return false
	}
	if !fileStatsMatch(e.lastGoodConvDBStats) {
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

// SwarmReader 是 Antigravity 原生 swarm 磁盘状态的只读读取器。并发安全。
type SwarmReader struct {
	mu              sync.Mutex
	now             func() time.Time
	cache           *SharedCache
	maxAnchorBytes  int64
	maxMembersBytes int64
	maxPlanBytes    int64
	maxBoardBytes   int64
	boards          map[string]*boardFileEntry
	swarms          map[string]*swarmCacheEntry
	nextEpoch       int
	metrics         swarmReaderMetrics
}

// NewSwarmReader 构造只读 swarm 读取器；now 为 nil 时使用 time.Now。
func NewSwarmReader(now func() time.Time) *SwarmReader {
	return NewSwarmReaderWithCache(nil, now)
}

// NewSwarmReaderWithCache 构造复用共享文件缓存 cache 的只读 swarm 读取器；cache 或 now 为 nil 时使用默认值。
func NewSwarmReaderWithCache(cache *SharedCache, now func() time.Time) *SwarmReader {
	if cache == nil {
		cache = NewSharedCache()
	}
	if now == nil {
		now = time.Now
	}
	return &SwarmReader{
		now:             now,
		cache:           cache,
		maxAnchorBytes:  maxSwarmAnchorBytes,
		maxMembersBytes: maxSwarmMembersBytes,
		maxPlanBytes:    maxSwarmPlanBytes,
		maxBoardBytes:   maxSwarmBoardBytes,
		boards:          map[string]*boardFileEntry{},
		swarms:          map[string]*swarmCacheEntry{},
	}
}

func (r *SwarmReader) stats() swarmReaderMetrics {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.metrics
}

// Forget 清理指定会话及其成员在读取器与共享缓存中的状态（含实时 convDBs）。
func (r *SwarmReader) Forget(agyDir, sessionID string) {
	if agyDir == "" || !IsSessionID(sessionID) {
		return
	}
	key := filepath.Clean(agyDir) + "\x00" + sessionID
	convIDs := []string{sessionID}
	r.mu.Lock()
	if entry := r.swarms[key]; entry != nil && entry.membersValid {
		for _, m := range entry.roster.Members {
			if m != nil && m.ConversationID != "" && m.ConversationID != sessionID {
				convIDs = append(convIDs, m.ConversationID)
			}
		}
	}
	delete(r.swarms, key)
	delete(r.boards, filepath.Join(swarmDirPath(agyDir, sessionID), "board.jsonl"))
	r.mu.Unlock()
	if r.cache != nil {
		r.cache.deleteSwarmSession(agyDir, sessionID)
		for _, id := range convIDs {
			r.cache.deleteConvDB(convDBPath(agyDir, id))
		}
	}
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

	key := filepath.Clean(agyDir) + "\x00" + sessionID
	dir := swarmDirPath(agyDir, sessionID)
	anchorRes := r.cache.ReadSmallFile(filepath.Join(dir, "swarm.json"), r.maxAnchorBytes)
	membersRes := r.cache.ReadSmallFile(filepath.Join(dir, "members.json"), r.maxMembersBytes)

	if !anchorRes.stat.Exists && !membersRes.stat.Exists {
		r.clearSwarmEntry(key, dir)
		r.mu.Unlock()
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
		snap := buildRemoteSnapshot(entry, sessionID, anchor, errs)
		r.mu.Unlock()
		return snap
	}

	if !membersRes.stat.Exists {
		if len(errs) > 0 {
			snap := staleSnapshot(entry.lastGood, sessionID, anchor, strings.Join(errs, "; "))
			r.mu.Unlock()
			return snap
		}
		r.clearSwarmEntry(key, dir)
		r.mu.Unlock()
		return nil
	}

	roster, rosterErr := r.loadRoster(entry, membersRes)
	if rosterErr != "" {
		addErr(rosterErr)
		snap := staleSnapshot(entry.lastGood, sessionID, anchor, strings.Join(errs, "; "))
		r.mu.Unlock()
		return snap
	}

	rawMsgs, boardStat, boardEpoch, boardErr := r.loadBoard(entry, filepath.Join(dir, "board.jsonl"))
	addErr(boardErr)

	plan, planErr := r.loadPlan(entry, filepath.Join(dir, "plan.json"))
	addErr(planErr)

	names := sortedRosterNames(roster)
	derived := r.computeDerivedBoard(entry, roster, names, rawMsgs, boardStat, boardEpoch)
	trs := r.readMemberTranscripts(agyDir, roster, names)
	extStat := readSwarmExternalStat(agyDir, sessionID)
	planStat := entry.planStat
	now := r.now()
	if len(errs) == 0 && entry.canReuseLastGood(anchorRes.stat, membersRes.stat, planStat, extStat, derived, trs, now) {
		snap := entry.lastGood
		r.mu.Unlock()
		return snap
	}
	r.mu.Unlock()

	// 成员 SQLite WAL 叠加及外部摘要/消息信号读取均在 r.mu 之外执行，避免阻塞并发读与 Forget。
	rows := readDBRows(agyDir)
	parentEnds := parentSubagentEnds(agyDir, sessionID)
	msgErrors, stopAllAt := r.readParentMessageSignals(agyDir, sessionID)
	head := boardHeadSeq(rawMsgs)
	convDBStats := map[string]fsutil.FileStat{}
	members, alerts, workingCount, nextAlertAt := buildMemberDetails(agyDir, sessionID, r.cache, roster, names, rawMsgs, derived, trs, convDBStats, rows, parentEnds, msgErrors, stopAllAt, head, now)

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
		Plan:         plan,
		Alerts:       alerts,
		WorkingCount: workingCount,
		AlertCount:   len(alerts),
	}
	for i := range snap.Members {
		m := &snap.Members[i]
		m.Identity, m.Kind = swarmMemberIdentity(m.Name, m.Role, snap.MemberBrief(m.Name))
	}
	if len(errs) > 0 {
		snap.ReadError = strings.Join(errs, "; ")
		snap.Stale = true
		return snap
	}
	r.mu.Lock()
	if r.swarms[key] == entry && !now.Before(entry.lastGoodNow) {
		entry.lastGood = snap
		entry.lastGoodAnchorStat = anchorRes.stat
		entry.lastGoodMembersStat = membersRes.stat
		entry.lastGoodPlanStat = planStat
		entry.lastGoodExternalStat = extStat
		entry.lastGoodDerived = derived
		entry.lastGoodTranscripts = trs
		entry.lastGoodConvDBStats = convDBStats
		entry.lastGoodNow = now
		entry.nextAlertAt = nextAlertAt
	}
	r.mu.Unlock()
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
	r.cache.DeleteSmallFile(filepath.Join(dir, "plan.json"))
}

func (r *SwarmReader) loadAnchor(entry *swarmCacheEntry, res smallFileResult) (rawSwarmAnchor, string) {
	if !res.stat.Exists {
		entry.anchorValid = false
		entry.anchorStat = fsutil.FileStat{}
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

func (r *SwarmReader) loadBoard(entry *swarmCacheEntry, path string) ([]rawBoardMsg, fsutil.FileStat, int, string) {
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
	res := r.cache.ReadSmallFile(path, r.maxPlanBytes)
	if !res.stat.Exists {
		entry.planValid = false
		entry.planStat = fsutil.FileStat{}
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

func (r *SwarmReader) readParentMessageSignals(agyDir, sessionID string) (map[string]subagentError, time.Time) {
	msgs, _, _ := r.cache.readNodeMessages(messagesDirPath(agyDir, sessionID), false)
	if len(msgs) == 0 {
		return nil, time.Time{}
	}
	msgErrors := map[string]subagentError{}
	var stopAllAt time.Time
	accumulateMessageSignals(msgs, "", msgErrors, &stopAllAt, nil)
	return msgErrors, stopAllAt
}

func buildMemberDetails(
	agyDir, sessionID string,
	cache *SharedCache,
	roster rawSwarmRoster,
	names []string,
	rawMsgs []rawBoardMsg,
	derived *derivedBoardState,
	trs []*transcriptSummary,
	convDBStats map[string]fsutil.FileStat,
	rows map[string]dbSummaryRow,
	parentEnds subagentEnds,
	msgErrors map[string]subagentError,
	stopAllAt time.Time,
	head int,
	now time.Time,
) ([]SwarmMemberDetail, []SwarmAlert, int, time.Time) {
	members := make([]SwarmMemberDetail, 0, len(names))
	var alerts []SwarmAlert
	workingCount := 0
	var nextAlertAt time.Time
	recordNext := func(t time.Time) {
		if !t.IsZero() && now.Before(t) && (nextAlertAt.IsZero() || t.Before(nextAlertAt)) {
			nextAlertAt = t
		}
	}
	for i, name := range names {
		m := roster.Members[name]
		if m == nil {
			continue
		}
		tr := trs[i]
		detail, trMtimeNs, failNextAt := buildMemberDetail(agyDir, sessionID, cache, name, m, tr, convDBStats, rows, parentEnds, msgErrors, stopAllAt, rawMsgs, derived, head, now)
		members = append(members, detail)
		if !detail.Killed && !detail.IsRoleWorker && detail.Role != "coordinator" && detail.Status == "working" {
			workingCount++
		}
		recordNext(failNextAt)
		alert, ok, alertNextAt := memberAlertOf(detail, trMtimeNs, now)
		if ok {
			alerts = append(alerts, alert)
		}
		recordNext(alertNextAt)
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

func buildMemberDetail(
	agyDir, sessionID string,
	cache *SharedCache,
	name string,
	m *rawSwarmMember,
	tr *transcriptSummary,
	convDBStats map[string]fsutil.FileStat,
	rows map[string]dbSummaryRow,
	parentEnds subagentEnds,
	msgErrors map[string]subagentError,
	stopAllAt time.Time,
	rawMsgs []rawBoardMsg,
	derived *derivedBoardState,
	head int,
	now time.Time,
) (SwarmMemberDetail, int64, time.Time) {
	row, hasRow := rows[m.ConversationID]
	lastStepAt := nodeLastStepAt(tr, row, hasRow)
	killed := m.Killed || m.DesiredState == "KILLED" || m.Phase == "KILLED" ||
		(hasRow && bool(row.Killed)) || parentEnds.killed[m.ConversationID]
	stop := resolveNodeStop(rows, parentEnds, msgErrors[m.ConversationID], m.ConversationID, lastStepAt, killed)
	role := SwarmRoleOf(name, m.Role)
	roleWorker := IsSwarmRoleWorker(name, m.Role)
	var regMtimeNs int64
	if lastStepAt == "" && !stopAllAt.IsZero() && IsSessionID(m.ConversationID) {
		if st := fsutil.StatFile(filepath.Join(subagentsDirPath(agyDir, sessionID), m.ConversationID+".json")); st.Exists && st.Regular {
			regMtimeNs = st.MtimeNs
		}
	}
	stoppedByNotice := !killed && stop.stopped != SubagentFailed &&
		m.ConversationID != "" && m.ConversationID != sessionID && role != "coordinator" &&
		!stopAllAt.IsZero() && !isResumedAfterStopAll(lastStepAt, regMtimeNs, "", time.Time{}, stopAllAt)
	status := memberStatusOf(killed, stop.stopped, m.WakeMode, tr, stoppedByNotice)

	var convDBNextAt time.Time
	if cache != nil && status == "working" && IsSessionID(m.ConversationID) {
		trStat := fsutil.StatFile(TranscriptPath(agyDir, m.ConversationID))
		tr, convDBNextAt = cache.overlayLiveConvDB(agyDir, m.ConversationID, tr, trStat, now, convDBStats)
	}

	unread := max(0, head-m.LastReadSeq)
	var effChannels []string
	if len(derived.channels) > 0 {
		current := currentMemberChannels(name, m.Channels, rawMsgs)
		unread = visibleUnreadCount(name, m.Role, current, derived.messages, m.LastReadSeq)
		effChannels = slices.Clone(effectiveChannels(m.Role, current, name))
	}

	steps, trMtimeNs, trMtimeMs := 0, int64(0), int64(0)
	activity, activityKind := "", ""
	var activityMsg *locales.Msg
	if tr != nil {
		steps = tr.Steps
		trMtimeNs = tr.MtimeNs
		trMtimeMs = tr.MtimeNs / int64(time.Millisecond)
		if status == "working" {
			activity = tr.Activity
			activityKind = tr.ActivityKind
			activityMsg = tr.ActivityMsg.Clone()
		}
	}

	ps := derived.posts[name]
	failure, failNextAt := resolveMemberFailure(tr, stop, killed, now)
	if !convDBNextAt.IsZero() && (failNextAt.IsZero() || convDBNextAt.Before(failNextAt)) {
		failNextAt = convDBNextAt
	}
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
		ActivityMsg:        activityMsg,
		Posts:              ps.posts,
		LastPostSeq:        ps.lastPostSeq,
		LastPostTime:       ps.lastPostTime,
		LastPostTs:         ps.lastPostTs,
		Unread:             unread,
		Failure:            failure,
		TranscriptMtime:    trMtimeMs,
	}, trMtimeNs, failNextAt
}

func memberAlertOf(m SwarmMemberDetail, trMtimeNs int64, now time.Time) (SwarmAlert, bool, time.Time) {
	if m.Killed || m.IsRoleWorker {
		return SwarmAlert{}, false, time.Time{}
	}
	if m.Failure != nil {
		return SwarmAlert{
			ID:             "sys-" + m.Name + "-" + m.Failure.Kind,
			Kind:           m.Failure.Kind,
			Member:         m.Name,
			ConversationID: m.ConversationID,
			Detail:         m.Failure.Text,
		}, true, time.Time{}
	}
	if m.Status == "working" && trMtimeNs > 0 {
		stuck, sinceMs, nextAt := agentStuckAlert(trMtimeNs, now)
		if stuck {
			return SwarmAlert{
				ID:             "sys-" + m.Name + "-stuck",
				Kind:           "stuck",
				Member:         m.Name,
				ConversationID: m.ConversationID,
				Since:          sinceMs,
			}, true, time.Time{}
		}
		return SwarmAlert{}, false, nextAt
	}
	return SwarmAlert{}, false, time.Time{}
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
	boardStat fsutil.FileStat,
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
			added := processBoardSlice(names, msgs, prev.msgCount, nil, posts)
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
			}
			entry.derived = d
			return d
		}
	}

	r.metrics.derivedRebuilds++
	posts := map[string]memberPostStats{}
	channels := buildChannelRegistry(msgs)
	byChannel := buildChannelAddressees(roster, names, msgs, channels)
	messages := processBoardSlice(names, msgs, 0, byChannel, posts)
	d := &derivedBoardState{
		boardStat:  boardStat,
		boardEpoch: boardEpoch,
		rosterKey:  rKey,
		msgCount:   len(msgs),
		messages:   messages,
		channels:   channels,
		posts:      posts,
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
	names []string,
	msgs []rawBoardMsg,
	startIdx int,
	byChannel func(int, string) *channelAddresseeResult,
	posts map[string]memberPostStats,
) []SwarmMessage {
	out := make([]SwarmMessage, 0, len(msgs)-startIdx)
	for i := startIdx; i < len(msgs); i++ {
		out = append(out, processBoardMsg(names, msgs[i], i, byChannel, posts))
	}
	return out
}

func processBoardMsg(
	names []string,
	m rawBoardMsg,
	idx int,
	byChannel func(int, string) *channelAddresseeResult,
	posts map[string]memberPostStats,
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
			Control:   m.Control,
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

func memberStatusOf(killed bool, stopped, wakeMode string, tr *transcriptSummary, stoppedByNotice bool) string {
	if killed {
		return "killed"
	}
	if stopped == SubagentFailed || stopped == SubagentStopped || stoppedByNotice {
		return "waiting"
	}
	if hasTerminalTranscriptError(tr) {
		return "waiting"
	}
	if tr != nil && !tr.Unreadable {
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

func resolveMemberFailure(tr *transcriptSummary, stop subagentStopState, killed bool, now time.Time) (*SwarmFailure, time.Time) {
	f, nextAt := resolveAgentFailure(tr, stop, killed, now)
	if f == nil {
		return nil, nextAt
	}
	return &SwarmFailure{Kind: f.Kind, Text: f.Text}, nextAt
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
