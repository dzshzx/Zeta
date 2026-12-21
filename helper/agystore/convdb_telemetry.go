package agystore

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	_ "modernc.org/sqlite"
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
	VisibleOutTokens int64
	CreatedAtMs      int64
	TTFTMs           int64
	DurationMs       int64
	ResponseModel    string
	DisplayLabel     string
	OriginCascadeID  string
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

type convDBTelemetryCache struct {
	mu      sync.Mutex
	entries map[string]*convDBTelemetry
}

var sharedConvDBTelemetryCache = &convDBTelemetryCache{
	entries: map[string]*convDBTelemetry{},
}

func readConvDBTelemetry(agyDir, sessionID string) *convDBTelemetry {
	if agyDir == "" || !IsSessionID(sessionID) {
		return nil
	}
	dbPath, dbStat, walStat := statConvDBPair(agyDir, sessionID)
	if !dbStat.Exists || !dbStat.Regular || dbStat.Size <= 0 {
		sharedConvDBTelemetryCache.mu.Lock()
		delete(sharedConvDBTelemetryCache.entries, dbPath)
		sharedConvDBTelemetryCache.mu.Unlock()
		return nil
	}

	sharedConvDBTelemetryCache.mu.Lock()
	if hit := sharedConvDBTelemetryCache.entries[dbPath]; hit != nil && hit.dbStat == dbStat && hit.walStat == walStat {
		sharedConvDBTelemetryCache.mu.Unlock()
		return hit
	}
	sharedConvDBTelemetryCache.mu.Unlock()

	steps, ok := loadConvDBTelemetrySQLite(dbPath, sessionID)
	if !ok {
		return nil
	}
	entry := &convDBTelemetry{
		dbStat:  dbStat,
		walStat: walStat,
		steps:   steps,
	}

	// 读取结束后再次核对文件指纹，避免把读取中途变更的过期快照写入缓存。
	_, curDBStat, curWALStat := statConvDBPair(agyDir, sessionID)
	if curDBStat == dbStat && curWALStat == walStat {
		sharedConvDBTelemetryCache.mu.Lock()
		if len(sharedConvDBTelemetryCache.entries) >= convDBTelemetryCacheMaxEntries {
			clear(sharedConvDBTelemetryCache.entries)
		}
		sharedConvDBTelemetryCache.entries[dbPath] = entry
		sharedConvDBTelemetryCache.mu.Unlock()
	}
	return entry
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
	displayLabel  string
	usage         convDBProtoUsage
}

func loadConvDBTelemetrySQLite(dbPath, sessionID string) (map[int]convDBStepTelemetry, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), convDBTelemetryQueryTimeout)
	defer cancel()

	sqlDB, err := sql.Open("sqlite", convDBReadOnlyDSN(dbPath))
	if err != nil {
		return nil, false
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(0)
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
		_ = rows.Close()
	}

	rows, err := sqlDB.QueryContext(ctx, `SELECT idx, CASE WHEN LENGTH(metadata) <= 4194304 THEN metadata ELSE NULL END FROM steps WHERE step_type = 15`)
	if err != nil {
		return nil, false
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
		return nil, false
	}
	return out, true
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
	case 0:
		v, next, ok := readVarint(rem)
		if !ok {
			return 0, 0, 0, nil, nil, false
		}
		return fieldNum, wireType, v, nil, next, true
	case 1:
		if len(rem) < 8 {
			return 0, 0, 0, nil, nil, false
		}
		return fieldNum, wireType, 0, rem[:8], rem[8:], true
	case 2:
		n, body, ok := readVarint(rem)
		if !ok || n > uint64(len(body)) {
			return 0, 0, 0, nil, nil, false
		}
		sz := int(n)
		return fieldNum, wireType, 0, body[:sz], body[sz:], true
	case 5:
		if len(rem) < 4 {
			return 0, 0, 0, nil, nil, false
		}
		return fieldNum, wireType, 0, rem[:4], rem[4:], true
	default:
		return 0, 0, 0, nil, nil, false
	}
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
	if sec <= 0 {
		return 0
	}
	return sec*1000 + nanos/1_000_000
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
			case 21:
				out.displayLabel = strings.TrimSpace(strings.ToValidUTF8(string(sdata), ""))
			}
		}
	}
	return out, out.responseModel != "" || out.displayLabel != "" || out.usage.nonZero()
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

	var responseModel, displayLabel string
	if genIdx >= 0 {
		if gm, ok := genMap[genIdx]; ok {
			responseModel = gm.responseModel
			displayLabel = gm.displayLabel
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
		VisibleOutTokens: u.visible,
		CreatedAtMs:      createdMs,
		TTFTMs:           ttftMs,
		DurationMs:       durMs,
		ResponseModel:    responseModel,
		DisplayLabel:     displayLabel,
		OriginCascadeID:  originID,
		ClonedFromParent: cloned,
	}, true
}
