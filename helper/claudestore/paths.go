package claudestore

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

const UUIDText = `[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`

var (
	UUIDName = regexp.MustCompile(`^` + UUIDText + `$`)
	cwdField = regexp.MustCompile(`"cwd":("(?:[^"\\]|\\.)*")`)
)

// Dir 返回家目录下的 Claude Code 根目录 ~/.claude。
func Dir(home string) string { return home + "/.claude" }

// ProjectsDir 返回 Claude Code 会话记录目录 ~/.claude/projects。
func ProjectsDir(claudeDir string) string { return claudeDir + "/projects" }

// SessionsDir 返回 Claude Code 进程登记目录 ~/.claude/sessions。
func SessionsDir(claudeDir string) string { return claudeDir + "/sessions" }

// DebugLogsDir 返回 Claude Code 调试日志目录 ~/.claude/debug。
func DebugLogsDir(claudeDir string) string { return claudeDir + "/debug" }

// SessionID 从 Claude Code 会话记录路径提取会话号（去掉末尾 ".jsonl"）。
func SessionID(path string) string { return fsutil.DropRunes(fsutil.BaseName(path), 6) }

// HoldsRecord 判断真实路径 real 是否是 projectsDir 下的 Claude Code 会话记录文件。
func HoldsRecord(projectsDir, real string) bool {
	return strings.HasPrefix(real, fsutil.RealPath(projectsDir)+"/") && strings.HasSuffix(real, ".jsonl")
}

// Records 列出 projectsDir 下各项目里的 *.jsonl 会话记录。
func Records(projectsDir string) []string {
	var files []string
	for _, project := range fsutil.GlobNames(projectsDir, true, nil) {
		dir := fsutil.JoinPath(projectsDir, project)
		for _, name := range fsutil.GlobNames(dir, false, func(n string) bool { return strings.HasSuffix(n, ".jsonl") }) {
			files = append(files, fsutil.JoinPath(dir, name))
		}
	}
	return files
}

// RecordsNamed 列出 projectsDir 各项目里名为 <id>.jsonl 的会话记录（存在就算，包括断链）。
func RecordsNamed(projectsDir, id string) []string {
	files := map[string][]string{id: nil}
	AppendRecordsNamed(context.Background(), projectsDir, files)
	return files[id]
}

// AppendRecordsNamed 把各项目里的同号记录追加到 files 的已有键下。
func AppendRecordsNamed(ctx context.Context, projectsDir string, files map[string][]string) {
	for _, project := range fsutil.GlobNames(projectsDir, true, nil) {
		if ctx.Err() != nil {
			return
		}
		dir := fsutil.JoinPath(projectsDir, project)
		if len(files) > 1 {
			if names, err := fsutil.ReadNames(dir); err == nil {
				for _, name := range names {
					id, ok := strings.CutSuffix(name, ".jsonl")
					if _, want := files[id]; ok && want {
						files[id] = append(files[id], fsutil.JoinPath(dir, name))
					}
				}
				continue
			}
		}
		// 单个会话直接查文件。目录没列举权限时，也可能有按名称查找的权限。
		for id := range files {
			if p := fsutil.JoinPath(dir, id+".jsonl"); fsutil.Lexists(p) {
				files[id] = append(files[id], p)
			}
		}
	}
}

// WatchDirs 返回会话列表需要监控的 Claude Code 目录（项目目录与进程登记目录）。
func WatchDirs(projectsDir, sessionsDir string) []string {
	dirs := []string{projectsDir, sessionsDir}
	for _, project := range fsutil.GlobNames(projectsDir, true, nil) {
		dirs = append(dirs, fsutil.JoinPath(projectsDir, project))
	}
	return dirs
}

// SessionDir 是会话记录 <项目>/<会话 id>.jsonl 旁边 Claude Code 自己建的同名目录（tool-results、subagents 等）。
// 只认 projectsDir/<项目>/<会话 id>/ 这一层，项目目录和它都按 SafeChild 核，记录文件本身也得真在这个项目目录里。
func SessionDir(projectsDir, p string) (string, bool) {
	if !strings.HasSuffix(p, ".jsonl") {
		return "", false
	}
	project := fsutil.DirName(fsutil.AbsPath(p))
	name := strings.TrimSuffix(fsutil.BaseName(p), ".jsonl")
	if !fsutil.SessionIDPattern.MatchString(name) || fsutil.DirName(fsutil.RealPath(project)) != fsutil.RealPath(projectsDir) {
		return "", false
	}
	real, ok := fsutil.SafeChild(project, name, true)
	if !ok || fsutil.DirName(fsutil.RealPath(p)) != fsutil.DirName(real) {
		return "", false
	}
	return real, true
}

// Delete 删除 Claude Code 的会话记录 path 和它的同名目录；记录已不存在不算出错。
func Delete(projectsDir, path string) (dirRemoved bool, err error) {
	dir, hasDir := SessionDir(projectsDir, path)
	if err := fsutil.UnlinkFile(path); err != nil && !fsutil.IsNotExist(err) {
		return false, err
	}
	cleaned := false
	if hasDir {
		fsutil.RemoveTree(dir)
		cleaned = !fsutil.Lexists(dir)
	}
	return cleaned, nil
}

// Rename 往 Claude Code 的会话记录 path 末尾追加一行 custom-title。
func Rename(path, title string) error {
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return err
	}
	needsNewline, err := lacksFinalNewline(f)
	f.Close()
	if err != nil {
		return err
	}
	line := []byte{}
	if needsNewline {
		line = append(line, '\n')
	}
	line = append(line, `{"type":"custom-title","customTitle":`...)
	line = fsutil.AppendQuoted(line, title)
	line = append(line, `,"sessionId":`...)
	line = fsutil.AppendQuoted(line, SessionID(path))
	line = append(line, "}\n"...)
	w, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666)
	if err != nil {
		return err
	}
	if _, err := w.Write(line); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}

func lacksFinalNewline(f *os.File) (bool, error) {
	size, err := f.Seek(0, 2)
	if err != nil || size == 0 {
		return false, err
	}
	last := make([]byte, 1)
	if _, err := f.ReadAt(last, size-1); err != nil {
		return false, err
	}
	return last[0] != '\n', nil
}

// CleanupPeriodDays 读取 ~/.claude/settings.json 里的 cleanupPeriodDays（整数）；没设或读不了是 nil。
func CleanupPeriodDays(claudeDir string) *json.Number {
	if n, ok := fsutil.ReadJSONObject(fsutil.JoinPath(claudeDir, "settings.json"))["cleanupPeriodDays"].(json.Number); ok && fsutil.IsIntegerLiteral(n) {
		return &n
	}
	return nil
}

// ProjectCwd 是项目对应的工作目录：最新那个会话记录开头的 cwd 字段；找不到时是空串。
func ProjectCwd(dir string, sessions []string) string {
	paths := make([]string, len(sessions))
	for i, n := range sessions {
		paths[i] = fsutil.JoinPath(dir, n)
	}
	fsutil.SortNewestFirst(paths)
	for _, p := range paths[:min(len(paths), 3)] {
		f, err := fsutil.OpenFile(p)
		if err != nil {
			continue
		}
		head, err := fsutil.ReadUpTo(f, 65536)
		f.Close()
		if err != nil {
			continue
		}
		m := cwdField.FindSubmatch(head)
		if m == nil {
			continue
		}
		if v, ok := fsutil.ParseJSON(m[1]); ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return ""
}
