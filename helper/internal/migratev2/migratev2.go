// Package migratev2 实现 Host 侧旧配置到 schema v2 的一次性事务迁移。
//
// 本包严格隔离全部 v1 "claude" 兼容字面量，不依赖 conv、agybridge、codexbridge 或 hub：
//   - commands.json：将裸键升级为显式携带 "harness" 的 v2 格式（旧 Claude 项显式标 "claude"，绝不静默改 "agy"）；
//   - context-windows.json：包装升级为 {"schema_version": 2, "windows": {...}}（裸模型键显式标 "claude:<model>"）；
//   - settings.json 与 idle-minutes：吸收旧 idle-minutes 至 settings.json、清理已退出的 "claude" 默认引擎，并仅在提交后删除 idle-minutes；
//   - session-accounts.jsonl 与 rate-limits.jsonl：将空 tool 行回填为显式 "claude"，保留全部历史行且不触碰 ~/.claude。
//
// 事务与恢复语义：
//   - 经 helper/filelock 独占锁串行执行；
//   - 所有目标文件在落盘前全量校验（损坏 JSON、截断、null、高版本、非法类型一律 fail-closed，零改写原文件）；
//   - 写入不可变 .pre-v2.bak 备份 → 写入 .v2.staged 暂存文件 → 经 helper/atomicfile 原子替换目标 → 清理旧遗留 → 写入提交日志 .migrate-v2.done；
//   - 崩溃重启不回滚窗口期新写入，重复执行完全幂等（零写入、inode 与 mtime 不变）。
package migratev2

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/filelock"
)

const (
	// SchemaVersion 是 Host 侧迁移目标版本。
	SchemaVersion = 2
	// LegacyToolClaude 是严格隔离在本迁移包内的 v1 历史工具名。
	LegacyToolClaude = "claude"

	// BackupSuffix 是不可变备份文件后缀。
	BackupSuffix = ".pre-v2.bak"
	// StagedSuffix 是提交前暂存文件后缀。
	StagedSuffix = ".v2.staged"
	// DoneMarkerFile 是事务提交日志/完成标记文件名。
	DoneMarkerFile = ".migrate-v2.done"
	// LockFileName 是迁移独占锁文件名。
	LockFileName = ".migrate-v2.lock"

	maxIdleMinutes = 1440
)

// Options 配置 Host 侧各类文件所在目录；留空的目录默认回落到 MigrateHost 的 dir 参数。
type Options struct {
	ConfigDir string // settings.json、idle-minutes、context-windows.json
	CacheDir  string // commands.json
	DataDir   string // session-accounts.jsonl、rate-limits.jsonl
}

// CommandEntryV2 是 commands.json v2 中的单条工作区命令缓存记录。
type CommandEntryV2 struct {
	Harness  string          `json:"harness"`
	Cwd      string          `json:"cwd"`
	Commands json.RawMessage `json:"commands"`
	Seq      int64           `json:"seq"`
	Archived bool            `json:"archived,omitempty"`
}

// CommandsV2 是 commands.json 的 schema v2 结构。
type CommandsV2 struct {
	SchemaVersion   int                       `json:"schema_version"`
	Entries         map[string]CommandEntryV2 `json:"entries"`
	ArchivedEntries map[string]CommandEntryV2 `json:"archived_entries,omitempty"`
}

// ContextWindowsV2 是 context-windows.json 的 schema v2 结构。
type ContextWindowsV2 struct {
	SchemaVersion int              `json:"schema_version"`
	Windows       map[string]int64 `json:"windows"`
}

type doneMarker struct {
	SchemaVersion int      `json:"schema_version"`
	Files         []string `json:"files"`
}

type crashStage int

const (
	crashNone crashStage = iota
	crashAfterBackup
	crashAfterStage
	crashAfterTargetRename
	crashBeforeCommitLog
)

// testCrashHook 仅供包内单测注入 4 点崩溃，生产路径恒为 nil。
var testCrashHook func(stage crashStage) error

func maybeCrash(stage crashStage) error {
	if testCrashHook != nil {
		return testCrashHook(stage)
	}
	return nil
}

type resolvedDirs struct {
	stateDir  string
	configDir string
	cacheDir  string
	dataDir   string
}

func resolveDirs(dir string, opts []Options) (resolvedDirs, error) {
	if strings.TrimSpace(dir) == "" {
		return resolvedDirs{}, os.ErrInvalid
	}
	clean := filepath.Clean(dir)
	d := resolvedDirs{
		stateDir:  clean,
		configDir: clean,
		cacheDir:  clean,
		dataDir:   clean,
	}
	if len(opts) > 0 {
		o := opts[0]
		if strings.TrimSpace(o.ConfigDir) != "" {
			d.configDir = filepath.Clean(o.ConfigDir)
		}
		if strings.TrimSpace(o.CacheDir) != "" {
			d.cacheDir = filepath.Clean(o.CacheDir)
		}
		if strings.TrimSpace(o.DataDir) != "" {
			d.dataDir = filepath.Clean(o.DataDir)
		}
	}
	return d, nil
}

type filePlan struct {
	name         string
	path         string
	existed      bool
	origBytes    []byte
	newBytes     []byte
	mode         os.FileMode
	needsUpgrade bool
}

type migrationPlan struct {
	files            []filePlan
	legacyIdlePath   string
	legacyIdleBytes  []byte
	legacyIdleExists bool
	removeLegacyIdle bool
	hasStagedFiles   bool
}

// MigrateHost 以事务方式将 Host 侧旧配置升级至 schema v2。
// 已提交完成的目录走只读快检（零写入、零改写文件 inode 与 mtime）；
// 任何损坏输入、高版本文件或不可写目录均 fail-closed 报错并保持原文件字节不变。
func MigrateHost(dir string, opts ...Options) error {
	dirs, err := resolveDirs(dir, opts)
	if err != nil {
		return err
	}

	donePath := filepath.Join(dirs.stateDir, DoneMarkerFile)
	if done, err := checkDoneFast(donePath, dirs); err != nil {
		return err
	} else if done {
		return nil
	}

	unlock, err := filelock.LockFile(filepath.Join(dirs.stateDir, LockFileName))
	if err != nil {
		return err
	}
	defer unlock()

	if done, err := checkDoneFast(donePath, dirs); err != nil {
		return err
	} else if done {
		return nil
	}

	plan, err := buildPlan(dirs)
	if err != nil {
		return err
	}

	// 1. 写入不可变 .pre-v2.bak 备份（已存在则保持不动，绝不覆盖首次备份）。
	if err := writeBackups(plan); err != nil {
		return err
	}
	if err := maybeCrash(crashAfterBackup); err != nil {
		return err
	}

	// 2. 写入暂存文件 .v2.staged（落盘同步）。
	if err := writeStaged(plan); err != nil {
		return err
	}
	if err := maybeCrash(crashAfterStage); err != nil {
		return err
	}

	// 3. 原子替换各目标文件。
	if err := commitTargets(plan); err != nil {
		return err
	}
	if err := maybeCrash(crashAfterTargetRename); err != nil {
		return err
	}

	// 4. 提交后清理暂存文件与旧遗留 idle-minutes。
	if err := postCommitCleanup(plan); err != nil {
		return err
	}
	if err := maybeCrash(crashBeforeCommitLog); err != nil {
		return err
	}

	// 5. 原子写入提交日志/完成标记。
	return writeDoneMarker(donePath, plan)
}

type migrationTarget struct {
	name                 string
	path                 string
	isJSON               bool
	requireSchemaVersion bool
}

func migrationTargets(dirs resolvedDirs) []migrationTarget {
	return []migrationTarget{
		{name: "commands.json", path: filepath.Join(dirs.cacheDir, "commands.json"), isJSON: true, requireSchemaVersion: true},
		{name: "context-windows.json", path: filepath.Join(dirs.configDir, "context-windows.json"), isJSON: true, requireSchemaVersion: true},
		{name: "settings.json", path: filepath.Join(dirs.configDir, "settings.json"), isJSON: true, requireSchemaVersion: false},
		{name: "session-accounts.jsonl", path: filepath.Join(dirs.dataDir, "session-accounts.jsonl"), isJSON: false},
		{name: "rate-limits.jsonl", path: filepath.Join(dirs.dataDir, "rate-limits.jsonl"), isJSON: false},
	}
}

func checkDoneFast(donePath string, dirs resolvedDirs) (bool, error) {
	doneInfo, err := os.Lstat(donePath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("检查迁移标记 %s 失败: %w", donePath, err)
	}
	if !doneInfo.Mode().IsRegular() {
		return false, fmt.Errorf("迁移标记 %s 不是普通文件", donePath)
	}
	raw, err := os.ReadFile(donePath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("读取迁移标记 %s 失败: %w", donePath, err)
	}
	obj, err := parseStrictJSONObject(raw, donePath)
	if err != nil {
		return false, err
	}
	ver, hasVer, err := parseSchemaVersionField(obj, donePath)
	if err != nil {
		return false, err
	}
	if !hasVer || ver < SchemaVersion {
		return false, fmt.Errorf("迁移标记 %s 缺少有效 schema_version", donePath)
	}
	if ver > SchemaVersion {
		return false, fmt.Errorf("迁移标记 %s schema_version=%d 高于当前支持版本 %d，拒绝打开", donePath, ver, SchemaVersion)
	}
	// 轻量只读稳态快检：仅校验 .migrate-v2.done 与目标文件 lstat/头部版本，跳过 5 个 JSON/JSONL 的全量反序列化。
	doneFiles, err := parseDoneMarkerFiles(obj, donePath)
	if err != nil {
		return false, err
	}
	idlePath := filepath.Join(dirs.configDir, "idle-minutes")
	if _, err := os.Lstat(idlePath); err == nil {
		return false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}

	for _, t := range migrationTargets(dirs) {
		if _, err := os.Lstat(t.path + StagedSuffix); err == nil {
			return false, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		info, err := os.Lstat(t.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		if !info.Mode().IsRegular() {
			return false, fmt.Errorf("%s 不是普通文件", t.path)
		}
		// 若存在提交日志未登记的目标文件：仅对无 .v2.staged 且头部确认为合法 v2 的必带版本文件放行稳态快检。
		if !doneFiles[t.name] {
			if t.isJSON && t.requireSchemaVersion && info.Size() > 0 {
				ok, err := checkJSONHeaderFast(t.path, true)
				if err != nil {
					return false, err
				}
				if ok {
					continue
				}
			}
			return false, nil
		}
		if t.isJSON {
			if info.Size() == 0 {
				return false, nil
			}
			ok, err := checkJSONHeaderFast(t.path, t.requireSchemaVersion)
			if err != nil {
				return false, err
			}
			if !ok {
				return false, nil
			}
		}
	}
	return true, nil
}

func parseDoneMarkerFiles(obj map[string]any, label string) (map[string]bool, error) {
	files := make(map[string]bool)
	rawFiles, ok := obj["files"]
	if !ok || rawFiles == nil {
		return files, nil
	}
	list, ok := rawFiles.([]any)
	if !ok {
		return nil, fmt.Errorf("迁移标记 %s files 字段不是数组", label)
	}
	for i, item := range list {
		name, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("迁移标记 %s files[%d] 不是字符串", label, i)
		}
		files[name] = true
	}
	return files, nil
}

const headerFastReadBytes = 512

// checkJSONHeaderFast 读取 JSON 文件前 512 字节做轻量检查：
// 确认以 '{' 开头，且若头部含 "schema_version" 字段，高版本立即 fail-closed，非 v2、重复键或缺失必带版本时回退冷路径。
func checkJSONHeaderFast(path string, requireSchemaVersion bool) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()

	var buf [headerFastReadBytes]byte
	n, err := io.ReadFull(f, buf[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	head := bytes.TrimLeft(buf[:n], " \t\r\n")
	if len(head) == 0 || head[0] != '{' {
		return false, nil
	}
	ver, found, valid := scanHeaderSchemaVersionWithEOF(head, n == headerFastReadBytes)
	if !valid {
		return false, nil
	}
	if !found {
		return !requireSchemaVersion, nil
	}
	if ver > SchemaVersion {
		return false, fmt.Errorf("%s schema_version=%d 高于当前支持版本 %d，拒绝迁移", path, ver, SchemaVersion)
	}
	if ver != SchemaVersion {
		return false, nil
	}
	return true, nil
}

// scanHeaderSchemaVersionWithEOF 用有界顶层 json.Decoder 浅层扫描顶层对象的 "schema_version" 字段，
// 跳过嵌套对象/数组/字符串，遇截断、复杂嵌套超深、重复顶层 schema_version 或解析不确定时返回 valid=false 以回退冷路径。
func scanHeaderSchemaVersionWithEOF(head []byte, mayTruncate bool) (ver int, found bool, valid bool) {
	const maxSkipDepth = 32
	dec := json.NewDecoder(bytes.NewReader(head))
	dec.UseNumber()

	tok, err := dec.Token()
	if err != nil {
		return 0, false, false
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return 0, false, false
	}
	for {
		tok, err = dec.Token()
		if err != nil {
			if found && mayTruncate && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
				return ver, true, true
			}
			return 0, found, false
		}
		if d, ok := tok.(json.Delim); ok && d == '}' {
			return ver, found, true
		}
		key, ok := tok.(string)
		if !ok {
			return 0, found, false
		}
		if key != "schema_version" {
			okSkip, truncated := skipJSONValue(dec, maxSkipDepth)
			if !okSkip {
				if found && mayTruncate && truncated {
					return ver, true, true
				}
				return 0, found, false
			}
			continue
		}
		if found {
			// 缓冲内发现重复顶层 schema_version，回退冷路径 fail-closed。
			return 0, true, false
		}
		valTok, err := dec.Token()
		if err != nil {
			return 0, true, false
		}
		num, ok := valTok.(json.Number)
		if !ok {
			return 0, true, false
		}
		// 若数字紧贴缓冲末尾，可能被 512 字节截断，回退冷路径做完整解析。
		if int(dec.InputOffset()) >= len(head) {
			return 0, true, false
		}
		n, err := strconv.ParseInt(num.String(), 10, 32)
		if err != nil {
			return 0, true, false
		}
		ver = int(n)
		found = true
	}
}

func skipJSONValue(dec *json.Decoder, maxDepth int) (ok bool, truncated bool) {
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return false, true
			}
			return false, false
		}
		d, isDelim := tok.(json.Delim)
		if !isDelim {
			if depth == 0 {
				return true, false
			}
			continue
		}
		switch d {
		case '{', '[':
			depth++
			if depth > maxDepth {
				return false, false
			}
		case '}', ']':
			depth--
			if depth == 0 {
				return true, false
			}
			if depth < 0 {
				return false, false
			}
		}
	}
}

func buildPlan(dirs resolvedDirs) (*migrationPlan, error) {
	p := &migrationPlan{}
	for _, t := range migrationTargets(dirs) {
		var (
			fp  filePlan
			err error
		)
		switch t.name {
		case "commands.json":
			fp, err = planCommands(t.path)
		case "context-windows.json":
			fp, err = planContextWindows(t.path)
		case "settings.json":
			var (
				idlePath   string
				idleBytes  []byte
				idleExists bool
				removeIdle bool
			)
			fp, idlePath, idleBytes, idleExists, removeIdle, err = planSettingsAndIdle(
				t.path,
				filepath.Join(dirs.configDir, "idle-minutes"),
			)
			p.legacyIdlePath = idlePath
			p.legacyIdleBytes = idleBytes
			p.legacyIdleExists = idleExists
			p.removeLegacyIdle = removeIdle
		default:
			fp, err = planJSONLToolBackfill(t.name, t.path)
		}
		if err != nil {
			return nil, err
		}
		p.files = append(p.files, fp)
	}

	for _, f := range p.files {
		stagedPath := f.path + StagedSuffix
		info, err := os.Lstat(stagedPath)
		if err == nil {
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("%s 不是普通文件", stagedPath)
			}
			p.hasStagedFiles = true
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return p, nil
}

func readExistingFile(path string) (data []byte, mode os.FileMode, existed bool, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0o600, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, false, fmt.Errorf("%s 不是普通文件", path)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		return nil, 0, false, err
	}
	perm := info.Mode().Perm()
	if perm == 0 {
		perm = 0o600
	}
	return data, perm, true, nil
}

func planCommands(path string) (filePlan, error) {
	fp := filePlan{name: "commands.json", path: path, mode: 0o600}
	raw, mode, existed, err := readExistingFile(path)
	if err != nil || !existed {
		return fp, err
	}
	fp.existed, fp.origBytes, fp.mode = true, raw, mode

	obj, err := parseStrictJSONObject(raw, path)
	if err != nil {
		return fp, err
	}
	ver, hasVer, err := parseSchemaVersionField(obj, path)
	if err != nil {
		return fp, err
	}
	if hasVer {
		if ver > SchemaVersion {
			return fp, fmt.Errorf("%s schema_version=%d 高于当前支持版本 %d，拒绝迁移", path, ver, SchemaVersion)
		}
		if ver != SchemaVersion {
			return fp, fmt.Errorf("%s schema_version=%d 不受支持", path, ver)
		}
		if err := validateCommandsV2(obj, path); err != nil {
			return fp, err
		}
		return fp, nil
	}

	entries := make(map[string]CommandEntryV2, len(obj))
	archivedEntries := make(map[string]CommandEntryV2)
	keys := slices.Sorted(maps.Keys(obj))
	// 先处理裸键再处理显式 "<harness>\x00<cwd>" 键，确保同名共存时显式键确定性优先。
	for _, explicitPass := range []bool{false, true} {
		for _, k := range keys {
			isExplicit := strings.Contains(k, "\x00")
			if isExplicit != explicitPass {
				continue
			}
			v := obj[k]
			entryObj, ok := v.(map[string]any)
			if !ok || entryObj == nil {
				return fp, fmt.Errorf("%s 项 %q 不是有效 JSON 对象", path, k)
			}
			var rawEntry struct {
				Commands json.RawMessage `json:"commands"`
				Seq      int64           `json:"seq"`
			}
			encodedItem, err := json.Marshal(entryObj)
			if err != nil {
				return fp, fmt.Errorf("%s 项 %q 序列化失败: %w", path, k, err)
			}
			if err := json.Unmarshal(encodedItem, &rawEntry); err != nil {
				return fp, fmt.Errorf("%s 项 %q 结构非法: %w", path, k, err)
			}
			harness, cwd := splitLegacyCommandKey(k)
			if strings.EqualFold(harness, LegacyToolClaude) {
				harness = LegacyToolClaude
				v2Key := harness + "\x00" + cwd
				archivedEntries[v2Key] = CommandEntryV2{
					Harness:  harness,
					Cwd:      cwd,
					Commands: rawEntry.Commands,
					Seq:      rawEntry.Seq,
					Archived: true,
				}
				continue
			}
			v2Key := harness + "\x00" + cwd
			entries[v2Key] = CommandEntryV2{
				Harness:  harness,
				Cwd:      cwd,
				Commands: rawEntry.Commands,
				Seq:      rawEntry.Seq,
			}
		}
	}
	if len(archivedEntries) == 0 {
		archivedEntries = nil
	}
	out, err := marshalDeterministic(CommandsV2{
		SchemaVersion:   SchemaVersion,
		Entries:         entries,
		ArchivedEntries: archivedEntries,
	})
	if err != nil {
		return fp, err
	}
	fp.newBytes = out
	fp.needsUpgrade = true
	return fp, nil
}

func splitLegacyCommandKey(key string) (harness, cwd string) {
	if h, rest, ok := strings.Cut(key, "\x00"); ok {
		h = strings.TrimSpace(h)
		if h == "" {
			h = LegacyToolClaude
		}
		return h, rest
	}
	// v1 裸工作目录键隐式属于 Claude Code，迁移时显式标记为 "claude"，绝不静默改写为 "agy"。
	return LegacyToolClaude, key
}

func validateCommandsV2(obj map[string]any, path string) error {
	if err := validateCommandsBucket(obj, "entries", true, path); err != nil {
		return err
	}
	if err := validateCommandsBucket(obj, "archived_entries", false, path); err != nil {
		return err
	}
	return nil
}

func validateCommandsBucket(obj map[string]any, field string, required bool, path string) error {
	rawEntries, ok := obj[field]
	if !ok || rawEntries == nil {
		if required {
			return fmt.Errorf("%s v2 缺少 %s 对象", path, field)
		}
		return nil
	}
	entries, ok := rawEntries.(map[string]any)
	if !ok {
		return fmt.Errorf("%s v2 %s 不是 JSON 对象", path, field)
	}
	for k, v := range entries {
		prefix, _, hasSep := strings.Cut(k, "\x00")
		if !hasSep || strings.TrimSpace(prefix) == "" {
			return fmt.Errorf("%s v2 %s[%q] 缺少 harness 前缀分隔符", path, field, k)
		}
		m, ok := v.(map[string]any)
		if !ok || m == nil {
			return fmt.Errorf("%s v2 %s[%q] 不是对象", path, field, k)
		}
		rawH, _ := m["harness"].(string)
		h := strings.TrimSpace(rawH)
		if h == "" {
			return fmt.Errorf("%s v2 %s[%q] 缺少 harness", path, field, k)
		}
		if h != prefix {
			return fmt.Errorf("%s v2 %s[%q] harness %q 与键前缀 %q 不一致", path, field, k, h, prefix)
		}
	}
	return nil
}

func planContextWindows(path string) (filePlan, error) {
	fp := filePlan{name: "context-windows.json", path: path, mode: 0o600}
	raw, mode, existed, err := readExistingFile(path)
	if err != nil || !existed {
		return fp, err
	}
	fp.existed, fp.origBytes, fp.mode = true, raw, mode

	obj, err := parseStrictJSONObject(raw, path)
	if err != nil {
		return fp, err
	}
	ver, hasVer, err := parseSchemaVersionField(obj, path)
	if err != nil {
		return fp, err
	}
	if hasVer {
		if ver > SchemaVersion {
			return fp, fmt.Errorf("%s schema_version=%d 高于当前支持版本 %d，拒绝迁移", path, ver, SchemaVersion)
		}
		if ver != SchemaVersion {
			return fp, fmt.Errorf("%s schema_version=%d 不受支持", path, ver)
		}
		rawWins, ok := obj["windows"]
		if !ok || rawWins == nil {
			return fp, fmt.Errorf("%s v2 缺少 windows 对象", path)
		}
		winMap, ok := rawWins.(map[string]any)
		if !ok {
			return fp, fmt.Errorf("%s v2 windows 不是对象", path)
		}
		for k, v := range winMap {
			n, err := strictInt64(v)
			if err != nil {
				return fp, fmt.Errorf("%s v2 windows[%q]: %w", path, k, err)
			}
			if n < 0 {
				return fp, fmt.Errorf("%s v2 windows[%q] 不能为负: %d", path, k, n)
			}
		}
		return fp, nil
	}

	windows := make(map[string]int64, len(obj))
	keys := slices.Sorted(maps.Keys(obj))
	// 先处理裸键再处理显式 "<harness>:<model>" 键，确保同名共存时显式键确定性优先。
	for _, explicitPass := range []bool{false, true} {
		for _, k := range keys {
			isExplicit := strings.Contains(k, ":")
			if isExplicit != explicitPass {
				continue
			}
			v := obj[k]
			n, err := strictInt64(v)
			if err != nil {
				return fp, fmt.Errorf("%s 模型 %q 窗口值非法: %w", path, k, err)
			}
			if n < 0 {
				return fp, fmt.Errorf("%s 模型 %q 窗口值不能为负: %d", path, k, n)
			}
			targetKey := k
			if !isExplicit && k != "" {
				// v1 裸模型键隐式属于 Claude Code，显式加 "claude:" 前缀，绝不静默改 "agy"。
				targetKey = LegacyToolClaude + ":" + k
			}
			windows[targetKey] = n
		}
	}
	out, err := marshalDeterministic(ContextWindowsV2{
		SchemaVersion: SchemaVersion,
		Windows:       windows,
	})
	if err != nil {
		return fp, err
	}
	fp.newBytes = out
	fp.needsUpgrade = true
	return fp, nil
}

func planSettingsAndIdle(settingsPath, idlePath string) (
	fp filePlan,
	legacyIdlePath string,
	legacyIdleBytes []byte,
	legacyIdleExists bool,
	removeLegacyIdle bool,
	err error,
) {
	fp = filePlan{name: "settings.json", path: settingsPath, mode: 0o600}
	legacyIdlePath = idlePath

	var legacyIdleVal *int
	idleRaw, _, idleExisted, err := readExistingFile(idlePath)
	if err != nil {
		return fp, "", nil, false, false, err
	}
	if idleExisted {
		legacyIdleExists = true
		legacyIdleBytes = idleRaw
		n, parseErr := strconv.Atoi(strings.TrimSpace(string(idleRaw)))
		if parseErr != nil || n < 0 || n > maxIdleMinutes {
			return fp, "", nil, false, false, fmt.Errorf("%s 不是合法的闲置分钟整数: %q", idlePath, strings.TrimSpace(string(idleRaw)))
		}
		legacyIdleVal = &n
	}

	raw, mode, existed, err := readExistingFile(settingsPath)
	if err != nil {
		return fp, "", nil, false, false, err
	}
	if !existed {
		if !idleExisted {
			return fp, legacyIdlePath, nil, false, false, nil
		}
		obj := map[string]any{
			"schema_version": SchemaVersion,
			"idle_minutes":   *legacyIdleVal,
		}
		out, err := marshalDeterministic(obj)
		if err != nil {
			return fp, "", nil, false, false, err
		}
		fp.newBytes = out
		fp.needsUpgrade = true
		return fp, legacyIdlePath, legacyIdleBytes, true, true, nil
	}

	fp.existed, fp.origBytes, fp.mode = true, raw, mode
	obj, err := parseStrictJSONObject(raw, settingsPath)
	if err != nil {
		return fp, "", nil, false, false, err
	}
	ver, hasVer, err := parseSchemaVersionField(obj, settingsPath)
	if err != nil {
		return fp, "", nil, false, false, err
	}
	if hasVer {
		if ver > SchemaVersion {
			return fp, "", nil, false, false, fmt.Errorf("%s schema_version=%d 高于当前支持版本 %d，拒绝迁移", settingsPath, ver, SchemaVersion)
		}
		if ver != SchemaVersion {
			return fp, "", nil, false, false, fmt.Errorf("%s schema_version=%d 不受支持", settingsPath, ver)
		}
		// settings.json 已提交为 v2（例如崩溃发生在目标替换后、清理 idle-minutes 前）：
		// 绝不回滚或覆盖窗口期新写入，只清理遗留 idle-minutes。
		return fp, legacyIdlePath, legacyIdleBytes, legacyIdleExists, legacyIdleExists, nil
	}

	if rawHarness, ok := obj["default_harness"]; ok && rawHarness != nil {
		h, ok := rawHarness.(string)
		if !ok {
			return fp, "", nil, false, false, fmt.Errorf("%s default_harness 不是字符串", settingsPath)
		}
		trimmed := strings.TrimSpace(h)
		if trimmed == "" || strings.EqualFold(trimmed, LegacyToolClaude) {
			// 清理已移除的 Claude 默认引擎，由运行时按已安装工具重新识别，绝不静默改写为 "agy"。
			delete(obj, "default_harness")
		}
	}
	if legacyIdleVal != nil {
		if _, hasIdle := obj["idle_minutes"]; !hasIdle {
			obj["idle_minutes"] = *legacyIdleVal
		}
	}
	obj["schema_version"] = SchemaVersion

	out, err := marshalDeterministic(obj)
	if err != nil {
		return fp, "", nil, false, false, err
	}
	fp.newBytes = out
	fp.needsUpgrade = true
	return fp, legacyIdlePath, legacyIdleBytes, legacyIdleExists, legacyIdleExists, nil
}

func planJSONLToolBackfill(name, path string) (filePlan, error) {
	fp := filePlan{name: name, path: path, mode: 0o600}
	raw, mode, existed, err := readExistingFile(path)
	if err != nil || !existed {
		return fp, err
	}
	fp.existed, fp.origBytes, fp.mode = true, raw, mode

	var buf bytes.Buffer
	changed := false
	lines := bytes.Split(raw, []byte{'\n'})
	for idx, rawLine := range lines {
		trimmed := bytes.TrimSpace(rawLine)
		if len(trimmed) == 0 {
			continue
		}
		obj, err := parseStrictJSONObject(trimmed, fmt.Sprintf("%s:%d", path, idx+1))
		if err != nil {
			return fp, err
		}
		rawTool, hasTool := obj["tool"]
		needFill := false
		if !hasTool || rawTool == nil {
			needFill = true
		} else {
			s, ok := rawTool.(string)
			if !ok {
				return fp, fmt.Errorf("%s:%d tool 字段不是字符串", path, idx+1)
			}
			if strings.TrimSpace(s) == "" {
				needFill = true
			}
		}
		if needFill {
			obj["tool"] = LegacyToolClaude
			encoded, err := marshalCompactDeterministic(obj)
			if err != nil {
				return fp, err
			}
			buf.Write(encoded)
			buf.WriteByte('\n')
			changed = true
		} else {
			buf.Write(trimmed)
			buf.WriteByte('\n')
		}
	}
	if changed {
		fp.newBytes = buf.Bytes()
		fp.needsUpgrade = true
	}
	return fp, nil
}

func writeBackups(plan *migrationPlan) error {
	for _, f := range plan.files {
		if !f.needsUpgrade || !f.existed {
			continue
		}
		if err := writeImmutableBackup(f.path+BackupSuffix, f.origBytes, f.mode); err != nil {
			return err
		}
	}
	if plan.removeLegacyIdle && plan.legacyIdleExists {
		if err := writeImmutableBackup(plan.legacyIdlePath+BackupSuffix, plan.legacyIdleBytes, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// writeImmutableBackup 仅在 backupPath 尚不存在时原子写入原始备份，已存在时绝不覆盖；遇到符号链接或非普通文件一律拒写。
func writeImmutableBackup(backupPath string, data []byte, mode os.FileMode) error {
	info, err := os.Lstat(backupPath)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s 不是普通文件", backupPath)
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return atomicfile.Write(backupPath, data, mode)
}

func writeStaged(plan *migrationPlan) error {
	for _, f := range plan.files {
		if !f.needsUpgrade {
			continue
		}
		if err := atomicfile.Write(f.path+StagedSuffix, f.newBytes, f.mode); err != nil {
			return err
		}
	}
	return nil
}

func commitTargets(plan *migrationPlan) error {
	dirs := make(map[string]struct{})
	for _, f := range plan.files {
		if !f.needsUpgrade {
			continue
		}
		// 直接将已 fsync 落盘的 .v2.staged 原子 rename 到目标路径，避免双倍临时文件写入与 fsync。
		if err := atomicfile.Rename(f.path+StagedSuffix, f.path); err != nil {
			return err
		}
		dirs[filepath.Dir(f.path)] = struct{}{}
	}
	for dir := range dirs {
		if err := atomicfile.SyncDir(dir); err != nil {
			return err
		}
	}
	return nil
}

func postCommitCleanup(plan *migrationPlan) error {
	for _, f := range plan.files {
		staged := f.path + StagedSuffix
		if err := os.Remove(staged); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if plan.removeLegacyIdle {
		if err := os.Remove(plan.legacyIdlePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func writeDoneMarker(donePath string, plan *migrationPlan) error {
	var names []string
	for _, f := range plan.files {
		if f.existed || f.needsUpgrade {
			names = append(names, f.name)
		}
	}
	slices.Sort(names)
	encoded, err := marshalDeterministic(doneMarker{
		SchemaVersion: SchemaVersion,
		Files:         names,
	})
	if err != nil {
		return err
	}
	return atomicfile.Write(donePath, encoded, 0o600)
}

func parseStrictJSONObject(raw []byte, label string) (map[string]any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("%s 内容为空，不是合法 JSON 对象", label)
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%s JSON 解析失败: %w", label, err)
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("%s 顶层必须是 JSON 对象（不能为 null 或数组/标量）", label)
	}
	obj := make(map[string]any)
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%s JSON 解析失败: %w", label, err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, fmt.Errorf("%s JSON 键不是字符串", label)
		}
		if _, dup := obj[key]; dup {
			return nil, fmt.Errorf("%s JSON 顶层存在重复键 %q", label, key)
		}
		var val any
		if err := dec.Decode(&val); err != nil {
			return nil, fmt.Errorf("%s JSON 解析失败: %w", label, err)
		}
		obj[key] = val
	}
	endTok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%s JSON 解析失败: %w", label, err)
	}
	if d, ok := endTok.(json.Delim); !ok || d != '}' {
		return nil, fmt.Errorf("%s JSON 缺少结束符 '}'", label)
	}
	// 仅允许纯空白后到达 EOF；拒绝尾随垃圾字节、多余右括号或半截拼接对象。
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, fmt.Errorf("%s JSON 后存在多余内容", label)
		}
		return nil, fmt.Errorf("%s JSON 后存在非法尾随字节: %w", label, err)
	}
	return obj, nil
}

func parseSchemaVersionField(obj map[string]any, label string) (ver int, present bool, err error) {
	raw, ok := obj["schema_version"]
	if !ok {
		return 0, false, nil
	}
	n, err := strictInt64(raw)
	if err != nil {
		return 0, true, fmt.Errorf("%s schema_version 非法: %w", label, err)
	}
	if n < math.MinInt32 || n > math.MaxInt32 {
		return 0, true, fmt.Errorf("%s schema_version 超出 int32 范围: %d", label, n)
	}
	return int(n), true, nil
}

const (
	maxStrictNumberLen = 64
	maxStrictNumberExp = 30
)

func isDecimalNumberLiteral(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expDigits := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			expDigits++
		}
		if expDigits == 0 {
			return false
		}
	}
	return i == len(s)
}

func parseExactNumberInt64(s string) (int64, error) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, nil
	}
	// 防 DoS：先限制字面量长度、字符格式与指数范围，避免分数写法（如 "4/2"）或 1e99999999 触发 big.Rat 异常分配。
	if len(s) > maxStrictNumberLen || !isDecimalNumberLiteral(s) {
		return 0, fmt.Errorf("值 %q 不是整数", s)
	}
	if idx := strings.IndexAny(s, "eE"); idx >= 0 {
		exp, err := strconv.Atoi(s[idx+1:])
		if err != nil || exp > maxStrictNumberExp || exp < -maxStrictNumberExp {
			return 0, fmt.Errorf("值 %q 超出可解析指数范围", s)
		}
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || !r.IsInt() {
		return 0, fmt.Errorf("值 %q 不是整数", s)
	}
	if !r.Num().IsInt64() {
		return 0, fmt.Errorf("值 %q 超出 int64 范围", s)
	}
	return r.Num().Int64(), nil
}

// floatToInt64 仅用于调用方直接传入 Go float64 的情形（超过 2^53 的精确整数须经 json.Number 承载）。
func floatToInt64(f float64) (int64, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
		return 0, fmt.Errorf("值 %v 不是整数", f)
	}
	if f < -0x1p63 || f >= 0x1p63 {
		return 0, fmt.Errorf("值 %v 超出 int64 范围", f)
	}
	return int64(f), nil
}

func strictInt64(v any) (int64, error) {
	switch x := v.(type) {
	case json.Number:
		return parseExactNumberInt64(x.String())
	case float64:
		return floatToInt64(x)
	case int64:
		return x, nil
	case int:
		return int64(x), nil
	default:
		return 0, fmt.Errorf("期望整数，实际为 %T", v)
	}
}

func marshalDeterministic(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func marshalCompactDeterministic(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}
