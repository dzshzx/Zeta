package agybridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

func TestAgyVersionAtLeast(t *testing.T) {
	for _, c := range []struct {
		version string
		want    bool
	}{
		{"1.5.28", true},
		{"1.5.29", true},
		{"1.6.0", true},
		{"2.0.0-beta", true},
		{"agy version 1.5.28", true},
		{"1.5.27", false},
		{"1.5.1", false},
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

func TestInitializeReportsZetaAndChecksVersion(t *testing.T) {
	for _, c := range []struct {
		name, result, code string
	}{
		{"够新", `{"protocolVersion":1,"agentInfo":{"name":"Antigravity ACP Server","version":"1.5.28"}}`, ""},
		{"太旧", `{"protocolVersion":1,"agentInfo":{"name":"Antigravity ACP Server","version":"1.5.27"}}`, "errAgyTooOld"},
		{"没报版本", `{"protocolVersion":1}`, "errAgyVersionUnknown"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srvR, cliW := io.Pipe()
			cliR, srvW := io.Pipe()
			t.Cleanup(func() {
				_ = cliW.Close()
				_ = srvW.Close()
				_ = srvR.Close()
				_ = cliR.Close()
			})

			acp := bridgekit.NewClient(cliW, cliR, acpClientConfig(nil, nil))
			defer acp.Close()

			sentCh := make(chan string, 1)
			go func() {
				line, err := bufio.NewReader(srvR).ReadString('\n')
				if err != nil {
					return
				}
				sentCh <- line
				var req bridgekit.RPCMessage
				if json.Unmarshal([]byte(line), &req) == nil {
					_, _ = io.WriteString(srvW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":`+c.result+`}`+"\n")
				}
			}()

			_, err := initializeACP(acp, "test", map[string]any{"terminal": false})
			var le *locales.Error
			switch {
			case c.code == "" && err != nil:
				t.Fatalf("应握手成功，却出错：%v", err)
			case c.code != "" && (!errors.As(err, &le) || le.Code() != c.code):
				t.Fatalf("应出错 %s，实际：%v", c.code, err)
			}
			sent := <-sentCh
			if !strings.Contains(sent, `"clientInfo":{"name":"Zeta"`) {
				t.Fatalf("握手没报 Zeta 的名字：%s", sent)
			}
		})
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

func TestEnsureSessionCoalescesInFlightAndReapsLateEmptySession(t *testing.T) {
	origOpen := rpcTimeoutSessionOpen
	origClose := rpcTimeoutSessionClose
	rpcTimeoutSessionOpen = 80 * time.Millisecond
	rpcTimeoutSessionClose = 500 * time.Millisecond
	t.Cleanup(func() {
		rpcTimeoutSessionOpen = origOpen
		rpcTimeoutSessionClose = origClose
	})

	fromBridge, toACP := io.Pipe()
	fromACP, toBridge := io.Pipe()
	t.Cleanup(func() {
		_ = fromBridge.Close()
		_ = toACP.Close()
		_ = fromACP.Close()
		_ = toBridge.Close()
	})

	acp := bridgekit.NewClient(toACP, fromACP, acpClientConfig(nil, nil))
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
		Runtime: bridgekit.NewRuntime(context.Background(), io.Discard),
		acp:     acp,
		agyDir:  agyDir,
		opts:    RunOptions{Options: bridgekit.Options{Cwd: t.TempDir()}},
	}
	b.StartQueues()
	t.Cleanup(func() { b.CloseQueues() })

	rd := bufio.NewReader(fromBridge)
	newReqCh := make(chan string, 4)
	closeReqCh := make(chan string, 2)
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
				var req bridgekit.RPCMessage
				if json.Unmarshal([]byte(line), &req) == nil {
					_, _ = io.WriteString(toBridge, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{}}`+"\n")
				}
			}
		}
	}()

	// 1) 两个并发 ensureSession 应合并为单次 session/new，同收超时错误，不起第二个 worker。
	errCh := make(chan error, 2)
	go func() { errCh <- b.ensureSession() }()
	firstLine := <-newReqCh
	go func() { errCh <- b.ensureSession() }()

	for i := 0; i < 2; i++ {
		if err := <-errCh; err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("并发 ensureSession #%d 应返回超时，实际：%v", i+1, err)
		}
	}
	select {
	case extra := <-newReqCh:
		t.Fatalf("并发在途时不应发出第二个 session/new：%s", extra)
	default:
	}

	// 2) 失败结束后用户立即重发，应立刻发起新的 session/new（不再被冷却期拦截）。
	go func() { errCh <- b.ensureSession() }()
	select {
	case <-newReqCh:
	case <-time.After(time.Second):
		t.Fatal("失败结束后再次调用 ensureSession 应立即发起新的 session/new")
	}
	<-errCh

	// 3) 模拟第 1 次 session/new 晚到返回 sessionId：应自动补发 session/close 并删掉空库。
	var req bridgekit.RPCMessage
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
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, statErr := os.Stat(agystore.TranscriptPath(agyDir, sid)); !os.IsNotExist(statErr) {
		t.Fatalf("晚到空会话文件未被清理：%s", dbPath)
	}
}

func TestReapLateOpenedSessionPreservesForkSource(t *testing.T) {
	agyDir := t.TempDir()
	srcID := "6a483348-5ffe-4ab4-93cb-04352cfcfb1b"
	srcPath := filepath.Join(agyDir, "conversations", srcID+".db")
	if err := os.MkdirAll(filepath.Dir(srcPath), 0o755); err != nil {
		t.Fatalf("mkdir conversations: %v", err)
	}
	if err := os.WriteFile(srcPath, []byte("source"), 0o600); err != nil {
		t.Fatalf("write source db: %v", err)
	}
	b := &bridge{agyDir: agyDir}
	b.reapLateOpenedSession(bridgekit.RPCMessage{Result: json.RawMessage(`{"sessionId":"` + srcID + `"}`)}, "session/fork", srcID)
	if _, err := os.Stat(srcPath); err != nil {
		t.Fatalf("session/fork 返回源会话号时不应删除源文件：%v", err)
	}
}

// 一轮回答到一半 agy 退出了：桥不等标准输入关闭，以退出码 1 结束，已经收到的那半句照常转出去。
func TestBridgeExitsWhenAgyDiesMidTurn(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	exitCh := make(chan int, 1)
	go func() {
		exitCh <- h.b.WaitExit(h.b.acpDone())
	}()

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "hi"}}}})
	h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": testQueueSID,
			"update":    map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "half"}},
		},
	})
	h.waitOut("半句回答", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return strings.Contains(string(b), `"text":"half"`)
	})

	// 关闭 ACP 输出端模拟子进程崩溃
	h.closeACPWriter()
	select {
	case code := <-exitCh:
		if code != 1 {
			t.Fatalf("agy 中途退出后桥的退出码 %d，应为 1", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("agy 中途退出后桥没有结束")
	}
}

// TestLiveAgyACPHandshake 使用空白隔离 HOME 启动真实 agy acp 做免登录 initialize 握手，核对版本号、能力声明与认证方式。
func TestLiveAgyACPHandshake(t *testing.T) {
	agyBin := harness.RequireLiveCLI(t, "agy", "ZETA_AGY_VERSION")

	tmpHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmpHome, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(tmpHome, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmpHome, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmpHome, ".local", "state"))
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")

	acp, err := startACP(agyBin, tmpHome, tmpHome, nil, "", false, io.Discard, nil, nil)
	if err != nil {
		t.Fatalf("startACP: %v", err)
	}
	defer acp.Close()

	raw, err := initializeACP(acp, "test", map[string]any{
		"fs":       map[string]any{"readTextFile": false, "writeTextFile": false},
		"terminal": false,
	})
	if err != nil {
		t.Fatalf("live agy initialize failed: %v", err)
	}

	var initRes struct {
		ProtocolVersion   int `json:"protocolVersion"`
		AgentCapabilities struct {
			LoadSession bool `json:"loadSession"`
			Meta        struct {
				Antigravity struct {
					TurnUsage bool `json:"turnUsage"`
				} `json:"antigravity"`
			} `json:"_meta"`
		} `json:"agentCapabilities"`
		AgentInfo struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"agentInfo"`
		AuthMethods []struct {
			ID string `json:"id"`
		} `json:"authMethods"`
	}
	if err := json.Unmarshal(raw, &initRes); err != nil {
		t.Fatalf("unmarshal live initialize response: %v (%s)", err, raw)
	}
	if initRes.ProtocolVersion != 1 {
		t.Fatalf("protocolVersion = %d, want 1 (%s)", initRes.ProtocolVersion, raw)
	}
	if initRes.AgentInfo.Name == "" || initRes.AgentInfo.Version == "" {
		t.Fatalf("missing agentInfo in %s", raw)
	}
	if !initRes.AgentCapabilities.LoadSession {
		t.Fatalf("expected agentCapabilities.loadSession=true in %s", raw)
	}
	if agyVersionAtLeast(initRes.AgentInfo.Version, [3]int{1, 5, 30}) && !initRes.AgentCapabilities.Meta.Antigravity.TurnUsage {
		t.Fatal("ACP 未声明 turnUsage")
	}
	if len(initRes.AuthMethods) == 0 {
		t.Fatalf("expected non-empty authMethods in %s", raw)
	}
}

func TestLiveAgyMCPMode(t *testing.T) {
	bin := harness.RequireLiveCLI(t, "agy", "ZETA_AGY_VERSION")
	home := t.TempDir()
	path := agystore.MCPConfigPath(home)
	for i, name := range []string{"first", "second"} {
		if i > 0 {
			if err := os.Chmod(path, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command(bin, "mcp", "add", name, "--", "echo", "ok")
		cmd.Dir = home
		cmd.Env = []string{"HOME=" + home, "PATH=" + harness.SearchPath(), "XDG_CONFIG_HOME=" + home, "XDG_RUNTIME_DIR=" + home}
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("MCP 配置权限 %v %v", info, err)
		}
	}
}

func TestOutOfTurnUsageOnce(t *testing.T) {
	var out, acp bytes.Buffer
	b := newTestBridge(&out, &acp)
	b.startOutOfTurnStreamLocked()
	for range 2 {
		b.onUsageUpdate(json.RawMessage(`{"used":9258,"_meta":{"antigravity":{"turnUsage":{"inputTokens":2220,"outputTokens":1028,"cachedReadTokens":7038,"thoughtTokens":1009}}}}`))
	}
	b.finishOutOfTurnLocked("end_turn")
	if b.cumInput != 2220 || b.cumOutput != 1028 || b.cumCacheRead != 7038 || b.contextTokens != 9258 {
		t.Fatalf("输入 %d，输出 %d，缓存 %d，上下文 %d", b.cumInput, b.cumOutput, b.cumCacheRead, b.contextTokens)
	}
}
