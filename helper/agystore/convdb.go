package agystore

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	_ "modernc.org/sqlite"
)

const (
	convDBCacheMaxEntries    = 1024
	convDBQueryTimeout       = 500 * time.Millisecond
	convDBMaxPayloadBytes    = 4 * 1024 * 1024
	convDBThinkingStallAfter = 20 * time.Second

	convDBStepTypePlanner  = 15
	convDBStepStatusActive = 8
	convDBStepFormatProto  = 0

	convDBTailQuery = `SELECT idx, step_type, status, step_format, CASE WHEN LENGTH(step_payload) <= 4194304 THEN step_payload ELSE NULL END FROM steps ORDER BY idx DESC LIMIT 1`
)

func convDBPath(agyDir, convID string) string {
	return filepath.Join(agyDir, "conversations", convID+".db")
}

func convDBReadOnlyDSN(path string) string {
	return fsutil.SQLiteFileURI(path, "mode=ro&_pragma=busy_timeout(80)&_pragma=query_only(1)&_pragma=temp_store(MEMORY)")
}

func openConvDBReadOnly(dbPath string) (*sql.DB, error) {
	sqlDB, err := sql.Open("sqlite", convDBReadOnlyDSN(dbPath))
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(0)
	return sqlDB, nil
}

type liveToolCall struct {
	id   string
	name string
	args string
}

type livePlannerStep struct {
	idx       int64
	thinking  string
	response  string
	toolCalls []liveToolCall
}

type livePlannerSummary struct {
	idx          int64
	activity     string
	activityKind string
	canStall     bool
}

type convDBSig struct {
	idx       int64
	thinkLen  int
	respLen   int
	toolCount int
}

func (s livePlannerStep) sig() convDBSig {
	return convDBSig{
		idx:       s.idx,
		thinkLen:  len(s.thinking),
		respLen:   len(s.response),
		toolCount: len(s.toolCalls),
	}
}

func summarizeLivePlannerStep(step livePlannerStep) livePlannerSummary {
	sum := livePlannerSummary{idx: step.idx}
	switch {
	case len(step.toolCalls) > 0:
		if label := describeLiveToolCalls(step.toolCalls); label != "" {
			sum.activity = label
			sum.activityKind = "tool"
		}
	case step.response != "":
		if resp := sessionproto.ClipRunes(sessionproto.ThinkingPreviewLine(step.response), 96); resp != "" {
			sum.activity = resp
			sum.activityKind = "responding"
		}
	case step.thinking != "":
		sum.canStall = true
		if line := extractThinkingHeading(step.thinking); line != "" {
			sum.activity = line
			sum.activityKind = "thinking"
		}
	}
	return sum
}

type convDBCacheEntry struct {
	dbStat           fsutil.FileStat
	walStat          fsutil.FileStat
	ok               bool
	summary          livePlannerSummary
	sig              convDBSig
	contentChangedAt time.Time
}

func readVarint(b []byte) (val uint64, rest []byte, ok bool) {
	v, n := binary.Uvarint(b)
	if n <= 0 {
		return 0, nil, false
	}
	return v, b[n:], true
}

func consumeProtoFieldVarint(b []byte) (fieldNum uint64, wireType uint64, varintVal uint64, data []byte, rest []byte, ok bool) {
	tag, rem, ok := readVarint(b)
	if !ok {
		return 0, 0, 0, nil, nil, false
	}
	fieldNum = tag >> 3
	wireType = tag & 0x7
	if fieldNum == 0 {
		return 0, 0, 0, nil, nil, false
	}
	switch wireType {
	case 0: // varint
		v, next, ok := readVarint(rem)
		if !ok {
			return 0, 0, 0, nil, nil, false
		}
		return fieldNum, wireType, v, nil, next, true
	case 1: // 64-bit
		if len(rem) < 8 {
			return 0, 0, 0, nil, nil, false
		}
		return fieldNum, wireType, 0, rem[:8], rem[8:], true
	case 2: // length-delimited
		n, body, ok := readVarint(rem)
		if !ok || n > uint64(len(body)) {
			return 0, 0, 0, nil, nil, false
		}
		sz := int(n)
		return fieldNum, wireType, 0, body[:sz], body[sz:], true
	case 5: // 32-bit
		if len(rem) < 4 {
			return 0, 0, 0, nil, nil, false
		}
		return fieldNum, wireType, 0, rem[:4], rem[4:], true
	default:
		return 0, 0, 0, nil, nil, false
	}
}

func consumeProtoField(b []byte) (fieldNum uint64, wireType uint64, data []byte, rest []byte, ok bool) {
	fieldNum, wireType, _, data, rest, ok = consumeProtoFieldVarint(b)
	return fieldNum, wireType, data, rest, ok
}

func parseLiveToolCall(b []byte) (liveToolCall, bool) {
	var tc liveToolCall
	for len(b) > 0 {
		num, wire, data, rem, ok := consumeProtoField(b)
		if !ok {
			return liveToolCall{}, false
		}
		b = rem
		if wire != 2 {
			continue
		}
		switch num {
		case 1:
			tc.id = strings.ToValidUTF8(string(data), "")
		case 2:
			tc.name = strings.ToValidUTF8(string(data), "")
		case 3:
			tc.args = strings.ToValidUTF8(string(data), "")
		}
	}
	return tc, true
}

func parseLivePlannerBody(b []byte) (livePlannerStep, bool) {
	var step livePlannerStep
	for len(b) > 0 {
		num, wire, data, rem, ok := consumeProtoField(b)
		if !ok {
			return livePlannerStep{}, false
		}
		b = rem
		if wire != 2 {
			continue
		}
		switch num {
		case 1:
			step.response = strings.ToValidUTF8(string(data), "")
		case 3:
			step.thinking = strings.ToValidUTF8(string(data), "")
		case 7:
			tc, ok := parseLiveToolCall(data)
			if !ok {
				return livePlannerStep{}, false
			}
			step.toolCalls = append(step.toolCalls, tc)
		}
	}
	return step, true
}

// parseLivePlannerStep 以零外部依赖、无 panic 的最小 Protobuf wire 解析器读取顶层 field 20。
// 任何畸形字段或未知 wire type 均静默返回 false（fail-open）。
func parseLivePlannerStep(payload []byte) (livePlannerStep, bool) {
	if len(payload) == 0 || len(payload) > convDBMaxPayloadBytes {
		return livePlannerStep{}, false
	}
	var (
		found bool
		out   livePlannerStep
	)
	rem := payload
	for len(rem) > 0 {
		num, wire, data, next, ok := consumeProtoField(rem)
		if !ok {
			return livePlannerStep{}, false
		}
		rem = next
		if num == 20 && wire == 2 {
			body, ok := parseLivePlannerBody(data)
			if !ok {
				return livePlannerStep{}, false
			}
			out = body
			found = true
		}
	}
	if !found {
		return livePlannerStep{}, false
	}
	return out, true
}

type liveStepOutcome uint8

const (
	liveStepNonOverlay liveStepOutcome = iota
	liveStepOK
	liveStepTransientErr
)

func readLivePlannerStepSQLite(dbPath string) (livePlannerStep, liveStepOutcome) {
	ctx, cancel := context.WithTimeout(context.Background(), convDBQueryTimeout)
	defer cancel()

	sqlDB, err := openConvDBReadOnly(dbPath)
	if err != nil {
		return livePlannerStep{}, liveStepTransientErr
	}
	defer sqlDB.Close()

	var (
		idx, stepType, status, stepFormat int64
		payload                           []byte
	)
	if err := sqlDB.QueryRowContext(ctx, convDBTailQuery).Scan(&idx, &stepType, &status, &stepFormat, &payload); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return livePlannerStep{}, liveStepNonOverlay
		}
		return livePlannerStep{}, liveStepTransientErr
	}
	if stepType != convDBStepTypePlanner || status != convDBStepStatusActive || stepFormat != convDBStepFormatProto || len(payload) == 0 {
		return livePlannerStep{}, liveStepNonOverlay
	}
	parsed, ok := parseLivePlannerStep(payload)
	if !ok {
		return livePlannerStep{}, liveStepNonOverlay
	}
	parsed.idx = idx
	return parsed, liveStepOK
}

func (c *SharedCache) deleteConvDB(dbPath string) {
	c.convDBMu.Lock()
	delete(c.convDBs, dbPath)
	delete(c.convDBTelemetry, dbPath)
	if c.convDBGen == nil {
		c.convDBGen = map[string]uint64{}
	}
	c.convDBGen[dbPath]++
	if c.convDBTelemetryGen == nil {
		c.convDBTelemetryGen = map[string]uint64{}
	}
	c.convDBTelemetryGen[dbPath]++
	c.convDBMu.Unlock()
}

func (c *SharedCache) readLiveConvDB(dbPath string, dbStat, walStat fsutil.FileStat, now time.Time) (summary livePlannerSummary, contentChangedAt time.Time, ok bool) {
	c.convDBMu.Lock()
	hit := c.convDBs[dbPath]
	if hit != nil && hit.dbStat == dbStat && hit.walStat == walStat {
		summary, contentChangedAt, ok = hit.summary, hit.contentChangedAt, hit.ok
		c.convDBMu.Unlock()
		return summary, contentChangedAt, ok
	}
	startGen := c.convDBGen[dbPath]
	readFn := c.readLiveConvDBStep
	c.convDBMu.Unlock()

	if readFn == nil {
		readFn = readLivePlannerStepSQLite
	}
	parsed, outcome := readFn(dbPath)
	var sig convDBSig
	if outcome == liveStepOK {
		sig = parsed.sig()
		summary = summarizeLivePlannerStep(parsed)
	}

	readMtime := max(dbStat.MtimeNs, walStat.MtimeNs)
	c.convDBMu.Lock()
	defer c.convDBMu.Unlock()

	prev := c.convDBs[dbPath]
	// 瞬时错误不覆写已有缓存项，也不写入负缓存，避免重置 contentChangedAt。
	if outcome == liveStepTransientErr {
		if prev != nil && prev.ok {
			return prev.summary, prev.contentChangedAt, true
		}
		return livePlannerSummary{}, time.Time{}, false
	}
	// 若读取期间发生删除或更新，丢弃本次过期回写，防止复活已删除项或覆盖新结果。
	if c.convDBGen[dbPath] != startGen {
		if prev != nil {
			return prev.summary, prev.contentChangedAt, prev.ok
		}
		return livePlannerSummary{}, time.Time{}, false
	}
	if prev != nil && max(prev.dbStat.MtimeNs, prev.walStat.MtimeNs) > readMtime {
		return prev.summary, prev.contentChangedAt, prev.ok
	}

	parsedOK := outcome == liveStepOK
	if parsedOK && prev != nil && prev.ok && prev.sig == sig && !prev.contentChangedAt.IsZero() {
		contentChangedAt = prev.contentChangedAt
	} else if parsedOK {
		contentChangedAt = now
	}
	if c.convDBs == nil {
		c.convDBs = map[string]*convDBCacheEntry{}
	}
	if len(c.convDBs) >= convDBCacheMaxEntries {
		clear(c.convDBs)
	}
	c.convDBs[dbPath] = &convDBCacheEntry{
		dbStat:           dbStat,
		walStat:          walStat,
		ok:               parsedOK,
		summary:          summary,
		sig:              sig,
		contentChangedAt: contentChangedAt,
	}
	if c.convDBGen == nil {
		c.convDBGen = map[string]uint64{}
	}
	c.convDBGen[dbPath]++
	return summary, contentChangedAt, parsedOK
}

func describeLiveToolCalls(calls []liveToolCall) string {
	label := ""
	for _, tc := range calls {
		if base, ok := harnessdef.SwarmBaseName(tc.name); ok && base == "swarm_wait" {
			return ""
		}
		name := strings.TrimPrefix(tc.name, "default_api:")
		var args map[string]json.RawMessage
		if trimmed := strings.TrimSpace(tc.args); trimmed != "" {
			_ = json.Unmarshal([]byte(trimmed), &args)
		}
		if d := describeSwarmToolCall(swarmTranscriptCall{Name: name, Args: args}); d != "" {
			label = d
		}
	}
	return label
}

func statConvDBPair(agyDir, convID string) (dbPath string, dbStat, walStat fsutil.FileStat) {
	dbPath = convDBPath(agyDir, convID)
	dbStat = fsutil.StatFile(dbPath)
	walStat = fsutil.StatFile(dbPath + "-wal")
	return dbPath, dbStat, walStat
}

func convDBNewerThanTranscript(dbStat, walStat, trStat fsutil.FileStat) bool {
	if !dbStat.Exists || !dbStat.Regular || dbStat.Size <= 0 {
		return false
	}
	if !trStat.Exists {
		return true
	}
	return max(dbStat.MtimeNs, walStat.MtimeNs) > trStat.MtimeNs
}

func applyLivePlannerStep(base *transcriptSummary, sum livePlannerSummary, contentChangedAt, now time.Time) (out *transcriptSummary, nextAt time.Time) {
	if base != nil {
		cp := *base
		out = &cp
	} else {
		out = &transcriptSummary{}
	}
	if sum.idx >= 0 {
		out.Steps = max(out.Steps, int(sum.idx)+1)
	}
	out.Idle = false
	// 仅在 WAL 内容签名推进时更新有效活跃时间，消除正常长思考 >10m 的假 stuck 告警。
	if !contentChangedAt.IsZero() && contentChangedAt.UnixNano() > out.MtimeNs {
		out.MtimeNs = contentChangedAt.UnixNano()
	}
	if sum.canStall && !contentChangedAt.IsZero() && now.Sub(contentChangedAt) >= convDBThinkingStallAfter {
		msg := locales.M("subagentPreparingOutput")
		out.Activity = msg.String()
		out.ActivityMsg = &msg
		out.ActivityKind = "thinking"
		return out, time.Time{}
	}
	if sum.activity != "" {
		out.Activity = sum.activity
		out.ActivityKind = sum.activityKind
		out.ActivityMsg = nil
	}
	if sum.canStall && !contentChangedAt.IsZero() {
		nextAt = contentChangedAt.Add(convDBThinkingStallAfter)
	}
	return out, nextAt
}

// overlayLiveConvDB 对活跃未终结子代理按只读 WAL 叠加实时思考/工具/输出状态。
// 调用方可在 statsOut 非 nil 时收集 .db 与 -wal 的 FileStat 以穿透快照缓存。
// 绝不原地修改缓存中的 *transcriptSummary；任何失败均 fail-open 返回原指针。
func (c *SharedCache) overlayLiveConvDB(
	agyDir, convID string,
	tr *transcriptSummary,
	trStat fsutil.FileStat,
	now time.Time,
	statsOut map[string]fsutil.FileStat,
) (*transcriptSummary, time.Time) {
	if agyDir == "" || !IsSessionID(convID) {
		return tr, time.Time{}
	}
	dbPath, dbStat, walStat := statConvDBPair(agyDir, convID)
	if statsOut != nil {
		statsOut[dbPath] = dbStat
		statsOut[dbPath+"-wal"] = walStat
	}
	if !convDBNewerThanTranscript(dbStat, walStat, trStat) {
		return tr, time.Time{}
	}
	sum, contentChangedAt, ok := c.readLiveConvDB(dbPath, dbStat, walStat, now)
	if !ok {
		return tr, time.Time{}
	}
	return applyLivePlannerStep(tr, sum, contentChangedAt, now)
}
