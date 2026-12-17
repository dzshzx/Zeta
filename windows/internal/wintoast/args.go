package wintoast

import (
	"fmt"
	"net/url"
	"strings"
)

// Toast 激活参数中的动作类型。
const (
	ActionOpen    = "open"
	ActionApprove = "approve"
	ActionDeny    = "deny"
)

const (
	argsSchemaVersion = "1"
	maxArgsLen        = 2048
)

// ActivationArgs 是写入 Toast XML launch/arguments 并在 COM Activate 回调中还原的结构化动作参数。
type ActivationArgs struct {
	Action    string // open / approve / deny
	NoteID    string // 通知编号（如 zeta-<backend>/<session>）
	Backend   string // 可选：设备/后端 ID
	SessionID string // 可选：会话 ID
	RequestID string // approve / deny 必填：当前挂起请求号，防过时错批
	Token     string // 进程级随机令牌，防跨进程重放与伪造
}

// EncodeArgs 校验并将 ActivationArgs 编码为确定性的查询串格式。
func EncodeArgs(a ActivationArgs) (string, error) {
	if err := validateArgs(a); err != nil {
		return "", err
	}
	v := url.Values{}
	v.Set("v", argsSchemaVersion)
	v.Set("a", a.Action)
	v.Set("n", a.NoteID)
	if a.Backend != "" {
		v.Set("b", a.Backend)
	}
	if a.SessionID != "" {
		v.Set("s", a.SessionID)
	}
	if a.RequestID != "" {
		v.Set("r", a.RequestID)
	}
	if a.Token != "" {
		v.Set("t", a.Token)
	}
	encoded := v.Encode()
	if len(encoded) > maxArgsLen {
		return "", fmt.Errorf("wintoast: encoded arguments exceed %d bytes", maxArgsLen)
	}
	return encoded, nil
}

// DecodeArgs 严格解析并校验 Toast 回调传入的参数串，拒绝未知键、重复键、缺失必填项与非法控制字符。
func DecodeArgs(raw string) (ActivationArgs, error) {
	if raw == "" {
		return ActivationArgs{}, fmt.Errorf("wintoast: empty arguments")
	}
	if len(raw) > maxArgsLen {
		return ActivationArgs{}, fmt.Errorf("wintoast: arguments exceed %d bytes", maxArgsLen)
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return ActivationArgs{}, fmt.Errorf("wintoast: malformed arguments: %w", err)
	}
	for k, list := range values {
		if len(list) != 1 {
			return ActivationArgs{}, fmt.Errorf("wintoast: duplicate key %q", k)
		}
		switch k {
		case "v", "a", "n", "b", "s", "r", "t":
		default:
			return ActivationArgs{}, fmt.Errorf("wintoast: unexpected key %q", k)
		}
	}
	if values.Get("v") != argsSchemaVersion {
		return ActivationArgs{}, fmt.Errorf("wintoast: unsupported schema version %q", values.Get("v"))
	}
	a := ActivationArgs{
		Action:    values.Get("a"),
		NoteID:    values.Get("n"),
		Backend:   values.Get("b"),
		SessionID: values.Get("s"),
		RequestID: values.Get("r"),
		Token:     values.Get("t"),
	}
	if err := validateArgs(a); err != nil {
		return ActivationArgs{}, err
	}
	return a, nil
}

func validateArgs(a ActivationArgs) error {
	switch a.Action {
	case ActionOpen, ActionApprove, ActionDeny:
	default:
		return fmt.Errorf("wintoast: invalid action %q", a.Action)
	}
	if strings.TrimSpace(a.NoteID) == "" {
		return fmt.Errorf("wintoast: missing note ID")
	}
	if (a.Action == ActionApprove || a.Action == ActionDeny) && strings.TrimSpace(a.RequestID) == "" {
		return fmt.Errorf("wintoast: action %q requires request ID", a.Action)
	}
	for _, field := range []string{a.Action, a.NoteID, a.Backend, a.SessionID, a.RequestID, a.Token} {
		if hasControlChar(field) {
			return fmt.Errorf("wintoast: argument contains control character")
		}
	}
	return nil
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
