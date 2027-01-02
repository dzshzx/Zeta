package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/fastgui"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/openaiclient"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestFastGUIEndpointAndTestRPCOverServe(t *testing.T) {
	var seenAuth atomic.Value
	var seenEffort atomic.Value
	var seenMaxTokens atomic.Int64
	var mode atomic.Int32 // 0: normal OK, 1: reasoning length OK, 2: JSON 401 with secret, 3: HTML 502

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth.Store(r.Header.Get("Authorization"))
		body, _ := io.ReadAll(r.Body)
		var req struct {
			ReasoningEffort string `json:"reasoning_effort"`
			MaxTokens       int64  `json:"max_tokens"`
		}
		_ = json.Unmarshal(body, &req)
		seenEffort.Store(req.ReasoningEffort)
		seenMaxTokens.Store(req.MaxTokens)

		switch mode.Load() {
		case 1:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"","reasoning_content":"Thinking about OK..."}}]}`))
		case 2:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"invalid_api_key","message":"rejected key custom-fg-secret and sk-live-999999999999999999"}}`))
		case 3:
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`<html><body><h1>502 Bad Gateway</h1><p>proxy internal host 10.0.0.99</p></body></html>`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"OK"}}]}`))
		}
	}))
	defer srv.Close()

	var otherHits atomic.Int32
	otherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHits.Add(1)
		seenAuth.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"OK"}}]}`))
	}))
	defer otherSrv.Close()

	e, c := startOneShots(t)
	secret := "custom-fg-secret"

	// 1. 通过 system.save_fastgui_endpoint 新增端点（顶层不冲突 id）
	saveRes := result(c, "system.save_fastgui_endpoint",
		`"name":"Vision Primary",`+
			`"base_url":`+quoted(srv.URL+"/v1")+`,`+
			`"model":"qwen4-35b-a3b",`+
			`"reasoning_effort":"low",`+
			`"api_key":`+quoted(secret))
	rawSave, _ := json.Marshal(saveRes)
	if strings.Contains(string(rawSave), secret) {
		t.Fatalf("secret leaked in save_fastgui_endpoint response: %s", rawSave)
	}
	epID := asString(saveRes["fastgui_active_id"])
	if epID == "" {
		t.Fatalf("expected auto-activated fastgui_active_id: %v", saveRes)
	}

	// 2. 新建草稿直测（不传 endpoint_id）：支持思考模型 finish_reason=length && reasoning_content!=""
	mode.Store(1)
	draftRes := result(c, "system.test_fastgui",
		`"base_url":`+quoted(srv.URL+"/v1")+`,`+
			`"model":"qwen4-35b-a3b",`+
			`"reasoning_effort":"high",`+
			`"api_key":"draft-secret"`)
	if draftRes["ok"] != true {
		t.Fatalf("thinking draft test should succeed: %v", draftRes)
	}
	if got, _ := seenAuth.Load().(string); got != "Bearer draft-secret" {
		t.Fatalf("draft auth = %q, want Bearer draft-secret", got)
	}
	if got, _ := seenEffort.Load().(string); got != "high" {
		t.Fatalf("draft reasoning_effort = %q, want high", got)
	}
	if got := seenMaxTokens.Load(); got != 1024 {
		t.Fatalf("probe max_tokens = %d, want 1024", got)
	}

	// 3. 指定 endpoint_id 同源省略 api_key -> 沿用版本密钥与已存 reasoning_effort
	mode.Store(0)
	sameRes := result(c, "system.test_fastgui", `"endpoint_id":`+quoted(epID)+`,"base_url":`+quoted(srv.URL+"/v2"))
	if sameRes["ok"] != true {
		t.Fatalf("same-origin endpoint test failed: %v", sameRes)
	}
	if got, _ := seenAuth.Load().(string); got != "Bearer "+secret {
		t.Fatalf("same-origin endpoint test auth = %q, want Bearer %s", got, secret)
	}
	if got, _ := seenEffort.Load().(string); got != "low" {
		t.Fatalf("stored reasoning_effort = %q, want low", got)
	}

	// 4. 指定 endpoint_id 换源省略 api_key -> 拒绝并返回 errFastGUIOriginKeyRequired，绝不打目标服务器
	crossOmit := c.call("system.test_fastgui", `"endpoint_id":`+quoted(epID)+`,"base_url":`+quoted(otherSrv.URL+"/v1"))
	if crossOmit["ok"] != false || asString(crossOmit["code"]) != "errFastGUIOriginKeyRequired" {
		t.Fatalf("cross-origin omitted api_key expected errFastGUIOriginKeyRequired: %v", crossOmit)
	}
	if otherHits.Load() != 0 {
		t.Fatalf("cross-origin rejected test hit otherSrv %d times", otherHits.Load())
	}

	// 5. 指定 endpoint_id 换源显式 api_key="" -> 允许无密钥探测
	crossEmpty := result(c, "system.test_fastgui", `"endpoint_id":`+quoted(epID)+`,"base_url":`+quoted(otherSrv.URL+"/v1")+`,"api_key":""`)
	if crossEmpty["ok"] != true || otherHits.Load() != 1 {
		t.Fatalf("cross-origin empty api_key failed: res=%v hits=%d", crossEmpty, otherHits.Load())
	}
	if got, _ := seenAuth.Load().(string); got != "" {
		t.Fatalf("empty api_key sent Authorization header: %q", got)
	}

	// 6. 指定不存在 endpoint_id -> 报错 errFastGUIEndpointNotFound
	missingRes := c.call("system.test_fastgui", `"endpoint_id":"fg-does-not-exist"`)
	if missingRes["ok"] != false || asString(missingRes["code"]) != "errFastGUIEndpointNotFound" {
		t.Fatalf("missing endpoint_id expected errFastGUIEndpointNotFound: %v", missingRes)
	}

	// 7. JSON 错误安全提取 + 脱敏，非 JSON HTML 响应体丢弃不透出
	mode.Store(2)
	jsonErrRes := result(c, "system.test_fastgui", `"endpoint_id":`+quoted(epID))
	if jsonErrRes["ok"] != false {
		t.Fatalf("expected ok=false on 401: %v", jsonErrRes)
	}
	errMsg := asString(jsonErrRes["error"])
	if !strings.Contains(errMsg, "401") || !strings.Contains(errMsg, "invalid_api_key") {
		t.Fatalf("expected status + JSON error code in message: %q", errMsg)
	}
	if strings.Contains(errMsg, secret) || strings.Contains(errMsg, "sk-live-999999999999999999") {
		t.Fatalf("secret leaked in test_fastgui error: %q", errMsg)
	}

	mode.Store(3)
	htmlErrRes := result(c, "system.test_fastgui", `"endpoint_id":`+quoted(epID))
	if htmlErrRes["ok"] != false {
		t.Fatalf("expected ok=false on 502 HTML: %v", htmlErrRes)
	}
	htmlMsg := asString(htmlErrRes["error"])
	if !strings.Contains(htmlMsg, "502") || strings.Contains(htmlMsg, "<html") || strings.Contains(htmlMsg, "10.0.0.99") {
		t.Fatalf("non-JSON HTML body must be dropped from error: %q", htmlMsg)
	}

	// 8. 校验非法 reasoning_effort="max" 与含 query/fragment URL 均报错拒绝
	if r := c.call("system.test_fastgui", `"base_url":`+quoted(srv.URL+"/v1")+`,"model":"m1","reasoning_effort":"max"`); r["ok"] != false || asString(r["code"]) != "errFastGUIReasoningEffort" {
		t.Fatalf("max effort should be rejected: %v", r)
	}
	if r := c.call("system.test_fastgui", `"base_url":`+quoted(srv.URL+"/v1?k=1")+`,"model":"m1"`); r["ok"] != false || asString(r["code"]) != "errFastGUIBaseURL" {
		t.Fatalf("query base_url should be rejected: %v", r)
	}

	// 9. 删除磁盘密钥文件后，同源省略 api_key 探测 fail-closed 返回 {ok:false, error:...}
	keyFile := filepath.Join(filepath.Dir(e.Settings), "fastgui-keys", epID+"-v1")
	if err := os.Remove(keyFile); err != nil {
		t.Fatal(err)
	}
	missingKeyRes := result(c, "system.test_fastgui", `"endpoint_id":`+quoted(epID))
	if missingKeyRes["ok"] != false || asString(missingKeyRes["error"]) == "" {
		t.Fatalf("missing versioned key file should return ok=false with error: %v", missingKeyRes)
	}

	// 10. 通过 system.delete_fastgui_endpoint 删除端点并验证清空激活态
	delRes := result(c, "system.delete_fastgui_endpoint", `"endpoint_id":`+quoted(epID))
	if asString(delRes["fastgui_active_id"]) != "" {
		t.Fatalf("deleted active endpoint should clear fastgui_active_id: %v", delRes)
	}
}

func TestFastGUITestHandlerContextCancelAndDrain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store := sysops.NewSettingsStore(filepath.Join(dir, "settings.json"), "", nil)

	started := make(chan struct{}, 2)
	h := newFastGUITestHandler(store, func(ctx context.Context, _ openaiclient.ClientConfig) (fastgui.ProbeResult, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return fastgui.ProbeResult{}, ctx.Err()
	})

	// 1. Context 取消穿透
	reqCtx, reqCancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		res, err := h.RequestContext(reqCtx, nil, core.Request{
			Method: "system.test_fastgui",
			Raw:    json.RawMessage(`{"base_url":"https://api.example.com/v1","model":"m1","api_key":""}`),
		})
		if err != nil {
			errCh <- err
			return
		}
		tr, ok := res.(coreapi.FastGUITestResult)
		if !ok || tr.OK {
			errCh <- errors.New("expected ok=false on canceled fastgui probe")
			return
		}
		errCh <- nil
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("fastgui probe did not start")
	}
	reqCancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("canceled fastgui probe failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("RequestContext did not respond to cancellation")
	}

	// 2. 通过 core.Mux 验证 HandleAsync 跟踪、Idle() 与 Drain() 排空在途探测
	var m core.Mux
	m.HandleAsync("system.test_fastgui", h)
	res, err := m.Request(nil, core.Request{
		Method: "system.test_fastgui",
		Raw:    json.RawMessage(`{"base_url":"https://api.example.com/v1","model":"m1","api_key":""}`),
	})
	if err != nil || res != core.Later {
		t.Fatalf("expected core.Later from Mux.Request, got res=%v err=%v", res, err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("in-flight fastgui probe did not start")
	}
	if m.Idle() {
		t.Fatal("mux should report not idle while probe is active")
	}
	drainDone := make(chan struct{})
	go func() {
		m.Drain()
		close(drainDone)
	}()
	select {
	case <-drainDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Drain did not complete promptly")
	}
	if !m.Idle() {
		t.Fatal("mux should report idle after Drain")
	}
	if _, err := m.Request(nil, core.Request{
		Method: "system.test_fastgui",
		Raw:    json.RawMessage(`{"base_url":"https://api.example.com/v1","model":"m1","api_key":""}`),
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled after Mux.Drain, got %v", err)
	}
}

func TestFastGUIServiceOnChangeSyncAndPhoneHubIntegration(t *testing.T) {
	var srv1Turns atomic.Int32
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := srv1Turns.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[{"id":"tc1","type":"function","function":{"name":"screen","arguments":"{}"}}]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"完成于端点 A"}}]}`))
	}))
	defer srv1.Close()

	var srv2Turns atomic.Int32
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := srv2Turns.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"完成于端点 B"}}]}`))
			return
		}
		// 第二次请求给 srv2：先发起 screen 再阻塞在 wait，用于测关总开关取消在途任务
		if n == 2 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[{"id":"tc2","type":"function","function":{"name":"screen","arguments":"{}"}}]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[{"id":"tc3","type":"function","function":{"name":"wait","arguments":"{\"duration_ms\":5000}"}}]}}]}`))
	}))
	defer srv2.Close()

	e, c := startOneShots(t)
	paths, err := core.Locate(e.Home, e.Name)
	if err != nil {
		t.Fatal(err)
	}

	dial := func() (func() map[string]any, func(any)) {
		t.Helper()
		conn, _, err := core.DialAndHandshakeBefore(paths, time.Now().Add(core.StartWait))
		if err != nil {
			t.Fatalf("DialAndHandshake: %v", err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		br := bufio.NewReader(conn)
		send := func(v any) {
			t.Helper()
			b, _ := json.Marshal(v)
			if _, err := conn.Write(append(b, '\n')); err != nil {
				t.Fatalf("write: %v", err)
			}
		}
		readMap := func() map[string]any {
			t.Helper()
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			line, err := br.ReadBytes('\n')
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			var m map[string]any
			if err := json.Unmarshal(line, &m); err != nil {
				t.Fatalf("unmarshal %q: %v", line, err)
			}
			return m
		}
		return readMap, send
	}

	provRead, provSend := dial()
	provSend(map[string]any{
		"id":        "reg1",
		"method":    "phone.register",
		"device_id": "emu-1",
		"tools": []map[string]any{
			{"name": "screen", "inputSchema": map[string]any{"type": "object"}},
			{"name": "wait", "inputSchema": map[string]any{"type": "object"}},
			{"name": "release_gui", "inputSchema": map[string]any{"type": "object"}},
		},
	})
	if ok, _ := provRead()["ok"].(bool); !ok {
		t.Fatal("phone.register failed")
	}

	callerRead, callerSend := dial()
	callRunGUI := func(id, task string) {
		callerSend(map[string]any{
			"id":     id,
			"method": "phone.call",
			"message": map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"method":  "tools/call",
				"params": map[string]any{
					"name":      "run_gui_task",
					"arguments": map[string]any{"task": task},
				},
			},
		})
	}
	readCallReply := func() (string, bool, []map[string]any) {
		t.Helper()
		var progs []map[string]any
		for {
			m := callerRead()
			if m["type"] == "zeta_progress" {
				progs = append(progs, m)
				continue
			}
			res := m["result"].(map[string]any)
			resp := res["response"].(map[string]any)
			mcpRes := resp["result"].(map[string]any)
			isErr, _ := mcpRes["isError"].(bool)
			blk := mcpRes["content"].([]any)[0].(map[string]any)
			txt, _ := blk["text"].(string)
			return txt, isErr, progs
		}
	}

	// 1. 默认关闭时调用 run_gui_task 返回 isError=true
	callRunGUI("g0", "初始调用")
	if _, isErr, _ := readCallReply(); !isErr {
		t.Fatal("run_gui_task should fail when FastGUI is disabled")
	}

	// 2. 配置端点 A、端点 B 并开启总开关 + max_turns=6 -> 第二个 OnChange 监听器热更新 fastgui.Service
	epARes := result(c, "system.save_fastgui_endpoint",
		`"name":"Vision A","base_url":`+quoted(srv1.URL+"/v1")+`,"model":"m1","api_key":"key-a"`)
	epAID := asString(epARes["fastgui_active_id"])
	epBRes := result(c, "system.save_fastgui_endpoint",
		`"name":"Vision B","base_url":`+quoted(srv2.URL+"/v1")+`,"model":"m2","api_key":"key-b"`)
	var epBID string
	for _, raw := range asList(epBRes["fastgui_endpoints"]) {
		ep := asObj(raw)
		if asString(ep["name"]) == "Vision B" {
			epBID = asString(ep["id"])
		}
	}
	if epAID == "" || epBID == "" {
		t.Fatalf("missing endpoint ids: A=%q B=%q", epAID, epBID)
	}
	_ = result(c, "system.set_settings", `"fastgui_enabled":true,"fastgui_max_turns":6`)

	// 3. 通过 phonehub 跑通端点 A
	callRunGUI("g1", "在端点 A 执行")
	push1 := provRead()
	reqID1 := push1["request_id"].(string)
	rpcID1 := push1["message"].(map[string]any)["id"]
	provSend(map[string]any{
		"id":         "rp1",
		"method":     "phone.reply",
		"request_id": reqID1,
		"response":   map[string]any{"jsonrpc": "2.0", "id": rpcID1, "result": map[string]any{"content": []any{map[string]any{"type": "text", "text": "[0] Home"}}}},
	})
	provRead()
	pushRel1 := provRead()
	provSend(map[string]any{
		"id":         "rpRel1",
		"method":     "phone.reply",
		"request_id": pushRel1["request_id"],
		"response":   map[string]any{"jsonrpc": "2.0", "id": pushRel1["message"].(map[string]any)["id"], "result": map[string]any{"content": []any{map[string]any{"type": "text", "text": "released"}}}},
	})
	provRead()

	txt1, isErr1, progs1 := readCallReply()
	if isErr1 || !strings.Contains(txt1, "endpoint: Vision A") || !strings.Contains(txt1, "完成于端点 A") {
		t.Fatalf("unexpected run_gui_task on Vision A: isErr=%v txt=%q", isErr1, txt1)
	}
	if len(progs1) == 0 || int(progs1[0]["total"].(float64)) != 6 {
		t.Fatalf("expected progress with synced max_turns=6, got %v", progs1)
	}

	// 4. 删除端点 A 密钥文件并触发 OnChange -> ConfigError 生效，fail-closed 返回含切换备用指引的错误
	if err := os.Remove(filepath.Join(filepath.Dir(e.Settings), "fastgui-keys", epAID+"-v1")); err != nil {
		t.Fatal(err)
	}
	_ = result(c, "system.set_settings", `"fastgui_max_turns":7`)
	callRunGUI("g-miss-key", "缺密钥测试")
	txtMiss, isErrMiss, _ := readCallReply()
	if !isErrMiss || !strings.Contains(txtMiss, "切换备用") {
		t.Fatalf("missing key file should fail-closed with standby guidance, isErr=%v txt=%q", isErrMiss, txtMiss)
	}

	// 5. 切换激活端点到 Vision B -> 立即恢复并切至端点 B
	_ = result(c, "system.set_settings", `"fastgui_active_id":`+quoted(epBID))
	callRunGUI("g2", "在端点 B 执行")
	txt2, isErr2, _ := readCallReply()
	if isErr2 || !strings.Contains(txt2, "endpoint: Vision B") || !strings.Contains(txt2, "完成于端点 B") {
		t.Fatalf("expected Vision B reply after active switch, isErr=%v txt=%q", isErr2, txt2)
	}

	// 6. 在途任务期间关闭总开关（fastgui_enabled: false）-> 立即取消在途任务并触发兜底 release_gui
	callRunGUI("g3", "总开关关闭取消")
	pScreen := provRead()
	provSend(map[string]any{
		"id":         "rp-s3",
		"method":     "phone.reply",
		"request_id": pScreen["request_id"],
		"response":   map[string]any{"jsonrpc": "2.0", "id": pScreen["message"].(map[string]any)["id"], "result": map[string]any{"content": []any{map[string]any{"type": "text", "text": "[0] Ok"}}}},
	})
	provRead()
	pWait := provRead()
	if pWait["message"].(map[string]any)["params"].(map[string]any)["name"] != "wait" {
		t.Fatalf("expected wait step, got %v", pWait)
	}

	_ = result(c, "system.set_settings", `"fastgui_enabled":false`)

	var sawWaitCancel bool
	var relReqID string
	var relRPCID any
	for !sawWaitCancel || relReqID == "" {
		msg := provRead()
		switch msg["type"] {
		case "phone.cancel":
			if msg["request_id"] == pWait["request_id"] {
				sawWaitCancel = true
			}
		case "phone.call":
			if msg["message"].(map[string]any)["params"].(map[string]any)["name"] == "release_gui" {
				relReqID = msg["request_id"].(string)
				relRPCID = msg["message"].(map[string]any)["id"]
			}
		}
	}
	provSend(map[string]any{
		"id":         "rp-rel3",
		"method":     "phone.reply",
		"request_id": relReqID,
		"response":   map[string]any{"jsonrpc": "2.0", "id": relRPCID, "result": map[string]any{"content": []any{map[string]any{"type": "text", "text": "released"}}}},
	})
	provRead()

	txt3, isErr3, _ := readCallReply()
	if !isErr3 || !strings.Contains(txt3, "status: cancelled") {
		t.Fatalf("disabling master switch should cancel in-flight task, isErr=%v txt=%q", isErr3, txt3)
	}
}

func TestFastGUIServiceInitSyncAndMuxDrain(t *testing.T) {
	var seenAuth atomic.Value
	var turn atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		switch turn.Add(1) {
		case 1:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[{"id":"tc1","type":"function","function":{"name":"screen","arguments":"{}"}}]}}]}`))
		default:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[{"id":"tc2","type":"function","function":{"name":"wait","arguments":"{\"duration_ms\":5000}"}}]}}]}`))
		}
	}))
	defer srv.Close()

	// 先落盘启用态配置和版本密钥，再初始化 newCoreHandler 验证启动时同步一次。
	e := testEnv(t)
	preStore := sysops.NewSettingsStore(e.Settings, e.Idle, e.DetectDefaultHarness)
	key := "init-sync-secret"
	if _, _, err := preStore.SaveFastGUIEndpoint(sysops.FastGUIEndpointInput{
		Name:     "Init Primary",
		BaseURL:  srv.URL + "/v1",
		Model:    "m-init",
		APIKey:   &key,
		Activate: true,
	}); err != nil {
		t.Fatal(err)
	}
	enabled := true
	if _, _, err := preStore.Update(sessionproto.CoreSettingsPatch{FastGUIEnabled: &enabled}); err != nil {
		t.Fatal(err)
	}

	h := newCoreHandler(e, fastWatch)
	paths, err := core.Locate(e.Home, e.Name)
	if err != nil {
		t.Fatal(err)
	}
	coreSrv, err := core.Listen(paths, core.Info{Build: 1, Version: "test", Protocol: core.Protocol})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan error, 1)
	go func() { serveDone <- coreSrv.Serve(ctx, h, time.Minute) }()
	t.Cleanup(func() {
		cancel()
		<-serveDone
	})

	dial := func() (func() map[string]any, func(any)) {
		t.Helper()
		conn, _, err := core.DialAndHandshakeBefore(paths, time.Now().Add(core.StartWait))
		if err != nil {
			t.Fatalf("DialAndHandshake: %v", err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		br := bufio.NewReader(conn)
		return func() map[string]any {
				t.Helper()
				_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
				line, err := br.ReadBytes('\n')
				if err != nil {
					t.Fatalf("read: %v", err)
				}
				var m map[string]any
				if err := json.Unmarshal(line, &m); err != nil {
					t.Fatalf("unmarshal %q: %v", line, err)
				}
				return m
			}, func(v any) {
				t.Helper()
				b, _ := json.Marshal(v)
				if _, err := conn.Write(append(b, '\n')); err != nil {
					t.Fatalf("write: %v", err)
				}
			}
	}

	provRead, provSend := dial()
	provSend(map[string]any{
		"id":        "r1",
		"method":    "phone.register",
		"device_id": "d-init",
		"tools": []map[string]any{
			{"name": "screen", "inputSchema": map[string]any{"type": "object"}},
			{"name": "wait", "inputSchema": map[string]any{"type": "object"}},
			{"name": "release_gui", "inputSchema": map[string]any{"type": "object"}},
		},
	})
	if ok, _ := provRead()["ok"].(bool); !ok {
		t.Fatal("phone.register failed")
	}

	_, callerSend := dial()
	callerSend(map[string]any{
		"id":      "init-call",
		"method":  "phone.call",
		"message": map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "run_gui_task", "arguments": map[string]any{"task": "init sync drain"}}},
	})

	p1 := provRead()
	if got, _ := seenAuth.Load().(string); got != "Bearer "+key {
		t.Fatalf("initial sync auth = %q, want Bearer %s", got, key)
	}
	if h.Idle() {
		t.Fatal("core handler Idle() must be false while run_gui_task is active")
	}
	provSend(map[string]any{
		"id":         "rp1",
		"method":     "phone.reply",
		"request_id": p1["request_id"],
		"response":   map[string]any{"jsonrpc": "2.0", "id": p1["message"].(map[string]any)["id"], "result": map[string]any{"content": []any{map[string]any{"type": "text", "text": "[0] Ready"}}}},
	})
	provRead()

	// 第 2 步 wait 在途时触发 core.Drainer.Drain()
	pWait := provRead()
	drainer, ok := h.(core.Drainer)
	if !ok {
		t.Fatal("newCoreHandler must implement core.Drainer")
	}
	drainDone := make(chan struct{})
	go func() {
		drainer.Drain()
		close(drainDone)
	}()

	var sawCancel bool
	var relReqID string
	var relRPCID any
	for !sawCancel || relReqID == "" {
		m := provRead()
		switch m["type"] {
		case "phone.cancel":
			if m["request_id"] == pWait["request_id"] {
				sawCancel = true
			}
		case "phone.call":
			if m["message"].(map[string]any)["params"].(map[string]any)["name"] == "release_gui" {
				relReqID = m["request_id"].(string)
				relRPCID = m["message"].(map[string]any)["id"]
			}
		}
	}
	provSend(map[string]any{
		"id":         "rp-rel",
		"method":     "phone.reply",
		"request_id": relReqID,
		"response":   map[string]any{"jsonrpc": "2.0", "id": relRPCID, "result": map[string]any{"content": []any{map[string]any{"type": "text", "text": "released"}}}},
	})
	provRead()

	select {
	case <-drainDone:
	case <-time.After(3 * time.Second):
		t.Fatal("core handler Drain did not complete after fallback release_gui")
	}
	if !h.Idle() {
		t.Fatal("core handler Idle() must be true after Drain")
	}
}

func TestFastGUICorruptSettingsPreservesConfigErrorAndGentleDegrade(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := sysops.NewSettingsStore(settingsPath, "", nil)

	// 1. 启动路径 newFastGUIService 遇到 settings.json 损坏时必须透出 ConfigError
	initSvc := newFastGUIService(store)
	if initSvc.Config().ConfigError == "" {
		t.Fatalf("newFastGUIService must surface ConfigError when settings.json is unreadable, got %+v", initSvc.Config())
	}

	// 2. 热更新路径 syncFastGUIService 在已知 next.FastGUIEnabled==true 且读盘失败时，
	//    必须保留 Enabled=true、MaxTurns/StandbyCount 与 ConfigError，且不得取消在途任务。
	liveSvc := fastgui.NewService(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep-live",
		EndpointName: "Live",
		BaseURL:      "http://127.0.0.1:1/v1",
		Model:        "m1",
	})
	next := sessionproto.CoreSettings{
		FastGUIEnabled:  true,
		FastGUIMaxTurns: 33,
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{ID: "ep-live", Name: "Live", BaseURL: "http://127.0.0.1:1/v1", Model: "m1"},
			{ID: "ep-b", Name: "Standby", BaseURL: "http://127.0.0.1:2/v1", Model: "m2"},
		},
		FastGUIActiveID: "ep-live",
	}
	syncFastGUIService(store, liveSvc, next)
	got := liveSvc.Config()
	if !got.Enabled {
		t.Fatalf("syncFastGUIService must keep Enabled=true on settings read error, got %+v", got)
	}
	if got.ConfigError == "" || !strings.Contains(got.ConfigError, "切换备用") {
		t.Fatalf("syncFastGUIService must preserve ConfigError with standby guidance on settings read error, got %+v", got)
	}
	if got.MaxTurns != next.EffectiveFastGUIMaxTurns() || got.StandbyCount != next.FastGUIStandbyCount() {
		t.Fatalf("syncFastGUIService must keep MaxTurns=%d StandbyCount=%d, got %+v",
			next.EffectiveFastGUIMaxTurns(), next.FastGUIStandbyCount(), got)
	}
}

func TestFastGUIOnChangeSyncsFailoverPool(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"OK"}}]}`))
	}))
	defer srv.Close()

	e, c := startOneShots(t)
	epA := result(c, "system.save_fastgui_endpoint",
		`"name":"Main","base_url":`+quoted(srv.URL+"/v1")+`,"model":"m1","api_key":"k-main","activate":true`)
	epAID := asString(epA["fastgui_active_id"])
	epB := result(c, "system.save_fastgui_endpoint",
		`"name":"Bak","base_url":`+quoted(srv.URL+"/v1")+`,"model":"m2","api_key":"k-bak","allow_failover":true`)
	var bakID string
	for _, raw := range asList(epB["fastgui_endpoints"]) {
		ep := asObj(raw)
		if asString(ep["name"]) == "Bak" {
			bakID = asString(ep["id"])
			if ep["allow_failover"] != true {
				t.Fatalf("expected allow_failover=true persisted on Bak: %v", ep)
			}
		}
	}
	if epAID == "" || bakID == "" {
		t.Fatalf("missing ids: main=%q bak=%q", epAID, bakID)
	}

	// 验证 readFastGUIServiceConfig 把备用池喂给 fastgui.Service
	store := sysops.NewSettingsStore(e.Settings, e.Idle, e.DetectDefaultHarness)
	sc := readFastGUIServiceConfig(store, nil)
	if len(sc.FailoverEndpoints) != 1 || sc.FailoverEndpoints[0].EndpointID != bakID || sc.FailoverEndpoints[0].APIKey != "k-bak" {
		t.Fatalf("readFastGUIServiceConfig failover pool unexpected: %+v", sc.FailoverEndpoints)
	}

	// 验证 system.test_fastgui 返回非零 latency_ms
	testRes := result(c, "system.test_fastgui", `"endpoint_id":`+quoted(epAID))
	if testRes["ok"] != true {
		t.Fatalf("test_fastgui failed: %v", testRes)
	}
	var lat int64
	switch v := testRes["latency_ms"].(type) {
	case json.Number:
		lat, _ = v.Int64()
	case float64:
		lat = int64(v)
	}
	if lat < 1 {
		t.Fatalf("expected latency_ms >= 1 in test_fastgui reply, got %v", testRes)
	}
}
