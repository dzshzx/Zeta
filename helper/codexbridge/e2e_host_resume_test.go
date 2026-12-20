package codexbridge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "host-run" {
		cfg, err := host.ParseDaemonArgs(os.Args[2:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		cfg.Bridges = map[string]host.BridgeFunc{
			bridgeproto.HarnessCodex: runHostedCodexBridge,
		}
		os.Exit(host.RunDaemon(cfg))
	}
	if len(os.Args) > 1 && os.Args[1] == "app-server" {
		runFakeCodexAppServer(os.Stdin, os.Stdout)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runHostedCodexBridge(ctx context.Context, _ []string, stdin io.Reader, stdout, stderr io.Writer) int {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return RunWithOptions(ctx, RunOptions{
		Options: bridgekit.Options{
			Cwd:           cwd,
			Home:          os.Getenv("HOME"),
			ClientVersion: "e2e-host-test",
		},
		CodexBin: exe,
	}, stdin, stdout, stderr)
}

func runFakeCodexAppServer(r io.Reader, w io.Writer) {
	br := bufio.NewReaderSize(r, 256*1024)
	writeMsg := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			return
		}
		_, _ = w.Write(append(b, '\n'))
	}
	reply := func(id json.RawMessage, result any) {
		writeMsg(map[string]any{"id": id, "result": result})
	}
	notify := func(method string, params any) {
		writeMsg(map[string]any{"method": method, "params": params})
	}

	turnSeq := 0
	var totalIn, totalOut int64
	for {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(trimmed, &req) == nil {
				switch req.Method {
				case "initialize":
					reply(req.ID, map[string]any{"userAgent": "fake-codex-e2e"})
				case "config/read":
					reply(req.ID, map[string]any{"config": map[string]any{"model": "gpt-5.4"}, "origins": map[string]any{}, "layers": nil})
				case "model/list":
					reply(req.ID, map[string]any{
						"data": []any{
							map[string]any{
								"id":          "gpt-5.4",
								"model":       "gpt-5.4",
								"displayName": "GPT-5.4",
								"isDefault":   true,
							},
						},
					})
				case "skills/list":
					reply(req.ID, map[string]any{"data": []any{}})
				case "thread/start":
					reply(req.ID, map[string]any{"model": "gpt-5.4", "thread": map[string]any{"id": "thr-e2e-1"}})
				case "turn/start":
					turnSeq++
					tid := fmt.Sprintf("turn-e2e-%d", turnSeq)
					var p struct {
						Input []struct {
							Type string `json:"type"`
							Text string `json:"text"`
						} `json:"input"`
					}
					_ = json.Unmarshal(req.Params, &p)
					promptText := ""
					for _, in := range p.Input {
						if in.Type == "text" {
							promptText = in.Text
							break
						}
					}
					cmdID := fmt.Sprintf("cmd-%d", turnSeq)
					msgID := fmt.Sprintf("msg-%d", turnSeq)
					outText := fmt.Sprintf("out-%d\n", turnSeq)
					replyText := "reply:" + promptText
					totalIn += 500
					totalOut += 100

					reply(req.ID, map[string]any{"turn": map[string]any{"id": tid, "status": "inProgress"}})
					notify("turn/started", map[string]any{"threadId": "thr-e2e-1", "turn": map[string]any{"id": tid}})
					notify("item/started", map[string]any{
						"threadId": "thr-e2e-1", "turnId": tid,
						"item": map[string]any{"id": cmdID, "type": "commandExecution", "command": "echo " + promptText, "status": "inProgress"},
					})
					notify("item/commandExecution/outputDelta", map[string]any{
						"threadId": "thr-e2e-1", "turnId": tid, "itemId": cmdID, "delta": outText,
					})
					notify("item/completed", map[string]any{
						"threadId": "thr-e2e-1", "turnId": tid,
						"item": map[string]any{"id": cmdID, "type": "commandExecution", "command": "echo " + promptText, "status": "completed", "exitCode": 0, "aggregatedOutput": outText},
					})
					notify("item/agentMessage/delta", map[string]any{
						"threadId": "thr-e2e-1", "turnId": tid, "itemId": msgID, "delta": replyText,
					})
					notify("item/completed", map[string]any{
						"threadId": "thr-e2e-1", "turnId": tid,
						"item": map[string]any{"id": msgID, "type": "agentMessage", "text": replyText},
					})
					notify("thread/tokenUsage/updated", map[string]any{
						"threadId": "thr-e2e-1", "turnId": tid,
						"tokenUsage": map[string]any{
							"modelContextWindow": 200000,
							"last":               map[string]any{"inputTokens": 500, "outputTokens": 100},
							"total":              map[string]any{"inputTokens": totalIn, "outputTokens": totalOut},
						},
					})
					notify("turn/completed", map[string]any{
						"threadId": "thr-e2e-1",
						"turn":     map[string]any{"id": tid, "status": "completed", "durationMs": 25},
					})
				case "turn/interrupt":
					reply(req.ID, map[string]any{})
				default:
					if len(req.ID) > 0 {
						reply(req.ID, map[string]any{})
					}
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func encodeTestInbound(t *testing.T, body bridgeproto.Body) []byte {
	t.Helper()
	raw, err := bridgeproto.EncodeFrame(bridgeproto.Header{
		Harness:   bridgeproto.HarnessCodex,
		Direction: bridgeproto.DirIn,
	}, body)
	if err != nil {
		t.Fatalf("encode inbound frame: %v", err)
	}
	return raw
}

type hostRecFrame struct {
	LineN int
	Frame bridgeproto.Frame
	Body  bridgeproto.Body
}

func waitHostAttached(t *testing.T, link *host.Link) host.Attached {
	t.Helper()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-link.Events():
			if !ok {
				t.Fatal("host link closed before Attached")
			}
			switch e := ev.(type) {
			case host.Attached:
				return e
			case host.Exit:
				t.Fatalf("host exited before Attached: %+v", e)
			}
		case <-timer.C:
			t.Fatal("timeout waiting for host.Attached")
		}
	}
}

func readHostFramesUntil(t *testing.T, link *host.Link, stop func(hostRecFrame) bool) []hostRecFrame {
	t.Helper()
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	var out []hostRecFrame
	for {
		select {
		case ev, ok := <-link.Events():
			if !ok {
				t.Fatalf("host link closed prematurely after %d frames", len(out))
			}
			switch e := ev.(type) {
			case host.Line:
				f, body, err := bridgeproto.Decode(e.Data)
				if err != nil {
					t.Fatalf("invalid bridgeproto v2 line %d: %v (raw=%s)", e.N, err, string(e.Data))
				}
				if f.BusProtocol != bridgeproto.ProtocolVersion || f.Harness != bridgeproto.HarnessCodex || f.Direction != bridgeproto.DirOut {
					t.Fatalf("unexpected frame header on line %d: %+v", e.N, f.Header)
				}
				rec := hostRecFrame{LineN: e.N, Frame: f, Body: body}
				out = append(out, rec)
				if stop(rec) {
					return out
				}
			case host.Exit:
				t.Fatalf("unexpected host exit after %d frames: %+v", len(out), e)
			}
		case <-timer.C:
			t.Fatalf("timeout waiting for host frames; collected %d frames", len(out))
		}
	}
}

func TestCodexHostRunAttachResumeAndCrashTailRecovery(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	home := t.TempDir()
	workDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}

	const (
		appName = "zt"
		hostKey = "codex-e2e-1"
	)
	mgr := &host.Manager{
		Home:           home,
		Name:           appName,
		HelperBin:      exe,
		SkipLoginShell: true,
	}
	t.Cleanup(func() {
		_ = mgr.Stop(hostKey, true)
	})

	// 1. 启动 host-run 守护进程托管进程内 codexbridge
	link1, err := mgr.Start(host.StartOptions{
		Key:     hostKey,
		Cwd:     workDir,
		Harness: bridgeproto.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("mgr.Start: %v", err)
	}
	att1 := waitHostAttached(t, link1)
	if att1.BusProtocol != bridgeproto.ProtocolVersion {
		t.Fatalf("Attached.BusProtocol = %d, want %d", att1.BusProtocol, bridgeproto.ProtocolVersion)
	}

	// 2. initialize + 第一轮完整对话，校验持久化 out.jsonl 与严格 v2 帧序
	if err := link1.Send(encodeTestInbound(t, bridgeproto.ControlRequestBody{
		RequestID: "init-e2e",
		Action:    bridgeproto.ControlInitialize,
	})); err != nil {
		t.Fatalf("send initialize: %v", err)
	}
	initFrames := readHostFramesUntil(t, link1, func(rec hostRecFrame) bool {
		resp, ok := rec.Body.(bridgeproto.ControlResponseBody)
		return ok && resp.RequestID == "init-e2e"
	})
	initResp := initFrames[len(initFrames)-1].Body.(bridgeproto.ControlResponseBody)
	if !initResp.OK {
		t.Fatalf("initialize failed: %+v", initResp)
	}
	var initRes bridgeproto.InitializeResult
	if err := bridgeproto.DecodeControlResult(initResp, &initRes); err != nil || initRes.SessionID != "thr-e2e-1" {
		t.Fatalf("unexpected InitializeResult: %+v (%v)", initRes, err)
	}

	if err := link1.Send(encodeTestInbound(t, bridgeproto.UserPromptBody{
		CommandUUID: "u-turn-1",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "first-turn"}},
	})); err != nil {
		t.Fatalf("send turn 1: %v", err)
	}
	turn1Frames := readHostFramesUntil(t, link1, func(rec hostRecFrame) bool {
		_, ok := rec.Body.(bridgeproto.TurnResultBody)
		return ok
	})

	phase1 := append(append([]hostRecFrame(nil), initFrames...), turn1Frames...)
	var sawTurn1Reply, sawTurn1Tool bool
	var prevSeq uint64
	for i, rec := range phase1 {
		if rec.LineN != i+1 {
			t.Fatalf("phase1 line number discontinuity: idx=%d got=%d", i, rec.LineN)
		}
		if rec.Frame.Seq <= prevSeq {
			t.Fatalf("phase1 seq not strictly monotonic: prev=%d cur=%d", prevSeq, rec.Frame.Seq)
		}
		prevSeq = rec.Frame.Seq
		switch b := rec.Body.(type) {
		case bridgeproto.ContentBlockStopBody:
			if b.BlockKind == "text" && b.Text == "reply:first-turn" {
				sawTurn1Reply = true
			}
		case bridgeproto.ToolResultBody:
			if b.ToolCallID == "cmd-1" && b.Text == "out-1\n" {
				sawTurn1Tool = true
			}
		}
	}
	if !sawTurn1Reply || !sawTurn1Tool {
		t.Fatalf("phase1 missing expected frames: reply=%v tool=%v", sawTurn1Reply, sawTurn1Tool)
	}
	turn1LastLine := phase1[len(phase1)-1].LineN
	turn1LastSeq := phase1[len(phase1)-1].Frame.Seq

	// 3. 客户端主动 Leave() 断连；确认守护进程仍存活且 tracker 已记录会话号
	link1.Leave()
	snap, err := mgr.Snapshot(hostKey)
	if err != nil {
		t.Fatalf("mgr.Snapshot after Leave: %v", err)
	}
	if snap.Meta.Session != "thr-e2e-1" || snap.Lines < turn1LastLine {
		t.Fatalf("unexpected snapshot after Leave: %+v", snap)
	}

	// 4. 从 from = turn1LastLine+1 重新 Attach，发送第二轮验证无丢帧、无重复
	link2, err := mgr.Attach(hostKey, turn1LastLine+1)
	if err != nil {
		t.Fatalf("mgr.Attach(from=%d): %v", turn1LastLine+1, err)
	}
	att2 := waitHostAttached(t, link2)
	if att2.From != turn1LastLine+1 || att2.BusProtocol != bridgeproto.ProtocolVersion {
		t.Fatalf("unexpected re-attach ack: %+v", att2)
	}

	if err := link2.Send(encodeTestInbound(t, bridgeproto.UserPromptBody{
		CommandUUID: "u-turn-2",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "second-turn"}},
	})); err != nil {
		t.Fatalf("send turn 2: %v", err)
	}
	phase2 := readHostFramesUntil(t, link2, func(rec hostRecFrame) bool {
		_, ok := rec.Body.(bridgeproto.TurnResultBody)
		return ok
	})
	if len(phase2) == 0 || phase2[0].LineN != turn1LastLine+1 {
		t.Fatalf("re-attach did not resume at exact next line %d: got %+v", turn1LastLine+1, phase2)
	}
	var sawTurn2Reply, sawTurn2Tool bool
	for i, rec := range phase2 {
		wantLine := turn1LastLine + 1 + i
		if rec.LineN != wantLine {
			t.Fatalf("phase2 line discontinuity: got=%d want=%d", rec.LineN, wantLine)
		}
		if rec.Frame.Seq <= prevSeq {
			t.Fatalf("phase2 seq not strictly monotonic across reconnect: prev=%d cur=%d", prevSeq, rec.Frame.Seq)
		}
		prevSeq = rec.Frame.Seq
		switch b := rec.Body.(type) {
		case bridgeproto.ContentBlockStopBody:
			if b.BlockKind == "text" && b.Text == "reply:second-turn" {
				sawTurn2Reply = true
			}
		case bridgeproto.ToolResultBody:
			if b.ToolCallID == "cmd-2" && b.Text == "out-2\n" {
				sawTurn2Tool = true
			}
		}
	}
	if !sawTurn2Reply || !sawTurn2Tool {
		t.Fatalf("phase2 missing expected frames: reply=%v tool=%v", sawTurn2Reply, sawTurn2Tool)
	}

	// 5. 在宿主进程退出前读取磁盘持久化的 out.jsonl，校验与两段在线接收完全逐帧一致
	outPath := filepath.Join(host.HostDir(home, appName, hostKey), host.OutputFile)
	persisted, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read persisted out.jsonl: %v", err)
	}

	allLive := append(append([]hostRecFrame(nil), phase1...), phase2...)
	var replayedAll []bridgeproto.Frame
	statsAll, err := bridgeproto.ReplayLog(bytes.NewReader(persisted), bridgeproto.ReplayOptions{}, func(f bridgeproto.Frame, _ bridgeproto.Body) error {
		replayedAll = append(replayedAll, f)
		return nil
	})
	if err != nil {
		t.Fatalf("strict ReplayLog on persisted out.jsonl failed: %v", err)
	}
	if statsAll.TotalLines != len(allLive) || statsAll.Delivered != len(allLive) || statsAll.TruncatedTail {
		t.Fatalf("persisted log stats mismatch: stats=%+v live=%d", statsAll, len(allLive))
	}
	for i, f := range replayedAll {
		if f.Seq != allLive[i].Frame.Seq || f.Kind != allLive[i].Frame.Kind {
			t.Fatalf("frame %d mismatch between out.jsonl and live stream: disk=(seq=%d,kind=%s) live=(seq=%d,kind=%s)",
				i, f.Seq, f.Kind, allLive[i].Frame.Seq, allLive[i].Frame.Kind)
		}
	}

	// 6. 模拟崩溃半写尾行（无末尾换行的截断 JSON 帧），验证 RecoverTruncatedTail + AfterSeq / SkipLines 续接
	corrupted := append(append([]byte(nil), persisted...), []byte(`{"bus_protocol":2,"harness":"codex","dir":"out","seq":99999,"kind":"content_delta","payload":{"delta":"half-written`)...)

	// 未开 RecoverTruncatedTail 时必须 fail-closed 报错
	if _, err := bridgeproto.ReplayLog(bytes.NewReader(corrupted), bridgeproto.ReplayOptions{RecoverTruncatedTail: false}, nil); err == nil {
		t.Fatal("ReplayLog without RecoverTruncatedTail should fail on truncated tail line")
	}

	// 开启 RecoverTruncatedTail：全量恢复所有完整帧并标记 TruncatedTail=true
	var recoveredAll []bridgeproto.Frame
	recStats, err := bridgeproto.ReplayLog(bytes.NewReader(corrupted), bridgeproto.ReplayOptions{
		RecoverTruncatedTail: true,
	}, func(f bridgeproto.Frame, _ bridgeproto.Body) error {
		recoveredAll = append(recoveredAll, f)
		return nil
	})
	if err != nil {
		t.Fatalf("ReplayLog(RecoverTruncatedTail=true) failed: %v", err)
	}
	if !recStats.TruncatedTail || recStats.TotalLines != len(allLive) || recStats.Delivered != len(allLive) || recStats.LastSeq != prevSeq {
		t.Fatalf("unexpected recovered stats: %+v (want lines=%d lastSeq=%d)", recStats, len(allLive), prevSeq)
	}

	// 按 AfterSeq=turn1LastSeq 崩溃续接：精确回放 phase2 全部帧，零丢帧零重复
	var resumedBySeq []bridgeproto.Frame
	var sawResumedReply bool
	seqStats, err := bridgeproto.ReplayLog(bytes.NewReader(corrupted), bridgeproto.ReplayOptions{
		AfterSeq:             turn1LastSeq,
		RecoverTruncatedTail: true,
	}, func(f bridgeproto.Frame, body bridgeproto.Body) error {
		resumedBySeq = append(resumedBySeq, f)
		if blk, ok := body.(bridgeproto.ContentBlockStopBody); ok && blk.BlockKind == "text" && blk.Text == "reply:second-turn" {
			sawResumedReply = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ReplayLog(AfterSeq=%d, RecoverTruncatedTail=true) failed: %v", turn1LastSeq, err)
	}
	if !seqStats.TruncatedTail || seqStats.Delivered != len(phase2) || seqStats.LastSeq != prevSeq || !sawResumedReply {
		t.Fatalf("AfterSeq resume mismatch: stats=%+v wantDelivered=%d sawReply=%v", seqStats, len(phase2), sawResumedReply)
	}
	for i, f := range resumedBySeq {
		if f.Seq != phase2[i].Frame.Seq || f.Kind != phase2[i].Frame.Kind {
			t.Fatalf("AfterSeq frame %d mismatch: got=(seq=%d,kind=%s) want=(seq=%d,kind=%s)",
				i, f.Seq, f.Kind, phase2[i].Frame.Seq, phase2[i].Frame.Kind)
		}
	}

	// 按 SkipLines=turn1LastLine 崩溃续接：与 AfterSeq 结果完全等价
	var resumedByLine []bridgeproto.Frame
	lineStats, err := bridgeproto.ReplayLog(bytes.NewReader(corrupted), bridgeproto.ReplayOptions{
		SkipLines:            turn1LastLine,
		RecoverTruncatedTail: true,
	}, func(f bridgeproto.Frame, _ bridgeproto.Body) error {
		resumedByLine = append(resumedByLine, f)
		return nil
	})
	if err != nil {
		t.Fatalf("ReplayLog(SkipLines=%d, RecoverTruncatedTail=true) failed: %v", turn1LastLine, err)
	}
	if !lineStats.TruncatedTail || lineStats.Delivered != len(phase2) || len(resumedByLine) != len(resumedBySeq) {
		t.Fatalf("SkipLines resume mismatch: stats=%+v", lineStats)
	}
	for i := range resumedByLine {
		if resumedByLine[i].Seq != resumedBySeq[i].Seq || resumedByLine[i].Kind != resumedBySeq[i].Kind {
			t.Fatalf("SkipLines vs AfterSeq mismatch at %d: %+v vs %+v", i, resumedByLine[i], resumedBySeq[i])
		}
	}

	// 7. 优雅结束托管会话并确认干净退出
	if err := link2.Send(encodeTestInbound(t, bridgeproto.ControlRequestBody{
		RequestID: "end-e2e",
		Action:    bridgeproto.ControlEndSession,
	})); err != nil {
		t.Fatalf("send end_session: %v", err)
	}
	exitTimer := time.NewTimer(10 * time.Second)
	defer exitTimer.Stop()
	for {
		select {
		case ev, ok := <-link2.Events():
			if !ok {
				t.Fatal("link2 closed before Exit event")
			}
			if ex, ok := ev.(host.Exit); ok {
				if ex.Code != 0 {
					t.Fatalf("host exited with code %d (stderr=%q)", ex.Code, ex.Stderr)
				}
				return
			}
		case <-exitTimer.C:
			t.Fatal("timeout waiting for host.Exit after end_session")
		}
	}
}
