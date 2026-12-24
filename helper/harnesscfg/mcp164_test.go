package harnesscfg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/locales"
)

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
	var gotHeaders http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header.Clone()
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
	if gotHeaders.Get("X-Custom") != "kept" {
		t.Fatalf("有效自定义头应保留：got %q", gotHeaders.Get("X-Custom"))
	}
	for _, blocked := range []string{"Keep-Alive", "TE", "Upgrade", "X-Bad-Value", "X-Too-Large", "X-Injected"} {
		if gotHeaders.Get(blocked) != "" {
			t.Errorf("非法或 framing 请求头 %q 不得发出，实际=%q", blocked, gotHeaders.Get(blocked))
		}
	}
}

func TestMCPHTTPRedirectHardening(t *testing.T) {
	t.Run("https_to_http_downgrade_blocked", func(t *testing.T) {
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
		if _, err := hc.tools(); err == nil {
			t.Fatal("https -> http 降级重定向必须被拦截")
		}
	})

	t.Run("cross_origin_strips_custom_and_session_headers_same_origin_keeps_them", func(t *testing.T) {
		var crossHeaders http.Header
		crossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			crossHeaders = r.Header.Clone()
			serveMockMCP(w, r, nil, nil)
		}))
		defer crossSrv.Close()

		var sameHeaders http.Header
		originSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/to-cross":
				http.Redirect(w, r, crossSrv.URL+"/mcp", http.StatusTemporaryRedirect)
			case "/to-same":
				http.Redirect(w, r, "/final", http.StatusTemporaryRedirect)
			case "/final":
				sameHeaders = r.Header.Clone()
				serveMockMCP(w, r, nil, nil)
			}
		}))
		defer originSrv.Close()

		hcCross := &mcpHTTP{
			ctx:     context.Background(),
			url:     originSrv.URL + "/to-cross",
			session: "sess-secret",
			headers: map[string]string{
				"Authorization": "Bearer secret-tok",
				"X-Tenant":      "acme",
			},
		}
		if _, err := hcCross.tools(); err != nil {
			t.Fatalf("cross-origin redirect tools: %v", err)
		}
		if crossHeaders.Get("Authorization") != "" || crossHeaders.Get("X-Tenant") != "" || crossHeaders.Get("Mcp-Session-Id") != "" {
			t.Fatalf("跨源重定向必须剥离自定义、认证与会话头：auth=%q tenant=%q sess=%q",
				crossHeaders.Get("Authorization"), crossHeaders.Get("X-Tenant"), crossHeaders.Get("Mcp-Session-Id"))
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
		if sameHeaders.Get("Authorization") != "Bearer secret-tok" || sameHeaders.Get("X-Tenant") != "acme" {
			t.Fatalf("同源重定向应保留自定义与认证头：auth=%q tenant=%q", sameHeaders.Get("Authorization"), sameHeaders.Get("X-Tenant"))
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
		err := error(nil)
		_, err = hc.toolsSSE()
		if err == nil {
			t.Fatal("https SSE 返回 http endpoint 必须被拒绝")
		}
		if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgMcpBadEndpoint" {
			t.Fatalf("期望 cfgMcpBadEndpoint，实际 %v", err)
		}
	})

	t.Run("cross_origin_sse_endpoint_strips_user_headers", func(t *testing.T) {
		msgCh := make(chan string, 4)
		var postHeaders http.Header
		crossPost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			postHeaders = r.Header.Clone()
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
		if postHeaders.Get("Authorization") != "" || postHeaders.Get("X-Tenant") != "" {
			t.Fatalf("跨源 SSE endpoint 不得携带用户头：auth=%q tenant=%q", postHeaders.Get("Authorization"), postHeaders.Get("X-Tenant"))
		}
	})
}
