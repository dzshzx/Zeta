package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

func TestConversationThroughCore(t *testing.T) {
	e := newE2E(t, `{"title":"假 AGY 起的标题","steps":[{"thinking":"想一想"},{"text":"你好，我是按剧本回话的假 AGY","chunk":4,"delayMs":5}]}`+"\n"+
		`{"steps":[{"permission":{"toolCallId":"call-ls","name":"run_command","title":"列出文件","kind":"execute","rawInput":{"CommandLine":"ls","Description":"列出文件"},"options":[{"optionId":"allow_once","name":"Allow once","kind":"allow_once"},{"optionId":"reject_once","name":"Reject once","kind":"reject_once"}],"emitResult":true}},{"text":"有一个 a.txt"}]}`+"\n"+
		`{"steps":[{"text":"慢慢说","chunk":2,"delayMs":150},{"waitMark":"steer-unblock","waitMs":20000}]}`+"\n"+
		`{"steps":[{"text":"收到插话"}]}`+"\n"+
		`{"steps":[{"text":"等一下开头"},{"waitMark":"never-arrives","waitMs":20000}]}`+"\n"+
		`{"steps":[{"text":"重连后继续"}]}`+"\n")
	h := e.hub

	convID := h.NewChat()
	e.until(t, "打开新对话", func() bool { c := h.Conv(convID); return c != nil && !c.Opening })
	c := h.Conv(convID)
	if c.Conv == nil || c.Problem != nil || c.CwdProblem != nil {
		t.Fatalf("打开：%+v", c)
	}
	e.record("open")

	e.send(t, "你好，介绍一下自己")
	e.until(t, "第一轮答完", func() bool { return e.finished(t, chat.OutcomeDone) })
	e.until(t, "起好标题", func() bool { return e.state.Title == "假 AGY 起的标题" })
	if got := e.texts(); !slices.Equal(got, []string{"user:你好，介绍一下自己", "work:", "answer:你好，我是按剧本回话的假 AGY"}) {
		t.Fatalf("条目：%v", got)
	}
	if steps := e.shown[1].Steps; len(steps) != 1 || steps[0].Kind != items.Thinking || steps[0].Text != "想一想" {
		t.Fatalf("思考步骤：%v", steps)
	}
	if e.state.Busy || !e.state.Process || e.state.Session == "" {
		t.Fatalf("状态：%+v", e.state)
	}
	e.record("turn")

	e.send(t, "看看有什么文件")
	e.until(t, "工具确认", func() bool {
		return len(e.state.Prompts) == 1
	})
	p := e.state.Prompts[0]
	if p.Kind != prompt.KindPermission || p.ToolName != "run_command" || len(p.Options) == 0 {
		t.Fatalf("确认：%+v", p)
	}
	e.record("permission")
	e.do(t, func(conv *chat.Conversation) error {
		return conv.Answer(e.ctx(), p.RequestID, prompt.Reply{Kind: prompt.ReplyAllow, OptionID: "allow_once"})
	})
	e.until(t, "确认以后答完", func() bool { return e.finished(t, chat.OutcomeDone) })
	if got := e.texts(); got[len(got)-1] != "answer:有一个 a.txt" {
		t.Fatalf("确认以后的条目：%v", got)
	}
	e.record("permission-answered")

	e.send(t, "说慢点")
	e.until(t, "开始回答", func() bool { return e.state.Busy && strings.HasPrefix(e.last(), "answer:慢") })
	e.do(t, func(conv *chat.Conversation) error {
		return conv.Send(e.ctx(), coreapi.Outgoing{Text: "先说重点", BusyMode: string(sessionproto.BusySendAfterTurn)})
	})
	e.until(t, "排队", func() bool { return len(e.state.Queued) == 1 })
	if e.state.Queued[0].Text != "先说重点" {
		t.Fatalf("排队的：%+v", e.state.Queued)
	}
	e.record("queued")
	e.do(t, func(conv *chat.Conversation) error { return conv.Steer(e.ctx()) })
	e.until(t, "插话的那条答完", func() bool { return e.last() == "answer:收到插话" && !e.state.Busy })
	if len(e.state.Queued) != 0 {
		t.Fatalf("插话以后还排着：%+v", e.state.Queued)
	}
	e.record("steered")

	e.send(t, "等一下")
	e.until(t, "开始", func() bool { return e.state.Busy && strings.Contains(e.last(), "等一下开头") })
	e.turns = nil
	e.do(t, func(conv *chat.Conversation) error { return conv.Interrupt(e.ctx()) })
	e.until(t, "停下", func() bool { return e.finished(t, chat.OutcomeStopped) })
	e.record("stopped")

	session, before := e.state.Session, e.texts()
	pid := e.hostedPid(t)
	dialed := e.server.Dialed()
	e.server.DropAll()
	e.until(t, "看到断线", func() bool { return h.ConvLinkProblem(convID) != "" })
	e.until(t, "重连以后重新打开", func() bool { return e.reopened(2) })
	if e.fulls != 1 {
		t.Fatalf("重连未变化应跳过 conv.items（期望 fulls=1，实际 %d）", e.fulls)
	}
	if e.server.Dialed() <= dialed {
		t.Fatal("断线以后没有重新连 SSH")
	}
	if e.state.Session != session || !slices.Equal(e.texts(), before) {
		t.Fatalf("重新打开后：会话 %s（原来 %s），条目 %v", e.state.Session, session, e.texts())
	}
	e.record("reopened")
	e.turn(t, "重连后继续问", "重连后继续")
	if got := e.hostedPid(t); got != pid {
		t.Fatalf("托管进程换了（%d → %d）：不是接回原来的那个", pid, got)
	}

	e.do(t, func(conv *chat.Conversation) error { return conv.End(e.ctx()) })
	e.until(t, "进程结束", func() bool { return !e.state.Process })
	h.CloseChat()
	e.flush(t)
}

type e2e struct {
	hub         *Hub
	server      *sshtest.Server
	posts       chan func()
	another     func(t *testing.T) *Hub
	anotherTee  func(t *testing.T, tee func([]byte)) *Hub
	anotherWrap func(t *testing.T, wrap func(*host.Devices) Connector) *Hub

	conv      *chat.Conversation
	itemSeq   uint64
	turnSeq   uint64
	state     chat.State
	connected bool
	connRev   uint64
	shown     []items.Item
	turns     []chat.Turn
	fulls     int

	mu       sync.Mutex
	lines    []string
	recorded map[string][]string
}

func newE2E(t *testing.T, scenario string) *e2e {
	t.Helper()
	if testing.Short() {
		t.Skip("hub SSH/fake-agy e2e tests run only in full gate")
	}
	program := hubtest.LoadProgram(t, hostlink.ZetaHelper)
	key := sshtest.NewKey(t)
	server := sshtest.Start(t, sshtest.ShortHome(t), key.PublicKey())
	hubtest.InstallFakeAgy(t, "..", server.Home, scenario)
	x := sshlink.Host{ID: "r-e2e", Target: "zeta@127.0.0.1:" + strconv.Itoa(server.Port), Home: server.Home,
		DefaultCwd: server.Home, HostKey: sshlink.EncodeHostKey(server.HostKey.PublicKey())}
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetHosts([]sshlink.Host{x}); err != nil {
		t.Fatal(err)
	}
	e := &e2e{server: server, posts: make(chan func(), 1000), recorded: map[string][]string{}}
	devices := &teeDevices{Devices: &host.Devices{Links: sshlink.NewLinks(sshlink.KeyAuth{Signer: key}, time.Minute), Helper: program},
		tee: e.received}
	run, post := func(f func()) { go f() }, func(f func()) { e.posts <- f }
	mainHub := New(s, Ports{Conn: devices, Files: devices}, run, post)
	e.hub = mainHub
	e.anotherWrap = func(t *testing.T, wrap func(*host.Devices) Connector) *Hub {
		s, err := settings.Load(t.TempDir())
		if err == nil {
			err = s.SetHosts([]sshlink.Host{x})
		}
		if err != nil {
			t.Fatal(err)
		}
		other := &host.Devices{Links: sshlink.NewLinks(sshlink.KeyAuth{Signer: key}, time.Minute), Helper: program}
		conn := Connector(other)
		if wrap != nil {
			conn = wrap(other)
		}
		h := New(s, Ports{Conn: conn, Files: other}, run, post)
		t.Cleanup(h.Close)
		return h
	}
	e.anotherTee = func(t *testing.T, tee func([]byte)) *Hub {
		if tee == nil {
			return e.anotherWrap(t, nil)
		}
		return e.anotherWrap(t, func(other *host.Devices) Connector {
			return &teeDevices{Devices: other, tee: tee}
		})
	}
	e.another = func(t *testing.T) *Hub { return e.anotherWrap(t, nil) }
	// LIFO：先注册停核心，再注册关客户端，确保清理时先停客户端连接再停远端核心与 sshtest。
	t.Cleanup(func() { hubtest.StopCore(server.Home) })
	t.Cleanup(mainHub.Close)
	return e
}

type teeDevices struct {
	*host.Devices
	tee func(line []byte)
}

func (d *teeDevices) OpenChat(h sshlink.Host, push func(string, []byte), hello func(hostlink.Hello), problem func(string)) host.ChatLink {
	return d.Devices.OpenChat(h, func(kind string, line []byte) { d.tee(line); push(kind, line) }, hello, problem)
}

func appendConvLine(mu *sync.Mutex, dst *[]string, line []byte) {
	if !bytes.Contains(line, []byte(`"conv"`)) {
		return
	}
	var head struct {
		Conv *string `json:"conv"`
	}
	if json.Unmarshal(line, &head) != nil || head.Conv == nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	*dst = append(*dst, string(line))
}

func (e *e2e) received(line []byte) {
	appendConvLine(&e.mu, &e.lines, line)
}

func (e *e2e) until(t *testing.T, what string, done func() bool) {
	t.Helper()
	e.untilWith(t, 30*time.Second, what, done)
}

func (e *e2e) untilConnect(t *testing.T, what string, done func() bool) {
	t.Helper()
	e.untilWith(t, 60*time.Second, what, done)
}

func (e *e2e) untilWith(t *testing.T, limit time.Duration, what string, done func() bool) {
	t.Helper()
	deadline := time.After(limit)
	for {
		e.take(t)
		if done() {
			return
		}
		select {
		case f := <-e.posts:
			f()
		case <-time.After(20 * time.Millisecond):
		case <-deadline:
			t.Fatalf("%s内没等到%s；条目 %v，状态 busy %v queued %d prompts %d，连接 %q，会话列表 %q", limit, what, e.texts(), e.state.Busy,
				len(e.state.Queued), len(e.state.Prompts), e.hub.ConvLinkProblem(e.hub.ForegroundID()), e.hub.Problem())
		}
	}
}

func (e *e2e) reopened(n int) bool {
	return e.connected && e.hub.ConvLinkProblem(e.hub.ForegroundID()) == "" && e.connRev >= uint64(2*n-1)
}

func (e *e2e) take(t *testing.T) {
	t.Helper()
	c := e.hub.Conv(e.hub.ForegroundID())
	if c == nil || c.Conv == nil {
		return
	}
	if e.conv != c.Conv {
		e.conv = c.Conv
		e.itemSeq, e.turnSeq = 0, 0
	}
	u := c.Conv.ReadSince(e.itemSeq, e.turnSeq, false)
	e.itemSeq, e.turnSeq = u.ItemSeq, u.TurnSeq
	e.state, e.connected, e.connRev = u.State, u.Connected, u.Revs.Connected
	for _, ch := range u.Items {
		if ch.Full {
			e.shown = ch.Items
			e.fulls++
			continue
		}
		if ch.StepPatch != nil {
			next, err := items.ApplyStepPatch(e.shown, ch.At, *ch.StepPatch)
			if err != nil {
				t.Fatal(err)
			}
			e.shown = next
			continue
		}
		if ch.Append != nil {
			next, err := items.ApplyAppend(e.shown, ch.At, *ch.Append)
			if err != nil {
				t.Fatal(err)
			}
			e.shown = next
			continue
		}
		next, err := items.Splice(e.shown, ch.At, ch.Remove, ch.Items)
		if err != nil {
			t.Fatal(err)
		}
		e.shown = next
	}
	e.turns = append(e.turns, u.Turns...)
}

func (e *e2e) finished(t *testing.T, outcome string) bool {
	t.Helper()
	for i, turn := range e.turns {
		if turn.Phase == chat.TurnFinished {
			e.turns = slices.Delete(e.turns, 0, i+1)
			if turn.Outcome != outcome {
				t.Fatalf("一轮以 %s 结束（要 %s）：%s", turn.Outcome, outcome, turn.Text)
			}
			return true
		}
	}
	return false
}

func (e *e2e) texts() []string {
	var out []string
	for _, it := range e.shown {
		out = append(out, string(it.Kind)+":"+it.Text)
	}
	return out
}

func (e *e2e) last() string {
	texts := e.texts()
	if len(texts) == 0 {
		return ""
	}
	return texts[len(texts)-1]
}

func (e *e2e) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	go func() { <-ctx.Done(); cancel() }()
	return ctx
}

func (e *e2e) do(t *testing.T, f func(conv *chat.Conversation) error) {
	t.Helper()
	done := make(chan error, 1)
	conv := e.hub.Conv(e.hub.ForegroundID()).Conv
	go func() { done <- f(conv) }()
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			return
		case f := <-e.posts:
			f()
		case <-time.After(30 * time.Second):
			t.Fatal("请求 30 秒没有应答")
		}
	}
}

func (e *e2e) send(t *testing.T, text string) {
	t.Helper()
	e.do(t, func(conv *chat.Conversation) error { return conv.Send(e.ctx(), coreapi.Outgoing{Text: text}) })
}

func (e *e2e) turn(t *testing.T, text, answer string) {
	t.Helper()
	e.send(t, text)
	e.until(t, text+" 答完", func() bool { return e.finished(t, chat.OutcomeDone) })
	if got := e.last(); got != "answer:"+answer {
		t.Fatalf("%s 的回答：%q（条目 %v）", text, got, e.texts())
	}
}

func (e *e2e) hostedPid(t *testing.T) int {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(e.server.Home, ".cache", host.LinuxName, "hosts", "*", "meta.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("托管目录应有一个：%v %v", files, err)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		PID int `json:"pid"`
	}
	if err := json.Unmarshal(b, &meta); err != nil || meta.PID <= 0 {
		t.Fatalf("%s：%v", files[0], err)
	}
	return meta.PID
}

var sessionLike = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

var recordedStages = []string{
	"open", "turn", "permission", "permission-answered",
	"queued", "steered", "stopped", "reopened",
}

var recordedStandaloneStages = []string{"history"}

func (e *e2e) record(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.recorded[name] = e.lines
	e.lines = nil
}

func (e *e2e) flush(t *testing.T) {
	dir := os.Getenv("ZETA_RECORD_DIR")
	if dir == "" {
		return
	}
	ids := map[string]string{}
	// 先按字典序输出主流程阶段，再输出独立冷开阶段，避免 history 插在主流程字典序中间导致主阶段 UUID（如 ...0001–...0006）漂移。
	var names, standalone []string
	for _, name := range slices.Sorted(maps.Keys(e.recorded)) {
		if slices.Contains(recordedStandaloneStages, name) {
			standalone = append(standalone, name)
		} else {
			names = append(names, name)
		}
	}
	for _, name := range append(names, standalone...) {
		lines := e.recorded[name]
		var b bytes.Buffer
		for _, line := range lines {
			line = strings.ReplaceAll(line, e.server.Home, "/home/zeta")
			line = sessionLike.ReplaceAllStringFunc(line, func(id string) string {
				if _, ok := ids[id]; !ok {
					ids[id] = fmt.Sprintf("00000000-0000-4000-8000-%012d", len(ids)+1)
				}
				return ids[id]
			})
			b.WriteString(line + "\n")
		}
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func seedAgySession(t *testing.T, home, id, cwd, title, userText string) string {
	t.Helper()
	brainDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", id)
	trPath := filepath.Join(brainDir, ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(trPath), 0o755); err != nil {
		t.Fatal(err)
	}
	line, err := json.Marshal(map[string]any{
		"step_index": 0,
		"source":     "USER_EXPLICIT",
		"type":       "USER_INPUT",
		"status":     "DONE",
		"content":    "<USER_REQUEST>\n" + userText + "\n</USER_REQUEST>",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trPath, append(line, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	meta := map[string]any{"cwd": cwd}
	if title != "" {
		meta["title"] = title
	}
	metaRaw, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brainDir, ".zeta_meta.json"), append(metaRaw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	return trPath
}

func seedAgyImage(t *testing.T, home, id string, png []byte) {
	t.Helper()
	brainDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", id)
	imgDir := filepath.Join(brainDir, ".zeta_images")
	if err := os.MkdirAll(imgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(imgDir, "t0-0.png"), png, 0o600); err != nil {
		t.Fatal(err)
	}
	idx := `[{"turn":0,"file":"t0-0.png","mediaType":"image/png"}]`
	if err := os.WriteFile(filepath.Join(brainDir, ".zeta_images.json"), []byte(idx), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeFakeAgyMark(t *testing.T, home, name string) {
	t.Helper()
	marks := filepath.Join(home, ".config", "zeta-dev", "fake-agy", "marks")
	if err := os.MkdirAll(marks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(marks, name), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestForegroundActiveConvBackgroundAndReconnectThroughCore(t *testing.T) {
	if testing.Short() {
		t.Skip("real core e2e")
	}
	e := newE2E(t, `{"steps":[{"text":"前半"},{"waitMark":"go","waitMs":20000},{"text":"后半"}]}`+"\n"+`{"steps":[{"text":"二号答"}]}`+"\n")
	h := e.hub
	h.SetTrackRunning(true)

	const idBFile = "bbbbbbbb-0000-4000-8000-000000000022"
	seedAgySession(t, e.server.Home, idBFile, e.server.Home, "", "旧消息")

	var evMu sync.Mutex
	var idA, idB string
	var fgATurnAnswer string
	var fgATurnFinished bool

	h.OnConvEvent(func(ev ConvEvent) {
		evMu.Lock()
		defer evMu.Unlock()
		if idA != "" && ev.ConvID == idA && ev.Type == EventTurnFinished {
			fgATurnAnswer = ev.Answer
			fgATurnFinished = true
		}
	})

	h.Start()
	e.untilConnect(t, "远端连上且 session B 列出", func() bool {
		return len(h.Hosts()) > 0 && h.Hosts()[0].Hostname != "" && find(h, idBFile).ID != ""
	})
	backendID := h.Hosts()[0].ID

	evMu.Lock()
	idA = h.NewChat()
	evMu.Unlock()
	e.until(t, "A 打开就绪", func() bool {
		c := h.Conv(idA)
		return c != nil && !c.Opening && c.Conv != nil && c.Conv.Opened()
	})

	// Start active turn on A; wait until A is busy with "前半".
	e.send(t, "问A")
	e.until(t, "A 正在回答且收到前半", func() bool {
		c := h.Conv(idA)
		if c == nil || c.Conv == nil || !c.Conv.Busy() {
			return false
		}
		for _, it := range c.Conv.Items() {
			if strings.Contains(it.Text, "前半") {
				return true
			}
		}
		return false
	})

	// Switch to B in foreground while A stays active in background.
	idB = h.OpenSession(find(h, idBFile))
	e.until(t, "B 在前台就绪，A 仍在后台忙碌", func() bool {
		ca, cb := h.Conv(idA), h.Conv(idB)
		return h.ForegroundID() == idB && cb != nil && !cb.Opening && cb.Conv != nil && cb.Conv.Connected() &&
			ca != nil && !ca.Opening && ca.Conv != nil && ca.Conv.Busy()
	})

	// Drop SSH/serve connection while A is active background & B is foreground, then wait for reconnect.
	dialed := e.server.Dialed()
	e.server.DropAll()
	e.until(t, "断线重连后 A 与 B 都恢复连接且无错误", func() bool {
		if e.server.Dialed() <= dialed {
			return false
		}
		ca, cb := h.Conv(idA), h.Conv(idB)
		return ca != nil && ca.Conv != nil && ca.Conv.Connected() && h.ConvLinkProblem(idA) == "" &&
			cb != nil && cb.Conv != nil && cb.Conv.Connected() && h.ConvLinkProblem(idB) == ""
	})

	// Unblock fake-agy for A; background A must receive "后半" and finish turn cleanly!
	writeFakeAgyMark(t, e.server.Home, "go")
	_ = backendID
	e.until(t, "后台 A 收到后半并完成轮次", func() bool {
		evMu.Lock()
		defer evMu.Unlock()
		return fgATurnFinished && strings.Contains(fgATurnAnswer, "后半")
	})
}
