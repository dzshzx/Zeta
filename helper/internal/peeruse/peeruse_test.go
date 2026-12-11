package peeruse

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHandshakeOfflineAndMethodNotFound(t *testing.T) {
	tmp := t.TempDir()
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"server/discover"}`,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":5,"method":"resources/templates/list"}`,
		`{"jsonrpc":"2.0","id":6,"method":"ping"}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	code := Run(Options{
		Version: "test",
		Getenv: func(k string) string {
			switch k {
			case "ZETA_CORE_DIR":
				return tmp
			case "ZETA_HOST":
				return "zeta/hk-1"
			}
			return ""
		},
	}, strings.NewReader(in), &out, &bytes.Buffer{})
	if code != 0 {
		t.Fatalf("退出码应为 0，got=%d", code)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("应返回 6 条应答，got=%d: %s", len(lines), out.String())
	}
	for _, idx := range []int{0, 3, 4} {
		var resp struct {
			Error *struct {
				Code int `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(lines[idx]), &resp); err != nil || resp.Error == nil || resp.Error.Code != -32601 {
			t.Fatalf("第 %d 条应返回 -32601，got=%s", idx, lines[idx])
		}
	}
	if !strings.Contains(lines[2], `"send_to_conversation"`) || !strings.Contains(lines[2], `"list_conversations"`) {
		t.Fatalf("有 ZETA_HOST 时 tools/list 应包含跨对话工具: %s", lines[2])
	}
}

func TestEmptyZetaHostReturnsEmptyToolsWithoutDialingCore(t *testing.T) {
	tmp := t.TempDir()
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n"
	var out bytes.Buffer
	code := Run(Options{
		Version: "test",
		Getenv: func(k string) string {
			if k == "ZETA_CORE_DIR" {
				return tmp
			}
			return ""
		},
	}, strings.NewReader(in), &out, &bytes.Buffer{})
	if code != 0 {
		t.Fatalf("退出码应为 0，got=%d", code)
	}
	var resp struct {
		Result struct {
			Tools []json.RawMessage `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &resp); err != nil {
		t.Fatalf("解析应答失败: %v (%s)", err, out.String())
	}
	if len(resp.Result.Tools) != 0 {
		t.Fatalf("无 ZETA_HOST 时 tools/list 应返回空清单，got=%d (%s)", len(resp.Result.Tools), out.String())
	}
}

func TestForwardToolCallOverCoreSock(t *testing.T) {
	tmp := t.TempDir()
	sock := filepath.Join(tmp, "core.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte(`{"type":"core_hello","build":1}` + "\n"))
		buf := make([]byte, 4096)
		n, _ := conn.Read(buf)
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Host   string `json:"host"`
		}
		_ = json.Unmarshal(bytes.TrimSpace(buf[:n]), &req)
		if req.Method == "peer.call" && req.Host == "zeta/hk-9" {
			_, _ = conn.Write([]byte(`{"type":"zeta_reply","id":1,"ok":true,"result":{"response":{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"ok-peer"}]}}}}` + "\n"))
		}
	}()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- Run(Options{
			Version:            "test",
			HandoverRetryDelay: 10 * time.Millisecond,
			Getenv: func(k string) string {
				switch k {
				case "ZETA_CORE_DIR":
					return tmp
				case "ZETA_HOST":
					return "zeta/hk-9"
				}
				return ""
			},
		}, inR, outW, &bytes.Buffer{})
		_ = outW.Close()
	}()

	_, _ = inW.Write([]byte(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"list_conversations","arguments":{}}}` + "\n"))
	line, err := bufio.NewReader(outR).ReadString('\n')
	if err != nil {
		t.Fatalf("读取应答失败: %v", err)
	}
	_ = inW.Close()
	if code := <-done; code != 0 {
		t.Fatalf("退出码应为 0，got=%d", code)
	}
	if !strings.Contains(line, "ok-peer") {
		t.Fatalf("应收到核心返回的正文，got=%s", line)
	}
}
