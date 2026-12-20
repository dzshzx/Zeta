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
	"github.com/dzshzx/Zeta/helper/bridgeproto"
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

	type decodedEvent struct {
		frame bridgeproto.Frame
		body  bridgeproto.Body
	}
	evCh := make(chan decodedEvent, 256)
	go func() {
		br := bufio.NewReaderSize(outR, 256*1024)
		for {
			line, rerr := br.ReadBytes('\n')
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				if frame, body, derr := bridgeproto.DecodeLenient(trimmed); derr == nil {
					evCh <- decodedEvent{frame: frame, body: body}
				}
			}
			if rerr != nil {
				close(evCh)
				return
			}
		}
	}()

	send := func(body bridgeproto.Body) {
		t.Helper()
		b, merr := bridgeproto.EncodeFrame(bridgeproto.Header{
			Harness: bridgeproto.HarnessAgy,
		}, body)
		if merr != nil {
			t.Fatal(merr)
		}
		if _, werr := inW.Write(append(b, '\n')); werr != nil {
			t.Fatalf("write stdin: %v (stderr=%s)", werr, stderrBuf.String())
		}
	}
	waitFor := func(desc string, pred func(decodedEvent) bool) decodedEvent {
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
	send(bridgeproto.ControlRequestBody{
		RequestID: "init-1",
		Action:    bridgeproto.ControlInitialize,
	})
	initEv := waitFor("initialize control_response", func(ev decodedEvent) bool {
		resp, ok := ev.body.(bridgeproto.ControlResponseBody)
		return ok && resp.RequestID == "init-1"
	})
	initResp := initEv.body.(bridgeproto.ControlResponseBody)
	if !initResp.OK {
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
	send(bridgeproto.UserPromptBody{
		CommandUUID: "u-rich-1",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "@scenario:tool_rich"}},
	})
	waitFor("turn 1 result", func(ev decodedEvent) bool {
		res, ok := ev.body.(bridgeproto.TurnResultBody)
		return ok && res.ForkMessageID == "step-tool-1"
	})

	// 3. Turn 2: 触发多选项 permission 请求并由测试批准。
	send(bridgeproto.UserPromptBody{
		CommandUUID: "u-perm-2",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "@scenario:permission"}},
	})
	permEv := waitFor("permission_request", func(ev decodedEvent) bool {
		_, ok := ev.body.(bridgeproto.PermissionRequestBody)
		return ok
	})
	permReq := permEv.body.(bridgeproto.PermissionRequestBody)
	send(bridgeproto.PermissionResponseBody{
		RequestID: permReq.RequestID,
		Outcome:   "selected",
		Behavior:  "allow",
	})
	waitFor("turn 2 result", func(ev decodedEvent) bool {
		res, ok := ev.body.(bridgeproto.TurnResultBody)
		return ok && res.ForkMessageID == "step-perm-1"
	})

	// 4. Turn 3: 触发结构化 JSON-Schema elicitation 表单并接受回传。
	send(bridgeproto.UserPromptBody{
		CommandUUID: "u-elicit-3",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "@scenario:elicitation_form"}},
	})
	elicitEv := waitFor("elicitation_request", func(ev decodedEvent) bool {
		_, ok := ev.body.(bridgeproto.ElicitationRequestBody)
		return ok
	})
	elicitReq := elicitEv.body.(bridgeproto.ElicitationRequestBody)
	send(bridgeproto.ElicitationResponseBody{
		RequestID: elicitReq.RequestID,
		Action:    "accept",
		Content:   json.RawMessage(`{"env":"prod","dryRun":false}`),
	})
	waitFor("turn 3 result", func(ev decodedEvent) bool {
		res, ok := ev.body.(bridgeproto.TurnResultBody)
		return ok && res.Outcome == bridgeproto.OutcomeCompleted && !res.IsError
	})

	// 5. end_session 优雅退出（退出码 0）。
	send(bridgeproto.ControlRequestBody{
		RequestID: "end-1",
		Action:    bridgeproto.ControlEndSession,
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
