package codexstore

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/codexitem"
)

// isPlaintextCompactionSummary 报告 Codex compacted.message 是否为可读明文摘要，
// 严格过滤 Fernet 密文（gAAAA...）及无空白字符的长不透明二进制/Base64 块。
func isPlaintextCompactionSummary(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || codexitem.Encrypted(trimmed) {
		return false
	}
	if len(trimmed) > 80 && !strings.ContainsAny(trimmed, " \t\r\n") {
		return false
	}
	return utf8.ValidString(trimmed)
}

// ReadCompactionSummary 按唯一边界锚点（"codex-line:<N>"）回读 Codex rollout 文件里该次压缩的明文摘要（<=maxBytes）。
// 锚点缺失、不匹配或内容为密文时返回 available=false。
func ReadCompactionSummary(path, anchor string, maxBytes int) (summary string, available, truncated bool, err error) {
	if path == "" || anchor == "" {
		return "", false, false, nil
	}
	rawNum, ok := strings.CutPrefix(anchor, "codex-line:")
	if !ok {
		return "", false, false, nil
	}
	wantLine, err := strconv.Atoi(rawNum)
	if err != nil || wantLine <= 0 {
		return "", false, false, nil
	}
	rr, err := openRollout(path)
	if err != nil {
		return "", false, false, err
	}
	defer rr.Close()

	for lineNum := 1; ; lineNum++ {
		raw, rerr := rr.nextLine()
		if rerr == io.EOF {
			return "", false, false, nil
		}
		if rerr != nil {
			return "", false, false, rerr
		}
		if lineNum != wantLine {
			continue
		}
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) != nil || rl.Type != "compacted" {
			return "", false, false, nil
		}
		var cp struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(rl.Payload, &cp) != nil || !isPlaintextCompactionSummary(cp.Message) {
			return "", false, false, nil
		}
		text, _, _, trunc := claudestore.ClipFullDetail(strings.TrimSpace(cp.Message), maxBytes, 0)
		return text, true, trunc, nil
	}
}

// ReadFullToolResult 从 Codex rollout 文件按 callID 回读未截断工具输出正文，施加 maxBytes / maxLines 硬护栏。
func ReadFullToolResult(path, callID string, maxBytes, maxLines int) (text string, totalLines, totalBytes int, truncated, found bool, err error) {
	if path == "" || callID == "" {
		return "", 0, 0, false, false, nil
	}
	rr, err := openRollout(path)
	if err != nil {
		return "", 0, 0, false, false, err
	}
	defer rr.Close()

	needle := []byte(`"` + callID + `"`)
	for {
		raw, rerr := rr.nextLine()
		if rerr == io.EOF {
			return "", 0, 0, false, false, nil
		}
		if rerr != nil {
			return "", 0, 0, false, false, rerr
		}
		if !bytes.Contains(raw, needle) {
			continue
		}
		var rl rolloutLine
		if json.Unmarshal(raw, &rl) != nil {
			continue
		}
		switch rl.Type {
		case "response_item":
			var ri responseItemPayload
			if json.Unmarshal(rl.Payload, &ri) != nil {
				continue
			}
			if (ri.Type == "function_call_output" || ri.Type == "custom_tool_call_output") && ri.CallID == callID {
				out, _ := codexitem.ParseOutput(ri.Output)
				t, lines, bytesCount, trunc := claudestore.ClipFullDetail(out, maxBytes, maxLines)
				return t, lines, bytesCount, trunc, true, nil
			}
		case "event_msg":
			if !bytes.Contains(rl.Payload, []byte(`"item_completed"`)) {
				continue
			}
			if item, _, ok := parseItemEvent(rl.Payload); ok {
				for _, st := range item.Steps() {
					if st.ID == callID {
						t, lines, bytesCount, trunc := claudestore.ClipFullDetail(st.Result, maxBytes, maxLines)
						return t, lines, bytesCount, trunc, true, nil
					}
				}
			}
		}
	}
}
