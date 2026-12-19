package claudestore

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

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
			row := fsutil.AsString(o["uuid"])
			lineAnchor := fmt.Sprintf("line:%d", number)
			if row != summaryAnchor && lineAnchor != summaryAnchor {
				continue
			}
			text := strings.TrimSpace(RawUserText(fsutil.AsObj(o["message"])["content"]))
			if text == "" {
				return "", false, false, nil
			}
			clipped, trunc := clipBytesUTF8(text, maxBytes)
			return clipped, true, trunc, nil
		}

		if !waitingForSummary {
			if !fsutil.Has(line, `"compact_boundary"`) {
				continue
			}
			o, parsed := fsutil.ParseObject(line)
			if !parsed || o["type"] != "system" || o["subtype"] != "compact_boundary" {
				continue
			}
			row := fsutil.AsString(o["uuid"])
			lineAnchor := fmt.Sprintf("line:%d", number)
			if row == boundaryAnchor || lineAnchor == boundaryAnchor {
				waitingForSummary = true
			}
			continue
		}

		// 已定位到目标 compact_boundary，仅接收紧随其后的本轮 isCompactSummary，遇下一个边界或普通用户消息即停防串台。
		if !fsutil.HasAny(line, `"isCompactSummary"`, `"compact_boundary"`, `"type":"user"`) {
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
				text := strings.TrimSpace(RawUserText(fsutil.AsObj(o["message"])["content"]))
				if text == "" {
					return "", false, false, nil
				}
				clipped, trunc := clipBytesUTF8(text, maxBytes)
				return clipped, true, trunc, nil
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
		for _, rawBlock := range fsutil.AsList(content) {
			blk, ok := rawBlock.(fsutil.Obj)
			if !ok || blk["type"] != "tool_result" || fsutil.AsString(blk["tool_use_id"]) != toolUseID {
				continue
			}
			rawText := unclippedResultText(blk["content"])
			if rawText == "" {
				if tur, ok := o["toolUseResult"].(fsutil.Obj); ok {
					if fileObj, ok := tur["file"].(fsutil.Obj); ok {
						rawText = fsutil.AsString(fileObj["content"])
					}
				}
			}
			clipped, lines, bytesCount, trunc := ClipFullDetail(rawText, maxBytes, maxLines)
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

// ClipFullDetail 对完整详情文本施加字节与行数双重硬护栏，并统计原始总行数与总字节数。
func ClipFullDetail(raw string, maxBytes, maxLines int) (text string, totalLines, totalBytes int, truncated bool) {
	totalBytes = len(raw)
	if raw == "" {
		return "", 0, 0, false
	}
	totalLines = strings.Count(raw, "\n") + 1
	if strings.HasSuffix(raw, "\n") {
		totalLines--
	}
	out := raw
	if maxLines > 0 && totalLines > maxLines {
		pos := 0
		lines := 0
		for pos < len(out) {
			nl := strings.IndexByte(out[pos:], '\n')
			lines++
			if lines == maxLines {
				if nl >= 0 {
					out = out[:pos+nl]
				}
				break
			}
			if nl < 0 {
				break
			}
			pos += nl + 1
		}
		truncated = true
	}
	if maxBytes > 0 && len(out) > maxBytes {
		var byteTrunc bool
		out, byteTrunc = clipBytesUTF8(out, maxBytes)
		truncated = truncated || byteTrunc
	}
	return out, totalLines, totalBytes, truncated
}

func clipBytesUTF8(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	res := s[:cut]
	if !utf8.ValidString(res) {
		res = strings.ToValidUTF8(res, "\uFFFD")
	}
	return res, true
}
