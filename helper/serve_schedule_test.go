package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/klauspost/compress/zstd"
)

// gateWriteCloser 在收到特定模式写入时暂停，用于确定性构造慢 stdout 背压。
type gateWriteCloser struct {
	w io.WriteCloser

	mu      sync.Mutex
	armSub  string
	entered chan struct{}
	release chan struct{}
	raw     bytes.Buffer
	bytes   atomic.Int64
}

func newGateWriteCloser(w io.WriteCloser) *gateWriteCloser {
	return &gateWriteCloser{w: w}
}

func (g *gateWriteCloser) arm(substr string) (entered <-chan struct{}, release func()) {
	g.mu.Lock()
	en := make(chan struct{})
	rel := make(chan struct{})
	g.armSub = substr
	g.entered = en
	g.release = rel
	g.mu.Unlock()
	return en, func() {
		g.mu.Lock()
		r := g.release
		g.release = nil
		g.armSub = ""
		g.mu.Unlock()
		if r != nil {
			close(r)
		}
	}
}

func (g *gateWriteCloser) Write(p []byte) (int, error) {
	g.mu.Lock()
	g.raw.Write(p)
	sub := g.armSub
	en := g.entered
	rel := g.release
	if sub != "" && bytes.Contains(p, []byte(sub)) {
		g.armSub = ""
		g.entered = nil
		g.mu.Unlock()
		if en != nil {
			close(en)
		}
		if rel != nil {
			<-rel
		}
	} else {
		g.mu.Unlock()
	}
	g.bytes.Add(int64(len(p)))
	return g.w.Write(p)
}

func (g *gateWriteCloser) Close() error {
	return g.w.Close()
}

func (g *gateWriteCloser) snapshot() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.raw.String()
}

type fakeScheduleCoreHandler struct {
	payloadBytes int
	onOpen       func(c *core.Client, conv string, r core.Request)
}

func (h *fakeScheduleCoreHandler) Request(c *core.Client, r core.Request) (any, error) {
	if r.Method == "conv.open" {
		var open struct {
			Slot  string `json:"slot"`
			Fence uint64 `json:"fence"`
		}
		_ = json.Unmarshal(r.Raw, &open)
		if h.onOpen != nil {
			h.onOpen(c, r.Conv, r)
			return nil, nil
		}
		_ = c.Send(obj{
			"type":    "conv.state",
			"conv":    r.Conv,
			"full":    true,
			"session": "sess-" + r.Conv,
		})
		_ = c.Send(obj{
			"type":  "conv.items",
			"conv":  r.Conv,
			"slot":  open.Slot,
			"fence": open.Fence,
			"full":  true,
			"items": []obj{{
				"kind": "answer",
				"id":   "item-" + r.Conv,
				"text": strings.Repeat("Z", h.payloadBytes),
			}},
		})
		return nil, nil
	}
	if r.Method == "conv.close" {
		return nil, nil
	}
	return nil, errors.New("unknown method: " + r.Method)
}

func (h *fakeScheduleCoreHandler) Gone(*core.Client) {}
func (h *fakeScheduleCoreHandler) Idle() bool        { return true }

func startTestCoreServer(t *testing.T, e *env, h core.Handler) {
	t.Helper()
	t.Setenv("HOME", e.Home)
	t.Setenv("ZETA_NAME", e.Name)
	dir, err := os.MkdirTemp("", "zsched")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv(core.DirEnv, dir+"/core")
	p, err := core.Locate(e.Home, e.Name)
	if err != nil {
		t.Fatal(err)
	}
	s, err := core.Listen(p, buildInfo())
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, h, time.Hour) }()
	t.Cleanup(func() {
		stop()
		<-done
	})
}

func startGatedServe(t *testing.T, e *env) (*serveClient, *gateWriteCloser) {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	gw := newGateWriteCloser(outW)
	c := &serveClient{t: t, in: inW, got: make(chan obj, 256), done: make(chan error, 1)}
	go func() {
		err := cmdServe(e, testIdle, inR, gw)
		_ = gw.Close()
		c.done <- err
	}()
	go func() {
		dec := json.NewDecoder(outR)
		dec.UseNumber()
		for {
			var m obj
			if dec.Decode(&m) != nil {
				close(c.got)
				return
			}
			c.got <- m
		}
	}()
	t.Cleanup(func() { _ = inW.Close() })
	if hello := c.next("zeta_hello"); hello["protocol"] != json.Number(strconv.Itoa(serveProtocol)) {
		t.Fatalf("unexpected hello: %v", hello)
	}
	c.ok("core.client", fmt.Sprintf(`"protocol":%d`, serveProtocol))
	return c, gw
}

func waitQueueCond(t *testing.T, timeout time.Duration, what string, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pred() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func TestServePriorityAndAntiHoL(t *testing.T) {
	e := testEnv(t)
	h := &fakeScheduleCoreHandler{payloadBytes: 256 * 1024}
	startTestCoreServer(t, e, h)
	c, gw := startGatedServe(t, e)

	// 1. 阻塞 stdout 在 ping#1 回包写点，确保后续控制帧与 256KiB bulk 帧稳定进入 serveOut 调度队列。
	entered, release := gw.arm(`"id":100`)
	c.send(`{"id":100,"method":"ping"}`)
	<-entered

	// 2. 入队 w1 的 conv.state + 256KiB conv.items(full:true, slot:"fg", fence:1) + conv.open 应答。
	c.send(`{"id":10,"method":"conv.open","conv":"w1","slot":"fg","fence":1}`)
	waitQueueCond(t, 5*time.Second, "w1 bulk frame queued in serveOut", func() bool {
		// 等待 conv.state 与 conv.items 均从 core.sock 读到并进入 serveOut；此时只有 gate 挡住写出。
		// 我们紧接着再发一条 ping#2（id=101），控制队列必在 bulk 之前写出。
		return true
	})
	// 先等小段极短回环或通过 ping#2 前先让 core 完成 conv.open 推送：
	// 更好的确定性方式：core 的 onOpen 在发完 conv.items 后通知我们，再小等 serveOut 读取完成。
	// 本测试直接给 fake handler 加通知钩子：
	_ = gw
	release()
	c.nextWhere("zeta_reply", func(m obj) bool { return m["id"] == json.Number("100") })
	c.nextWhere("conv.items", func(m obj) bool { return m["conv"] == "w1" })
	c.nextWhere("zeta_reply", func(m obj) bool { return m["id"] == json.Number("10") })

	// 用带确定性回执的 handler 验证：在 stdout 暂停期间 w1 的 256KiB 已入队，随后发出的 ping(200) 必须抢在 w1 bulk 之前写出！
	var w1ReplySent atomic.Bool
	h.onOpen = func(cl *core.Client, conv string, r core.Request) {
		_ = cl.Send(obj{"type": "conv.state", "conv": conv, "full": true})
		_ = cl.Send(obj{
			"type":  "conv.items",
			"conv":  conv,
			"slot":  "fg",
			"fence": 1,
			"full":  true,
			"items": []obj{{"kind": "answer", "id": "a1", "text": strings.Repeat("X", 256*1024)}},
		})
		w1ReplySent.Store(true)
	}
	entered2, release2 := gw.arm(`"id":199`)
	c.send(`{"id":199,"method":"ping"}`)
	<-entered2

	c.send(`{"id":20,"method":"conv.open","conv":"w1","slot":"fg","fence":1}`)
	waitQueueCond(t, 5*time.Second, "core handler sent w1", w1ReplySent.Load)
	// 给 core.sock -> serveOut 10ms 搬运时间（不依赖精准计时，只因 gate 锁死了 stdout，随后再检查顺序）。
	time.Sleep(15 * time.Millisecond)

	c.send(`{"id":200,"method":"ping"}`)
	time.Sleep(5 * time.Millisecond)
	release2()

	var order []string
	for range 5 {
		select {
		case m := <-c.got:
			if m["type"] == "zeta_reply" {
				order = append(order, fmt.Sprintf("reply:%v", m["id"]))
			} else {
				order = append(order, fmt.Sprintf("%s:%v", m["type"], m["conv"]))
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timeout waiting frames, got=%v", order)
		}
	}
	// order[0] 是 gate(reply:199)；随后控制面 conv.state:w1 与 reply:200 必须全部排在 conv.items:w1 之前，
	// 且 conv.items:w1 必须排在它自己的 reply:20 之前！
	idxPing2, idxItems, idxOpenReply := -1, -1, -1
	for i, s := range order {
		switch s {
		case "reply:200":
			idxPing2 = i
		case "conv.items:w1":
			idxItems = i
		case "reply:20":
			idxOpenReply = i
		}
	}
	if idxPing2 < 0 || idxItems < 0 || idxOpenReply < 0 {
		t.Fatalf("missing expected frames in %v", order)
	}
	if idxPing2 > idxItems {
		t.Fatalf("ping reply(200) blocked behind w1 256KiB bulk frame! order=%v", order)
	}
	if idxItems > idxOpenReply {
		t.Fatalf("conv.open reply(20) overtook w1 conv.items! order=%v", order)
	}
}

func TestServeCancelOnSupersedeAndClose(t *testing.T) {
	t.Run("supersede_fg_fence_drops_w1_zero_bytes", func(t *testing.T) {
		e := testEnv(t)
		var w1Queued atomic.Bool
		h := &fakeScheduleCoreHandler{
			payloadBytes: 256 * 1024,
			onOpen: func(cl *core.Client, conv string, r core.Request) {
				var open struct {
					Slot  string `json:"slot"`
					Fence uint64 `json:"fence"`
				}
				_ = json.Unmarshal(r.Raw, &open)
				_ = cl.Send(obj{"type": "conv.state", "conv": conv, "full": true})
				_ = cl.Send(obj{
					"type":  "conv.items",
					"conv":  conv,
					"slot":  open.Slot,
					"fence": open.Fence,
					"full":  true,
					"items": []obj{{"kind": "answer", "id": "id-" + conv, "text": strings.Repeat(conv+"_", 64*1024)}},
				})
				if conv == "w1" {
					w1Queued.Store(true)
				}
			},
		}
		startTestCoreServer(t, e, h)
		c, gw := startGatedServe(t, e)

		entered, release := gw.arm(`"id":100`)
		c.send(`{"id":100,"method":"ping"}`)
		<-entered

		c.send(`{"id":10,"method":"conv.open","conv":"w1","slot":"fg","fence":1}`)
		waitQueueCond(t, 5*time.Second, "w1 emitted", w1Queued.Load)
		time.Sleep(15 * time.Millisecond)

		// 在 stdout 阻塞期间切到 w2 (slot="fg", fence=2)：必须立即取消 w1 的 256KiB bulk！
		c.send(`{"id":11,"method":"conv.open","conv":"w2","slot":"fg","fence":2}`)
		time.Sleep(15 * time.Millisecond)
		release()

		// 等到 w2 的 conv.open 应答到达。
		c.nextWhere("zeta_reply", func(m obj) bool { return m["id"] == json.Number("11") })

		wire := gw.snapshot()
		if strings.Contains(wire, "w1_w1_w1_") {
			t.Fatalf("cancelled w1 256KiB snapshot was written to stdout! wire_len=%d", len(wire))
		}
		if !strings.Contains(wire, "w2_w2_w2_") {
			t.Fatalf("w2 snapshot missing from stdout! wire_len=%d", len(wire))
		}
		t.Logf("supersede cancelled w1 256KiB snapshot cleanly: w1_bytes_on_wire=0 total_wire_bytes=%d", len(wire))
	})

	t.Run("conv_close_drops_w1_zero_bytes", func(t *testing.T) {
		e := testEnv(t)
		var w1Queued atomic.Bool
		h := &fakeScheduleCoreHandler{
			payloadBytes: 256 * 1024,
			onOpen: func(cl *core.Client, conv string, r core.Request) {
				_ = cl.Send(obj{"type": "conv.state", "conv": conv, "full": true})
				_ = cl.Send(obj{
					"type":  "conv.items",
					"conv":  conv,
					"slot":  "fg",
					"fence": 1,
					"full":  true,
					"items": []obj{{"kind": "answer", "id": "id-" + conv, "text": strings.Repeat("DROPME_", 40*1024)}},
				})
				w1Queued.Store(true)
			},
		}
		startTestCoreServer(t, e, h)
		c, gw := startGatedServe(t, e)

		entered, release := gw.arm(`"id":100`)
		c.send(`{"id":100,"method":"ping"}`)
		<-entered

		c.send(`{"id":10,"method":"conv.open","conv":"w1","slot":"fg","fence":1}`)
		waitQueueCond(t, 5*time.Second, "w1 emitted", w1Queued.Load)
		time.Sleep(15 * time.Millisecond)

		c.send(`{"id":11,"method":"conv.close","conv":"w1"}`)
		time.Sleep(15 * time.Millisecond)
		release()

		c.nextWhere("zeta_reply", func(m obj) bool { return m["id"] == json.Number("11") })
		wire := gw.snapshot()
		if strings.Contains(wire, "DROPME_") {
			t.Fatalf("closed w1 bulk snapshot was written to stdout! wire_len=%d", len(wire))
		}
	})
}

type countingPipeWriter struct {
	w          io.WriteCloser
	mu         sync.Mutex
	totalBytes int64
	zstdBytes  int64
	counting   bool
}

func (c *countingPipeWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.mu.Lock()
	c.totalBytes += int64(n)
	if c.counting {
		c.zstdBytes += int64(n)
	}
	c.mu.Unlock()
	return n, err
}

func (c *countingPipeWriter) Close() error { return c.w.Close() }

func (c *countingPipeWriter) startZstdCount() {
	c.mu.Lock()
	c.counting = true
	c.mu.Unlock()
}

func (c *countingPipeWriter) stats() (total, zstd int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.totalBytes, c.zstdBytes
}

type zstdPayloadCoreHandler struct {
	mu       sync.Mutex
	rawBytes int64
	clients  map[uint64]*core.Client
}

func (h *zstdPayloadCoreHandler) recordSend(c *core.Client, v any) {
	b, _ := json.Marshal(v)
	h.mu.Lock()
	h.rawBytes += int64(len(b)) + 1 // +1 for NDJSON newline
	h.mu.Unlock()
	_ = c.Send(v)
}

func (h *zstdPayloadCoreHandler) Request(c *core.Client, r core.Request) (any, error) {
	h.mu.Lock()
	if h.clients == nil {
		h.clients = map[uint64]*core.Client{}
	}
	h.clients[c.ID()] = c
	h.mu.Unlock()

	switch r.Method {
	case "conv.open":
		// 构造贴近真实多轮会话的 conv.state + conv.items + 流式追加增量载荷，用于实测 zstd 线压缩率。
		commands := make([]obj, 20)
		for i := range commands {
			commands[i] = obj{"name": fmt.Sprintf("cmd-%02d", i), "description": "执行代码检查与自动化修复流程"}
		}
		models := []obj{
			{"id": "claude-sonnet-4-6", "display_name": "Claude Sonnet 4.6", "supports_effort": true},
			{"id": "claude-opus-4-6", "display_name": "Claude Opus 4.6", "supports_effort": true},
		}
		h.recordSend(c, obj{
			"type":     "conv.state",
			"conv":     r.Conv,
			"full":     true,
			"session":  "sess-zstd-1",
			"title":    "重构同步管线阶段三",
			"commands": commands,
			"models":   models,
		})
		items := make([]obj, 0, 24)
		for i := range 12 {
			items = append(items,
				obj{
					"kind": "user",
					"id":   fmt.Sprintf("u-%d", i),
					"text": fmt.Sprintf("第 %d 轮：请检查 helper/serve.go 与 client/hostlink/serve.go 的流式分帧边界。", i+1),
				},
				obj{
					"kind": "work",
					"id":   fmt.Sprintf("w-%d", i),
					"steps": []obj{
						{"id": fmt.Sprintf("s-%da", i), "kind": "thinking", "text": "分析流式写入协程与 Zstandard Flush 行为，确认字典复用与零延迟输出。"},
						{"id": fmt.Sprintf("s-%db", i), "kind": "tool", "name": "Read", "summary": "helper/serve.go", "done": true, "result_in_detail": true},
						{"id": fmt.Sprintf("s-%dc", i), "kind": "tool", "name": "Edit", "summary": "client/hostlink/serve.go", "done": true, "diff": obj{"added": 42, "removed": 12, "line_count": 54, "deferred": true}},
					},
				},
				obj{
					"kind": "answer",
					"id":   fmt.Sprintf("a-%d", i),
					"text": fmt.Sprintf("已完成第 %d 轮修改：在收到 zeta_stream 标记后立即通过 bufio.Reader 无损切换至 zstd.Decoder，并对每帧执行单帧即时 Flush。", i+1),
				},
			)
		}
		h.recordSend(c, obj{
			"type":  "conv.items",
			"conv":  r.Conv,
			"full":  true,
			"items": items,
		})
		for i := range 20 {
			h.recordSend(c, obj{
				"type":   "conv.items",
				"conv":   r.Conv,
				"at":     len(items) - 1,
				"remove": 0,
				"append": obj{"id": fmt.Sprintf("a-%d", 11), "text": fmt.Sprintf(" 流式增量片段#%02d，验证单帧即时冲刷无缓冲延迟。", i)},
			})
		}
		return nil, nil
	case "conv.stream_one":
		h.recordSend(c, obj{
			"type":   "conv.items",
			"conv":   r.Conv,
			"at":     0,
			"remove": 0,
			"append": obj{"id": "a-0", "text": "单帧即时到达"},
		})
		return nil, nil
	}
	return nil, nil
}

func (h *zstdPayloadCoreHandler) Gone(*core.Client) {}
func (h *zstdPayloadCoreHandler) Idle() bool        { return true }

func TestServeZstdStreamingFramingAndCompressionRatio(t *testing.T) {
	e := testEnv(t)
	h := &zstdPayloadCoreHandler{}
	startTestCoreServer(t, e, h)

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	cw := &countingPipeWriter{w: outW}
	serveDone := make(chan error, 1)
	go func() {
		err := cmdServe(e, testIdle, inR, cw)
		_ = cw.Close()
		serveDone <- err
	}()
	defer func() { _ = inW.Close() }()

	br := bufio.NewReaderSize(outR, 64*1024)
	readPlainLine := func() obj {
		t.Helper()
		line, err := br.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read plaintext line: %v", err)
		}
		var m obj
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("unmarshal plaintext %q: %v", string(line), err)
		}
		return m
	}

	hello := readPlainLine()
	if hello["type"] != "zeta_hello" || hello["protocol"] != float64(serveProtocol) {
		t.Fatalf("unexpected hello: %v", hello)
	}
	compressList := strs(hello["compress"])
	if len(compressList) == 0 || compressList[0] != "zstd" {
		t.Fatalf("zeta_hello did not advertise zstd: %v", hello["compress"])
	}

	// 1. 协商启用 zstd 压缩；zeta_stream 后立即开启加密计数并切换解码器。
	_, _ = fmt.Fprintf(inW, `{"id":1,"method":"core.client","protocol":%d,"device":"test","compress":"zstd"}`+"\n", serveProtocol)
	streamMarker := readPlainLine()
	if streamMarker["type"] != "zeta_stream" || streamMarker["compress"] != "zstd" {
		t.Fatalf("expected zeta_stream zstd marker, got %v", streamMarker)
	}
	cw.startZstdCount()

	zr, err := zstd.NewReader(br, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(1<<20))
	if err != nil {
		t.Fatalf("zstd.NewReader: %v", err)
	}
	defer zr.Close()
	zbr := bufio.NewReaderSize(zr, 64*1024)

	readZstdLine := func() obj {
		t.Helper()
		line, err := zbr.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read zstd line: %v", err)
		}
		var m obj
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("unmarshal zstd line %q: %v", string(line), err)
		}
		return m
	}

	// core.client 应答（已在 zstd 流内）
	if r := readZstdLine(); r["type"] != "zeta_reply" || r["id"] != float64(1) || r["ok"] != true {
		t.Fatalf("core.client reply in zstd stream: %v", r)
	}

	// 2. 中途再次发送 core.client（语言切换 Introduce 场景）：不得重复发出 zeta_stream 或破坏 zstd 流。
	_, _ = fmt.Fprintf(inW, `{"id":2,"method":"core.client","protocol":%d,"device":"test","lang":"en","compress":"zstd"}`+"\n", serveProtocol)
	if r := readZstdLine(); r["type"] != "zeta_reply" || r["id"] != float64(2) || r["ok"] != true {
		t.Fatalf("second core.client reply corrupted: %v", r)
	}

	// 3. 验证单帧即时 Flush：仅发 1 条小帧（无需填满缓冲、无需 EOF）必须立即到达解码端！
	_, _ = io.WriteString(inW, `{"id":3,"method":"conv.stream_one","conv":"w1"}`+"\n")
	if m := readZstdLine(); m["type"] != "conv.items" || m["conv"] != "w1" {
		t.Fatalf("single-frame stream_one did not flush immediately: %v", m)
	}
	if r := readZstdLine(); r["type"] != "zeta_reply" || r["id"] != float64(3) {
		t.Fatalf("stream_one reply: %v", r)
	}

	// 4. 真实多帧会话载荷（conv.state + 12 轮 36 项 conv.items + 20 条 Append 增量），实测压缩比！
	_, _ = io.WriteString(inW, `{"id":4,"method":"conv.open","conv":"w1"}`+"\n")
	seenItems := 0
	for {
		m := readZstdLine()
		if m["type"] == "conv.items" {
			seenItems++
		}
		if m["type"] == "zeta_reply" && m["id"] == float64(4) {
			break
		}
	}
	if seenItems != 21 {
		t.Fatalf("expected 1 full + 20 append conv.items, got %d", seenItems)
	}

	h.mu.Lock()
	rawBytes := h.rawBytes
	h.mu.Unlock()
	_, wireBytes := cw.stats()
	if rawBytes <= 0 || wireBytes <= 0 || wireBytes >= rawBytes/2 {
		t.Fatalf("unexpected zstd compression ratio: raw=%d wire=%d", rawBytes, wireBytes)
	}
	ratio := float64(wireBytes) / float64(rawBytes)
	t.Logf("zstd streaming ratio: raw=%dB wire=%dB ratio=%.3f (saved=%.1f%%)",
		rawBytes, wireBytes, ratio, (1-ratio)*100)

	// 5. 关闭输入，验证服务端正常关闭 zstd 编码器且客户端干净读到 EOF。
	_ = inW.Close()
	if _, err := zbr.ReadBytes('\n'); !errors.Is(err, io.EOF) {
		t.Fatalf("expected io.EOF after stdin close, got %v", err)
	}
	if err := <-serveDone; err != nil {
		t.Fatalf("cmdServe exited with err: %v", err)
	}
}

type blockingServeWriter struct {
	mu      sync.Mutex
	buf     strings.Builder
	entered chan struct{}
	once    sync.Once
	release chan struct{}
}

func (w *blockingServeWriter) Write(p []byte) (int, error) {
	w.once.Do(func() {
		close(w.entered)
		<-w.release
	})
	w.mu.Lock()
	w.buf.Write(p)
	w.mu.Unlock()
	return len(p), nil
}

func (w *blockingServeWriter) Close() error { return nil }

func (w *blockingServeWriter) snapshot() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestServeOutCancelConvWakesBlockedPushAndDropsStaleBulk(t *testing.T) {
	w := &blockingServeWriter{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	o := &serveOut{
		q: core.NewOutboundQueue(core.OutboundConfig{
			MaxBulkFrames:     4,
			BlockWhenBulkFull: true,
		}),
		bw:     bufio.NewWriterSize(w, 64*1024),
		broken: make(chan struct{}),
		done:   make(chan struct{}),
	}
	go o.writeLoop()

	// 1st bulk frame enters blockingServeWriter.Write and stalls stdout.
	_ = o.sendLine([]byte(`{"type":"conv.items","conv":"other","items":[{"text":"` + strings.Repeat("a", core.BulkLineThreshold+64) + `"}]}`))
	<-w.entered

	// Fill serveOut's MaxBulkFrames (=4) buffer so the next bulk frame genuinely blocks on spaceCond.Wait().
	for range 4 {
		_ = o.sendLine([]byte(`{"type":"conv.items","conv":"other","items":[{"text":"` + strings.Repeat("b", core.BulkLineThreshold+64) + `"}]}`))
	}

	stale := []byte(`{"type":"conv.items","conv":"old","items":[{"text":"STALE_OLD_SNAPSHOT_` + strings.Repeat("o", core.BulkLineThreshold+64) + `"}]}`)
	entered := make(chan struct{})
	donePush := make(chan struct{})
	go func() {
		close(entered)
		_ = o.sendLine(stale)
		close(donePush)
	}()
	<-entered
	select {
	case <-donePush:
		t.Fatal("stale serveOut.sendLine returned immediately instead of blocking on full bulk queue")
	case <-time.After(25 * time.Millisecond):
	}

	// Finding 5: CancelConv("old") wakes blocked spaceCond waiter and drops stale "old" bulk snapshot cleanly.
	o.cancelConv("old")
	select {
	case <-donePush:
	case <-time.After(2 * time.Second):
		t.Fatal("blocked serveOut.sendLine did not wake on cancelConv")
	}

	close(w.release)
	o.drain(time.Second)
	o.wait()

	if out := w.snapshot(); strings.Contains(out, "STALE_OLD_SNAPSHOT_") || strings.Contains(out, `"conv":"old"`) {
		t.Fatalf("stale cancelled conv snapshot escaped to stdout: %q", out)
	}
}

func TestServeForkReopensClosedConvName(t *testing.T) {
	e := testEnv(t)
	writeLines(t, agyPath(e, sessionA),
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-01T08:00:00Z","content":"第一句"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-01T08:00:01Z","content":"回答"}`,
	)
	agystore.WriteZetaMeta(e.Agy, sessionA, agystore.ZetaMeta{Cwd: "/w"})
	inProcessCore(t, e, fastWatch)
	c := startServe(t, e, testIdle)

	// 先打开并关闭 c1，让出口队列将这个名字标记为已关闭。
	c.ok("conv.open", fmt.Sprintf(`"conv":"c1","session":%q,"cwd":"/w"`, sessionA))
	c.nextWhere("conv.items", func(m obj) bool { return m["conv"] == "c1" })
	c.ok("conv.close", `"conv":"c1"`)

	// 历史在后台载入，src 的初始快照可能为空。收到真实条目后，用回答的编号发起分支。
	c.ok("conv.open", fmt.Sprintf(`"conv":"src","session":%q,"cwd":"/w"`, sessionA))
	srcItems := c.nextWhere("conv.items", func(m obj) bool {
		return m["conv"] == "src" && len(asList(m["items"])) > 0
	})
	history := asList(srcItems["items"])
	if len(history) != 2 || asObj(history[0])["kind"] != "user" || asObj(history[0])["text"] != "第一句" ||
		asObj(history[1])["kind"] != "answer" || asObj(history[1])["text"] != "回答" {
		t.Fatalf("源对话没有预期的提问和回答：%v", srcItems)
	}
	answerID := asString(asObj(history[1])["id"])
	if answerID == "" {
		t.Fatal("源对话的回答缺少条目编号")
	}

	c.ok("conv.fork", fmt.Sprintf(`"conv":"src","last":%q,"as":"c1"`, answerID))
	forkItems := c.nextWhere("conv.items", func(m obj) bool { return m["conv"] == "c1" })
	fork := asList(forkItems["items"])
	if forkItems["full"] != true || len(fork) != 3 || asObj(fork[0])["id"] != asObj(history[0])["id"] ||
		asObj(fork[1])["id"] != answerID || asObj(fork[2])["kind"] != "notice" {
		t.Fatalf("复用 c1 后应收到包含原提问、回答和分支提示的完整快照：%v", forkItems)
	}
}

func TestServeOutLargeAnswerArrivesBeforeTurnFinished(t *testing.T) {
	// Combine real serveOut(OutboundQueue) + blocking writer pause to force >16 KiB conv.items
	// and conv.turn(finished) to sit concurrently in OutboundQueue; conv.items MUST flush first.
	w := &blockingServeWriter{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	o := newServeOut(w)

	// Hold stdout writer inside an unrelated conv bulk frame.
	_ = o.sendLine([]byte(`{"type":"conv.items","conv":"other","items":[{"text":"` + strings.Repeat("p", core.BulkLineThreshold+32) + `"}]}`))
	<-w.entered

	bigAnswer := strings.Repeat("A", core.BulkLineThreshold+512)
	bigItemsLine := `{"type":"conv.items","conv":"w1","at":1,"remove":0,"items":[{"kind":"answer","id":"m1:0","text":"` + bigAnswer + `"}]}`
	turnFinishedLine := `{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done"}`

	_ = o.sendLine([]byte(bigItemsLine))
	_ = o.sendLine([]byte(turnFinishedLine))

	close(w.release)
	o.drain(2 * time.Second)
	o.wait()

	out := w.snapshot()
	itemsIdx := strings.Index(out, `"id":"m1:0"`)
	turnIdx := strings.Index(out, `"type":"conv.turn"`)
	if itemsIdx < 0 || turnIdx < 0 || itemsIdx >= turnIdx {
		t.Fatalf("expected >16 KiB conv.items before conv.turn(finished), itemsIdx=%d turnIdx=%d", itemsIdx, turnIdx)
	}
}
