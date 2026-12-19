package claudestore

import (
	"fmt"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

func matchesAnchor(o fsutil.Obj, number int, want string) bool {
	return fsutil.AsString(o["uuid"]) == want || fmt.Sprintf("line:%d", number) == want
}

func clipCompactionSummary(o fsutil.Obj, maxBytes int) (summary string, available, truncated bool) {
	text := strings.TrimSpace(RawUserText(fsutil.AsObj(o["message"])["content"]))
	if text == "" {
		return "", false, false
	}
	clipped, trunc := fsutil.ClipBytesUTF8(text, maxBytes)
	return clipped, true, trunc
}

// ReadCompactionSummary 按唯一边界锚点（boundaryAnchor）或摘要行锚点（summaryAnchor）回读 Claude Code 会话记录里的
// isCompactSummary 摘要正文（不超过 maxBytes 字节）。无锚点或未匹配时返回 available=false（绝不跨边界串台）。
func ReadCompactionSummary(path, boundaryAnchor, summaryAnchor string, maxBytes int) (summary string, available, truncated bool, err error) {
	if path == "" || (boundaryAnchor == "" && summaryAnchor == "") {
		return "", false, false, nil
	}
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return "", false, false, err
	}
	defer f.Close()

	lr := fsutil.NewLineReader(f)
	waitingForSummary := false
	for number := 0; ; number++ {
		line, ok := lr.Next()
		if !ok {
			break
		}
		if summaryAnchor != "" {
			if !fsutil.Has(line, `"isCompactSummary"`) {
				continue
			}
			o, parsed := fsutil.ParseObject(line)
			if !parsed || o["type"] != "user" || !fsutil.Truthy(o["isCompactSummary"]) || fsutil.Truthy(o["isSidechain"]) {
				continue
			}
			if !matchesAnchor(o, number, summaryAnchor) {
				continue
			}
			clipped, avail, trunc := clipCompactionSummary(o, maxBytes)
			return clipped, avail, trunc, nil
		}

		if !waitingForSummary {
			if !fsutil.Has(line, `"compact_boundary"`) {
				continue
			}
			o, parsed := fsutil.ParseObject(line)
			if !parsed || o["type"] != "system" || o["subtype"] != "compact_boundary" {
				continue
			}
			if matchesAnchor(o, number, boundaryAnchor) {
				waitingForSummary = true
			}
			continue
		}

		// 已定位到目标 compact_boundary，仅接收紧随其后的本轮 isCompactSummary，遇下一个边界或普通用户消息即停防串台。
		if !fsutil.HasAny(line, `"isCompactSummary"`, `"compact_boundary"`, `"type":"user"`, `"type": "user"`) {
			continue
		}
		o, parsed := fsutil.ParseObject(line)
		if !parsed || fsutil.Truthy(o["isSidechain"]) {
			continue
		}
		if o["type"] == "system" && o["subtype"] == "compact_boundary" {
			return "", false, false, nil
		}
		if o["type"] == "user" {
			if fsutil.Truthy(o["isCompactSummary"]) {
				clipped, avail, trunc := clipCompactionSummary(o, maxBytes)
				return clipped, avail, trunc, nil
			}
			if !fsutil.Truthy(o["isMeta"]) && !HasToolResult(fsutil.AsObj(o["message"])["content"]) {
				return "", false, false, nil
			}
		}
	}
	if lr.Err != nil {
		return "", false, false, lr.Err
	}
	return "", false, false, nil
}

// ReadFullToolResult 从原始 Claude Code JSONL 会话记录按 toolUseID 回读未经 6000 字截断的工具结果正文，
// 并施加 maxBytes（256 KiB）与 maxLines（2000 行）硬护栏。
func ReadFullToolResult(path, toolUseID string, maxBytes, maxLines int) (text string, totalLines, totalBytes int, truncated, found bool, err error) {
	if path == "" || toolUseID == "" {
		return "", 0, 0, false, false, nil
	}
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return "", 0, 0, false, false, err
	}
	defer f.Close()

	needle := `"` + toolUseID + `"`
	lr := fsutil.NewLineReader(f)
	for {
		line, ok := lr.Next()
		if !ok {
			break
		}
		if !fsutil.Has(line, needle) || !fsutil.Has(line, `"tool_result"`) {
			continue
		}
		o, parsed := fsutil.ParseObject(line)
		if !parsed || o["type"] != "user" {
			continue
		}
		content := fsutil.AsObj(o["message"])["content"]
		blocks := fsutil.AsList(content)
		for _, rawBlock := range blocks {
			blk, ok := rawBlock.(fsutil.Obj)
			if !ok || blk["type"] != "tool_result" || fsutil.AsString(blk["tool_use_id"]) != toolUseID {
				continue
			}
			rawText := unclippedResultText(blk["content"])
			if rawText == "" && len(blocks) == 1 {
				if tur, ok := o["toolUseResult"].(fsutil.Obj); ok {
					if fileObj, ok := tur["file"].(fsutil.Obj); ok {
						rawText = fsutil.AsString(fileObj["content"])
					}
				}
			}
			clipped, lines, bytesCount, trunc := fsutil.ClipFullDetail(rawText, maxBytes, maxLines)
			return clipped, lines, bytesCount, trunc, true, nil
		}
	}
	if lr.Err != nil {
		return "", 0, 0, false, false, lr.Err
	}
	return "", 0, 0, false, false, nil
}

func unclippedResultText(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, item := range c {
			if m, ok := item.(fsutil.Obj); ok {
				if m["type"] == "text" {
					parts = append(parts, fsutil.AsString(m["text"]))
				} else if m["type"] == "tool_reference" {
					if name := fsutil.AsString(m["tool_name"]); name != "" {
						parts = append(parts, name)
					}
				}
			}
		}
		return strings.Join(parts, "\n")
	case fsutil.Obj:
		if c["type"] == "text" {
			return fsutil.AsString(c["text"])
		}
	}
	return ""
}
