//go:build !windows

package fakeagy_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agybridge"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

func TestFakeAgyCompatWithRealAgyBridgeSubprocess(t *testing.T) {
	home, _ := isolatedEnv(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	t.Setenv(fakeagy.EnvReexec, "1")
	t.Setenv(fakeagy.EnvTier, "Google AI Pro")

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var stderrBuf bytes.Buffer

	tierCh := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	exitCh := make(chan int, 1)
	go func() {
		exitCh <- agybridge.RunWithOptions(ctx, agybridge.RunOptions{
			Options: bridgekit.Options{
				Home:          home,
				Cwd:           home,
				ClientVersion: "test",
			},
			AgyBin: exe,
			TierReporter: func(_, tier string) {
				select {
				case tierCh <- tier:
				default:
				}
			},
		}, inR, outW, &stderrBuf)
		_ = outW.Close()
	}()
	t.Cleanup(func() {
		cancel()
		_ = inW.Close()
		_ = inR.Close()
		_ = outR.Close()
	})

	evCh := make(chan map[string]any, 256)
	go func() {
		br := bufio.NewReaderSize(outR, 256*1024)
		for {
			line, rerr := br.ReadBytes('\n')
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				var m map[string]any
				if json.Unmarshal(trimmed, &m) == nil {
					evCh <- m
				}
			}
			if rerr != nil {
				close(evCh)
				return
			}
		}
	}()

	send := func(v any) {
		t.Helper()
		b, merr := json.Marshal(v)
		if merr != nil {
			t.Fatal(merr)
		}
		if _, werr := inW.Write(append(b, '\n')); werr != nil {
			t.Fatalf("write stdin: %v (stderr=%s)", werr, stderrBuf.String())
		}
	}
	waitFor := func(desc string, pred func(map[string]any) bool) map[string]any {
		t.Helper()
		timer := time.NewTimer(8 * time.Second)
		defer timer.Stop()
		for {
			select {
			case ev, ok := <-evCh:
				if !ok {
					t.Fatalf("bridge stdout closed waiting for %s (stderr=%s)", desc, stderrBuf.String())
				}
				if pred(ev) {
					return ev
				}
			case <-timer.C:
				t.Fatalf("timed out waiting for %s (stderr=%s)", desc, stderrBuf.String())
			}
		}
	}

	// 1. initialize 控制请求（触发 real fakeagy subprocess 的 initialize + session/new + available_commands_update）
	send(map[string]any{
		"type":       "control_request",
		"request_id": "init-1",
		"request":    map[string]any{"subtype": "initialize"},
	})
	initResp := waitFor("initialize control_response", func(ev map[string]any) bool {
		resp, _ := ev["response"].(map[string]any)
		return ev["type"] == "control_response" && resp["request_id"] == "init-1"
	})
	respObj, _ := initResp["response"].(map[string]any)
	if respObj["subtype"] != "success" {
		t.Fatalf("initialize failed: %#v (stderr=%s)", initResp, stderrBuf.String())
	}
	select {
	case tier := <-tierCh:
		if tier != "Google AI Pro" {
			t.Fatalf("TierReporter got %q, want Google AI Pro", tier)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("TierReporter was not called")
	}

	// 2. Turn 1: 触发 tool_rich（diff + locations + terminal + in_progress）并验证 agybridge 完整接收结果。
	send(map[string]any{
		"type": "user",
		"uuid": "u-rich-1",
		"message": map[string]any{
			"role":    "user",
			"content": "@scenario:tool_rich",
		},
	})
	waitFor("turn 1 result", func(ev map[string]any) bool {
		return ev["type"] == "result" && ev["fork_message_id"] == "step-tool-1"
	})

	// 3. Turn 2: 触发多选项 permission 请求并由测试批准。
	send(map[string]any{
		"type": "user",
		"uuid": "u-perm-2",
		"message": map[string]any{
			"role":    "user",
			"content": "@scenario:permission",
		},
	})
	permReq := waitFor("permission control_request", func(ev map[string]any) bool {
		req, _ := ev["request"].(map[string]any)
		return ev["type"] == "control_request" && req["subtype"] == "can_use_tool"
	})
	permReqID, _ := permReq["request_id"].(string)
	send(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": permReqID,
			"response":   map[string]any{"behavior": "allow"},
		},
	})
	waitFor("turn 2 result", func(ev map[string]any) bool {
		return ev["type"] == "result" && ev["fork_message_id"] == "step-perm-1"
	})

	// 4. Turn 3: 触发结构化 JSON-Schema elicitation 表单并接受回传。
	send(map[string]any{
		"type": "user",
		"uuid": "u-elicit-3",
		"message": map[string]any{
			"role":    "user",
			"content": "@scenario:elicitation_form",
		},
	})
	elicitReq := waitFor("elicitation control_request", func(ev map[string]any) bool {
		req, _ := ev["request"].(map[string]any)
		return ev["type"] == "control_request" && req["subtype"] == "elicitation"
	})
	elicitReqID, _ := elicitReq["request_id"].(string)
	send(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": elicitReqID,
			"response": map[string]any{
				"action":  "accept",
				"content": map[string]any{"env": "prod", "dryRun": false},
			},
		},
	})
	waitFor("turn 3 result", func(ev map[string]any) bool {
		return ev["type"] == "result" && ev["subtype"] == "success"
	})

	// 5. end_session 优雅退出（退出码 0）。
	send(map[string]any{
		"type":       "control_request",
		"request_id": "end-1",
		"request":    map[string]any{"subtype": "end_session"},
	})
	select {
	case code := <-exitCh:
		if code != 0 {
			t.Fatalf("agybridge exited %d, want 0 (stderr=%s)", code, stderrBuf.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("agybridge did not exit on end_session (stderr=%s)", stderrBuf.String())
	}
}
