package fastgui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/openaiclient"
	"github.com/dzshzx/Zeta/helper/redact"
)

const (
	maxErrorDetailRunes     = 180
	maxLastObservationRunes = 1500
)

// FormatAPIError converts an upstream model or transport error into a concise,
// redacted Chinese diagnostic message. For *openaiclient.APIStatusError, standard
// JSON error.code/error.message (or top-level code/message) fields are redacted and
// truncated to 180 runes; non-JSON bodies (e.g. proxy HTML error pages) are discarded.
func FormatAPIError(err error, secret string) string {
	if err == nil {
		return ""
	}
	var apiErr *openaiclient.APIStatusError
	if errors.As(err, &apiErr) {
		reason := httpStatusReason(apiErr.StatusCode)
		if detail := sanitizeErrorSnippet(extractJSONErrorDetail(apiErr.Body), secret, maxErrorDetailRunes); detail != "" {
			return fmt.Sprintf("HTTP %d（%s：%s）", apiErr.StatusCode, reason, detail)
		}
		return fmt.Sprintf("HTTP %d（%s）", apiErr.StatusCode, reason)
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "请求已取消"
	case errors.Is(err, context.DeadlineExceeded):
		return "上游请求超时"
	case errors.Is(err, openaiclient.ErrCrossOriginRedirect):
		return "拒绝跨源重定向"
	case errors.Is(err, openaiclient.ErrTooManyRedirects):
		return "重定向次数过多"
	default:
		return sanitizeErrorSnippet(err.Error(), secret, maxErrorDetailRunes)
	}
}

// IsFailoverableError reports whether err qualifies for automatic endpoint failover.
// HTTP 402/429/5xx and network/timeout errors qualify; HTTP 400/401/403/404 and context.Canceled do not.
func IsFailoverableError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, openaiclient.ErrCrossOriginRedirect) || errors.Is(err, openaiclient.ErrTooManyRedirects) {
		return false
	}
	var apiErr *openaiclient.APIStatusError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == http.StatusPaymentRequired ||
			apiErr.StatusCode == http.StatusTooManyRequests ||
			apiErr.StatusCode >= http.StatusInternalServerError
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

// FormatEndpointFailure builds a redacted failure description for an active endpoint
// with explicit manual switch guidance based on standbyCount (never auto-switching).
func FormatEndpointFailure(err error, secret, endpointName string, standbyCount int) string {
	reason := FormatAPIError(err, secret)
	var b strings.Builder
	if name := strings.TrimSpace(endpointName); name != "" {
		b.WriteString("视觉模型端点「")
		b.WriteString(name)
		b.WriteString("」调用失败：")
	} else {
		b.WriteString("视觉模型端点调用失败：")
	}
	b.WriteString(reason)
	b.WriteString("。")
	if standbyCount > 0 {
		b.WriteString("请去主机设置 → 手机快速操作切换备用端点。")
	} else {
		b.WriteString("请前往主机设置 → 手机快速操作检查或添加备用配置。")
	}
	return b.String()
}

func httpStatusReason(code int) string {
	switch code {
	case http.StatusBadRequest:
		return "请求参数无效"
	case http.StatusUnauthorized:
		return "鉴权失败，请检查 API Key"
	case http.StatusPaymentRequired:
		return "账户余额不足或额度耗尽"
	case http.StatusForbidden:
		return "无访问权限或模型未开通"
	case http.StatusNotFound:
		return "接口地址或模型不存在"
	case http.StatusRequestTimeout:
		return "上游请求超时"
	case http.StatusTooManyRequests:
		return "请求频率或并发超限"
	case http.StatusInternalServerError:
		return "上游服务内部错误"
	case http.StatusBadGateway:
		return "上游网关错误"
	case http.StatusServiceUnavailable:
		return "上游服务暂不可用"
	case http.StatusGatewayTimeout:
		return "上游网关超时"
	default:
		if code >= 500 {
			return "上游服务异常"
		}
		return "请求失败"
	}
}

func extractJSONErrorDetail(body string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || trimmed[0] != '{' {
		return ""
	}
	var payload struct {
		Error   json.RawMessage `json:"error"`
		Code    json.RawMessage `json:"code"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		return ""
	}
	var code, msg string
	if errObj := bytes.TrimSpace(payload.Error); len(errObj) > 0 && errObj[0] == '{' {
		var nested struct {
			Code    json.RawMessage `json:"code"`
			Message string          `json:"message"`
		}
		if err := json.Unmarshal(errObj, &nested); err == nil {
			code = parseJSONScalar(nested.Code)
			msg = strings.TrimSpace(nested.Message)
		}
	}
	if code == "" {
		code = parseJSONScalar(payload.Code)
	}
	if msg == "" {
		msg = strings.TrimSpace(payload.Message)
	}
	switch {
	case code != "" && msg != "":
		if strings.EqualFold(code, msg) || strings.HasPrefix(msg, code+":") {
			return msg
		}
		return code + ": " + msg
	case msg != "":
		return msg
	default:
		return code
	}
}

func parseJSONScalar(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			return strings.TrimSpace(s)
		}
		return ""
	}
	if (trimmed[0] >= '0' && trimmed[0] <= '9') || trimmed[0] == '-' {
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.UseNumber()
		var n json.Number
		if err := dec.Decode(&n); err == nil {
			return strings.TrimSpace(n.String())
		}
	}
	return ""
}

func sanitizeErrorSnippet(raw, secret string, maxRunes int) string {
	if raw == "" {
		return ""
	}
	s := openaiclient.RedactSecret(raw, secret)
	s = redact.Text(s)
	s = strings.Join(strings.Fields(s), " ")
	return truncateRunes(s, maxRunes)
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		for _, r := range s {
			return string(r)
		}
		return ""
	}
	limit := maxRunes - 1
	count := 0
	for i := range s {
		if count == limit {
			return s[:i] + "…"
		}
		count++
	}
	return s
}
