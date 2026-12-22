package harnesscfg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
)

// Plugin 是插件列表接口返回的一条插件摘要。
type Plugin struct {
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	Source      string `json:"source,omitempty"`
	Updatable   bool   `json:"updatable"`
}

type agyPluginMeta struct {
	Plugin
	Path string `json:"path,omitempty"`
}

const (
	agyPluginRemoteCheckTimeout = 30 * time.Second
	agyPluginRestoreTimeout     = 15 * time.Second
)

var (
	runAgyPluginCmd      = defaultRunAgyPluginCmd
	checkAgyPluginRemote = defaultCheckAgyPluginRemote
)

// runPluginShellCmd 经登录 shell 执行各工具的 plugin 子命令，捕获 stdout 并在失败时优先返回 stderr/stdout 原文。
func runPluginShellCmd(ctx context.Context, home, script string, args, extraEnv, envNames []string) ([]byte, error) {
	cmd := loginShellCommand(ctx, home, script, args, extraEnv, envNames)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return nil, rawError(msg)
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

func defaultRunAgyPluginCmd(ctx context.Context, home string, args ...string) ([]byte, error) {
	const script = harnessdef.ShellPath + `exec ` + harnessdef.AgyBin + ` plugin "$@"`
	extraEnv := []string{"BROWSER=true"}
	if bin := strings.TrimSpace(os.Getenv("ZETA_AGY_BIN")); bin != "" {
		extraEnv = append(extraEnv, "ZETA_AGY_BIN="+bin)
	}
	return runPluginShellCmd(ctx, home, script, args, extraEnv, []string{"BROWSER", "ZETA_AGY_BIN"})
}

func defaultCheckAgyPluginRemote(ctx context.Context, home, remoteURL string) error {
	checkCtx, cancel := context.WithTimeout(ctx, agyPluginRemoteCheckTimeout)
	defer cancel()
	const script = harnessdef.ShellPath + `exec git ls-remote -- "$1" >/dev/null`
	_, err := runPluginShellCmd(checkCtx, home, script, []string{remoteURL}, []string{"GIT_TERMINAL_PROMPT=0"}, []string{"GIT_TERMINAL_PROMPT"})
	return err
}

func resolveAgyPluginDir(home, name, rawPath string) string {
	pluginDir := strings.TrimSpace(rawPath)
	if pluginDir == "" {
		if !fsutil.IsSafePathSegment(name) || hasControl(name) {
			return ""
		}
		return filepath.Join(agyConfigDir(home), "plugins", name)
	}
	if rest, ok := strings.CutPrefix(pluginDir, "~/"); ok {
		return resolve(home, rest)
	}
	if !filepath.IsAbs(pluginDir) {
		return resolve(home, pluginDir)
	}
	return pluginDir
}

func agyPluginRemote(home, name, rawPath string) (pluginDir, remoteURL string) {
	if !isValidPluginCLIArg(strings.TrimSpace(name)) {
		return "", ""
	}
	pluginDir = resolveAgyPluginDir(home, name, rawPath)
	return pluginDir, agyInstallSource(readGitOriginURL(pluginDir))
}

// agyInstallSource 把 Git 远端地址换成 agy plugin install 认的写法：它只收 https://github.com/… 和本机目录。
// GitHub 的 SSH 地址换成 https，其他地址返回空（没法更新）。
func agyInstallSource(remote string) string {
	const github = "https://github.com/"
	for _, prefix := range []string{github, "git@github.com:", "ssh://git@github.com/"} {
		if len(remote) > len(prefix) && strings.EqualFold(remote[:len(prefix)], prefix) {
			return github + remote[len(prefix):]
		}
	}
	if filepath.IsAbs(remote) {
		return remote
	}
	return ""
}

func (s *Store) agyListPlugins(ctx context.Context) ([]Plugin, error) {
	meta, err := s.agyListPluginsRaw(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Plugin, len(meta))
	for i, m := range meta {
		item := m.Plugin
		_, remoteURL := agyPluginRemote(s.Home(), item.Name, m.Path)
		item.Updatable = remoteURL != ""
		out[i] = item
	}
	return out, nil
}

func (s *Store) agyListPluginsRaw(ctx context.Context) ([]agyPluginMeta, error) {
	out, err := runAgyPluginCmd(ctx, s.Home(), "list", "--json")
	if err != nil {
		return nil, err
	}
	return decodePluginList[agyPluginMeta](out)
}

// isValidPluginCLIArg 拒绝前导 '-' 与控制字符，防止把插件名、市场名或远端地址作为选项注入插件 CLI。
func isValidPluginCLIArg(s string) bool {
	return s != "" && !strings.HasPrefix(s, "-") && !hasControl(s)
}

func (s *Store) agyPluginOp(ctx context.Context, verb, arg string) ([]Plugin, error) {
	if verb == "update" {
		return s.agyUpdatePlugin(ctx, arg)
	}
	if _, err := runAgyPluginCmd(ctx, s.Home(), verb, arg); err != nil {
		return nil, err
	}
	return s.agyListPlugins(ctx)
}

// agyUpdatePlugin 通过解析插件目录中的 Git origin 远端地址，预检远端可达性并备份原目录后，
// 直接重装以实现 Antigravity 插件更新（agy 会替换已装的那份；先卸载会丢掉安装清单里的来源）；
// 安装失败时自动回滚原目录并恢复原禁用状态。没有 agy 能装的远端地址（例如纯手工本地插件）时直接拒绝并返回本地化错误。
func (s *Store) agyUpdatePlugin(ctx context.Context, name string) ([]Plugin, error) {
	items, err := s.agyListPluginsRaw(ctx)
	if err != nil {
		return nil, err
	}
	explicitDisabled := agyparse.ExplicitlyDisabledPlugins(s.Home())
	pendingReview := s.agyDisabledPlugins()[name] && !explicitDisabled[name]
	var rawPath string
	var wasDisabled bool
	found := false
	for _, it := range items {
		if it.Name == name {
			found = true
			rawPath = it.Path
			// disabledForReview 待审查态由 agy 审查门禁管理，更新后不补跑 agy plugin disable 以免覆盖为显式禁用。
			wasDisabled = !it.Enabled && !pendingReview
			break
		}
	}
	if !found {
		wasDisabled = explicitDisabled[name]
	}
	pluginDir, remoteURL := agyPluginRemote(s.Home(), name, rawPath)
	if remoteURL == "" {
		return nil, locales.Err("cfgPluginNoRemote", "name", name)
	}
	if err := checkAgyPluginRemote(ctx, s.Home(), remoteURL); err != nil {
		return nil, err
	}
	backup, err := backupAgyPluginDir(s.Home(), pluginDir)
	if err != nil {
		return nil, err
	}
	defer backup.cleanup()
	rollback := func(cause error) error {
		rollbackErr := backup.restore()
		if wasDisabled {
			if disErr := s.restoreAgyPluginDisabled(ctx, name); disErr != nil && rollbackErr == nil {
				rollbackErr = disErr
			}
		}
		if rollbackErr != nil {
			return locales.Err("cfgPluginRollbackFailed", "cause", locales.ErrArg(cause), "reason", locales.ErrArg(rollbackErr))
		}
		return cause
	}
	if _, err := runAgyPluginCmd(ctx, s.Home(), "install", remoteURL); err != nil {
		return nil, rollback(err)
	}
	if wasDisabled {
		if err := s.restoreAgyPluginDisabled(ctx, name); err != nil {
			return nil, rollback(err)
		}
	}
	return s.agyListPlugins(ctx)
}

func (s *Store) restoreAgyPluginDisabled(ctx context.Context, name string) error {
	restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), agyPluginRestoreTimeout)
	defer cancel()
	_, err := runAgyPluginCmd(restoreCtx, s.Home(), "disable", name)
	return err
}

type agyPluginBackup struct {
	origPath   string
	isSymlink  bool
	linkTarget string
	tempDir    string
	backupPath string
}

func backupAgyPluginDir(home, pluginDir string) (*agyPluginBackup, error) {
	cleaned := filepath.Clean(pluginDir)
	if strings.TrimSpace(pluginDir) == "" ||
		cleaned == "/" ||
		cleaned == "." ||
		cleaned == filepath.Clean(home) ||
		cleaned == filepath.Clean(agyConfigDir(home)) ||
		cleaned == filepath.Join(agyConfigDir(home), "plugins") {
		return nil, nil
	}
	info, err := os.Lstat(cleaned)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(cleaned)
		if err != nil {
			return nil, err
		}
		return &agyPluginBackup{
			origPath:   cleaned,
			isSymlink:  true,
			linkTarget: target,
		}, nil
	}
	if !info.IsDir() {
		return nil, nil
	}
	// 优先在配置根（同文件系统且不落入 plugins/ 扫描目录）建临时备份，使回滚时的 os.Rename 走 O(1) 同盘移动；
	// 不可写时回退系统临时目录。
	tempDir, err := os.MkdirTemp(agyConfigDir(home), ".zeta-agy-plugin-backup-*")
	if err != nil {
		tempDir, err = os.MkdirTemp("", "zeta-agy-plugin-backup-*")
		if err != nil {
			return nil, err
		}
	}
	backupPath := filepath.Join(tempDir, "plugin")
	if err := copyDirTree(cleaned, backupPath); err != nil {
		_ = os.RemoveAll(tempDir)
		return nil, err
	}
	return &agyPluginBackup{
		origPath:   cleaned,
		tempDir:    tempDir,
		backupPath: backupPath,
	}, nil
}

func (b *agyPluginBackup) restore() error {
	if b == nil {
		return nil
	}
	if err := removeAllWritable(b.origPath); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(b.origPath), 0o755); err != nil {
		return err
	}
	if b.isSymlink {
		return os.Symlink(b.linkTarget, b.origPath)
	}
	if err := os.Rename(b.backupPath, b.origPath); err == nil {
		return nil
	}
	return copyDirTree(b.backupPath, b.origPath)
}

func (b *agyPluginBackup) cleanup() {
	if b != nil && b.tempDir != "" {
		_ = removeAllWritable(b.tempDir)
	}
}

func removeAllWritable(path string) error {
	err := os.RemoveAll(path)
	if err == nil {
		return nil
	}
	info, statErr := os.Lstat(path)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return err
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			_ = os.Chmod(p, 0o700)
			return nil
		}
		if d.IsDir() {
			if fi, infoErr := d.Info(); infoErr == nil {
				_ = os.Chmod(p, fi.Mode().Perm()|0o700)
			} else {
				_ = os.Chmod(p, 0o700)
			}
		}
		return nil
	})
	return os.RemoveAll(path)
}

func copyDirTree(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	buf := make([]byte, 32<<10)
	return copyDirTreeWithMode(src, dst, info.Mode().Perm(), buf)
}

func copyDirTreeWithMode(src, dst string, dirPerm os.FileMode, buf []byte) error {
	if err := os.MkdirAll(dst, dirPerm|0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		typ := entry.Type()
		switch {
		case typ&os.ModeSymlink != 0:
			target, err := os.Readlink(srcPath)
			if err != nil {
				return err
			}
			if err := os.Symlink(target, dstPath); err != nil {
				return err
			}
		case entry.IsDir():
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if err := copyDirTreeWithMode(srcPath, dstPath, info.Mode().Perm(), buf); err != nil {
				return err
			}
		case typ.IsRegular():
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if err := copyRegularFile(srcPath, dstPath, info.Mode().Perm(), buf); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyRegularFile(src, dst string, perm os.FileMode, buf []byte) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, copyErr := io.CopyBuffer(out, in, buf)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func readGitOriginURL(pluginDir string) string {
	cfgPath := resolveGitConfigPath(pluginDir)
	if cfgPath == "" {
		return ""
	}
	data, _, ok := readHead(cfgPath, MaxText)
	if !ok {
		return ""
	}
	return parseGitOriginURL(data)
}

func resolveGitConfigPath(dir string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	dotGit := filepath.Join(dir, ".git")
	st, err := os.Stat(dotGit)
	if err != nil {
		return ""
	}
	if st.IsDir() {
		return filepath.Join(dotGit, "config")
	}
	if !st.Mode().IsRegular() {
		return ""
	}
	raw, _, ok := readHead(dotGit, 4096)
	if !ok {
		return ""
	}
	firstLine, _, _ := strings.Cut(string(raw), "\n")
	firstLine = strings.TrimSpace(firstLine)
	if len(firstLine) < len("gitdir:") || !strings.EqualFold(firstLine[:len("gitdir:")], "gitdir:") {
		return ""
	}
	target := strings.TrimSpace(firstLine[len("gitdir:"):])
	if target == "" {
		return ""
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(dir, target)
	}
	gitDir := filepath.Clean(target)
	cfg := filepath.Join(gitDir, "config")
	if st, err := os.Stat(cfg); err == nil && st.Mode().IsRegular() {
		return cfg
	}
	if commonRaw, _, ok := readHead(filepath.Join(gitDir, "commondir"), 4096); ok {
		commonLine, _, _ := strings.Cut(string(commonRaw), "\n")
		commonDir := strings.TrimSpace(commonLine)
		if commonDir != "" {
			if !filepath.IsAbs(commonDir) {
				commonDir = filepath.Join(gitDir, commonDir)
			}
			return filepath.Join(filepath.Clean(commonDir), "config")
		}
	}
	return cfg
}

func parseGitOriginURL(data []byte) string {
	inOrigin := false
	for rawLine := range strings.SplitSeq(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			sec, sub, rest, ok := parseGitSectionHeader(line)
			if !ok {
				inOrigin = false
				continue
			}
			inOrigin = strings.EqualFold(sec, "remote") && sub == "origin"
			line = rest
		}
		if inOrigin && line != "" {
			if url := parseGitOriginURLKeyValue(line); url != "" {
				return url
			}
		}
	}
	return ""
}

func parseGitSectionHeader(line string) (section, subsection, rest string, ok bool) {
	inQuotes := false
	escaped := false
	end := -1
	for i := 1; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if inQuotes {
			if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inQuotes = false
			}
			continue
		}
		if ch == '"' {
			inQuotes = true
		} else if ch == ']' {
			end = i
			break
		}
	}
	if end < 0 {
		return "", "", "", false
	}
	inside := strings.TrimSpace(line[1:end])
	rest = strings.TrimSpace(line[end+1:])
	if inside == "" {
		return "", "", "", false
	}
	sp := strings.IndexAny(inside, " \t")
	if sp < 0 {
		return inside, "", rest, true
	}
	section = inside[:sp]
	subPart := strings.TrimSpace(inside[sp+1:])
	if subPart == "" {
		return section, "", rest, true
	}
	if !strings.HasPrefix(subPart, `"`) || !strings.HasSuffix(subPart, `"`) || len(subPart) < 2 {
		return "", "", "", false
	}
	return section, unquoteGitString(subPart), rest, true
}

func unquoteGitString(quoted string) string {
	var b strings.Builder
	for i := 1; i < len(quoted)-1; i++ {
		if quoted[i] == '\\' && i+1 < len(quoted)-1 {
			i++
		}
		b.WriteByte(quoted[i])
	}
	return b.String()
}

func parseGitOriginURLKeyValue(line string) string {
	k, v, ok := strings.Cut(line, "=")
	if !ok || !strings.EqualFold(strings.TrimSpace(k), "url") {
		return ""
	}
	val, ok := parseGitConfigValue(v)
	if !ok || !isValidPluginCLIArg(val) {
		return ""
	}
	return val
}

// parseGitConfigValue 按 Git config 语法解析单行配置值：
// 支持引号与非引号片段混合拼接、标准反斜杠转义（\" \\ \n \t \b）、未加引号的 #/; 行内注释，
// 并拒绝未闭合引号或未知转义。
func parseGitConfigValue(raw string) (string, bool) {
	var b strings.Builder
	inQuotes := false
	escaped := false
	lastNonSpace := 0
	started := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if escaped {
			escaped = false
			switch ch {
			case '\\', '"':
				b.WriteByte(ch)
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			default:
				return "", false
			}
			started = true
			lastNonSpace = b.Len()
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			inQuotes = !inQuotes
			started = true
			lastNonSpace = b.Len()
			continue
		}
		if !inQuotes {
			if ch == '#' || ch == ';' {
				break
			}
			if ch == ' ' || ch == '\t' || ch == '\r' {
				if started {
					b.WriteByte(ch)
				}
				continue
			}
		}
		b.WriteByte(ch)
		started = true
		lastNonSpace = b.Len()
	}
	if inQuotes || escaped {
		return "", false
	}
	return b.String()[:lastNonSpace], true
}

func (s *Store) verbSetPluginEnabled(ctx context.Context, name string, enabled bool) ([]Plugin, error) {
	verb := "disable"
	if enabled {
		verb = "enable"
	}
	return s.pluginOp(ctx, verb, name, locales.Err("cfgPluginNameEmpty"))
}

// ListPlugins 按 harnessSpec 获取已安装的插件清单。
func (s *Store) ListPlugins(ctx context.Context) ([]Plugin, error) {
	if s.spec.plugins == nil {
		return nil, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.plugins.list(s, ctx)
}

// SetPluginEnabled 按 harnessSpec 启停插件并返回最新清单。
func (s *Store) SetPluginEnabled(ctx context.Context, name string, enabled bool) ([]Plugin, error) {
	if s.spec.plugins == nil {
		return nil, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.plugins.setEnabled(s, ctx, name, enabled)
}

// InstallPlugin 按 harnessSpec 安装插件并返回最新清单。
func (s *Store) InstallPlugin(ctx context.Context, target string) ([]Plugin, error) {
	return s.pluginOp(ctx, "install", target, locales.Err("cfgPluginTargetEmpty"))
}

// UninstallPlugin 按 harnessSpec 卸载插件并返回最新清单。
func (s *Store) UninstallPlugin(ctx context.Context, name string) ([]Plugin, error) {
	return s.pluginOp(ctx, "uninstall", name, locales.Err("cfgPluginNameEmpty"))
}

// UpdatePlugin 按 harnessSpec 更新插件并返回最新清单。
func (s *Store) UpdatePlugin(ctx context.Context, name string) ([]Plugin, error) {
	return s.pluginOp(ctx, "update", name, locales.Err("cfgPluginNameEmpty"))
}

func (s *Store) pluginOp(ctx context.Context, verb, arg string, emptyErr error) ([]Plugin, error) {
	if s.spec.plugins == nil {
		return nil, locales.Err("errAgyConfigUnsupported")
	}
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return nil, emptyErr
	}
	if !isValidPluginCLIArg(arg) {
		return nil, locales.Err("cfgSkillBadName")
	}
	return s.spec.plugins.op(s, ctx, verb, arg)
}

// decodePluginList 解码插件 CLI 的 JSON 清单，裸数组与 {"plugins": [...]} 两种外形都认；空输出给空清单。
func decodePluginList[T any](raw []byte) ([]T, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	var items []T
	if json.Unmarshal(trimmed, &items) == nil {
		return items, nil
	}
	var wrapped struct {
		Plugins []T `json:"plugins"`
	}
	if err := json.Unmarshal(trimmed, &wrapped); err != nil {
		return nil, err
	}
	return wrapped.Plugins, nil
}
