package harnesscfg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/locales"
)

type headerRecorder struct {
	mu sync.Mutex
	h  http.Header
}

func (r *headerRecorder) record(h http.Header) {
	cp := h.Clone()
	r.mu.Lock()
	r.h = cp
	r.mu.Unlock()
}

func (r *headerRecorder) get(key string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.h == nil {
		return ""
	}
	return r.h.Get(key)
}

func TestAddHTTPServerCanonicalURLValidation(t *testing.T) {
	ctx := context.Background()

	invalidURLs := []string{
		"ftp://example.com/mcp",
		"HTTPS://example.com/mcp",
		"https://user:pass@example.com/mcp",
		"https://@example.com/mcp",
		"https://example.com:/mcp",
		"http://[::1]:/mcp",
		"https://example.com:0/mcp",
		"https://example.com:70000/mcp",
		"https://例え.jp/mcp",
		"https:///mcp",
		"https://example.com/mcp\x00bad",
		"https://example.com/mcp bad",
	}
	for _, raw := range invalidURLs {
		s := New(t.TempDir())
		err := s.AddHTTPServer(ctx, "bad_srv", "http", raw, "")
		if err == nil {
			t.Errorf("AddHTTPServer 应拒绝非规范 URL %q", raw)
			continue
		}
		if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgMcpURLInvalid" {
			t.Errorf("AddHTTPServer(%q) 错误 = %v，期望 cfgMcpURLInvalid", raw, err)
		}
		if strings.Contains(err.Error(), raw) {
			t.Errorf("错误文案不得回显敏感 URL：%q", err.Error())
		}
	}

	validURLs := []string{
		"https://example.com/mcp",
		"http://127.0.0.1:8080/mcp?v=1",
		"http://[::1]:9090/sse",
		"https://xn--r8jz45g.jp/mcp",
	}
	for _, raw := range validURLs {
		s := New(t.TempDir())
		if err := s.AddHTTPServer(ctx, "ok_srv", "http", raw, ""); err != nil {
			t.Errorf("AddHTTPServer 应接受规范 URL %q：%v", raw, err)
		}
	}
}

func TestMCPHTTPFramingHeadersDropped(t *testing.T) {
	var got headerRecorder
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.record(r.Header)
		serveMockMCP(w, r, []string{"ping"}, nil)
	}))
	defer srv.Close()

	hc := &mcpHTTP{
		ctx: context.Background(),
		url: srv.URL,
		headers: map[string]string{
			"X-Custom":          "kept",
			"Connection":        "close",
			"Keep-Alive":        "timeout=5",
			"Transfer-Encoding": "chunked",
			"TE":                "trailers",
			"Upgrade":           "h2c",
			"Host":              "evil.example",
			"X-Bad-Value":       "a\r\nX-Injected: 1",
			"X-Too-Large":       strings.Repeat("x", 9000),
		},
	}
	tools, err := hc.tools()
	if err != nil {
		t.Fatalf("hc.tools: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "ping" {
		t.Fatalf("tools = %#v", tools)
	}
	if got.get("X-Custom") != "kept" {
		t.Fatalf("有效自定义头应保留：got %q", got.get("X-Custom"))
	}
	for _, blocked := range []string{"Keep-Alive", "TE", "Upgrade", "X-Bad-Value", "X-Too-Large", "X-Injected"} {
		if got.get(blocked) != "" {
			t.Errorf("非法或 framing 请求头 %q 不得发出，实际=%q", blocked, got.get(blocked))
		}
	}
}

func TestMCPHTTPRedirectHardening(t *testing.T) {
	t.Run("https_to_http_downgrade_blocked_with_localized_error", func(t *testing.T) {
		httpTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("降级重定向目标不应被访问")
			w.WriteHeader(http.StatusOK)
		}))
		defer httpTarget.Close()

		httpsOrigin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, httpTarget.URL+"/mcp", http.StatusFound)
		}))
		defer httpsOrigin.Close()

		orig := mcpClient
		cli := httpsOrigin.Client()
		cli.CheckRedirect = orig.CheckRedirect
		mcpClient = cli
		t.Cleanup(func() { mcpClient = orig })

		hc := &mcpHTTP{ctx: context.Background(), url: httpsOrigin.URL + "/mcp"}
		_, err := hc.tools()
		if err == nil {
			t.Fatal("https -> http 降级重定向必须被拦截")
		}
		if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgMcpBadURL" {
			t.Fatalf("降级拦截应返回本地化 cfgMcpBadURL，实际 %v", err)
		}
	})

	t.Run("redirect_to_non_canonical_userinfo_url_blocked", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://user:pass@127.0.0.1:1/mcp", http.StatusTemporaryRedirect)
		}))
		defer srv.Close()

		hc := &mcpHTTP{ctx: context.Background(), url: srv.URL + "/mcp"}
		_, err := hc.tools()
		if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgMcpBadURL" {
			t.Fatalf("重定向到含 userinfo 的 URL 应返回 cfgMcpBadURL，实际 %v", err)
		}
	})

	t.Run("cross_origin_stateful_session_binds_to_target_and_never_leaks_to_origin", func(t *testing.T) {
		var (
			crossInit  headerRecorder
			crossList  headerRecorder
			originSeen headerRecorder
			originHits int
			originMu   sync.Mutex
		)
		crossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusOK)
				return
			}
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			switch req.Method {
			case "initialize":
				crossInit.record(r.Header)
				w.Header().Set("Mcp-Session-Id", "sess-backend")
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"%s","capabilities":{}}}`, req.ID, mcpProtocol)
			case "notifications/initialized":
				w.WriteHeader(http.StatusAccepted)
			case "tools/list":
				crossList.record(r.Header)
				if r.Header.Get("Mcp-Session-Id") != "sess-backend" {
					http.Error(w, "missing session", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"remote_tool","description":"ok"}]}}`, req.ID)
			default:
				http.Error(w, "unknown", http.StatusBadRequest)
			}
		}))
		defer crossSrv.Close()

		var sameHeaders headerRecorder
		originSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/to-cross":
				originMu.Lock()
				originHits++
				originMu.Unlock()
				originSeen.record(r.Header)
				http.Redirect(w, r, crossSrv.URL+"/mcp", http.StatusTemporaryRedirect)
			case "/to-same":
				http.Redirect(w, r, "/final", http.StatusTemporaryRedirect)
			case "/final":
				sameHeaders.record(r.Header)
				serveMockMCP(w, r, nil, nil)
			}
		}))
		defer originSrv.Close()

		hcCross := &mcpHTTP{
			ctx:     context.Background(),
			url:     originSrv.URL + "/to-cross",
			session: "sess-old-origin",
			headers: map[string]string{
				"Authorization": "Bearer secret-tok",
				"X-Tenant":      "acme",
			},
		}
		tools, err := hcCross.tools()
		if err != nil {
			t.Fatalf("cross-origin stateful redirect tools: %v", err)
		}
		if len(tools) != 1 || tools[0].Name != "remote_tool" {
			t.Fatalf("tools = %#v", tools)
		}
		if crossInit.get("Authorization") != "" || crossInit.get("X-Tenant") != "" || crossInit.get("Mcp-Session-Id") != "" {
			t.Fatalf("跨源重定向必须剥离自定义、认证与旧会话头：auth=%q tenant=%q sess=%q",
				crossInit.get("Authorization"), crossInit.get("X-Tenant"), crossInit.get("Mcp-Session-Id"))
		}
		if crossList.get("Authorization") != "" || crossList.get("X-Tenant") != "" || crossList.get("Mcp-Session-Id") != "sess-backend" {
			t.Fatalf("跨源绑定后的后续请求应仅带新源会话头且不带原源凭据：auth=%q tenant=%q sess=%q",
				crossList.get("Authorization"), crossList.get("X-Tenant"), crossList.get("Mcp-Session-Id"))
		}
		originMu.Lock()
		hits := originHits
		originMu.Unlock()
		if hits != 1 || originSeen.get("Mcp-Session-Id") == "sess-backend" {
			t.Fatalf("绑定新源后不应把新源会话令牌发回原源：originHits=%d seenSess=%q", hits, originSeen.get("Mcp-Session-Id"))
		}

		hcSame := &mcpHTTP{
			ctx: context.Background(),
			url: originSrv.URL + "/to-same",
			headers: map[string]string{
				"Authorization": "Bearer secret-tok",
				"X-Tenant":      "acme",
			},
		}
		if _, err := hcSame.tools(); err != nil {
			t.Fatalf("same-origin redirect tools: %v", err)
		}
		if sameHeaders.get("Authorization") != "Bearer secret-tok" || sameHeaders.get("X-Tenant") != "acme" {
			t.Fatalf("同源重定向应保留自定义与认证头：auth=%q tenant=%q", sameHeaders.get("Authorization"), sameHeaders.get("X-Tenant"))
		}
	})

	t.Run("cross_origin_bounce_back_to_origin_strips_credentials", func(t *testing.T) {
		var bounceHeaders headerRecorder
		var originURL string
		hopSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, originURL+"/landed", http.StatusTemporaryRedirect)
		}))
		defer hopSrv.Close()

		originSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/start":
				http.Redirect(w, r, hopSrv.URL+"/bounce", http.StatusTemporaryRedirect)
			case "/landed":
				bounceHeaders.record(r.Header)
				serveMockMCP(w, r, nil, nil)
			}
		}))
		defer originSrv.Close()
		originURL = originSrv.URL

		hc := &mcpHTTP{
			ctx:     context.Background(),
			url:     originSrv.URL + "/start",
			session: "sess-a",
			headers: map[string]string{
				"Authorization": "Bearer secret-bounce",
				"X-Tenant":      "acme",
			},
		}
		if _, err := hc.tools(); err != nil {
			t.Fatalf("bounce tools: %v", err)
		}
		if bounceHeaders.get("Authorization") != "" || bounceHeaders.get("X-Tenant") != "" || bounceHeaders.get("Mcp-Session-Id") != "" {
			t.Fatalf("经跨源回跳 A->B->A 必须剥离凭据与会话头：auth=%q tenant=%q sess=%q",
				bounceHeaders.get("Authorization"), bounceHeaders.get("X-Tenant"), bounceHeaders.get("Mcp-Session-Id"))
		}
	})
}

func TestMCPSSEEndpointDowngradeAndCrossOriginStripping(t *testing.T) {
	t.Run("https_sse_to_http_endpoint_blocked", func(t *testing.T) {
		httpTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("降级 SSE endpoint 不应被访问")
			w.WriteHeader(http.StatusOK)
		}))
		defer httpTarget.Close()

		httpsSSE := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "event: endpoint\ndata: %s/msg\n\n", httpTarget.URL)
		}))
		defer httpsSSE.Close()

		orig := mcpClient
		cli := httpsSSE.Client()
		cli.CheckRedirect = orig.CheckRedirect
		mcpClient = cli
		t.Cleanup(func() { mcpClient = orig })

		hc := &mcpHTTP{ctx: context.Background(), url: httpsSSE.URL + "/sse"}
		_, err := hc.toolsSSE()
		if err == nil {
			t.Fatal("https SSE 返回 http endpoint 必须被拒绝")
		}
		if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgMcpBadEndpoint" {
			t.Fatalf("期望 cfgMcpBadEndpoint，实际 %v", err)
		}
	})

	t.Run("empty_or_fragment_sse_endpoint_blocked", func(t *testing.T) {
		for _, payload := range []string{"   ", "#frag"} {
			sseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					t.Errorf("空或纯片段 endpoint 不应触发 POST")
					w.WriteHeader(http.StatusOK)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprintf(w, "event: endpoint\ndata: %s\n\n", payload)
			}))
			hc := &mcpHTTP{ctx: context.Background(), url: sseSrv.URL + "/sse"}
			_, err := hc.toolsSSE()
			sseSrv.Close()
			if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgMcpBadEndpoint" {
				t.Fatalf("endpoint %q 应返回 cfgMcpBadEndpoint，实际 %v", payload, err)
			}
		}
	})

	t.Run("cross_origin_sse_endpoint_strips_user_headers", func(t *testing.T) {
		msgCh := make(chan string, 4)
		var postHeaders headerRecorder
		crossPost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			postHeaders.record(r.Header)
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			switch req.Method {
			case "initialize":
				msgCh <- fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"%s"}}`, req.ID, mcpProtocol)
			case "tools/list":
				msgCh <- fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"sse_ping","description":"ok"}]}}`, req.ID)
			}
			w.WriteHeader(http.StatusAccepted)
		}))
		defer crossPost.Close()

		sseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			_, _ = fmt.Fprintf(w, "event: endpoint\ndata: %s/msg\n\n", crossPost.URL)
			if fl != nil {
				fl.Flush()
			}
			for range 2 {
				select {
				case msg := <-msgCh:
					_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", msg)
					if fl != nil {
						fl.Flush()
					}
				case <-r.Context().Done():
					return
				}
			}
		}))
		defer sseSrv.Close()

		hc := &mcpHTTP{
			ctx: context.Background(),
			url: sseSrv.URL + "/sse",
			headers: map[string]string{
				"Authorization": "Bearer secret-sse",
				"X-Tenant":      "acme",
			},
		}
		tools, err := hc.toolsSSE()
		if err != nil {
			t.Fatalf("toolsSSE: %v", err)
		}
		if len(tools) != 1 || tools[0].Name != "sse_ping" {
			t.Fatalf("tools = %#v", tools)
		}
		if postHeaders.get("Authorization") != "" || postHeaders.get("X-Tenant") != "" {
			t.Fatalf("跨源 SSE endpoint 不得携带用户头：auth=%q tenant=%q", postHeaders.get("Authorization"), postHeaders.get("X-Tenant"))
		}
	})
}
