package chatpage

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/egoist/mygo"
)

func TestServePreviewSwarmDashboardSandboxAndCSP(t *testing.T) {
	sess := testPreview(t, previewDocument{kind: previewKindSwarmDash})
	defer sess.Destroy()

	req := httptest.NewRequest(http.MethodGet, sess.url, nil)
	rec := httptest.NewRecorder()
	servePreview(sess.callerPage(), rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET root status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); csp != chat.SwarmDashboardCSP {
		t.Fatalf("CSP = %q, want %q", csp, chat.SwarmDashboardCSP)
	}
	if !strings.Contains(rec.Body.String(), "__zetaSwarmUpdate") {
		t.Fatalf("dashboard HTML missing __zetaSwarmUpdate hook")
	}

	// 子路径一律 404，防止借助仪表盘源读任意文件
	subRec := httptest.NewRecorder()
	servePreview(sess.callerPage(), subRec, httptest.NewRequest(http.MethodGet, sess.url+"secret.txt", nil))
	if subRec.Code != http.StatusNotFound {
		t.Fatalf("subpath status = %d, want 404", subRec.Code)
	}

	// 跨页/跨源访问一律 403
	var otherPage mygo.Page
	crossRec := httptest.NewRecorder()
	servePreview(&otherPage, crossRec, httptest.NewRequest(http.MethodGet, sess.url, nil))
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("cross-page status = %d, want 403", crossRec.Code)
	}
}

func TestParseSwarmDashOpenMember(t *testing.T) {
	cases := []struct {
		raw    string
		wantID string
		wantOK bool
	}{
		{"zeta-action://open-member?id=conv-alpha-1", "conv-alpha-1", true},
		{"ZETA-ACTION://OPEN-MEMBER?id=sub%2F42", "sub/42", true},
		{"zeta-action://open-member?id=agent+1", "agent+1", true},
		{"zeta-action://open-member:8080?id=conv-1", "", false},
		{"zeta-action://user@open-member?id=conv-1", "", false},
		{"zeta-action://open-member/extra?id=conv-1", "", false},
		{"zeta-action://open-member?id=", "", false},
		{"zeta-action://other?id=conv-1", "", false},
		{"https://example.com/?id=conv-1", "", false},
		{"javascript:alert(1)", "", false},
	}
	for _, tc := range cases {
		id, ok := chat.ParseSwarmDashboardOpenMember(tc.raw)
		if ok != tc.wantOK || id != tc.wantID {
			t.Errorf("ParseSwarmDashboardOpenMember(%q) = (%q, %v), want (%q, %v)", tc.raw, id, ok, tc.wantID, tc.wantOK)
		}
	}
}

func TestSwarmDashboardLifecyclePushAndMemberNavigation(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)

	evalCh := make(chan string, 8)
	var created *fakePreviewWebView
	f.app.newWebView = func(opts mygo.WebViewOptions) (previewWebView, error) {
		wv := &fakePreviewWebView{opts: opts, evalCh: evalCh}
		created = wv
		return wv, nil
	}

	p := f.app.pane
	v := newSwarmView(f.app.scope.Child())
	v.dashboard = true
	p.pages.stack = append(p.pages.stack, subpage{swarm: v})

	f.app.ensureSwarmDashboard(p, v)
	if v.dash == nil || v.dash.err != nil || v.dash.sess == nil || created == nil {
		t.Fatalf("ensureSwarmDashboard failed: dash=%+v", v.dash)
	}
	if !created.opts.Page.Untrusted {
		t.Fatalf("Swarm dashboard WebView must be Untrusted")
	}

	// 页面加载完成前不推送，加载完成后推送 JSON 投影
	board := chat.SwarmBoard{
		Loaded: true,
		Rev:    1,
		Title:  "Alpha Swarm",
		Head:   5,
		Total:  1,
		Members: []chat.SwarmBoardMember{{
			SwarmBoardMember: coreapi.SwarmBoardMember{
				Name:           "worker-1",
				Role:           "worker",
				Model:          "gemini-neon",
				WorkspaceMode:  "share",
				Workspace:      "/repo/w1",
				Channels:       []string{"main"},
				Posts:          3,
				Status:         "working",
				ConversationID: "conv-worker-1",
			},
		}},
	}
	f.app.syncSwarmDashboard(v, board, 0, "zh-Hans", true)
	if len(created.evalCalls()) != 0 {
		t.Fatalf("eval should wait until OnDidFinishLoad")
	}

	created.triggerFinishLoad()
	f.tt.Frame()
	f.app.syncSwarmDashboard(v, board, 0, "zh-Hans", true)
	deadline := time.After(2 * time.Second)
	var matched string
	for matched == "" {
		select {
		case js := <-evalCh:
			if strings.Contains(js, "worker-1") {
				matched = js
			}
		case <-deadline:
			t.Fatalf("timed out waiting for dashboard EvalContext with worker-1; got %v", created.evalCalls())
		}
	}
	if !strings.Contains(matched, "window.__zetaSwarmUpdate") || !strings.Contains(matched, "gemini-neon") || !strings.Contains(matched, ", true);") {
		t.Fatalf("unexpected eval script: %s", matched)
	}

	// 非当前协同成员的 convID 必须被拦截，不能越权打开任意子对话
	foreignNav := created.triggerNavigate("zeta-action://open-member?id=conv-foreign", true)
	if !foreignNav.DefaultPrevented() {
		t.Fatal("foreign member navigation should call PreventDefault")
	}
	f.tt.Frame()
	if top := p.pages.stack[len(p.pages.stack)-1]; top.swarm != v {
		t.Fatalf("foreign member id should not navigate away from swarm, got stack top %+v", top)
	}

	// 点击成员触发 zeta-action://open-member?id=conv-worker-1 拦截跳转并打开原生子对话
	nav := created.triggerNavigate("zeta-action://open-member?id=conv-worker-1", true)
	if !nav.DefaultPrevented() {
		t.Fatal("zeta-action navigation should call PreventDefault")
	}
	f.tt.Frame()
	if top := p.pages.stack[len(p.pages.stack)-1]; top.agent == nil || top.agent.toolUseID != "conv-worker-1" {
		t.Fatalf("expected subagent page for conv-worker-1, got stack top %+v", top)
	}

	// 外部链接被阻断且新窗口返回 nil
	extNav := created.triggerNavigate("https://example.com/", true)
	if !extNav.DefaultPrevented() {
		t.Fatal("external navigation should be prevented")
	}
	if win := created.triggerWindowOpen("https://example.com/", true); win != nil {
		t.Fatal("window open should be blocked")
	}

	// 退出页面时销毁 WebView 会话
	f.app.back(p) // 关子对话
	f.app.back(p) // 关 swarm 页
	if _, destroyed := created.snapshot(); destroyed != 1 {
		t.Fatalf("destroyed = %d, want 1", destroyed)
	}
}

func TestSwarmDashboardUnavailableFallback(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)

	f.app.newWebView = func(mygo.WebViewOptions) (previewWebView, error) {
		return nil, errors.New("webview2 missing")
	}
	v := newSwarmView(f.app.scope.Child())
	f.app.ensureSwarmDashboard(f.app.pane, v)
	if v.dash == nil || v.dash.err == nil || !strings.Contains(v.dash.err.Error(), "webview2 missing") {
		t.Fatalf("expected unavailable error, got %+v", v.dash)
	}
}
