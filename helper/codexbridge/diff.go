package codexbridge

import (
	"encoding/base64"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

var hunkHeaderPattern = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

type fileChangeEntry struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
	Diff string `json:"diff"`
}

// buildFileChangePatch 把 Codex fileChange.changes 中主文件的 unified diff 解析为 Zeta 识别的 structuredPatch。
// 多文件变更时仅在 changes 只含单个文件（或同路径）时生成，避免把其余文件的 hunk 错挂在 changes[0].Path 名下。
func buildFileChangePatch(changes []fileChangeEntry) map[string]any {
	if len(changes) == 0 {
		return nil
	}
	primaryPath := changes[0].Path
	var hunks []bridgekit.PatchHunk
	for _, ch := range changes {
		if ch.Path != primaryPath {
			return nil
		}
		hunks = append(hunks, parseUnifiedDiffHunks(ch.Diff)...)
	}
	created := strings.EqualFold(changes[0].Kind, "add") || strings.EqualFold(changes[0].Kind, "create")
	return bridgekit.WrapStructuredPatch(created, hunks)
}

func parseUnifiedDiffHunks(diffText string) []bridgekit.PatchHunk {
	if strings.TrimSpace(diffText) == "" {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(diffText, "\r\n", "\n"), "\n")
	var out []bridgekit.PatchHunk
	var cur *bridgekit.PatchHunk
	for _, line := range lines {
		if h, ok := parseHunkHeader(line); ok {
			if cur != nil {
				out = append(out, *cur)
			}
			cur = &h
			continue
		}
		if cur == nil {
			continue
		}
		if len(line) > 0 && (line[0] == ' ' || line[0] == '+' || line[0] == '-') {
			cur.Lines = append(cur.Lines, line)
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}

func parseHunkHeader(line string) (bridgekit.PatchHunk, bool) {
	m := hunkHeaderPattern.FindStringSubmatch(line)
	if m == nil {
		return bridgekit.PatchHunk{}, false
	}
	oldStart, _ := strconv.Atoi(m[1])
	oldLines := parseHunkCount(m[2])
	newStart, _ := strconv.Atoi(m[3])
	newLines := parseHunkCount(m[4])
	return bridgekit.PatchHunk{
		OldStart: oldStart,
		OldLines: oldLines,
		NewStart: newStart,
		NewLines: newLines,
	}, true
}

func parseHunkCount(s string) int {
	if s == "" {
		return 1
	}
	n, _ := strconv.Atoi(s)
	return n
}

const maxToolImageBytes = 8 * 1024 * 1024

// readImageToolBlock 安全读取本地图片并编码为 Zeta tool_result 支持的 base64 图片块。
func readImageToolBlock(path string) map[string]any {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return nil
	}
	mime := sessionproto.ImageMimeByExt(clean)
	if mime == "" {
		return nil
	}
	fi, err := os.Stat(clean)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() <= 0 || fi.Size() > maxToolImageBytes {
		return nil
	}
	data, err := os.ReadFile(clean)
	if err != nil || len(data) == 0 {
		return nil
	}
	return map[string]any{
		"type": "image",
		"source": map[string]any{
			"type":       "base64",
			"media_type": mime,
			"data":       base64.StdEncoding.EncodeToString(data),
		},
	}
}
