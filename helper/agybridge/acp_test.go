package agybridge

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/locales"
)

func TestAgyVersionAtLeast(t *testing.T) {
	for _, c := range []struct {
		version string
		want    bool
	}{
		{"1.5.1", true},
		{"1.5.19", true},
		{"1.6.0", true},
		{"2.0.0-beta", true},
		{"agy version 1.5.19", true},
		{"1.5.0", false},
		{"1.4.99", false},
		{"0.9.9", false},
		{"1.5", false},
		{"", false},
	} {
		if got := agyVersionAtLeast(c.version, minAgyVersion); got != c.want {
			t.Errorf("agyVersionAtLeast(%q) = %v，应为 %v", c.version, got, c.want)
		}
	}
}

// fakeInitAgy 写一个只答 initialize 的假 agy：把收到的请求记进 req 文件，应答的 result 是 result。
func fakeInitAgy(t *testing.T, result string) (bin, req string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, "fake-agy-init.sh")
	req = filepath.Join(dir, "init.json")
	script := `#!/usr/bin/env bash
IFS= read -r line
printf '%s\n' "$line" > ` + req + `
id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
printf '{"jsonrpc":"2.0","id":%s,"result":` + result + `}\n' "$id"
cat > /dev/null
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, req
}

func TestInitializeReportsZetaAndChecksVersion(t *testing.T) {
	for _, c := range []struct {
		name, result, code string
	}{
		{"够新", `{"protocolVersion":1,"agentInfo":{"name":"agy","version":"1.5.19"}}`, ""},
		{"太旧", `{"protocolVersion":1,"agentInfo":{"name":"agy","version":"1.5.0"}}`, "errAgyTooOld"},
		{"没报版本", `{"protocolVersion":1}`, "errAgyVersionUnknown"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin, req := fakeInitAgy(t, c.result)
			acp, err := startACP(bin, "", t.TempDir(), nil, "", false, io.Discard, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer acp.close()
			_, err = acp.initialize("test", map[string]any{"terminal": false})
			var le *locales.Error
			switch {
			case c.code == "" && err != nil:
				t.Fatalf("应握手成功，却出错：%v", err)
			case c.code != "" && (!errors.As(err, &le) || le.Code() != c.code):
				t.Fatalf("应出错 %s，实际：%v", c.code, err)
			}
			sent, err := os.ReadFile(req)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(sent), `"clientInfo":{"name":"Zeta"`) {
				t.Fatalf("握手没报 Zeta 的名字：%s", sent)
			}
		})
	}
}

func TestACPCallTimeoutAndRecovery(t *testing.T) {
	oldNew, oldCfg, oldClose := rpcTimeoutSessionOpen, rpcTimeoutSetConfig, rpcTimeoutSessionClose
	rpcTimeoutSessionOpen = 60 * time.Millisecond
	rpcTimeoutSetConfig = 60 * time.Millisecond
	rpcTimeoutSessionClose = 60 * time.Millisecond
	t.Cleanup(func() {
		rpcTimeoutSessionOpen = oldNew
		rpcTimeoutSetConfig = oldCfg
		rpcTimeoutSessionClose = oldClose
	})

	toAgy, fromBridge := io.Pipe()
	fromAgy, toBridge := io.Pipe()
	t.Cleanup(func() {
		_ = fromBridge.Close()
		_ = toBridge.Close()
		_ = toAgy.Close()
		_ = fromAgy.Close()
	})

	c := newACPClient(nil, fromBridge, fromAgy, nil, nil)
	rd := bufio.NewReader(toAgy)

	// 1) session/new、session/fork、session/set_config_option、session/close 在对端无响应时都应按超时返回，不永久阻塞
	for _, method := range []string{"session/new", "session/fork", "session/set_config_option", "session/close"} {
		reqCh := make(chan string, 1)
		go func() {
			line, _ := rd.ReadString('\n')
			reqCh <- line
		}()
		_, err := c.call(method, map[string]any{"sessionId": "s1"})
		if err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("%s 应超时报错，实际：%v", method, err)
		}
		line := <-reqCh
		if !strings.Contains(line, `"method":"`+method+`"`) {
			t.Fatalf("发给 agy 的请求 = %q，期望 method=%s", line, method)
		}
		// 模拟迟到应答：不应阻塞 readLoop，也不应破坏后续调用
		var req struct {
			ID json.RawMessage `json:"id"`
		}
		if json.Unmarshal([]byte(line), &req) == nil {
			_, _ = io.WriteString(toBridge, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{}}`+"\n")
		}
	}

	// 2) 超时并清理 pending 后，后续正常 RPC 仍可正常完成
	go func() {
		line, err := rd.ReadString('\n')
		if err != nil {
			return
		}
		var req struct {
			ID json.RawMessage `json:"id"`
		}
		if json.Unmarshal([]byte(line), &req) == nil {
			_, _ = io.WriteString(toBridge, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"ok":true}}`+"\n")
		}
	}()
	raw, err := c.call("session/set_config_option", map[string]any{"sessionId": "s1", "configId": "mode", "value": "auto"})
	if err != nil || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("超时后的正常 RPC 应成功，实际 raw=%s err=%v", raw, err)
	}
}

func TestACPCallPromptHasNoDefaultTimeout(t *testing.T) {
	if d := defaultRPCTimeout("session/prompt"); d != 0 {
		t.Fatalf("session/prompt 不应设默认超时，实际 %s", d)
	}
	for _, m := range []string{"initialize", "session/new", "session/resume", "session/fork", "session/set_config_option", "session/close"} {
		if d := defaultRPCTimeout(m); d <= 0 {
			t.Fatalf("%s 应设正数超时，实际 %s", m, d)
		}
	}
}

func TestEnsureSessionTimeoutReapsLateEmptySessionAndCooldown(t *testing.T) {
	origOpen := rpcTimeoutSessionOpen
	origClose := rpcTimeoutSessionClose
	origCooldown := sessionOpenFailCooldown
	rpcTimeoutSessionOpen = 50 * time.Millisecond
	rpcTimeoutSessionClose = 500 * time.Millisecond
	sessionOpenFailCooldown = 400 * time.Millisecond
	t.Cleanup(func() {
		rpcTimeoutSessionOpen = origOpen
		rpcTimeoutSessionClose = origClose
		sessionOpenFailCooldown = origCooldown
	})

	fromBridge, toACP := io.Pipe()
	fromACP, toBridge := io.Pipe()
	t.Cleanup(func() {
		_ = fromBridge.Close()
		_ = toACP.Close()
		_ = fromACP.Close()
		_ = toBridge.Close()
	})

	acp := newACPClient(nil, toACP, fromACP, nil, nil)
	agyDir := t.TempDir()
	sid := "071e239d-8eb4-4d60-b94c-595f9b62bc5e"
	dbPath := filepath.Join(agyDir, "conversations", sid+".db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatalf("mkdir conversations: %v", err)
	}
	if err := os.WriteFile(dbPath, []byte("empty"), 0o600); err != nil {
		t.Fatalf("write empty db: %v", err)
	}

	b := &bridge{
		acp:    acp,
		agyDir: agyDir,
		opts:   RunOptions{Cwd: t.TempDir()},
		events: bridgekit.NewEventQueue(),
	}
	t.Cleanup(func() { b.events.Close() })

	rd := bufio.NewReader(fromBridge)
	newReqCh := make(chan string, 2)
	closeReqCh := make(chan string, 1)
	go func() {
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				return
			}
			if strings.Contains(line, `"method":"session/new"`) {
				newReqCh <- line
			} else if strings.Contains(line, `"method":"session/close"`) {
				closeReqCh <- line
				var req struct {
					ID json.RawMessage `json:"id"`
				}
				if json.Unmarshal([]byte(line), &req) == nil {
					_, _ = io.WriteString(toBridge, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{}}`+"\n")
				}
			}
		}
	}()

	// 第 1 次 ensureSession 超时。
	err := b.ensureSession()
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("第 1 次 ensureSession 应超时，实际：%v", err)
	}
	firstLine := <-newReqCh

	// 冷却期内第 2 次 ensureSession 应直接复用错误，不再发第二个 session/new。
	err2 := b.ensureSession()
	if err2 == nil || !strings.Contains(err2.Error(), "timed out") {
		t.Fatalf("冷却期内 ensureSession 应直接返回超时错误，实际：%v", err2)
	}
	select {
	case extra := <-newReqCh:
		t.Fatalf("冷却期内不应发出第二个 session/new：%s", extra)
	case <-time.After(60 * time.Millisecond):
	}

	// 模拟第 1 次 session/new 晚到返回 sessionId：应自动补发 session/close 并删掉空库。
	var req struct {
		ID json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal([]byte(firstLine), &req); err != nil {
		t.Fatalf("unmarshal session/new: %v", err)
	}
	_, _ = io.WriteString(toBridge, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"sessionId":"`+sid+`"}}`+"\n")

	select {
	case closeLine := <-closeReqCh:
		if !strings.Contains(closeLine, sid) {
			t.Fatalf("session/close 应携带晚到 sessionId %s，实际：%s", sid, closeLine)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("未收到晚到会话的 session/close 清理请求")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, statErr := os.Stat(agystore.TranscriptPath(agyDir, sid)); os.IsNotExist(statErr) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("晚到空会话文件未被清理：%s", dbPath)
}
