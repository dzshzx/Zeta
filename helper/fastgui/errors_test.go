package fastgui

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/openaiclient"
)

func TestFormatAPIError_StatusCodesJSONAndNonJSONDiscarded(t *testing.T) {
	t.Run("nested error code and message redacted", func(t *testing.T) {
		secret := "my-exact-secret-token-42"
		err := &openaiclient.APIStatusError{
			StatusCode: http.StatusUnauthorized,
			Body:       `{"error":{"code":"invalid_api_key","message":"bad key my-exact-secret-token-42 and sk-1234567890abcdefghij"}}`,
		}
		got := FormatAPIError(err, secret)
		if !strings.Contains(got, "HTTP 401") || !strings.Contains(got, "鉴权失败") {
			t.Fatalf("missing 401 Chinese reason: %q", got)
		}
		if !strings.Contains(got, "invalid_api_key") {
			t.Fatalf("missing extracted error.code: %q", got)
		}
		if strings.Contains(got, secret) || strings.Contains(got, "sk-1234567890abcdefghij") {
			t.Fatalf("secret leaked in formatted error: %q", got)
		}
	})

	t.Run("top-level code and message with numeric code", func(t *testing.T) {
		err := &openaiclient.APIStatusError{
			StatusCode: http.StatusTooManyRequests,
			Body:       `{"code":100429,"message":"rate limit exceeded for Bearer abcdefgh12345678"}`,
		}
		got := FormatAPIError(err, "")
		if !strings.Contains(got, "HTTP 429") || !strings.Contains(got, "频率") {
			t.Fatalf("missing 429 Chinese reason: %q", got)
		}
		if !strings.Contains(got, "100429") || !strings.Contains(got, "rate limit exceeded") {
			t.Fatalf("missing top-level code/message: %q", got)
		}
		if strings.Contains(got, "abcdefgh12345678") {
			t.Fatalf("bearer token leaked: %q", got)
		}
	})

	t.Run("non-JSON HTML proxy page discarded", func(t *testing.T) {
		err := &openaiclient.APIStatusError{
			StatusCode: http.StatusBadGateway,
			Body:       `<html><body><h1>502 Bad Gateway</h1><p>internal-proxy-host.corp</p></body></html>`,
		}
		got := FormatAPIError(err, "")
		if !strings.Contains(got, "HTTP 502") || !strings.Contains(got, "网关") {
			t.Fatalf("missing 502 reason: %q", got)
		}
		if strings.Contains(got, "<html>") || strings.Contains(got, "internal-proxy-host") {
			t.Fatalf("HTML response body must be discarded: %q", got)
		}
	})

	t.Run("plain text non-JSON body discarded", func(t *testing.T) {
		err := &openaiclient.APIStatusError{
			StatusCode: http.StatusForbidden,
			Body:       "raw upstream stack trace secret=xyz",
		}
		got := FormatAPIError(err, "")
		if strings.Contains(got, "stack trace") {
			t.Fatalf("plain text body must be discarded: %q", got)
		}
		if !strings.Contains(got, "HTTP 403") {
			t.Fatalf("missing HTTP 403: %q", got)
		}
	})

	t.Run("long JSON message truncated to 160..200 runes", func(t *testing.T) {
		longMsg := strings.Repeat("模型配额不足详情", 50) // 400 runes
		err := &openaiclient.APIStatusError{
			StatusCode: http.StatusPaymentRequired,
			Body:       `{"error":{"message":"` + longMsg + `"}}`,
		}
		got := FormatAPIError(err, "")
		if !strings.Contains(got, "HTTP 402") {
			t.Fatalf("missing HTTP 402: %q", got)
		}
		// Extract parenthetical detail after "："
		_, detailWithParen, ok := strings.Cut(got, "：")
		if !ok {
			t.Fatalf("expected detail inside parentheses: %q", got)
		}
		detail := strings.TrimSuffix(detailWithParen, "）")
		runes := utf8.RuneCountInString(detail)
		if runes < 160 || runes > 200 {
			t.Fatalf("truncated detail rune count = %d, want in [160, 200]: %q", runes, detail)
		}
	})

	t.Run("common status codes and transport errors", func(t *testing.T) {
		for _, code := range []int{400, 401, 402, 403, 404, 408, 429, 500, 502, 503, 504} {
			got := FormatAPIError(&openaiclient.APIStatusError{StatusCode: code}, "")
			if !strings.Contains(got, "HTTP ") {
				t.Fatalf("code %d got %q", code, got)
			}
		}
		if got := FormatAPIError(context.DeadlineExceeded, ""); !strings.Contains(got, "超时") {
			t.Fatalf("DeadlineExceeded got %q", got)
		}
		if got := FormatAPIError(openaiclient.ErrCrossOriginRedirect, ""); !strings.Contains(got, "重定向") {
			t.Fatalf("ErrCrossOriginRedirect got %q", got)
		}
		if got := FormatAPIError(errors.New("dial failed with token=topsecret999"), "topsecret999"); strings.Contains(got, "topsecret999") {
			t.Fatalf("transport error leaked secret: %q", got)
		}
	})
}

func TestFormatEndpointFailure_ManualSwitchGuidance(t *testing.T) {
	err := &openaiclient.APIStatusError{
		StatusCode: http.StatusServiceUnavailable,
		Body:       `{"error":{"message":"overloaded"}}`,
	}

	withStandby := FormatEndpointFailure(err, "", "主用端点", 2)
	if !strings.Contains(withStandby, "主用端点") {
		t.Fatalf("expected endpoint name in message: %q", withStandby)
	}
	if !strings.Contains(withStandby, "主机设置 → 手机快速操作") || !strings.Contains(withStandby, "切换") {
		t.Fatalf("expected manual switch guidance when StandbyCount>0: %q", withStandby)
	}

	noStandby := FormatEndpointFailure(err, "", "主用端点", 0)
	if !strings.Contains(noStandby, "检查或添加备用配置") {
		t.Fatalf("expected inspect/add standby guidance when StandbyCount==0: %q", noStandby)
	}
}
