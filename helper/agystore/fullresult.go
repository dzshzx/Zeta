package agystore

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// ReadFullToolResult 从 Antigravity transcript（优先 transcript_full.jsonl）按 stepID 回读未截断工具输出正文，
// 并施加 maxBytes / maxLines 硬护栏。
func ReadFullToolResult(path, stepID string, maxBytes, maxLines int) (text string, totalLines, totalBytes int, truncated, found bool, err error) {
	if path == "" || stepID == "" {
		return "", 0, 0, false, false, nil
	}
	fullPath := filepath.Join(filepath.Dir(path), "transcript_full.jsonl")
	if fi, statErr := os.Stat(fullPath); statErr == nil && fi.Mode().IsRegular() {
		if t, lines, bytesCount, trunc, ok, rerr := readFullToolResultFromFile(fullPath, path, stepID, maxBytes, maxLines); rerr == nil && ok {
			return t, lines, bytesCount, trunc, true, nil
		}
	}
	return readFullToolResultFromFile(path, path, stepID, maxBytes, maxLines)
}

func readFullToolResultFromFile(filePath, canonicalTranscriptPath, stepID string, maxBytes, maxLines int) (text string, totalLines, totalBytes int, truncated, found bool, err error) {
	_, sessionID, _ := ParseTranscriptPath(canonicalTranscriptPath)
	f, err := fsutil.OpenFile(filePath)
	if err != nil {
		return "", 0, 0, false, false, err
	}
	defer f.Close()

	lr := fsutil.NewLineReader(f)
	var pending callQueue
	for {
		line, ok := lr.Next()
		if !ok {
			break
		}
		if !bytes.Contains(line, []byte("USER_INPUT")) && !bytes.Contains(line, []byte("PLANNER_RESPONSE")) && !bytes.Contains(line, []byte("GENERIC")) {
			continue
		}
		var st rawStep
		if json.Unmarshal(line, &st) != nil {
			continue
		}
		switch st.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			pending.push(sessionID, st)
		case "GENERIC":
			if call, ok := pending.pop(st); ok && call.id == stepID {
				t, lines, bytesCount, trunc := fsutil.ClipFullDetail(st.genericOutput(), maxBytes, maxLines)
				return t, lines, bytesCount, trunc, true, nil
			}
		}
	}
	if lr.Err != nil {
		return "", 0, 0, false, false, lr.Err
	}
	return "", 0, 0, false, false, nil
}
