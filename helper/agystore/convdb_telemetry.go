package agystore

import (
	"context"
	"database/sql"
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
	metaBytes        int
}

type convDBTelemetry struct {
	dbStat       fsutil.FileStat
	walStat      fsutil.FileStat
	steps        map[int]convDBStepTelemetry
	skippedSteps map[int]int
	genMap       map[int64]convDBGenMeta
	genRowCount  int
	genDataBytes int64
	maxGenIdx    int64
	maxStepIdx   int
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
	hit := c.convDBTelemetry[dbPath]
	if hit != nil && hit.dbStat == dbStat && hit.walStat == walStat {
		c.convDBMu.Unlock()
		return hit, true
	}
	startGen := c.convDBTelemetryGen[dbPath]
	c.convDBMu.Unlock()

	var prev *convDBTelemetry
	if hit != nil && hit.dbStat.Ino != 0 && hit.dbStat.Ino == dbStat.Ino && dbStat.Size >= hit.dbStat.Size {
		prev = hit
	}
	entry, outcome := loadConvDBTelemetrySQLite(dbPath, sessionID, prev, dbStat, walStat)
	if outcome != convDBTelemetryOK {
		return nil, outcome != convDBTelemetryTransientErr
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

func loadConvDBTelemetrySQLite(dbPath, sessionID string, prev *convDBTelemetry, dbStat, walStat fsutil.FileStat) (*convDBTelemetry, convDBTelemetryOutcome) {
	sqlDB, err := openConvDBReadOnly(dbPath)
	if err != nil {
		return nil, classifyConvDBTelemetryErr(err)
	}
	defer sqlDB.Close()

	if prev != nil {
		incCtx, incCancel := context.WithTimeout(context.Background(), convDBTelemetryQueryTimeout)
		entry, outcome := loadConvDBTelemetryIncremental(incCtx, sqlDB, sessionID, prev, dbStat, walStat)
		incCancel()
		if entry != nil || outcome != convDBTelemetryOK {
			return entry, outcome
		}
	}
	fullCtx, fullCancel := context.WithTimeout(context.Background(), convDBTelemetryQueryTimeout)
	defer fullCancel()
	return loadConvDBTelemetryFull(fullCtx, sqlDB, sessionID, dbStat, walStat)
}

func scanConvDBGenMetadata(ctx context.Context, sqlDB *sql.DB, minIdx int64, prev map[int64]convDBGenMeta) (map[int64]convDBGenMeta, int64, int, int64, convDBTelemetryOutcome) {
	var (
		rows *sql.Rows
		err  error
	)
	if minIdx >= 0 {
		rows, err = sqlDB.QueryContext(ctx, `SELECT idx, COALESCE(LENGTH(data), 0), CASE WHEN LENGTH(data) <= 4194304 THEN data ELSE NULL END FROM gen_metadata WHERE idx > ?`, minIdx)
	} else {
		rows, err = sqlDB.QueryContext(ctx, `SELECT idx, COALESCE(LENGTH(data), 0), CASE WHEN LENGTH(data) <= 4194304 THEN data ELSE NULL END FROM gen_metadata`)
	}
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such table") {
			return prev, minIdx, 0, 0, convDBTelemetryOK
		}
		return nil, minIdx, 0, 0, classifyConvDBTelemetryErr(err)
	}
	defer rows.Close()

	genMap := prev
	copied := prev == nil
	if genMap == nil {
		genMap = map[int64]convDBGenMeta{}
	}
	maxGenIdx := minIdx
	var (
		rowCount  int
		dataBytes int64
	)
	for rows.Next() {
		var (
			idx    int64
			rawLen int64
			raw    []byte
		)
		if rows.Scan(&idx, &rawLen, &raw) != nil {
			continue
		}
		rowCount++
		dataBytes += rawLen
		if idx > maxGenIdx {
			maxGenIdx = idx
		}
		if len(raw) == 0 {
			continue
		}
		gm, ok := parseConvDBGenMetadata(raw)
		if !ok {
			continue
		}
		if !copied {
			cp := make(map[int64]convDBGenMeta, len(prev)+4)
			for k, v := range prev {
				cp[k] = v
			}
			genMap = cp
			copied = true
		}
		genMap[idx] = gm
	}
	if err := rows.Err(); err != nil {
		return nil, maxGenIdx, rowCount, dataBytes, classifyConvDBTelemetryErr(err)
	}
	return genMap, maxGenIdx, rowCount, dataBytes, convDBTelemetryOK
}

func scanConvDBSteps(
	ctx context.Context,
	sqlDB *sql.DB,
	sessionID string,
	fromIdx int,
	genMap map[int64]convDBGenMeta,
	out map[int]convDBStepTelemetry,
	skipped map[int]int,
	maxStepIdx int,
) (rowCount int, nextMax int, outcome convDBTelemetryOutcome) {
	var (
		rows *sql.Rows
		err  error
	)
	if fromIdx >= 0 {
		rows, err = sqlDB.QueryContext(ctx, `SELECT idx, COALESCE(LENGTH(metadata), 0), CASE WHEN LENGTH(metadata) <= 4194304 THEN metadata ELSE NULL END FROM steps WHERE step_type IN (15, 23) AND idx >= ?`, fromIdx)
	} else {
		rows, err = sqlDB.QueryContext(ctx, `SELECT idx, COALESCE(LENGTH(metadata), 0), CASE WHEN LENGTH(metadata) <= 4194304 THEN metadata ELSE NULL END FROM steps WHERE step_type IN (15, 23)`)
	}
	if err != nil {
		return 0, maxStepIdx, classifyConvDBTelemetryErr(err)
	}
	defer rows.Close()

	nextMax = maxStepIdx
	for rows.Next() {
		var (
			idx    int64
			rawLen int
			raw    []byte
		)
		if rows.Scan(&idx, &rawLen, &raw) != nil {
			continue
		}
		rowCount++
		i := int(idx)
		if i > nextMax {
			nextMax = i
		}
		if len(raw) == 0 {
			skipped[i] = rawLen
			delete(out, i)
			continue
		}
		st, ok := parseConvDBStepMetadata(raw, sessionID, genMap)
		if !ok {
			skipped[i] = rawLen
			delete(out, i)
			continue
		}
		st.metaBytes = rawLen
		delete(skipped, i)
		out[i] = st
	}
	if err := rows.Err(); err != nil {
		return rowCount, nextMax, classifyConvDBTelemetryErr(err)
	}
	return rowCount, nextMax, convDBTelemetryOK
}

func loadConvDBTelemetryFull(ctx context.Context, sqlDB *sql.DB, sessionID string, dbStat, walStat fsutil.FileStat) (*convDBTelemetry, convDBTelemetryOutcome) {
	genMap, maxGenIdx, genRowCount, genDataBytes, outcome := scanConvDBGenMetadata(ctx, sqlDB, -1, nil)
	if outcome != convDBTelemetryOK {
		return nil, outcome
	}
	out := make(map[int]convDBStepTelemetry)
	skipped := make(map[int]int)
	_, maxStepIdx, outcome := scanConvDBSteps(ctx, sqlDB, sessionID, -1, genMap, out, skipped, -1)
	if outcome != convDBTelemetryOK {
		return nil, outcome
	}
	return &convDBTelemetry{
		dbStat:       dbStat,
		walStat:      walStat,
		steps:        out,
		skippedSteps: skipped,
		genMap:       genMap,
		genRowCount:  genRowCount,
		genDataBytes: genDataBytes,
		maxGenIdx:    maxGenIdx,
		maxStepIdx:   maxStepIdx,
	}, convDBTelemetryOK
}

// loadConvDBTelemetryIncremental 在 conv.db 仅追加新步时按主键区间增量读取，避免大库每 2 秒全表解码。
// 若检测到历史步或 gen_metadata 被删改、原地更新或乱序插入，返回 (nil, convDBTelemetryOK) 在同一连接上以独立超时回退全表扫描。
func loadConvDBTelemetryIncremental(ctx context.Context, sqlDB *sql.DB, sessionID string, prev *convDBTelemetry, dbStat, walStat fsutil.FileStat) (*convDBTelemetry, convDBTelemetryOutcome) {
	// 重扫尾部少量步（含可能就地由 RUNNING 变为 DONE 的末步），同时避免遗漏并发乱序落盘。
	fromIdx := max(0, prev.maxStepIdx-4)
	var (
		totalRows   int
		beforeCount int
		beforeBytes int64
	)
	if err := sqlDB.QueryRowContext(ctx,
		`SELECT COUNT(*),
		        COALESCE(SUM(CASE WHEN idx < ? THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN idx < ? THEN COALESCE(LENGTH(metadata), 0) ELSE 0 END), 0)
		 FROM steps WHERE step_type IN (15, 23)`,
		fromIdx, fromIdx,
	).Scan(&totalRows, &beforeCount, &beforeBytes); err != nil {
		return nil, classifyConvDBTelemetryErr(err)
	}
	if totalRows < len(prev.steps)+len(prev.skippedSteps) {
		return nil, convDBTelemetryOK
	}

	out := make(map[int]convDBStepTelemetry, totalRows)
	prevBefore := 0
	var prevBeforeBytes int64
	for k, v := range prev.steps {
		if k < fromIdx {
			out[k] = v
			prevBefore++
			prevBeforeBytes += int64(v.metaBytes)
		}
	}
	skipped := make(map[int]int, len(prev.skippedSteps))
	for k, sz := range prev.skippedSteps {
		if k < fromIdx {
			skipped[k] = sz
			prevBefore++
			prevBeforeBytes += int64(sz)
		}
	}
	if beforeCount != prevBefore || beforeBytes != prevBeforeBytes {
		return nil, convDBTelemetryOK
	}

	var (
		totalGenRows    int
		beforeGenCount  int
		beforeGenBytes  int64
		genTableMissing bool
	)
	if err := sqlDB.QueryRowContext(ctx,
		`SELECT COUNT(*),
		        COALESCE(SUM(CASE WHEN idx <= ? THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN idx <= ? THEN COALESCE(LENGTH(data), 0) ELSE 0 END), 0)
		 FROM gen_metadata`,
		prev.maxGenIdx, prev.maxGenIdx,
	).Scan(&totalGenRows, &beforeGenCount, &beforeGenBytes); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such table") {
			genTableMissing = true
		} else {
			return nil, classifyConvDBTelemetryErr(err)
		}
	}
	if genTableMissing {
		if prev.genRowCount != 0 {
			return nil, convDBTelemetryOK
		}
	} else if beforeGenCount != prev.genRowCount || beforeGenBytes != prev.genDataBytes {
		return nil, convDBTelemetryOK
	}

	genMap := prev.genMap
	maxGenIdx := prev.maxGenIdx
	genRowCount := prev.genRowCount
	genDataBytes := prev.genDataBytes
	if !genTableMissing && totalGenRows > prev.genRowCount {
		var (
			newGenRows  int
			newGenBytes int64
			outcome     convDBTelemetryOutcome
		)
		genMap, maxGenIdx, newGenRows, newGenBytes, outcome = scanConvDBGenMetadata(ctx, sqlDB, prev.maxGenIdx, prev.genMap)
		if outcome != convDBTelemetryOK {
			return nil, outcome
		}
		if prev.genRowCount+newGenRows != totalGenRows {
			return nil, convDBTelemetryOK
		}
		genRowCount = totalGenRows
		genDataBytes = prev.genDataBytes + newGenBytes
	}

	tailRows, maxStepIdx, outcome := scanConvDBSteps(ctx, sqlDB, sessionID, fromIdx, genMap, out, skipped, prev.maxStepIdx)
	if outcome != convDBTelemetryOK {
		return nil, outcome
	}
	if beforeCount+tailRows != totalRows {
		return nil, convDBTelemetryOK
	}
	return &convDBTelemetry{
		dbStat:       dbStat,
		walStat:      walStat,
		steps:        out,
		skippedSteps: skipped,
		genMap:       genMap,
		genRowCount:  genRowCount,
		genDataBytes: genDataBytes,
		maxGenIdx:    maxGenIdx,
		maxStepIdx:   maxStepIdx,
	}, convDBTelemetryOK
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
		case 8:
			if completedMs == 0 {
				completedMs = parseProtoTimestampMs(data)
			}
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
