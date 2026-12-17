package wintoast

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"strings"
)

const (
	maxToastTitleRunes = 200
	maxToastBodyRunes  = 500
	maxToastActions    = 5
)

// Action 描述 Toast 通知底部的一个快捷按钮。
type Action struct {
	Label     string
	Arguments string
}

// Toast 描述一条待渲染为 WinRT Toast XML 的通知。
type Toast struct {
	Tag     string
	Group   string
	Title   string
	Body    string
	Launch  string
	Actions []Action
}

// ToastTag 将任意通知编号稳定映射为 16 位小写十六进制 Tag，满足全版本 Windows 10/11 的长度与字符限制。
func ToastTag(noteID string) string {
	sum := sha256.Sum256([]byte(noteID))
	return hex.EncodeToString(sum[:8])
}

// BuildXML 生成严格转义的 WinRT ToastGeneric XML 文档。
// 动作按钮统一使用 activationType="background"，由进程内 COM INotificationActivationCallback 静默处理，不强拉主窗口抢焦点。
func BuildXML(t Toast) (string, error) {
	title := clipRunes(sanitizeXMLText(strings.TrimSpace(t.Title)), maxToastTitleRunes)
	body := clipRunes(sanitizeXMLText(strings.TrimSpace(t.Body)), maxToastBodyRunes)
	if title == "" && body == "" {
		return "", fmt.Errorf("wintoast: empty title and body")
	}

	var buf bytes.Buffer
	buf.WriteString("<toast")
	if launch := sanitizeXMLText(t.Launch); launch != "" {
		buf.WriteString(` launch="`)
		if err := escapeXMLAttr(&buf, launch); err != nil {
			return "", err
		}
		buf.WriteByte('"')
	}
	buf.WriteString(`><visual><binding template="ToastGeneric">`)
	if title != "" {
		buf.WriteString("<text>")
		if err := xml.EscapeText(&buf, []byte(title)); err != nil {
			return "", err
		}
		buf.WriteString("</text>")
	}
	if body != "" {
		buf.WriteString("<text>")
		if err := xml.EscapeText(&buf, []byte(body)); err != nil {
			return "", err
		}
		buf.WriteString("</text>")
	}
	buf.WriteString("</binding></visual>")

	var validActions []Action
	for _, a := range t.Actions {
		label := strings.TrimSpace(sanitizeXMLText(a.Label))
		args := sanitizeXMLText(a.Arguments)
		if label == "" || args == "" {
			continue
		}
		validActions = append(validActions, Action{Label: label, Arguments: args})
		if len(validActions) == maxToastActions {
			break
		}
	}
	if len(validActions) > 0 {
		buf.WriteString("<actions>")
		for _, a := range validActions {
			buf.WriteString(`<action content="`)
			if err := escapeXMLAttr(&buf, a.Label); err != nil {
				return "", err
			}
			buf.WriteString(`" arguments="`)
			if err := escapeXMLAttr(&buf, a.Arguments); err != nil {
				return "", err
			}
			buf.WriteString(`" activationType="background"/>`)
		}
		buf.WriteString("</actions>")
	}
	buf.WriteString("</toast>")
	return buf.String(), nil
}

func escapeXMLAttr(buf *bytes.Buffer, s string) error {
	return xml.EscapeText(buf, []byte(s))
}

// sanitizeXMLText 去除 XML 1.0 不允许的控制字符（保留 \t、\n、\r），避免 WinRT XmlDocument.LoadXml 解析失败。
func sanitizeXMLText(s string) string {
	if !strings.ContainsFunc(s, isIllegalXMLRune) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !isIllegalXMLRune(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isIllegalXMLRune(r rune) bool {
	if r == '\t' || r == '\n' || r == '\r' {
		return false
	}
	return r < 0x20 || r == 0x7f || r == 0xFFFE || r == 0xFFFF
}

func clipRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || len(s) <= maxRunes {
		return s
	}
	n, cut := 0, -1
	for i := range s {
		if n == maxRunes-1 {
			cut = i
		}
		if n == maxRunes {
			return strings.TrimSpace(s[:cut]) + "…"
		}
		n++
	}
	return s
}
