package agybridge

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// agy 在等应答时退出：还在等的调用拿到出错返回，不会一直卡着；之后再调、再发通知都直接报错。
func TestACPCallFailsWhenAgyExits(t *testing.T) {
	toAgy, fromBridge := io.Pipe()
	fromAgy, toBridge := io.Pipe()
	c := newACPClient(nil, fromBridge, fromAgy, nil, nil)

	errs := make(chan error, 1)
	go func() {
		_, err := c.call("session/prompt", map[string]any{"sessionId": "s"})
		errs <- err
	}()
	// 读到请求再让 agy 退出：调用这时一定已经在等应答
	line, err := bufio.NewReader(toAgy).ReadString('\n')
	if err != nil || !strings.Contains(line, `"method":"session/prompt"`) {
		t.Fatalf("发给 agy 的：%q，%v", line, err)
	}
	_ = toBridge.Close()
	select {
	case err := <-errs:
		if err == nil || err.Error() != "agy acp exited" {
			t.Fatalf("agy 退出后等着的调用应报错：%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("agy 退出后等着的调用一直没返回")
	}
	<-c.done
	if _, err := c.call("session/cancel", nil); err == nil {
		t.Fatal("agy 退出后再调应直接报错")
	}
	if err := c.notify("session/cancel", nil); err == nil {
		t.Fatal("agy 退出后再发通知应直接报错")
	}
}

// 一轮回答到一半 agy 退出了：桥不等标准输入关闭，以退出码 1 结束，已经收到的那半句照常转出去。
func TestBridgeExitsWhenAgyDiesMidTurn(t *testing.T) {
	tmp := t.TempDir()
	fakeBin := filepath.Join(tmp, "fake-agy.sh")
	script := `#!/usr/bin/env bash
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"agy","version":"1.5.18"}}}\n' "$id"
  elif [[ "$line" == *'"method":"session/new"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"11111111-2222-3333-4444-555555555555"}}\n' "$id"
  elif [[ "$line" == *'"method":"session/prompt"'* ]]; then
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"11111111-2222-3333-4444-555555555555","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"half"}}}}\n'
    exit 7
  fi
done
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", tmp)
	t.Setenv("ZETA_AGY_BIN", fakeBin)

	inR, inW := io.Pipe()
	defer inW.Close()
	outR, outW := io.Pipe()
	var errBuf bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- Run([]string{"--cwd", tmp}, inR, outW, &errBuf)
		_ = outW.Close()
	}()
	send := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = inW.Write(append(b, '\n'))
	}
	send(map[string]any{"type": "control_request", "request_id": "init-1", "request": map[string]any{"subtype": "initialize"}})
	send(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "hi"}}}})

	half := make(chan bool, 1)
	go func() {
		saw := false
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			saw = saw || strings.Contains(sc.Text(), `"text":"half"`)
		}
		half <- saw
	}()
	select {
	case code := <-done:
		if code != 1 {
			t.Fatalf("agy 中途退出后桥的退出码 %d，应为 1；stderr：%s", code, errBuf.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("agy 中途退出后桥没有结束")
	}
	if !<-half {
		t.Fatal("agy 退出前送来的半句没转出去")
	}
}
