// 存量裸名账号统一迁移器：将历史裸名（claude / codex / agy）的槽位、状态文件、读数日志、
// 归属日志与 usage.db 记录幂等迁至 <tool>-a（已归档且无本地槽位与稳定身份的停用历史号迁至 <tool>-legacy）。
package usagestats

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/reading"
)

const bareSlotMigratedMetaKey = "bare_slot_migrated"

// ToolMigrateResult 记录单个工具的裸名迁移结果。
type ToolMigrateResult struct {
	Tool          string `json:"tool"`
	From          string `json:"from"`
	To            string `json:"to"`
	Action        string `json:"action"` // migrated | skipped_conflict | noop
	EventsMoved   int64  `json:"events_moved,omitempty"`
	ReadingsMoved int64  `json:"readings_moved,omitempty"`
	Detail        string `json:"detail,omitempty"`
}

// MigrateReport 是存量裸名迁移的汇总报告。
type MigrateReport struct {
	Results  []ToolMigrateResult `json:"results"`
	Warnings []string            `json:"warnings"`
}

// defaultAccountFor 返回工具 tool 在 ts 时刻无登记会话的默认归属账号名：
// 若 config.json 已归档 <tool>-legacy 且 ts 早于归档日，归入 <tool>-legacy；否则统一归入 <tool>-a。
func (ctx *Context) defaultAccountFor(tool string, ts float64) string {
	if ts > 0 {
		if cutoff, ok := ctx.archivedLegacyCutoffFor(tool); ok && ts < cutoff {
			return acctlog.LegacyArchivedSlot(tool)
		}
	}
	return acctlog.FirstSlot(tool)
}

func (ctx *Context) archivedLegacyCutoffFor(tool string) (float64, bool) {
	if !ctx.archivedLegacyLoaded {
		ctx.archivedLegacyLoaded = true
		ctx.archivedLegacyCutoff = map[string]float64{}
		if cfg, err := loadConfig(ctx.Args); err == nil {
			for _, t := range []string{acctlog.ToolClaude, acctlog.ToolCodex, acctlog.ToolAgy} {
				key := sourceKey(t, acctlog.LegacyArchivedSlot(t))
				raw, ok := cfg.Archived[key]
				if !ok {
					continue
				}
				if day, err := time.ParseInLocation("2006-01-02", raw, time.Local); err == nil {
					ctx.archivedLegacyCutoff[t] = float64(day.Unix())
				}
			}
		}
	}
	v, ok := ctx.archivedLegacyCutoff[tool]
	return v, ok
}

// maybeMigrateBareSlots 在打开库后按 meta 标记轻量触发一次全链路幂等迁移。
func maybeMigrateBareSlots(db *DB, args *Args) ([]string, error) {
	if v, err := db.meta(bareSlotMigratedMetaKey); err != nil {
		return nil, err
	} else if v != nil && *v == "1" {
		return nil, nil
	}
	rep, err := MigrateBareSlots(db, args, false)
	if err != nil {
		return nil, err
	}
	return rep.Warnings, nil
}

// runMigrateSlots 执行显式子命令 `zeta-helper usage migrate-slots`。
func runMigrateSlots(args *Args) (*MigrateReport, error) {
	db, err := openDB(args.DataDir)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return MigrateBareSlots(db, args, true)
}

// MigrateBareSlots 幂等迁移 claude / codex / agy 存量裸名槽位、读数日志、归属日志、config.json 与 usage.db。
func MigrateBareSlots(db *DB, args *Args, force bool) (*MigrateReport, error) {
	if !force {
		if v, err := db.meta(bareSlotMigratedMetaKey); err != nil {
			return nil, err
		} else if v != nil && *v == "1" {
			return &MigrateReport{Results: []ToolMigrateResult{}, Warnings: []string{}}, nil
		}
	}
	unlock, err := lockUsageDir(args.DataDir)
	if err != nil {
		return nil, err
	}
	defer unlock()

	cfg, err := loadConfig(args)
	if err != nil {
		cfg = &config{}
	}
	home := migrationHome(args)
	rep := &MigrateReport{Results: []ToolMigrateResult{}, Warnings: []string{}}
	hadConflict := false
	cfgChanged := false

	for _, tool := range []string{acctlog.ToolClaude, acctlog.ToolCodex, acctlog.ToolAgy} {
		res, cfgHit, conflict, err := migrateOneTool(db, args, home, cfg, tool)
		if err != nil {
			return nil, err
		}
		if cfgHit {
			cfgChanged = true
		}
		if conflict {
			hadConflict = true
			rep.Warnings = append(rep.Warnings, res.Detail)
		}
		rep.Results = append(rep.Results, res)
	}
	if cfgChanged {
		if err := saveConfigFile(args.ConfigPath, cfg); err != nil {
			return nil, err
		}
	}
	if !hadConflict {
		if err := db.setMeta(bareSlotMigratedMetaKey, "1"); err != nil {
			return nil, err
		}
	}
	return rep, nil
}

func lockUsageDir(dataDir string) (func(), error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dataDir, "usage.lock"), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

// migrationHome 仅在 DataDir 位于当前用户 HOME 下时返回对应 home，避免使用独立临时 --data-dir 的测试误触真实家目录。
func migrationHome(args *Args) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	cleanHome := filepath.Clean(home)
	cleanData := filepath.Clean(args.DataDir)
	if cleanData == filepath.Clean(filepath.Join(cleanHome, ".local/share/agent-usage")) ||
		strings.HasPrefix(cleanData, cleanHome+string(filepath.Separator)) {
		return cleanHome
	}
	return ""
}

type slotLayout struct {
	stateDir string
	slotsDir string
	ext      string
	isClaude bool
}

func layoutForTool(args *Args, home, tool string) slotLayout {
	switch tool {
	case acctlog.ToolClaude:
		return slotLayout{stateDir: args.SwitchStateDir, isClaude: true}
	case acctlog.ToolCodex:
		if home == "" {
			return slotLayout{}
		}
		return slotLayout{stateDir: filepath.Join(home, codex.StateRelDir), slotsDir: "auths", ext: ".json"}
	case acctlog.ToolAgy:
		if home == "" {
			return slotLayout{}
		}
		return slotLayout{stateDir: filepath.Join(home, agy.StateRelDir), slotsDir: "tokens", ext: ".token"}
	default:
		return slotLayout{}
	}
}

func migrateOneTool(db *DB, args *Args, home string, cfg *config, tool string) (res ToolMigrateResult, cfgChanged, conflict bool, err error) {
	bare := tool
	bareSrc := sourceKey(tool, bare)
	layout := layoutForTool(args, home, tool)

	hasBareSlot := toolHasSlot(layout, bare)
	hasBareDB, bareDBIDs, err := dbSourceInfo(db, tool, bareSrc)
	if err != nil {
		return ToolMigrateResult{}, false, false, err
	}
	hasBareLogs := hasBareReadingFiles(args.DataDir, tool, bare)
	_, bareArchived := cfg.Archived[bareSrc]
	if !hasBareSlot && !hasBareDB && !hasBareLogs && !bareArchived {
		return ToolMigrateResult{Tool: tool, From: bare, To: acctlog.FirstSlot(tool), Action: "noop"}, false, false, nil
	}

	// 已归档且无本地槽位且无稳定 account_id 的历史裸名，迁入 <tool>-legacy，避免占用新号 <tool>-a 槽位。
	target := acctlog.FirstSlot(tool)
	if bareArchived && !hasBareSlot && len(bareDBIDs) == 0 {
		target = acctlog.LegacyArchivedSlot(tool)
	}
	targetSrc := sourceKey(tool, target)

	if isConflict, detail, err := checkSlotConflict(db, layout, tool, bare, target, bareDBIDs); err != nil {
		return ToolMigrateResult{}, false, false, err
	} else if isConflict {
		return ToolMigrateResult{Tool: tool, From: bare, To: target, Action: "skipped_conflict", Detail: detail}, false, true, nil
	}

	if hasBareSlot {
		if err := migrateToolSlotFiles(layout, bare, target); err != nil {
			return ToolMigrateResult{}, false, false, err
		}
	}
	if err := migrateReadingFiles(args.DataDir, tool, bare, target); err != nil {
		return ToolMigrateResult{}, false, false, err
	}
	if err := migrateAcctLogFiles(args.DataDir, tool, bare, target); err != nil {
		return ToolMigrateResult{}, false, false, err
	}
	evMoved, rdMoved, err := migrateDBSource(db, tool, bareSrc, target, targetSrc)
	if err != nil {
		return ToolMigrateResult{}, false, false, err
	}
	if bareArchived {
		if _, exists := cfg.Archived[targetSrc]; !exists {
			cfg.Archived[targetSrc] = cfg.Archived[bareSrc]
		}
		delete(cfg.Archived, bareSrc)
		cfgChanged = true
	}
	return ToolMigrateResult{
		Tool:          tool,
		From:          bare,
		To:            target,
		Action:        "migrated",
		EventsMoved:   evMoved,
		ReadingsMoved: rdMoved,
	}, cfgChanged, false, nil
}

func checkSlotConflict(db *DB, layout slotLayout, tool, bare, target string, bareDBIDs []string) (bool, string, error) {
	targetSrc := sourceKey(tool, target)
	hasTargetSlot := toolHasSlot(layout, target)
	hasTargetDB, targetDBIDs, err := dbSourceInfo(db, tool, targetSrc)
	if err != nil {
		return false, "", err
	}
	if !hasTargetSlot && !hasTargetDB {
		return false, "", nil
	}
	bareIDs := collectAccountIDs(bareDBIDs, slotAccountID(layout, tool, bare))
	targetIDs := collectAccountIDs(targetDBIDs, slotAccountID(layout, tool, target))
	if len(bareIDs) > 0 && len(targetIDs) > 0 && !slices.Equal(bareIDs, targetIDs) {
		msg := fmt.Sprintf("%s: 同时存在 %s 与 %s 且账号标识不同（%s vs %s），已跳过自动迁移",
			tool, bare, target, strings.Join(bareIDs, ","), strings.Join(targetIDs, ","))
		return true, msg, nil
	}
	if hasTargetSlot && toolHasSlot(layout, bare) && (len(bareIDs) == 0 || len(targetIDs) == 0) {
		msg := fmt.Sprintf("%s: 同时存在 %s 与 %s 槽位但缺少稳定账号标识，无法确认是否为同一账号，已跳过自动迁移", tool, bare, target)
		return true, msg, nil
	}
	return false, "", nil
}

func collectAccountIDs(fromDB []string, fromSlot string) []string {
	set := map[string]bool{}
	for _, id := range fromDB {
		if id = strings.TrimSpace(id); id != "" {
			set[id] = true
		}
	}
	if id := strings.TrimSpace(fromSlot); id != "" {
		set[id] = true
	}
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func toolHasSlot(layout slotLayout, name string) bool {
	if layout.stateDir == "" {
		return false
	}
	if layout.isClaude {
		if _, err := os.Stat(filepath.Join(layout.stateDir, name+".json")); err == nil {
			return true
		}
		var accts map[string]string
		if readJSONFile(filepath.Join(layout.stateDir, "accounts.json"), &accts) == nil && accts[name] != "" {
			return true
		}
		return false
	}
	_, err := os.Stat(filepath.Join(layout.stateDir, layout.slotsDir, name+layout.ext))
	return err == nil
}

func slotAccountID(layout slotLayout, tool, name string) string {
	if layout.stateDir == "" {
		return ""
	}
	if layout.isClaude {
		var accts map[string]string
		if readJSONFile(filepath.Join(layout.stateDir, "accounts.json"), &accts) == nil {
			return accts[name]
		}
		return ""
	}
	data, err := os.ReadFile(filepath.Join(layout.stateDir, layout.slotsDir, name+layout.ext))
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return ""
	}
	if tool == acctlog.ToolCodex {
		st := codex.ParseAuthStatus(data)
		if !st.LoggedIn {
			return ""
		}
		return slotstore.AccountKey(st.AccountID, "")
	}
	var raw struct {
		IDTokenEmail string `json:"id_token_email"`
	}
	if json.Unmarshal(data, &raw) == nil && strings.TrimSpace(raw.IDTokenEmail) != "" {
		return slotstore.AccountKey(strings.ToLower(strings.TrimSpace(raw.IDTokenEmail)), "")
	}
	return ""
}

func dbSourceInfo(db *DB, tool, src string) (exists bool, ids []string, err error) {
	evRow, err := db.QueryRow("SELECT 1 FROM events WHERE tool=? AND source=? LIMIT 1", tool, src)
	if err != nil {
		return false, nil, err
	}
	rdRow, err := db.QueryRow("SELECT 1 FROM readings WHERE tool=? AND source=? LIMIT 1", tool, src)
	if err != nil {
		return false, nil, err
	}
	if evRow == nil && rdRow == nil {
		return false, nil, nil
	}
	rows, err := db.Query(`SELECT DISTINCT account_id FROM events WHERE tool=? AND source=? AND account_id IS NOT NULL AND account_id != ''
UNION SELECT DISTINCT account_id FROM readings WHERE tool=? AND source=? AND account_id IS NOT NULL AND account_id != ''`,
		tool, src, tool, src)
	if err != nil {
		return false, nil, err
	}
	for _, r := range rows {
		if id := strings.TrimSpace(r.Str("account_id")); id != "" {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return true, ids, nil
}

func migrateToolSlotFiles(layout slotLayout, bare, target string) error {
	if layout.isClaude {
		return migrateClaudeSwitchFiles(layout.stateDir, bare, target)
	}
	oldSlot := filepath.Join(layout.stateDir, layout.slotsDir, bare+layout.ext)
	newSlot := filepath.Join(layout.stateDir, layout.slotsDir, target+layout.ext)
	if _, err := os.Stat(oldSlot); err == nil {
		if _, dstErr := os.Stat(newSlot); errors.Is(dstErr, fs.ErrNotExist) {
			if err := os.Rename(oldSlot, newSlot); err != nil {
				return err
			}
		} else if dstErr == nil {
			_ = os.Remove(oldSlot)
		}
	}
	stPath := filepath.Join(layout.stateDir, "state.json")
	data, err := os.ReadFile(stPath)
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(data, &m) != nil || m == nil {
		return nil
	}
	changed := false
	for _, field := range []string{"current", "prevAccount", "pendingLogin"} {
		if m[field] == bare {
			m[field] = target
			changed = true
		}
	}
	if accts, ok := m["accounts"].(map[string]any); ok {
		if v, exists := accts[bare]; exists {
			if _, dstExists := accts[target]; !dstExists {
				accts[target] = v
			}
			delete(accts, bare)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	encoded, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(stPath, append(encoded, '\n'), 0o600)
}

func migrateClaudeSwitchFiles(stateDir, bare, target string) error {
	oldSlot := filepath.Join(stateDir, bare+".json")
	newSlot := filepath.Join(stateDir, target+".json")
	if _, err := os.Stat(oldSlot); err == nil {
		if _, dstErr := os.Stat(newSlot); errors.Is(dstErr, fs.ErrNotExist) {
			if err := os.Rename(oldSlot, newSlot); err != nil {
				return err
			}
		} else if dstErr == nil {
			_ = os.Remove(oldSlot)
		}
	}
	curPath := filepath.Join(stateDir, "current")
	if data, err := os.ReadFile(curPath); err == nil && strings.TrimSpace(string(data)) == bare {
		if err := atomicfile.WriteAtomic(curPath, []byte(target+"\n")); err != nil {
			return err
		}
	}
	acctsPath := filepath.Join(stateDir, "accounts.json")
	var accts map[string]string
	if readJSONFile(acctsPath, &accts) == nil && accts != nil {
		if v, ok := accts[bare]; ok {
			if _, dstOK := accts[target]; !dstOK {
				accts[target] = v
			}
			delete(accts, bare)
			encoded, err := json.MarshalIndent(accts, "", "  ")
			if err != nil {
				return err
			}
			return atomicfile.Write(acctsPath, append(encoded, '\n'), 0o600)
		}
	}
	return nil
}

func hasBareReadingFiles(dataDir, tool, bare string) bool {
	if _, err := os.Stat(reading.LogPathFor(dataDir, tool, bare)); err == nil {
		return true
	}
	prefix := fmt.Sprintf("rate-limits.%s.%s.", tool, bare)
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ".state") {
			return true
		}
		if tool == acctlog.ToolClaude && name == "rate-limits.state" {
			return true
		}
	}
	return false
}

func migrateReadingFiles(dataDir, tool, bare, target string) error {
	oldLog := reading.LogPathFor(dataDir, tool, bare)
	newLog := reading.LogPathFor(dataDir, tool, target)
	if oldLog != newLog {
		if err := moveOrAppendFile(oldLog, newLog); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	oldPrefix := fmt.Sprintf("rate-limits.%s.%s.", tool, bare)
	newPrefix := fmt.Sprintf("rate-limits.%s.%s.", tool, target)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		var newName string
		switch {
		case strings.HasPrefix(name, oldPrefix) && strings.HasSuffix(name, ".state"):
			newName = newPrefix + strings.TrimPrefix(name, oldPrefix)
		case tool == acctlog.ToolClaude && name == "rate-limits.state":
			newName = fmt.Sprintf("rate-limits.%s.state", target)
		default:
			continue
		}
		oldP := filepath.Join(dataDir, name)
		newP := filepath.Join(dataDir, newName)
		if _, err := os.Stat(newP); errors.Is(err, fs.ErrNotExist) {
			if err := os.Rename(oldP, newP); err != nil {
				return err
			}
		} else if err == nil {
			_ = os.Remove(oldP)
		}
	}
	return nil
}

func moveOrAppendFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, dstErr := os.Stat(dst); errors.Is(dstErr, fs.ErrNotExist) {
		return os.Rename(src, dst)
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	if len(data) > 0 {
		if _, err := f.Write(data); err != nil {
			_ = f.Close()
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Remove(src)
}

func migrateAcctLogFiles(dataDir, tool, bare, target string) error {
	if err := rewriteJSONLAccount(acctlog.SessionLogPath(dataDir), tool, bare, target, true); err != nil {
		return err
	}
	return rewriteJSONLAccount(acctlog.SwitchLogPath(dataDir), tool, bare, target, false)
}

func rewriteJSONLAccount(path, tool, bare, target string, defaultClaude bool) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var out bytes.Buffer
	changed := false
	for _, rawLine := range bytes.Split(data, []byte{'\n'}) {
		trimmed := bytes.TrimSpace(rawLine)
		if len(trimmed) == 0 {
			continue
		}
		var obj map[string]any
		if json.Unmarshal(trimmed, &obj) != nil || obj == nil {
			out.Write(trimmed)
			out.WriteByte('\n')
			continue
		}
		rowTool, _ := obj["tool"].(string)
		if rowTool == "" && defaultClaude {
			rowTool = acctlog.ToolClaude
		}
		lineChanged := false
		if rowTool == tool && obj["target"] != true {
			if acct, _ := obj["account"].(string); acct == bare {
				obj["account"] = target
				lineChanged = true
			}
			if before, _ := obj["before"].(string); before == bare {
				obj["before"] = target
				lineChanged = true
			}
		}
		if lineChanged {
			changed = true
			enc, err := json.Marshal(obj)
			if err != nil {
				return err
			}
			out.Write(enc)
		} else {
			out.Write(trimmed)
		}
		out.WriteByte('\n')
	}
	if !changed {
		return nil
	}
	return atomicfile.Write(path, out.Bytes(), 0o644)
}

func migrateDBSource(db *DB, tool, bareSrc, targetAcct, targetSrc string) (eventsMoved, readingsMoved int64, err error) {
	err = db.Tx(func() error {
		evRes, err := db.Exec("UPDATE events SET source=?, account=? WHERE tool=? AND source=?", targetSrc, targetAcct, tool, bareSrc)
		if err != nil {
			return err
		}
		eventsMoved, _ = evRes.RowsAffected()

		// 若目标来源已有同键读数（合并同 account_id 场景），先删除重复键行再更新，避免唯一索引冲突。
		if _, err := db.Exec(`DELETE FROM readings WHERE tool=? AND source=? AND EXISTS (
			SELECT 1 FROM readings r2
			WHERE r2.source=? AND r2.limit_id=readings.limit_id AND r2.ts=readings.ts AND r2.used_percent=readings.used_percent
		)`, tool, bareSrc, targetSrc); err != nil {
			return err
		}
		rdRes, err := db.Exec("UPDATE readings SET source=?, account=? WHERE tool=? AND source=?", targetSrc, targetAcct, tool, bareSrc)
		if err != nil {
			return err
		}
		readingsMoved, _ = rdRes.RowsAffected()

		if _, err := db.Exec("UPDATE OR REPLACE files SET source=? WHERE source=? AND name='@rate-limits'", targetSrc, bareSrc); err != nil {
			return err
		}
		return nil
	})
	return eventsMoved, readingsMoved, err
}

func saveConfigFile(path string, cfg *config) error {
	if path == "" {
		return nil
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(path, append(data, '\n'), 0o644)
}

func renderMigrate(r *MigrateReport) string {
	var lines []string
	for _, it := range r.Results {
		switch it.Action {
		case "migrated":
			lines = append(lines, fmt.Sprintf("%s: %s -> %s（事件 %d 条、读数 %d 条）",
				it.Tool, it.From, it.To, it.EventsMoved, it.ReadingsMoved))
		case "skipped_conflict":
			lines = append(lines, fmt.Sprintf("%s: 跳过（%s）", it.Tool, it.Detail))
		default:
			lines = append(lines, fmt.Sprintf("%s: 无需迁移", it.Tool))
		}
	}
	for _, w := range r.Warnings {
		lines = append(lines, "warning: "+w)
	}
	return strings.Join(lines, "\n")
}
