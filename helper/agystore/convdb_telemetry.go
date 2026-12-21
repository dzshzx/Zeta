package agystore

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

const (
	convDBTelemetryCacheMaxEntries = 256
	convDBTelemetryQueryTimeout    = 300 * time.Millisecond
	convDBMaxMetaBytes             = 4 * 1024 * 1024
	convDBMaxTTFTMs                = 600_000
	convDBMaxDurationMs            = 3_600_000
)

// convDBStepTelemetry 是从 conversations/<id>.db 只读提取的单步精确遥测与分叉归属信息。
type convDBStepTelemetry struct {
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	ThinkingTokens   int64
	CreatedAtMs      int64
	TTFTMs           int64
	DurationMs       int64
	ResponseModel    string
	ClonedFromParent bool
}

type convDBTelemetry struct {
	dbStat  fsutil.FileStat
	walStat fsutil.FileStat
	steps   map[int]convDBStepTelemetry
}

func (t *convDBTelemetry) Step(stepIndex int) (convDBStepTelemetry, bool) {
	if t == nil {
		return convDBStepTelemetry{}, false
	}
	v, ok := t.steps[stepIndex]
	return v, ok
}

type convDBTelemetryOutcome uint8

const (
	convDBTelemetryOK convDBTelemetryOutcome = iota
	convDBTelemetryTransientErr
	convDBTelemetryPermanentErr
)

func isTransientSQLiteErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "busy") || strings.Contains(msg, "locked")
}

func classifyConvDBTelemetryErr(err error) convDBTelemetryOutcome {
	if isTransientSQLiteErr(err) {
		return convDBTelemetryTransientErr
	}
	return convDBTelemetryPermanentErr
}

func readConvDBTelemetry(agyDir, sessionID string) (*convDBTelemetry, bool) {
	return defaultAgentTreeReader.cache.readConvDBTelemetry(agyDir, sessionID)
}

// readConvDBTelemetry 读取指定会话的 conv.db 遥测缓存。
// 返回的 ok 为 false 表示 conv.db 存在但本次遇到瞬时锁冲突/超时，调用方不应缓存降级结果或推进扫描游标。
func (c *SharedCache) readConvDBTelemetry(agyDir, sessionID string) (*convDBTelemetry, bool) {
	if agyDir == "" || !IsSessionID(sessionID) {
		return nil, true
	}
	if c == nil {
		c = defaultAgentTreeReader.cache
	}
	dbPath, dbStat, walStat := statConvDBPair(agyDir, sessionID)
	if !dbStat.Exists || !dbStat.Regular || dbStat.Size <= 0 {
		c.convDBMu.Lock()
		delete(c.convDBTelemetry, dbPath)
		c.convDBMu.Unlock()
		return nil, true
	}

	c.convDBMu.Lock()
	if hit := c.convDBTelemetry[dbPath]; hit != nil && hit.dbStat == dbStat && hit.walStat == walStat {
		c.convDBMu.Unlock()
		return hit, true
	}
	startGen := c.convDBTelemetryGen[dbPath]
	c.convDBMu.Unlock()

	steps, outcome := loadConvDBTelemetrySQLite(dbPath, sessionID)
	if outcome != convDBTelemetryOK {
		return nil, outcome != convDBTelemetryTransientErr
	}
	entry := &convDBTelemetry{
		dbStat:  dbStat,
		walStat: walStat,
		steps:   steps,
	}

	// 读取结束后核对文件指纹与删除代数，避免把读取中途变更或已删会话的过期快照写回缓存。
	_, curDBStat, curWALStat := statConvDBPair(agyDir, sessionID)
	if curDBStat == dbStat && curWALStat == walStat {
		c.convDBMu.Lock()
		if c.convDBTelemetryGen[dbPath] == startGen {
			if c.convDBTelemetry == nil {
				c.convDBTelemetry = map[string]*convDBTelemetry{}
			}
			if len(c.convDBTelemetry) >= convDBTelemetryCacheMaxEntries {
				clear(c.convDBTelemetry)
			}
			c.convDBTelemetry[dbPath] = entry
		}
		c.convDBMu.Unlock()
	}
	return entry, true
}

type convDBProtoUsage struct {
	input    int64
	output   int64
	cache    int64
	thinking int64
	visible  int64
}

func (u convDBProtoUsage) nonZero() bool {
	return u.input > 0 || u.output > 0 || u.cache > 0 || u.thinking > 0 || u.visible > 0
}

type convDBGenMeta struct {
	responseModel string
	usage         convDBProtoUsage
}

func loadConvDBTelemetrySQLite(dbPath, sessionID string) (map[int]convDBStepTelemetry, convDBTelemetryOutcome) {
	ctx, cancel := context.WithTimeout(context.Background(), convDBTelemetryQueryTimeout)
	defer cancel()

	sqlDB, err := openConvDBReadOnly(dbPath)
	if err != nil {
		return nil, classifyConvDBTelemetryErr(err)
	}
	defer sqlDB.Close()

	genMap := map[int64]convDBGenMeta{}
	if rows, gerr := sqlDB.QueryContext(ctx, `SELECT idx, CASE WHEN LENGTH(data) <= 4194304 THEN data ELSE NULL END FROM gen_metadata`); gerr == nil {
		for rows.Next() {
			var idx int64
			var raw []byte
			if rows.Scan(&idx, &raw) == nil && len(raw) > 0 {
				if gm, ok := parseConvDBGenMetadata(raw); ok {
					genMap[idx] = gm
				}
			}
		}
		rerr := rows.Err()
		_ = rows.Close()
		if rerr != nil {
			return nil, classifyConvDBTelemetryErr(rerr)
		}
	} else if !strings.Contains(strings.ToLower(gerr.Error()), "no such table") {
		return nil, classifyConvDBTelemetryErr(gerr)
	}

	rows, err := sqlDB.QueryContext(ctx, `SELECT idx, CASE WHEN LENGTH(metadata) <= 4194304 THEN metadata ELSE NULL END FROM steps WHERE step_type = 15`)
	if err != nil {
		return nil, classifyConvDBTelemetryErr(err)
	}
	defer rows.Close()

	out := make(map[int]convDBStepTelemetry)
	for rows.Next() {
		var idx int64
		var raw []byte
		if rows.Scan(&idx, &raw) != nil || len(raw) == 0 {
			continue
		}
		st, ok := parseConvDBStepMetadata(raw, sessionID, genMap)
		if !ok {
			continue
		}
		out[int(idx)] = st
	}
	if err := rows.Err(); err != nil {
		return nil, classifyConvDBTelemetryErr(err)
	}
	return out, convDBTelemetryOK
}

func parseProtoTimestampMs(b []byte) int64 {
	var sec, nanos int64
	for len(b) > 0 {
		num, wire, v, _, rem, ok := consumeProtoFieldVarint(b)
		if !ok {
			return 0
		}
		b = rem
		if wire != 0 {
			continue
		}
		switch num {
		case 1:
			sec = int64(v)
		case 2:
			nanos = int64(v)
		}
	}
	if sec <= 0 || sec > math.MaxInt64/1000 || nanos < 0 || nanos >= 1_000_000_000 {
		return 0
	}
	ms := nanos / 1_000_000
	if sec == math.MaxInt64/1000 && ms > math.MaxInt64%1000 {
		return 0
	}
	return sec*1000 + ms
}

func parseProtoUsage(b []byte) (convDBProtoUsage, bool) {
	var u convDBProtoUsage
	for len(b) > 0 {
		num, wire, v, _, rem, ok := consumeProtoFieldVarint(b)
		if !ok {
			return convDBProtoUsage{}, false
		}
		b = rem
		if wire != 0 {
			continue
		}
		val := int64(v)
		if val < 0 {
			continue
		}
		switch num {
		case 2:
			u.input = val
		case 3:
			u.output = val
		case 5:
			u.cache = val
		case 9:
			u.thinking = val
		case 10:
			u.visible = val
		}
	}
	return u, true
}

func parseConvDBGenMetadata(raw []byte) (convDBGenMeta, bool) {
	if len(raw) == 0 || len(raw) > convDBMaxMetaBytes {
		return convDBGenMeta{}, false
	}
	var out convDBGenMeta
	rem := raw
	for len(rem) > 0 {
		num, wire, _, data, next, ok := consumeProtoFieldVarint(rem)
		if !ok {
			return convDBGenMeta{}, false
		}
		rem = next
		if num != 1 || wire != 2 {
			continue
		}
		sub := data
		for len(sub) > 0 {
			sf, sw, _, sdata, snext, ok := consumeProtoFieldVarint(sub)
			if !ok {
				return convDBGenMeta{}, false
			}
			sub = snext
			if sw != 2 {
				continue
			}
			switch sf {
			case 4:
				if u, ok := parseProtoUsage(sdata); ok {
					out.usage = u
				}
			case 19:
				out.responseModel = strings.TrimSpace(strings.ToValidUTF8(string(sdata), ""))
			}
		}
	}
	return out, out.responseModel != "" || out.usage.nonZero()
}

func parseConvDBStepMetadata(raw []byte, sessionID string, genMap map[int64]convDBGenMeta) (convDBStepTelemetry, bool) {
	if len(raw) == 0 || len(raw) > convDBMaxMetaBytes {
		return convDBStepTelemetry{}, false
	}
	var (
		createdMs   int64
		firstTokMs  int64
		completedMs int64
		u           convDBProtoUsage
		genIdx      int64 = -1
		originID    string
	)
	rem := raw
	for len(rem) > 0 {
		num, wire, _, data, next, ok := consumeProtoFieldVarint(rem)
		if !ok {
			return convDBStepTelemetry{}, false
		}
		rem = next
		if wire != 2 {
			continue
		}
		switch num {
		case 1:
			createdMs = parseProtoTimestampMs(data)
		case 6:
			firstTokMs = parseProtoTimestampMs(data)
		case 7:
			completedMs = parseProtoTimestampMs(data)
		case 9:
			if parsed, ok := parseProtoUsage(data); ok {
				u = parsed
			}
		case 20:
			sub := data
			for len(sub) > 0 {
				mf, mw, mv, mdata, mnext, ok := consumeProtoFieldVarint(sub)
				if !ok {
					return convDBStepTelemetry{}, false
				}
				sub = mnext
				switch {
				case mf == 3 && mw == 0:
					genIdx = int64(mv)
				case mf == 4 && mw == 2:
					originID = strings.TrimSpace(strings.ToValidUTF8(string(mdata), ""))
				}
			}
		}
	}

	var responseModel string
	if genIdx >= 0 {
		if gm, ok := genMap[genIdx]; ok {
			responseModel = gm.responseModel
			if !u.nonZero() && gm.usage.nonZero() {
				u = gm.usage
			}
		}
	}

	var durMs int64
	if createdMs > 0 && completedMs > createdMs {
		if d := completedMs - createdMs; d >= 1 && d <= convDBMaxDurationMs {
			durMs = d
		}
	}
	var ttftMs int64
	if createdMs > 0 && firstTokMs > createdMs {
		if d := firstTokMs - createdMs; d >= 1 && d <= convDBMaxTTFTMs && (durMs == 0 || d <= durMs) {
			ttftMs = d
		}
	}

	outTok := u.output
	if outTok == 0 && (u.thinking > 0 || u.visible > 0) {
		outTok = u.thinking + u.visible
	}

	cloned := originID != "" && sessionID != "" && !strings.EqualFold(originID, sessionID)
	if !u.nonZero() && ttftMs == 0 && durMs == 0 && responseModel == "" && !cloned {
		return convDBStepTelemetry{}, false
	}

	return convDBStepTelemetry{
		InputTokens:      u.input,
		OutputTokens:     outTok,
		CacheReadTokens:  u.cache,
		ThinkingTokens:   u.thinking,
		CreatedAtMs:      createdMs,
		TTFTMs:           ttftMs,
		DurationMs:       durMs,
		ResponseModel:    responseModel,
		ClonedFromParent: cloned,
	}, true
}
