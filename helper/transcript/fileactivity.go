package transcript

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// FileActivityKind 标识 5 类只读文件工具（stat 协议预留）。
type FileActivityKind string

const (
	FileActivityRead    FileActivityKind = "read"
	FileActivityGrep    FileActivityKind = "grep"
	FileActivityGlob    FileActivityKind = "glob"
	FileActivityListDir FileActivityKind = "list_directory"
	FileActivityStat    FileActivityKind = "stat"
)

// FileActivity 是只读文件工具在步骤列表里携带的轻量元数据（序列化后 <120B），
// 用于两端 L1 行尾计数徽标与 L2/L3 结构化展示，不携带正文。
type FileActivity struct {
	Kind       FileActivityKind `json:"kind"`
	StartLine  int              `json:"start_line,omitempty"`
	EndLine    int              `json:"end_line,omitempty"`
	TotalLines int              `json:"total_lines,omitempty"`
	MatchCount int              `json:"match_count,omitempty"`
	FileCount  int              `json:"file_count,omitempty"`
	EntryCount int              `json:"entry_count,omitempty"`
	Truncated  bool             `json:"truncated,omitempty"`
}

var (
	agyShowingLinesRe = regexp.MustCompile(`^Showing lines (\d+)-(\d+) of (\d+)`)
	claudeCatLineRe   = regexp.MustCompile(`^\s*(\d+)[→\t]`)
	grepMatchLineRe   = regexp.MustCompile(`^(.+?):(\d+)(?::\d+)?:`)
	lsTotalLineRe     = regexp.MustCompile(`^total\s+\d+$`)
)

func fileActivityKindOf(name string, in map[string]any, images int) (FileActivityKind, bool) {
	t, ok := harnessdef.ToolNamed(name)
	if !ok {
		return "", false
	}
	switch t.Kind {
	case harnessdef.ToolRead:
		if images > 0 || name == "view_image" || name == "list_items" {
			return "", false
		}
		return FileActivityRead, true
	case harnessdef.ToolGrep:
		return FileActivityGrep, true
	case harnessdef.ToolGlob:
		return FileActivityGlob, true
	case harnessdef.ToolListDir:
		return FileActivityListDir, true
	case harnessdef.ToolCommand:
		if strings.TrimSpace(firstNonEmpty(in, t.Label...)) != "" {
			return "", false
		}
		switch {
		case strOf(in, "read_path") != "":
			return FileActivityRead, true
		case strOf(in, "search_query") != "":
			return FileActivityGrep, true
		case strOf(in, "list_path") != "":
			return FileActivityListDir, true
		}
	}
	return "", false
}

func deriveFileActivity(s *Step, in map[string]any) *FileActivity {
	if s == nil || s.Kind != StepTool {
		return nil
	}
	kind, ok := fileActivityKindOf(s.Name, in, len(s.Images))
	if !ok {
		return nil
	}
	fa := &FileActivity{Kind: kind}
	if kind == FileActivityRead {
		applyReadInputRange(fa, in)
	}
	if s.Status != ToolSuccess {
		return fa
	}
	switch kind {
	case FileActivityRead:
		fillReadActivity(fa, s.Result, s.fileMeta)
	case FileActivityGrep:
		fillGrepActivity(fa, s.Result, s.fileMeta)
	case FileActivityGlob:
		fillGlobActivity(fa, s.Result, s.fileMeta)
	case FileActivityListDir:
		fillListDirActivity(fa, s.Result)
	}
	return fa
}

func applyReadInputRange(fa *FileActivity, in map[string]any) {
	if in == nil {
		return
	}
	if start, ok := positiveIntArg(in, "StartLine"); ok {
		fa.StartLine = int(start)
	} else if offset, ok := positiveIntArg(in, "offset"); ok {
		fa.StartLine = int(offset)
	}
	if end, ok := positiveIntArg(in, "EndLine"); ok {
		fa.EndLine = int(end)
	} else if limit, ok := positiveIntArg(in, "limit"); ok && fa.StartLine > 0 {
		fa.EndLine = fa.StartLine + int(limit) - 1
	}
}

func fillReadActivity(fa *FileActivity, result string, meta *ToolUseResult) {
	clipped := strings.HasSuffix(result, fsutil.TruncMark)
	if clipped {
		fa.Truncated = true
	}
	if meta != nil && meta.File != nil {
		f := meta.File
		if f.StartLine > 0 {
			fa.StartLine = f.StartLine
		} else if fa.StartLine == 0 && f.NumLines > 0 {
			fa.StartLine = 1
		}
		if f.NumLines > 0 {
			start := max(fa.StartLine, 1)
			fa.StartLine = start
			fa.EndLine = start + f.NumLines - 1
		}
		if f.TotalLines > 0 {
			fa.TotalLines = f.TotalLines
		}
		if fa.TotalLines > 0 && fa.EndLine > 0 && fa.EndLine < fa.TotalLines {
			fa.Truncated = true
		}
		return
	}
	clean := strings.TrimSuffix(result, fsutil.TruncMark)
	clean = strings.TrimRight(clean, "\r\n")
	if clean == "" {
		return
	}
	lines := strings.Split(clean, "\n")
	// Antigravity read_file header: "Showing lines A-B of C"
	if m := agyShowingLinesRe.FindStringSubmatch(strings.TrimSpace(lines[0])); len(m) == 4 {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		c, _ := strconv.Atoi(m[3])
		if a > 0 {
			fa.StartLine = a
		}
		if b > 0 {
			fa.EndLine = b
		}
		if c > 0 {
			fa.TotalLines = c
		}
		if fa.TotalLines > 0 && fa.EndLine > 0 && fa.EndLine < fa.TotalLines {
			fa.Truncated = true
		}
		return
	}
	// Claude Read cat -n numbered lines: "     1→..."
	firstNum, lastNum, numberedCount := 0, 0, 0
	for _, ln := range lines {
		if m := claudeCatLineRe.FindStringSubmatch(ln); len(m) == 2 {
			if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
				if firstNum == 0 {
					firstNum = n
				}
				lastNum = n
				numberedCount++
			}
		}
	}
	if numberedCount > 0 {
		fa.StartLine = firstNum
		fa.EndLine = lastNum
		if !clipped && firstNum == 1 && fa.TotalLines == 0 {
			fa.TotalLines = lastNum
		}
		return
	}
	n := len(lines)
	if fa.StartLine == 0 {
		fa.StartLine = 1
	}
	fa.EndLine = fa.StartLine + n - 1
	if !clipped && fa.StartLine == 1 && fa.TotalLines == 0 {
		fa.TotalLines = n
	}
}

func fillGrepActivity(fa *FileActivity, result string, meta *ToolUseResult) {
	clipped := strings.HasSuffix(result, fsutil.TruncMark)
	if clipped {
		fa.Truncated = true
	}
	if meta != nil && (meta.NumFiles > 0 || meta.NumMatches > 0 || meta.NumLines > 0 || len(meta.Filenames) > 0 || meta.Truncated || meta.Mode != "") {
		fa.FileCount = max(meta.NumFiles, len(meta.Filenames))
		fa.MatchCount = meta.NumMatches
		if fa.MatchCount == 0 && meta.NumLines > 0 && meta.Mode == "content" {
			fa.MatchCount = meta.NumLines
		}
		if meta.Truncated {
			fa.Truncated = true
		}
		if meta.AppliedLimit > 0 && (fa.FileCount >= meta.AppliedLimit || fa.MatchCount >= meta.AppliedLimit) {
			fa.Truncated = true
		}
		return
	}
	clean := strings.TrimSpace(strings.TrimSuffix(result, fsutil.TruncMark))
	if clean == "" || isEmptySearchText(clean) {
		return
	}
	files := map[string]struct{}{}
	matches := 0
	pathOnly := 0
	for _, raw := range strings.Split(clean, "\n") {
		ln := strings.TrimSpace(raw)
		if ln == "" || ln == "--" {
			continue
		}
		if m := grepMatchLineRe.FindStringSubmatch(ln); len(m) == 3 {
			files[m[1]] = struct{}{}
			matches++
		} else {
			pathOnly++
		}
	}
	if matches > 0 {
		fa.MatchCount = matches
		fa.FileCount = len(files)
		return
	}
	fa.FileCount = pathOnly
}

func fillGlobActivity(fa *FileActivity, result string, meta *ToolUseResult) {
	clipped := strings.HasSuffix(result, fsutil.TruncMark)
	if clipped {
		fa.Truncated = true
	}
	if meta != nil && (meta.NumFiles > 0 || len(meta.Filenames) > 0 || meta.Truncated) {
		fa.FileCount = max(meta.NumFiles, len(meta.Filenames))
		if meta.Truncated {
			fa.Truncated = true
		}
		return
	}
	clean := strings.TrimSpace(strings.TrimSuffix(result, fsutil.TruncMark))
	if clean == "" || isEmptySearchText(clean) {
		return
	}
	count := 0
	for _, raw := range strings.Split(clean, "\n") {
		ln := strings.TrimSpace(raw)
		if ln == "" {
			continue
		}
		if strings.HasPrefix(ln, "Found ") && strings.HasSuffix(ln, " results") {
			continue
		}
		count++
	}
	fa.FileCount = count
}

func fillListDirActivity(fa *FileActivity, result string) {
	if strings.HasSuffix(result, fsutil.TruncMark) {
		fa.Truncated = true
	}
	clean := strings.TrimSpace(strings.TrimSuffix(result, fsutil.TruncMark))
	if clean == "" {
		return
	}
	count := 0
	for _, raw := range strings.Split(clean, "\n") {
		ln := strings.TrimSpace(raw)
		if ln == "" || lsTotalLineRe.MatchString(ln) {
			continue
		}
		if strings.HasPrefix(ln, "Summary:") {
			continue
		}
		count++
	}
	fa.EntryCount = count
}

func isEmptySearchText(s string) bool {
	lower := strings.ToLower(s)
	return lower == "no files found" || lower == "no matches found" || strings.HasPrefix(lower, "no matches found") || strings.HasPrefix(lower, "found 0 ")
}
