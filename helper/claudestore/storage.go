package claudestore

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// ResiduePlace 是 Claude Code 按会话 id 存残留数据的位置定义。
type ResiduePlace struct {
	Place   string
	Pattern *regexp.Regexp
	Dir     bool
}

// ResiduePlaces 是 ~/.claude 下按会话 id 存残留的目录和命名规则（第一组为会话 id）。
var ResiduePlaces = []ResiduePlace{
	{"file-history", regexp.MustCompile(`^(` + UUIDText + `)$`), true},
	{"session-env", regexp.MustCompile(`^(` + UUIDText + `)$`), true},
	{"tasks", regexp.MustCompile(`^(` + UUIDText + `)$`), true},
	{"uploads", regexp.MustCompile(`^(` + UUIDText + `)$`), true},
	{"todos", regexp.MustCompile(`^(` + UUIDText + `)(?:-agent-[0-9a-f-]+)?\.json$`), false},
}

var (
	DebugLogPattern   = regexp.MustCompile(`^(` + UUIDText + `)\.txt$`)
	PasteCachePattern = regexp.MustCompile(`^[0-9a-f]{16}\.txt$`)
	ImageCachePattern = regexp.MustCompile(`^(` + UUIDText + `)$`)
	TelemetryPattern  = regexp.MustCompile(`^1p_failed_events\.(` + UUIDText + `)\.[0-9a-f-]+\.json$`)
	SnapshotPattern   = regexp.MustCompile(`^snapshot-[A-Za-z0-9]+-([0-9]{10,16})-[A-Za-z0-9]+(?:-[A-Za-z0-9._-]+)?\.sh$`)
)

// StorageMeasureFunc 统计路径占用（字节数、普通文件数、最新修改时刻）。
type StorageMeasureFunc func(path string) (bytes, files int64, newest float64)

// StorageScanInput 是 Claude 存储清理计划的输入上下文。
type StorageScanInput struct {
	ClaudeDir   string
	ProjectsDir string
	Now         float64
	FreshSecs   float64
	Keep        map[string]bool
	Transcripts map[string]bool
	MaybeLive   func(moment float64) bool
	Count       StorageMeasureFunc
	Add         func(root, name string, dir bool, size int64, part string)
}

// CollectResidue 扫描已经没有会话记录的 Claude Code 残留项。
func CollectResidue(in StorageScanInput) {
	consider := func(root, name, session string, dir bool, part string) {
		path := fsutil.JoinPath(root, name)
		if in.Transcripts[session] || !fsutil.Lexists(path) {
			return
		}
		bytes, _, newest := in.Count(path)
		if !in.Keep[session] && in.Now-newest >= in.FreshSecs {
			in.Add(root, name, dir, bytes, part)
		}
	}
	for _, place := range ResiduePlaces {
		root := fsutil.JoinPath(in.ClaudeDir, place.Place)
		for _, name := range fsutil.Children(root) {
			if m := place.Pattern.FindStringSubmatch(name); m != nil {
				consider(root, name, m[1], place.Dir, place.Place)
			}
		}
	}
	for _, project := range fsutil.Children(in.ProjectsDir) {
		root := fsutil.JoinPath(in.ProjectsDir, project)
		if !fsutil.IsRealDir(root) {
			continue
		}
		for _, name := range fsutil.Children(root) {
			if UUIDName.MatchString(name) {
				consider(root, name, name, true, "projects")
			}
		}
	}
}

// CollectNamed 扫描 ~/.claude/<place> 中符合 pattern 的清理候选。
func CollectNamed(in StorageScanInput, place string, pattern *regexp.Regexp, dir, liveByTime bool) {
	root := fsutil.JoinPath(in.ClaudeDir, place)
	for _, name := range fsutil.Children(root) {
		bytes, _, newest := in.Count(fsutil.JoinPath(root, name))
		m := pattern.FindStringSubmatch(name)
		if m == nil || (len(m) > 1 && in.Keep[m[1]]) {
			continue
		}
		if in.Now-newest < in.FreshSecs || (liveByTime && in.MaybeLive(newest)) {
			continue
		}
		in.Add(root, name, dir, bytes, "")
	}
}

// CollectSnapshots 扫描 ~/.claude/shell-snapshots 中可安全清理的旧快照。
func CollectSnapshots(in StorageScanInput) {
	root := fsutil.JoinPath(in.ClaudeDir, "shell-snapshots")
	for _, name := range fsutil.Children(root) {
		bytes, _, newest := in.Count(fsutil.JoinPath(root, name))
		m := SnapshotPattern.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		created, _ := strconv.ParseInt(m[1], 10, 64)
		if !in.MaybeLive(float64(created)/1000) && !in.MaybeLive(newest) {
			in.Add(root, name, false, bytes, "")
		}
	}
}

// StorageProject 是 Claude 项目目录的占用统计。
type StorageProject struct {
	Dir      string
	Bytes    int64
	Files    int64
	Sessions int
	Cwd      string
}

// StorageSession 是 Claude 项目中单个会话的占用统计。
type StorageSession struct {
	ID      string
	File    string
	Bytes   int64
	Updated int64
	Live    bool
}

// StorageProjectUsage 是单个 Claude 项目下各会话和其余文件的占用。
type StorageProjectUsage struct {
	Sessions []StorageSession
	Rest     int64
}

// ScanProjects 统计 projectsDir 下各 Claude 项目的磁盘占用。
func ScanProjects(projectsDir string, measure StorageMeasureFunc) []StorageProject {
	var projects []StorageProject
	for _, project := range fsutil.Children(projectsDir) {
		path := fsutil.JoinPath(projectsDir, project)
		if !fsutil.IsRealDir(path) {
			continue
		}
		bytes, files, _ := measure(path)
		var sessions []string
		for _, n := range fsutil.Children(path) {
			if strings.HasSuffix(n, ".jsonl") {
				sessions = append(sessions, n)
			}
		}
		projects = append(projects, StorageProject{
			Dir:      project,
			Bytes:    bytes,
			Files:    files,
			Sessions: len(sessions),
			Cwd:      ProjectCwd(path, sessions),
		})
	}
	return projects
}

// ScanProjectSessions 统计指定 Claude 项目下各会话及非会话文件的磁盘占用。
func ScanProjectSessions(projectsDir, project string, keep map[string]bool, measure StorageMeasureFunc) (StorageProjectUsage, bool) {
	dir, ok := fsutil.SafeChild(projectsDir, project, true)
	if !ok {
		return StorageProjectUsage{}, false
	}
	names := fsutil.Children(dir)
	sessions := map[string]bool{}
	for _, n := range names {
		if stem := fsutil.DropRunes(n, 6); strings.HasSuffix(n, ".jsonl") && UUIDName.MatchString(stem) {
			sessions[stem] = true
		}
	}
	u := StorageProjectUsage{Sessions: []StorageSession{}}
	for _, name := range names {
		path := fsutil.JoinPath(dir, name)
		stem := fsutil.DropRunes(name, 6)
		switch {
		case sessions[stem] && strings.HasSuffix(name, ".jsonl"):
			file := fsutil.JoinPath(fsutil.JoinPath(projectsDir, project), name)
			size, _, _ := measure(path)
			if _, ok := SessionDir(projectsDir, file); ok {
				dirBytes, _, _ := measure(fsutil.JoinPath(dir, stem))
				size += dirBytes
			}
			u.Sessions = append(u.Sessions, StorageSession{
				ID:      stem,
				File:    file,
				Bytes:   size,
				Updated: fsutil.Millis(fsutil.MtimeFollow(path)),
				Live:    keep[stem],
			})
		case !sessions[name]:
			restBytes, _, _ := measure(path)
			u.Rest += restBytes
		}
	}
	return u, true
}
