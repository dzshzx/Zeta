package codexstore

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/usage"
)

const (
	codexForkReplaySeconds = 3.0
	codexDefaultLimitID    = "codex"
)

var codexUsageMarkers = [][]byte{
	[]byte(`"token_count"`),
	[]byte(`"turn_context"`),
	[]byte(`"thread_settings_applied"`),
	[]byte(`"session_meta"`),
}

// RolloutRateLimitWindow 是 token_count 中单个限额窗口（如 5h 或周限）的读数。
type RolloutRateLimitWindow struct {
	WindowMinutes int64
	UsedPercent   float64
	ResetsAt      int64
}

// RolloutRateLimit 是 token_count 附带的限额读数快照。
type RolloutRateLimit struct {
	LimitID   string
	LimitName string
	PlanType  string
	Windows   []RolloutRateLimitWindow
}

// RolloutUsageEvent 是从 Codex rollout 的单次有效 token_count 提取的正交 token 用量与上下文属性。
type RolloutUsageEvent struct {
	Ukey               string
	Ts                 float64
	File               string
	ThreadID           string
	RootSessionID      string
	ParentThreadID     string
	ForkedFromID       string
	CreatorAccountID   string
	AccountScoped      bool
	ModelProvider      string
	Originator         string
	ThreadSource       string
	Model              string
	Tier               string
	RawServiceTier     string
	Effort             string
	Agent              string
	ApprovalPolicy     string
	ApprovalsReviewer  string
	IsAutoReview       bool
	FreshInputTokens   int64
	CachedInputTokens  int64
	CacheWrite5mTokens int64
	CacheWrite1hTokens int64
	OutputTokens       int64
	ReasoningTokens    int64
	RateLimit          *RolloutRateLimit
}

// RolloutLineError 记录增量扫描时跳过的单行结构异常（不中断整份文件）。
type RolloutLineError struct {
	Line int64
	Err  string
}

// RolloutUsageState 保存单个 Codex rollout 文件的增量读取位点与上下文状态（可直接 JSON 序列化入库）。
type RolloutUsageState struct {
	Offset    int64 `json:"offset,omitempty"`
	LinesRead int64 `json:"lines_read,omitempty"`
	FileSize  int64 `json:"file_size,omitempty"`
	MtimeNano int64 `json:"mtime_nano,omitempty"`
	Scanned   bool  `json:"scanned,omitempty"`

	ThreadID         string  `json:"thread_id,omitempty"`
	RootSessionID    string  `json:"root_session_id,omitempty"`
	ParentThreadID   string  `json:"parent_thread_id,omitempty"`
	ForkedFromID     string  `json:"forked_from_id,omitempty"`
	SessionTS        float64 `json:"session_ts,omitempty"`
	CreatorAccountID string  `json:"creator_account_id,omitempty"`
	AccountScoped    bool    `json:"account_scoped,omitempty"`
	ModelProvider    string  `json:"model_provider,omitempty"`
	Originator       string  `json:"originator,omitempty"`
	ThreadSource     string  `json:"thread_source,omitempty"`
	Agent            string  `json:"agent,omitempty"`
	IsAutoReview     bool    `json:"is_auto_review,omitempty"`

	Model             string `json:"model,omitempty"`
	Effort            string `json:"effort,omitempty"`
	ServiceTier       string `json:"service_tier,omitempty"`
	ApprovalPolicy    string `json:"approval_policy,omitempty"`
	ApprovalsReviewer string `json:"approvals_reviewer,omitempty"`

	ReplayUntil          *float64 `json:"replay_until,omitempty"`
	CumTotal             *int64   `json:"cum_total,omitempty"`
	PrevTotal            [3]int64 `json:"prev_total,omitempty"`
	HasPrevTotal         bool     `json:"has_prev_total,omitempty"`
	PrevReasoning        int64    `json:"prev_reasoning,omitempty"`
	HasOwnMeta           bool     `json:"has_own_meta,omitempty"`
	SubagentHistoryStart int64    `json:"subagent_history_start,omitempty"`
}

// RolloutUsageResult 是单次增量扫描 rollout 文件的返回结果。
type RolloutUsageResult struct {
	Events    []RolloutUsageEvent
	State     RolloutUsageState
	BadLines  []RolloutLineError
	FilesRead bool
}

// StableFileKey 返回不含目录的稳定文件名，确保会话从 sessions 移至 archived_sessions 后不重复入库。
func StableFileKey(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	return filepath.Base(filepath.Clean(path))
}

// UsageTranscriptFiles 同时扫描 codexDir 下的 sessions 与 archived_sessions（兼容 .jsonl 与 .jsonl.zst），
// 按 StableFileKey 去重后按文件名升序排列。
func UsageTranscriptFiles(codexDir string) []string {
	seen := map[string]bool{}
	var files []string
	add := func(p string) {
		key := StableFileKey(p)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		files = append(files, p)
	}
	for _, p := range ListedTranscriptFiles(codexDir) {
		add(p)
	}
	walkRolloutDir(filepath.Join(codexDir, "archived_sessions"), func(p string) bool {
		add(p)
		return true
	})
	slices.SortStableFunc(files, func(a, b string) int {
		return cmp.Compare(StableFileKey(a), StableFileKey(b))
	})
	return files
}

func newRolloutUsageState(path string) RolloutUsageState {
	var st RolloutUsageState
	if _, id, ok := ParseTranscriptPath(path); ok {
		st.ThreadID = id
	}
	return st
}

// ReadRolloutUsage 从 state 记录的位置增量（或全量）扫描 Codex rollout 文件（支持 .jsonl 与 .jsonl.zst）。
func ReadRolloutUsage(path string, state RolloutUsageState) (RolloutUsageResult, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return RolloutUsageResult{State: state}, err
	}
	if !fi.Mode().IsRegular() {
		return RolloutUsageResult{State: state}, os.ErrInvalid
	}
	if state.ThreadID == "" {
		if _, id, ok := ParseTranscriptPath(path); ok {
			state.ThreadID = id
		}
	}
	if strings.HasSuffix(path, ".zst") {
		return readZstRolloutUsage(path, fi, state)
	}
	return readPlainRolloutUsage(path, fi, state)
}

func readPlainRolloutUsage(path string, fi os.FileInfo, state RolloutUsageState) (RolloutUsageResult, error) {
	size := fi.Size()
	if size < state.Offset {
		state = newRolloutUsageState(path)
	}
	if state.Scanned && size == state.Offset {
		return RolloutUsageResult{State: state}, nil
	}
	rr, err := openRollout(path)
	if err != nil {
		return RolloutUsageResult{State: state}, err
	}
	defer rr.Close()
	if state.Offset > 0 {
		if _, err := rr.file.Seek(state.Offset, io.SeekStart); err != nil {
			return RolloutUsageResult{State: state}, err
		}
		rr.r.Reset(rr.file)
	}

	res := RolloutUsageResult{State: state, FilesRead: true}
	for {
		line, rerr := rr.nextLine()
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return RolloutUsageResult{State: state}, rerr
		}
		if len(line) == 0 || line[len(line)-1] != '\n' {
			break
		}
		res.State.Offset += int64(len(line))
		res.State.LinesRead++
		consumeCodexUsageLine(path, res.State.LinesRead, line, &res.State, &res.Events, &res.BadLines)
	}
	res.State.FileSize = size
	res.State.MtimeNano = fi.ModTime().UnixNano()
	res.State.Scanned = true
	return res, nil
}

func readZstRolloutUsage(path string, fi os.FileInfo, state RolloutUsageState) (RolloutUsageResult, error) {
	size, mt := fi.Size(), fi.ModTime().UnixNano()
	if state.Scanned && size == state.FileSize && mt == state.MtimeNano {
		return RolloutUsageResult{State: state}, nil
	}
	if size < state.FileSize {
		state = newRolloutUsageState(path)
	}
	res, truncated, err := scanZstRollout(path, state)
	if err != nil {
		return RolloutUsageResult{State: state}, err
	}
	if truncated {
		res, _, err = scanZstRollout(path, newRolloutUsageState(path))
		if err != nil {
			return RolloutUsageResult{State: state}, err
		}
	}
	res.State.Offset = size
	res.State.FileSize = size
	res.State.MtimeNano = mt
	res.State.Scanned = true
	res.FilesRead = true
	return res, nil
}

func scanZstRollout(path string, state RolloutUsageState) (RolloutUsageResult, bool, error) {
	rr, err := openRollout(path)
	if err != nil {
		return RolloutUsageResult{}, false, err
	}
	defer rr.Close()

	skip := state.LinesRead
	res := RolloutUsageResult{State: state}
	var lineNo int64
	for {
		line, rerr := rr.nextLine()
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return RolloutUsageResult{}, false, rerr
		}
		lineNo++
		if lineNo <= skip {
			continue
		}
		consumeCodexUsageLine(path, lineNo, line, &res.State, &res.Events, &res.BadLines)
	}
	if lineNo < skip {
		return RolloutUsageResult{}, true, nil
	}
	res.State.LinesRead = lineNo
	return res, false, nil
}

func consumeCodexUsageLine(
	path string,
	lineNo int64,
	raw []byte,
	state *RolloutUsageState,
	events *[]RolloutUsageEvent,
	badLines *[]RolloutLineError,
) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || !hasAnyMarker(trimmed, codexUsageMarkers) {
		return
	}
	rec, err := decodeUsageJSONObject(trimmed)
	if err != nil {
		*badLines = append(*badLines, RolloutLineError{Line: lineNo, Err: err.Error()})
		return
	}
	payload, err := optJSONObj(rec, "payload")
	if err != nil {
		*badLines = append(*badLines, RolloutLineError{Line: lineNo, Err: err.Error()})
		return
	}
	if state.HasOwnMeta && state.SubagentHistoryStart > 0 {
		ord, hasOrd, oerr := optNumber(rec, "ordinal")
		if oerr != nil {
			*badLines = append(*badLines, RolloutLineError{Line: lineNo, Err: oerr.Error()})
			return
		}
		if hasOrd && int64(ord) < state.SubagentHistoryStart {
			switch optStrOr(rec, "type") {
			case "turn_context":
				err = applyUsageTurnContext(payload, state)
			case "event_msg":
				if optStrOr(payload, "type") == "thread_settings_applied" {
					err = applyUsageThreadSettings(payload, state)
				}
			}
			if err != nil {
				*badLines = append(*badLines, RolloutLineError{Line: lineNo, Err: err.Error()})
			}
			return
		}
	}
	switch optStrOr(rec, "type") {
	case "session_meta":
		err = applyUsageSessionMeta(rec, payload, state)
	case "turn_context":
		err = applyUsageTurnContext(payload, state)
	case "event_msg":
		err = applyUsageEventMsg(path, lineNo, rec, payload, state, events)
	}
	if err != nil {
		*badLines = append(*badLines, RolloutLineError{Line: lineNo, Err: err.Error()})
	}
}

func hasAnyMarker(line []byte, markers [][]byte) bool {
	for _, m := range markers {
		if bytes.Contains(line, m) {
			return true
		}
	}
	return false
}

func applyUsageSessionMeta(rec, payload map[string]any, state *RolloutUsageState) error {
	if len(payload) == 0 {
		return nil
	}
	metaID, err := optStr(payload, "id")
	if err != nil {
		return err
	}
	if state.HasOwnMeta {
		return nil
	}
	if state.ThreadID != "" && metaID != "" && !strings.EqualFold(metaID, state.ThreadID) {
		return nil
	}
	state.HasOwnMeta = true
	if metaID != "" {
		state.ThreadID = metaID
	}
	if err := fillSessionMetaStrings(payload, state); err != nil {
		return err
	}
	if b, ok := payload["account_scoped"].(bool); ok {
		state.AccountScoped = b
	}
	if start, hasStart, err := optNumber(payload, "subagent_history_start_ordinal"); err != nil {
		return err
	} else if hasStart && int64(start) > 0 {
		state.SubagentHistoryStart = int64(start)
	}
	if state.SessionTS == 0 {
		if ts, ok := firstValidTimestamp(rec, payload); ok {
			state.SessionTS = ts
		}
	}
	if state.ForkedFromID != "" && state.ReplayUntil == nil {
		rawTs, err := reqStr(rec, "timestamp")
		if err != nil {
			return err
		}
		ts, err := parseCodexTimestamp(rawTs)
		if err != nil {
			return err
		}
		until := ts + codexForkReplaySeconds
		state.ReplayUntil = &until
	}
	return nil
}

func fillSessionMetaStrings(payload map[string]any, state *RolloutUsageState) error {
	for _, pair := range []struct {
		key string
		dst *string
	}{
		{"parent_thread_id", &state.ParentThreadID},
		{"forked_from_id", &state.ForkedFromID},
		{"creator_account_id", &state.CreatorAccountID},
		{"model_provider", &state.ModelProvider},
		{"originator", &state.Originator},
		{"thread_source", &state.ThreadSource},
	} {
		v, err := optStr(payload, pair.key)
		if err != nil {
			return err
		}
		if v != "" {
			*pair.dst = v
		}
	}
	sessID, err := optStr(payload, "session_id")
	if err != nil {
		return err
	}
	role, err := optStr(payload, "agent_role")
	if err != nil {
		return err
	}
	srcRole, srcParent, srcIsSub, isGuardian := parseUsageSource(payload["source"])
	if state.ParentThreadID == "" && srcParent != "" {
		state.ParentThreadID = srcParent
	}
	state.RootSessionID = cmp.Or(sessID, state.ParentThreadID, state.ThreadID)
	if state.ThreadSource == "guardian_review" || isGuardian {
		state.IsAutoReview = true
	}
	if state.ThreadSource == "subagent" || state.ThreadSource == "guardian_review" || srcIsSub {
		state.Agent = cmp.Or(role, srcRole, "subagent")
	} else if state.Agent == "" {
		state.Agent = "main"
	}
	return nil
}

func parseUsageSource(raw any) (role, parentID string, isSubagent, isGuardian bool) {
	srcMap, ok := raw.(map[string]any)
	if !ok || srcMap["subagent"] == nil {
		return "", "", false, false
	}
	switch sub := srcMap["subagent"].(type) {
	case string:
		return sub, "", true, strings.EqualFold(sub, "guardian")
	case map[string]any:
		if ts, ok := sub["thread_spawn"].(map[string]any); ok {
			role = optStrOr(ts, "agent_role")
			parentID = optStrOr(ts, "parent_thread_id")
		}
		other := optStrOr(sub, "other")
		return cmp.Or(role, other), parentID, true, strings.EqualFold(other, "guardian")
	}
	return "", "", true, false
}

func firstValidTimestamp(rec, payload map[string]any) (float64, bool) {
	for _, obj := range []map[string]any{rec, payload} {
		if s := optStrOr(obj, "timestamp"); s != "" {
			if ts, err := parseCodexTimestamp(s); err == nil {
				return ts, true
			}
		}
	}
	return 0, false
}

func applyUsageTurnContext(payload map[string]any, state *RolloutUsageState) error {
	return mergeOptionalStrings(payload, []struct {
		key string
		dst *string
	}{
		{"model", &state.Model},
		{"effort", &state.Effort},
		{"service_tier", &state.ServiceTier},
		{"approval_policy", &state.ApprovalPolicy},
		{"approvals_reviewer", &state.ApprovalsReviewer},
	})
}

func applyUsageEventMsg(
	path string,
	lineNo int64,
	rec, payload map[string]any,
	state *RolloutUsageState,
	events *[]RolloutUsageEvent,
) error {
	switch optStrOr(payload, "type") {
	case "thread_settings_applied":
		return applyUsageThreadSettings(payload, state)
	case "token_count":
		return applyUsageTokenCount(path, lineNo, rec, payload, state, events)
	}
	return nil
}

func applyUsageThreadSettings(payload map[string]any, state *RolloutUsageState) error {
	ts, err := optJSONObj(payload, "thread_settings")
	if err != nil || len(ts) == 0 {
		return err
	}
	if err := mergeOptionalStrings(ts, []struct {
		key string
		dst *string
	}{
		{"model", &state.Model},
		{"reasoning_effort", &state.Effort},
		{"approval_policy", &state.ApprovalPolicy},
		{"approvals_reviewer", &state.ApprovalsReviewer},
	}); err != nil {
		return err
	}
	// 这里是完整的设置，没有 service_tier 就是标准，不沿用之前的
	if state.ServiceTier, err = optStr(ts, "service_tier"); err != nil {
		return err
	}
	if state.ModelProvider == "" {
		if mp, err := optStr(ts, "model_provider_id"); err != nil {
			return err
		} else if mp != "" {
			state.ModelProvider = mp
		}
	}
	return nil
}

func mergeOptionalStrings(src map[string]any, fields []struct {
	key string
	dst *string
}) error {
	for _, f := range fields {
		v, err := optStr(src, f.key)
		if err != nil {
			return err
		}
		if v != "" {
			*f.dst = v
		}
	}
	return nil
}

func applyUsageTokenCount(
	path string,
	lineNo int64,
	rec, payload map[string]any,
	state *RolloutUsageState,
	events *[]RolloutUsageEvent,
) error {
	info, err := optJSONObj(payload, "info")
	if err != nil || len(info) == 0 {
		return err
	}
	totalObj, err := optJSONObj(info, "total_token_usage")
	if err != nil {
		return err
	}
	lastObj, err := optJSONObj(info, "last_token_usage")
	if err != nil {
		return err
	}
	if len(totalObj) == 0 && len(lastObj) == 0 {
		return nil
	}
	totalFields, hasTotal, err := parseTokenUsageFields(totalObj)
	if err != nil {
		return err
	}
	lastFields, hasLast, err := parseTokenUsageFields(lastObj)
	if err != nil {
		return err
	}
	if !hasTotal && !hasLast {
		return nil
	}
	cumVal := cumulativeTokenKey(totalFields)
	if hasTotal && cumVal > 0 && state.CumTotal != nil && cumVal == *state.CumTotal {
		return nil
	}
	rawTs, err := reqStr(rec, "timestamp")
	if err != nil {
		return err
	}
	ts, err := parseCodexTimestamp(rawTs)
	if err != nil {
		return err
	}

	tok, reasoning := resolveDeltaTokens(state, totalFields, hasTotal, lastFields, hasLast, cumVal)
	if state.ReplayUntil != nil && ts <= *state.ReplayUntil {
		return nil
	}
	if tok == [3]int64{} && reasoning == 0 {
		return nil
	}
	rl, err := parseRolloutRateLimit(payload)
	if err != nil {
		return err
	}
	*events = append(*events, buildRolloutEvent(path, lineNo, ts, hasTotal, cumVal, tok, reasoning, state, rl))
	return nil
}

func cumulativeTokenKey(f tokenUsageFields) int64 {
	if f.TotalTokens > 0 {
		return f.TotalTokens
	}
	return f.InputTokens + f.OutputTokens
}

func resolveDeltaTokens(
	state *RolloutUsageState,
	totalFields tokenUsageFields,
	hasTotal bool,
	lastFields tokenUsageFields,
	hasLast bool,
	cumVal int64,
) ([3]int64, int64) {
	var curTotal [3]int64
	var curReasoning int64
	if hasTotal {
		if cumVal > 0 {
			c := cumVal
			state.CumTotal = &c
		}
		curTotal = normalizeCodexTokens(&totalFields)
		curReasoning = max(totalFields.ReasoningOutputTokens, 0)
	}

	var tok [3]int64
	var reasoning int64
	if hasLast {
		tok = normalizeCodexTokens(&lastFields)
		reasoning = max(lastFields.ReasoningOutputTokens, 0)
	} else if hasTotal {
		tok = tokenDelta(curTotal, state.PrevTotal, state.HasPrevTotal)
		if state.HasPrevTotal {
			reasoning = max(curReasoning-state.PrevReasoning, 0)
		} else {
			reasoning = curReasoning
		}
	}

	if hasTotal {
		state.PrevTotal = curTotal
		state.HasPrevTotal = true
		state.PrevReasoning = curReasoning
	}
	return tok, reasoning
}

func buildRolloutEvent(
	path string,
	lineNo int64,
	ts float64,
	hasTotal bool,
	cumVal int64,
	tok [3]int64,
	reasoning int64,
	state *RolloutUsageState,
	rl *RolloutRateLimit,
) RolloutUsageEvent {
	threadID := state.ThreadID
	rootID := cmp.Or(state.RootSessionID, state.ParentThreadID, threadID)
	ukey := fmt.Sprintf("codex:%s|%.6f|l%d|%d|%d", threadID, ts, lineNo, tok[0], tok[1])
	if hasTotal {
		ukey = fmt.Sprintf("codex:%s|%.6f|%d|%d|%d", threadID, ts, cumVal, tok[0], tok[1])
	}
	return RolloutUsageEvent{
		Ukey:              ukey,
		Ts:                ts,
		File:              StableFileKey(path),
		ThreadID:          threadID,
		RootSessionID:     rootID,
		ParentThreadID:    state.ParentThreadID,
		ForkedFromID:      state.ForkedFromID,
		CreatorAccountID:  state.CreatorAccountID,
		AccountScoped:     state.AccountScoped,
		ModelProvider:     state.ModelProvider,
		Originator:        state.Originator,
		ThreadSource:      state.ThreadSource,
		Model:             state.Model,
		Tier:              usage.NormalizeTier(state.ServiceTier),
		RawServiceTier:    state.ServiceTier,
		Effort:            state.Effort,
		Agent:             cmp.Or(state.Agent, "main"),
		ApprovalPolicy:    state.ApprovalPolicy,
		ApprovalsReviewer: state.ApprovalsReviewer,
		IsAutoReview:      state.IsAutoReview || strings.EqualFold(state.Model, "codex-auto-review"),
		FreshInputTokens:  tok[0],
		CachedInputTokens: tok[2],
		OutputTokens:      tok[1],
		ReasoningTokens:   reasoning,
		RateLimit:         rl,
	}
}

func parseTokenUsageFields(m map[string]any) (tokenUsageFields, bool, error) {
	if len(m) == 0 {
		return tokenUsageFields{}, false, nil
	}
	var out tokenUsageFields
	for _, f := range []struct {
		key string
		dst *int64
	}{
		{"input_tokens", &out.InputTokens},
		{"cached_input_tokens", &out.CachedInputTokens},
		{"output_tokens", &out.OutputTokens},
		{"reasoning_output_tokens", &out.ReasoningOutputTokens},
		{"total_tokens", &out.TotalTokens},
	} {
		v, _, err := optNumber(m, f.key)
		if err != nil {
			return tokenUsageFields{}, false, err
		}
		*f.dst = int64(v)
	}
	return out, true, nil
}

func parseRolloutRateLimit(payload map[string]any) (*RolloutRateLimit, error) {
	limits, err := optJSONObj(payload, "rate_limits")
	if err != nil || len(limits) == 0 {
		return nil, err
	}
	limitID, err := optStr(limits, "limit_id")
	if err != nil {
		return nil, err
	}
	limitName, err := optStr(limits, "limit_name")
	if err != nil {
		return nil, err
	}
	planType, err := optStr(limits, "plan_type")
	if err != nil {
		return nil, err
	}
	var windows []RolloutRateLimitWindow
	for _, key := range []string{"primary", "secondary"} {
		win, err := optJSONObj(limits, key)
		if err != nil {
			return nil, err
		}
		if len(win) == 0 {
			continue
		}
		wm, hasWm, err := optNumber(win, "window_minutes")
		if err != nil {
			return nil, err
		}
		ra, hasRa, err := optNumber(win, "resets_at")
		if err != nil {
			return nil, err
		}
		if !hasWm || wm <= 0 || !hasRa || int64(ra) <= 0 {
			continue
		}
		used, _, err := optNumber(win, "used_percent")
		if err != nil {
			return nil, err
		}
		windows = append(windows, RolloutRateLimitWindow{
			WindowMinutes: int64(wm),
			UsedPercent:   used,
			ResetsAt:      int64(ra),
		})
	}
	return &RolloutRateLimit{
		LimitID:   cmp.Or(limitID, codexDefaultLimitID),
		LimitName: limitName,
		PlanType:  planType,
		Windows:   windows,
	}, nil
}

func decodeUsageJSONObject(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("不是合法的 JSON：%w", err)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("顶层应为对象")
	}
	return m, nil
}

func optJSONObj(m map[string]any, key string) (map[string]any, error) {
	v, ok := m[key]
	if !ok || v == nil {
		return nil, nil
	}
	if a, ok := v.([]any); ok && len(a) == 0 {
		return nil, nil
	}
	o, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("字段 %s 应为对象", key)
	}
	return o, nil
}

func optStr(m map[string]any, key string) (string, error) {
	v, ok := m[key]
	if !ok || v == nil {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("字段 %s 应为字符串", key)
	}
	return strings.TrimSpace(s), nil
}

func optStrOr(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

func reqStr(m map[string]any, key string) (string, error) {
	v, ok := m[key]
	if !ok {
		return "", fmt.Errorf("缺少字段 %s", key)
	}
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("字段 %s 应为非空字符串", key)
	}
	return strings.TrimSpace(s), nil
}

func optNumber(m map[string]any, key string) (float64, bool, error) {
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false, nil
	}
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, true, fmt.Errorf("字段 %s 不是有效数字", key)
		}
		return f, true, nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, true, fmt.Errorf("字段 %s 不是有效数字", key)
		}
		return x, true, nil
	case bool:
		if x {
			return 1, true, nil
		}
		return 0, true, nil
	case string:
		if strings.TrimSpace(x) == "" {
			return 0, false, nil
		}
	}
	return 0, true, fmt.Errorf("字段 %s 应为数字", key)
}

func parseCodexTimestamp(value string) (float64, error) {
	t, err := time.Parse(time.RFC3339Nano, strings.Replace(value, "Z", "+00:00", 1))
	if err != nil {
		var naiveErr error
		t, naiveErr = time.ParseInLocation("2006-01-02T15:04:05.999999999", value, time.Local)
		if naiveErr != nil {
			return 0, fmt.Errorf("时间戳 %q 不是 ISO 8601 写法", value)
		}
	}
	return float64(t.UnixMicro()) / 1e6, nil
}
