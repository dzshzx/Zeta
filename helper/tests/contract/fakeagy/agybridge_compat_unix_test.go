//go:build !windows

package fakeagy_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agybridge"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
	"github.com/dzshzx/Zeta/helper/transcript"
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

func TestFakeAgyMCPCallWithRealAgyBridgeSubprocess(t *testing.T) {
	home, tmpDir := isolatedEnv(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	startedFile := filepath.Join(tmpDir, "mcp-started")
	releaseFile := filepath.Join(tmpDir, "mcp-release")
	echoBin := filepath.Join(tmpDir, "mock-mcp-echo.sh")
	gateBin := filepath.Join(tmpDir, "mock-mcp-gate.sh")
	if err := os.WriteFile(echoBin, []byte(fmt.Sprintf(
		"#!/bin/sh\nexec env -u %s %s=echo %q\n",
		fakeagy.EnvReexec, envTestMCPMode, exe,
	)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gateBin, []byte(fmt.Sprintf(
		"#!/bin/sh\nexec env -u %s %s=gate %s=%q %s=%q %q\n",
		fakeagy.EnvReexec, envTestMCPMode, envTestMCPStartedFile, startedFile, envTestMCPReleaseFile, releaseFile, exe,
	)), 0o755); err != nil {
		t.Fatal(err)
	}

	scenarioPath := filepath.Join(tmpDir, "mcp-bridge-scenario.jsonl")
	if err := fakeagy.WriteScenarioFile(scenarioPath, []fakeagy.Turn{
		{
			Steps: []fakeagy.Step{{
				MCPCall: &fakeagy.MCPCallStep{
					ServerBin: echoBin,
					ToolName:  "open_app",
					Arguments: json.RawMessage(`{"app":"com.android.settings"}`),
				},
			}},
		},
		{
			Steps: []fakeagy.Step{{
				MCPCall: &fakeagy.MCPCallStep{
					ServerBin:    gateBin,
					ToolCallID:   "call-e2e-fastgui",
					ToolName:     "run_gui_task",
					Arguments:    json.RawMessage(`{"task":"打开设置并检查版本"}`),
					EmitToolCall: true,
				},
			}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	t.Setenv(fakeagy.EnvReexec, "1")
	t.Setenv(fakeagy.EnvScenario, scenarioPath)

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var stderrBuf bytes.Buffer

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
		b, merr := bridgeproto.EncodeFrame(bridgeproto.Header{Harness: bridgeproto.HarnessAgy}, body)
		if merr != nil {
			t.Fatal(merr)
		}
		if _, werr := inW.Write(append(b, '\n')); werr != nil {
			t.Fatalf("write stdin: %v (stderr=%s)", werr, stderrBuf.String())
		}
	}
	nextEv := func(desc string) decodedEvent {
		t.Helper()
		select {
		case ev, ok := <-evCh:
			if !ok {
				t.Fatalf("bridge stdout closed waiting for %s (stderr=%s)", desc, stderrBuf.String())
			}
			return ev
		case <-time.After(8 * time.Second):
			t.Fatalf("timed out waiting for %s (stderr=%s)", desc, stderrBuf.String())
			return decodedEvent{}
		}
	}

	send(bridgeproto.ControlRequestBody{RequestID: "init-mcp", Action: bridgeproto.ControlInitialize})
	for {
		ev := nextEv("init response")
		if resp, ok := ev.body.(bridgeproto.ControlResponseBody); ok && resp.RequestID == "init-mcp" {
			if !resp.OK {
				t.Fatalf("initialize failed: %+v", resp)
			}
			break
		}
	}

	// Turn 1: 默认关闭 emitToolCall，仅出 content_delta，绝不出 tool_call / tool_result。
	send(bridgeproto.UserPromptBody{
		CommandUUID: "u-mcp-default",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "turn1"}},
	})
	var sawDefaultDelta bool
	for {
		ev := nextEv("turn 1 event")
		switch b := ev.body.(type) {
		case bridgeproto.ToolCallBody, bridgeproto.ToolUpdateBody, bridgeproto.ToolResultBody:
			t.Fatalf("default MCPCall emitted unexpected tool event: %T %+v", b, b)
		case bridgeproto.ContentDeltaBody:
			if strings.Contains(b.Delta, "ok:open_app:") {
				sawDefaultDelta = true
			}
		case bridgeproto.TurnResultBody:
			if !sawDefaultDelta {
				t.Fatal("default MCPCall missing legacy content_delta")
			}
			goto turn2
		}
	}

turn2:
	// Turn 2: 显式开启 emitToolCall，验证 agybridge + transcript 实时解析为 mcp__zeta-phone-use__run_gui_task。
	send(bridgeproto.UserPromptBody{
		CommandUUID: "u-mcp-optin",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "turn2"}},
	})

	red := transcript.New("")
	var gotCall bridgeproto.ToolCallBody
	for {
		ev := nextEv("turn 2 tool_call")
		red.ApplyBusFrame(ev.frame, ev.body, 1000)
		if tc, ok := ev.body.(bridgeproto.ToolCallBody); ok {
			gotCall = tc
			break
		}
	}
	if gotCall.ToolCallID != "call-e2e-fastgui" || gotCall.Name != "mcp__zeta-phone-use__run_gui_task" ||
		gotCall.Status != bridgeproto.ToolInProgress {
		t.Fatalf("unexpected ToolCallBody: %+v", gotCall)
	}
	// 验证 transcript 在执行中已识别 PhoneTool=run_gui_task 与 PhoneArgs[task]，供卡片与后台胶囊使用。
	if len(red.Items) == 0 || len(red.Items[0].Steps) != 1 {
		t.Fatalf("transcript items unexpected while running: %+v", red.Items)
	}
	runningStep := red.Items[0].Steps[0]
	if runningStep.Status != transcript.ToolRunning ||
		runningStep.Look.PhoneTool != "run_gui_task" ||
		runningStep.Look.PhoneArgs["task"] != "打开设置并检查版本" {
		t.Fatalf("running transcript step unexpected: status=%q look=%+v", runningStep.Status, runningStep.Look)
	}

	// 确认 MCP 进程确实还在门控等待中，然后放行并校验终态 tool_result。
	waitFileExists(t, startedFile, 3*time.Second)
	if err := os.WriteFile(releaseFile, []byte("go\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var gotResult *bridgeproto.ToolResultBody
	for {
		ev := nextEv("turn 2 result")
		red.ApplyBusFrame(ev.frame, ev.body, 2000)
		switch b := ev.body.(type) {
		case bridgeproto.ContentDeltaBody:
			t.Fatalf("emitToolCall=true should not emit legacy raw JSON content_delta: %+v", b)
		case bridgeproto.ToolResultBody:
			cp := b
			gotResult = &cp
		case bridgeproto.TurnResultBody:
			if gotResult == nil {
				t.Fatal("missing ToolResultBody before TurnResultBody")
			}
			goto verifyResult
		}
	}

verifyResult:
	if gotResult.ToolCallID != "call-e2e-fastgui" ||
		gotResult.Name != "mcp__zeta-phone-use__run_gui_task" ||
		gotResult.Status != bridgeproto.ToolCompleted ||
		gotResult.IsError ||
		!strings.Contains(gotResult.Text, "gate released for run_gui_task") {
		t.Fatalf("unexpected ToolResultBody: %+v", gotResult)
	}
	if red.Items[0].Steps[0].Status != transcript.ToolSuccess {
		t.Fatalf("final transcript step status = %q, want success", red.Items[0].Steps[0].Status)
	}

	send(bridgeproto.ControlRequestBody{RequestID: "end-mcp", Action: bridgeproto.ControlEndSession})
	select {
	case code := <-exitCh:
		if code != 0 {
			t.Fatalf("agybridge exited %d, want 0 (stderr=%s)", code, stderrBuf.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("agybridge did not exit on end_session (stderr=%s)", stderrBuf.String())
	}
}
