// 存量裸名账号统一迁移器：将历史裸名（claude / codex / agy）的槽位、状态文件、读数日志、
// 归属日志与 usage.db 记录幂等迁至 <tool>-a（已归档且无本地槽位的停用历史号迁至 <tool>-legacy）。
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

var allMigrationTools = []string{acctlog.ToolClaude, acctlog.ToolCodex, acctlog.ToolAgy}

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
			for _, t := range allMigrationTools {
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

// maybeMigrateBareSlots 在打开库后轻量按需探测是否存在裸名残留，仅在检出残留时加锁迁移。
func maybeMigrateBareSlots(db *DB, args *Args) ([]string, error) {
	cfg, err := loadConfig(args)
	if err != nil {
		return nil, err
	}
	home := migrationHome(args)
	pending, err := hasPendingBareSlots(db, args, home, cfg)
	if err != nil || !pending {
		return nil, err
	}
	rep, err := MigrateBareSlots(db, args, false)
	if err != nil {
		return nil, err
	}
	return rep.Warnings, nil
}

// hasPendingBareSlots 纯只读探测是否存在任一工具的裸名槽位、数据库行、读数文件、归属日志或归档配置。
func hasPendingBareSlots(db *DB, args *Args, home string, cfg *config) (bool, error) {
	for _, tool := range allMigrationTools {
		bare := tool
		bareSrc := sourceKey(tool, bare)
		if _, archived := cfg.Archived[bareSrc]; archived {
			return true, nil
		}
		layout := layoutForTool(args, home, tool)
		if toolHasSlot(layout, bare) || hasBareReadingFiles(args.DataDir, tool, bare) {
			return true, nil
		}
		if hasBareAcctLogs(args.DataDir, tool, bare) {
			return true, nil
		}
		hasDB, err := dbHasSource(db, tool, bareSrc)
		if err != nil {
			return false, err
		}
		if hasDB {
			return true, nil
		}
	}
	return false, nil
}

// runMigrateSlots 执行显式子命令 `zeta-helper usage migrate-slots`。
func runMigrateSlots(args *Args) (*MigrateReport, error) {
	if _, err := loadConfig(args); err != nil {
		return nil, err
	}
	db, err := openDB(args.DataDir)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return MigrateBareSlots(db, args, true)
}

// MigrateBareSlots 幂等迁移 claude / codex / agy 存量裸名槽位、读数日志、归属日志、config.json 与 usage.db。
func MigrateBareSlots(db *DB, args *Args, _ bool) (*MigrateReport, error) {
	cfg, err := loadConfig(args)
	if err != nil {
		return nil, err
	}
	unlock, err := lockUsageDir(args.DataDir)
	if err != nil {
		return nil, err
	}
	defer unlock()

	home := migrationHome(args)
	rep := &MigrateReport{Results: []ToolMigrateResult{}, Warnings: []string{}}
	cfgChanged := false

	for _, tool := range allMigrationTools {
		res, cfgHit, conflict, err := migrateOneTool(db, args, home, cfg, tool)
		if err != nil {
			return nil, err
		}
		if cfgHit {
			cfgChanged = true
		}
		if conflict {
			rep.Warnings = append(rep.Warnings, res.Detail)
		}
		rep.Results = append(rep.Results, res)
	}
	if cfgChanged {
		if err := saveConfigFile(args.ConfigPath, cfg); err != nil {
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

// migrationHome 在 DataDir 位于当前用户 HOME 下、或显式经 AGENT_USAGE_DATA_DIR 外置配置时返回 home；
// 使用独立临时 --data-dir 隔离测试时返回空串，避免误触真实家目录。
func migrationHome(args *Args) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	cleanHome := resolvedPath(home)
	cleanData := resolvedPath(args.DataDir)
	if cleanData == resolvedPath(filepath.Join(home, ".local/share/agent-usage")) ||
		strings.HasPrefix(cleanData, cleanHome+string(filepath.Separator)) {
		return filepath.Clean(home)
	}
	if envDir := strings.TrimSpace(os.Getenv("AGENT_USAGE_DATA_DIR")); envDir != "" &&
		cleanData == resolvedPath(envDir) {
		return filepath.Clean(home)
	}
	return ""
}

func resolvedPath(p string) string {
	clean := filepath.Clean(p)
	if real, err := filepath.EvalSymlinks(clean); err == nil {
		return real
	}
	return clean
}

type slotLayout struct {
	stateDir string
	home     string
	slotsDir string
	ext      string
	isClaude bool
}

func layoutForTool(args *Args, home, tool string) slotLayout {
	switch tool {
	case acctlog.ToolClaude:
		if home == "" {
			if userHome, err := os.UserHomeDir(); err == nil && userHome != "" &&
				resolvedPath(args.SwitchStateDir) == resolvedPath(filepath.Join(userHome, ".local/state/claude-switch")) {
				return slotLayout{}
			}
		}
		return slotLayout{stateDir: args.SwitchStateDir, home: home, isClaude: true}
	case acctlog.ToolCodex:
		if home == "" {
			return slotLayout{}
		}
		return slotLayout{stateDir: filepath.Join(home, codex.StateRelDir), home: home, slotsDir: "auths", ext: ".json"}
	case acctlog.ToolAgy:
		if home == "" {
			return slotLayout{}
		}
		return slotLayout{stateDir: filepath.Join(home, agy.StateRelDir), home: home, slotsDir: "tokens", ext: ".token"}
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
	hasBareAcct := hasBareAcctLogs(args.DataDir, tool, bare)
	_, bareArchived := cfg.Archived[bareSrc]
	if !hasBareSlot && !hasBareDB && !hasBareLogs && !hasBareAcct && !bareArchived {
		return ToolMigrateResult{Tool: tool, From: bare, To: acctlog.FirstSlot(tool), Action: "noop"}, false, false, nil
	}

	// 已归档且无本地槽位的历史裸名，即使带 account_id 也迁入 <tool>-legacy，避免占用或归档首号 <tool>-a。
	target := acctlog.FirstSlot(tool)
	if bareArchived && !hasBareSlot {
		target = acctlog.LegacyArchivedSlot(tool)
	}
	targetSrc := sourceKey(tool, target)

	if isConflict, detail, err := checkSlotConflict(db, args, layout, tool, bare, target, bareDBIDs); err != nil {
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

func checkSlotConflict(db *DB, args *Args, layout slotLayout, tool, bare, target string, bareDBIDs []string) (bool, string, error) {
	targetSrc := sourceKey(tool, target)
	hasTargetSlot := toolHasSlot(layout, target)
	hasTargetDB, targetDBIDs, err := dbSourceInfo(db, tool, targetSrc)
	if err != nil {
		return false, "", err
	}
	hasTargetLogs := hasBareReadingFiles(args.DataDir, tool, target)
	if !hasTargetSlot && !hasTargetDB && !hasTargetLogs {
		return false, "", nil
	}
	bareIDs := collectAccountIDs(bareDBIDs, slotAccountIDs(layout, tool, bare), readingAccountIDs(args.DataDir, tool, bare))
	targetIDs := collectAccountIDs(targetDBIDs, slotAccountIDs(layout, tool, target), readingAccountIDs(args.DataDir, tool, target))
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

func collectAccountIDs(groups ...[]string) []string {
	set := map[string]bool{}
	for _, grp := range groups {
		for _, id := range grp {
			if id = strings.TrimSpace(id); id != "" {
				set[id] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func readingAccountIDs(dataDir, tool, name string) []string {
	data, err := os.ReadFile(reading.LogPathFor(dataDir, tool, name))
	if err != nil || len(data) == 0 {
		return nil
	}
	var out []string
	for _, rawLine := range bytes.Split(data, []byte{'\n'}) {
		trimmed := bytes.TrimSpace(rawLine)
		if len(trimmed) == 0 {
			continue
		}
		var row struct {
			AccountID string `json:"account_id"`
		}
		if json.Unmarshal(trimmed, &row) == nil {
			if id := strings.TrimSpace(row.AccountID); id != "" {
				out = append(out, id)
			}
		}
	}
	return out
}

func toolHasSlot(layout slotLayout, name string) bool {
	if layout.stateDir == "" {
		return false
	}
	if layout.isClaude {
		return claudeHasSlot(layout.stateDir, name)
	}
	if _, err := os.Stat(filepath.Join(layout.stateDir, layout.slotsDir, name+layout.ext)); err == nil {
		return true
	}
	return stateJSONMentionsAccount(filepath.Join(layout.stateDir, "state.json"), name)
}

func claudeHasSlot(stateDir, name string) bool {
	if _, err := os.Stat(filepath.Join(stateDir, name+".json")); err == nil {
		return true
	}
	if data, err := os.ReadFile(filepath.Join(stateDir, "current")); err == nil && strings.TrimSpace(string(data)) == name {
		return true
	}
	var accts map[string]string
	return readJSONFile(filepath.Join(stateDir, "accounts.json"), &accts) == nil && accts[name] != ""
}

func stateJSONMentionsAccount(path, name string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var m map[string]any
	if json.Unmarshal(data, &m) != nil || m == nil {
		return false
	}
	for _, field := range []string{"current", "prevAccount", "pendingLogin"} {
		if m[field] == name {
			return true
		}
	}
	if accts, ok := m["accounts"].(map[string]any); ok {
		_, exists := accts[name]
		return exists
	}
	return false
}

func slotAccountIDs(layout slotLayout, tool, name string) []string {
	if layout.stateDir == "" {
		return nil
	}
	if layout.isClaude {
		return claudeSlotAccountIDs(layout, name)
	}
	data, err := os.ReadFile(filepath.Join(layout.stateDir, layout.slotsDir, name+layout.ext))
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if tool == acctlog.ToolCodex {
		st := codex.ParseAuthStatus(data)
		if !st.LoggedIn {
			return nil
		}
		return []string{slotstore.AccountKey(st.AccountID, "")}
	}
	var raw struct {
		IDTokenEmail string `json:"id_token_email"`
	}
	if json.Unmarshal(data, &raw) == nil && strings.TrimSpace(raw.IDTokenEmail) != "" {
		return []string{slotstore.AccountKey(strings.ToLower(strings.TrimSpace(raw.IDTokenEmail)), "")}
	}
	return nil
}

func claudeSlotAccountIDs(layout slotLayout, name string) []string {
	var ids []string
	var accts map[string]string
	if readJSONFile(filepath.Join(layout.stateDir, "accounts.json"), &accts) == nil && accts[name] != "" {
		ids = append(ids, accts[name])
	}
	if id := readClaudeSlotUUID(filepath.Join(layout.stateDir, name+".json")); id != "" {
		ids = append(ids, id)
	}
	if layout.home != "" {
		if cur, err := os.ReadFile(filepath.Join(layout.stateDir, "current")); err == nil && strings.TrimSpace(string(cur)) == name {
			if id := readClaudeConfigUUID(filepath.Join(layout.home, ".claude.json")); id != "" {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func readClaudeSlotUUID(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var slot struct {
		Config struct {
			OAuth *struct {
				UUID string `json:"accountUuid"`
			} `json:"oauthAccount"`
		} `json:"config"`
	}
	if json.Unmarshal(data, &slot) != nil || slot.Config.OAuth == nil {
		return ""
	}
	return strings.TrimSpace(slot.Config.OAuth.UUID)
}

func readClaudeConfigUUID(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var cfg struct {
		OAuth *struct {
			UUID string `json:"accountUuid"`
		} `json:"oauthAccount"`
	}
	if json.Unmarshal(data, &cfg) != nil || cfg.OAuth == nil {
		return ""
	}
	return strings.TrimSpace(cfg.OAuth.UUID)
}

func dbHasSource(db *DB, tool, src string) (bool, error) {
	evRow, err := db.QueryRow("SELECT 1 FROM events WHERE tool=? AND source=? LIMIT 1", tool, src)
	if err != nil || evRow != nil {
		return evRow != nil, err
	}
	rdRow, err := db.QueryRow("SELECT 1 FROM readings WHERE tool=? AND source=? LIMIT 1", tool, src)
	return rdRow != nil, err
}

func dbSourceInfo(db *DB, tool, src string) (exists bool, ids []string, err error) {
	exists, err = dbHasSource(db, tool, src)
	if err != nil || !exists {
		return exists, nil, err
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
	if err := renameOrRemoveOld(oldSlot, newSlot); err != nil {
		return err
	}
	return migrateSlotStateJSON(filepath.Join(layout.stateDir, "state.json"), bare, target)
}

func renameOrRemoveOld(oldPath, newPath string) error {
	if _, err := os.Stat(oldPath); err != nil {
		return nil
	}
	if _, dstErr := os.Stat(newPath); errors.Is(dstErr, fs.ErrNotExist) {
		return os.Rename(oldPath, newPath)
	} else if dstErr == nil {
		_ = os.Remove(oldPath)
	}
	return nil
}

func migrateSlotStateJSON(stPath, bare, target string) error {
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
	if err := renameOrRemoveOld(filepath.Join(stateDir, bare+".json"), filepath.Join(stateDir, target+".json")); err != nil {
		return err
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

func hasBareReadingFiles(dataDir, tool, name string) bool {
	if _, err := os.Stat(reading.LogPathFor(dataDir, tool, name)); err == nil {
		return true
	}
	prefix := fmt.Sprintf("rate-limits.%s.%s.", tool, name)
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		fn := e.Name()
		if strings.HasPrefix(fn, prefix) && strings.HasSuffix(fn, ".state") {
			return true
		}
		if tool == acctlog.ToolClaude && name == acctlog.ToolClaude && fn == "rate-limits.state" {
			return true
		}
	}
	return false
}

func hasBareAcctLogs(dataDir, tool, bare string) bool {
	return jsonlHasBareAccount(acctlog.SessionLogPath(dataDir), tool, bare, true) ||
		jsonlHasBareAccount(acctlog.SwitchLogPath(dataDir), tool, bare, false)
}

func jsonlHasBareAccount(path, tool, bare string, defaultClaude bool) bool {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return false
	}
	for _, rawLine := range bytes.Split(data, []byte{'\n'}) {
		trimmed := bytes.TrimSpace(rawLine)
		if len(trimmed) == 0 {
			continue
		}
		var obj map[string]any
		if json.Unmarshal(trimmed, &obj) != nil || obj == nil {
			continue
		}
		rowTool, _ := obj["tool"].(string)
		if rowTool == "" && defaultClaude {
			rowTool = acctlog.ToolClaude
		}
		if rowTool != tool {
			continue
		}
		if obj["target"] != true {
			if acct, _ := obj["account"].(string); acct == bare {
				return true
			}
		}
		if before, _ := obj["before"].(string); before == bare {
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
		newName := migratedStateName(e.Name(), tool, oldPrefix, newPrefix, target)
		if newName == "" {
			continue
		}
		if err := renameOrRemoveOld(filepath.Join(dataDir, e.Name()), filepath.Join(dataDir, newName)); err != nil {
			return err
		}
	}
	return nil
}

func migratedStateName(name, tool, oldPrefix, newPrefix, target string) string {
	if strings.HasPrefix(name, oldPrefix) && strings.HasSuffix(name, ".state") {
		return newPrefix + strings.TrimPrefix(name, oldPrefix)
	}
	if tool == acctlog.ToolClaude && name == "rate-limits.state" {
		return fmt.Sprintf("rate-limits.%s.state", target)
	}
	return ""
}

func moveOrAppendFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	dstData, dstErr := os.ReadFile(dst)
	if errors.Is(dstErr, fs.ErrNotExist) {
		return os.Rename(src, dst)
	}
	if dstErr != nil {
		return dstErr
	}
	if len(data) > 0 {
		var buf bytes.Buffer
		buf.Grow(len(dstData) + len(data) + 2)
		buf.Write(dstData)
		if len(dstData) > 0 && dstData[len(dstData)-1] != '\n' {
			buf.WriteByte('\n')
		}
		buf.Write(data)
		if data[len(data)-1] != '\n' {
			buf.WriteByte('\n')
		}
		if err := atomicfile.Write(dst, buf.Bytes(), 0o644); err != nil {
			return err
		}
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
		encoded, hit, err := rewriteAccountLine(trimmed, tool, bare, target, defaultClaude)
		if err != nil {
			return err
		}
		if hit {
			changed = true
		}
		out.Write(encoded)
		out.WriteByte('\n')
	}
	if !changed {
		return nil
	}
	return atomicfile.Write(path, out.Bytes(), 0o644)
}

func rewriteAccountLine(trimmed []byte, tool, bare, target string, defaultClaude bool) ([]byte, bool, error) {
	var obj map[string]any
	if json.Unmarshal(trimmed, &obj) != nil || obj == nil {
		return trimmed, false, nil
	}
	rowTool, _ := obj["tool"].(string)
	if rowTool == "" && defaultClaude {
		rowTool = acctlog.ToolClaude
	}
	if rowTool != tool {
		return trimmed, false, nil
	}
	lineChanged := false
	if obj["target"] != true {
		if acct, _ := obj["account"].(string); acct == bare {
			obj["account"] = target
			lineChanged = true
		}
	}
	if before, _ := obj["before"].(string); before == bare {
		obj["before"] = target
		lineChanged = true
	}
	if !lineChanged {
		return trimmed, false, nil
	}
	enc, err := json.Marshal(obj)
	return enc, true, err
}

func migrateDBSource(db *DB, tool, bareSrc, targetAcct, targetSrc string) (eventsMoved, readingsMoved int64, err error) {
	err = db.Tx(func() error {
		evRes, err := db.Exec("UPDATE events SET source=?, account=? WHERE tool=? AND source=?", targetSrc, targetAcct, tool, bareSrc)
		if err != nil {
			return err
		}
		eventsMoved, _ = evRes.RowsAffected()

		// 严格按 readings 5 列唯一键 (source, limit_id, ts, used_percent, resets_at) 去重，避免误删不同 resets_at 行。
		if _, err := db.Exec(`DELETE FROM readings WHERE tool=? AND source=? AND EXISTS (
			SELECT 1 FROM readings r2
			WHERE r2.source=? AND r2.limit_id=readings.limit_id AND r2.ts=readings.ts
			  AND r2.used_percent=readings.used_percent AND r2.resets_at=readings.resets_at
		)`, tool, bareSrc, targetSrc); err != nil {
			return err
		}
		rdRes, err := db.Exec("UPDATE readings SET source=?, account=? WHERE tool=? AND source=?", targetSrc, targetAcct, tool, bareSrc)
		if err != nil {
			return err
		}
		readingsMoved, _ = rdRes.RowsAffected()

		// 归零 @rate-limits 偏移量（删除新旧 source 的文件状态行），下次同步从 0 重扫合并后的日志以防漏读。
		if _, err := db.Exec("DELETE FROM files WHERE name='@rate-limits' AND source IN (?, ?)", bareSrc, targetSrc); err != nil {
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
