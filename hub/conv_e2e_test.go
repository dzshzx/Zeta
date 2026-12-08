package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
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
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/hub/testasset"
)

// 整条链路：中枢经 SSH（sshtest，命令在临时家目录里真跑 bash）起 zeta-helper serve，serve 拉起核心，核心经 host-run
// 起按剧本回话的假 Claude（tools/fake-claude，放成 ~/.local/bin/claude）。走一遍：新对话、流式回答、工具确认、
// 回答中排队再插话、停止、断线重连后重新打开。设了 ZETA_RECORD_DIR 时把各段收到的推送写成 hubtest/recorded 的样子。
func TestConversationThroughCore(t *testing.T) {
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("假 Claude 要 %s：%v", tool, err)
		}
	}
	e := newE2E(t, `{"title":"假 Claude 起的标题","steps":[{"thinking":"想一想"},{"text":"你好，我是按剧本回话的假 Claude","chunk":4,"delay":5}]}
{"steps":[{"tool":"Bash","input":{"command":"ls","description":"列出文件"},"result":"a.txt","ask":true},{"text":"有一个 a.txt"}]}
{"steps":[{"text":"慢慢说","chunk":2,"delay":200},{"pause":20000}]}
{"steps":[{"text":"收到插话"}]}
{"steps":[{"pause":20000}]}
{"steps":[{"text":"重连后继续"}]}
`)
	h := e.hub

	convID := h.NewChat()
	e.until(t, "打开新对话", func() bool { c := h.Conv(convID); return c != nil && !c.Opening })
	c := h.Conv(convID)
	if c.Conv == nil || c.Problem != nil || c.CwdProblem != nil {
		t.Fatalf("打开：%+v", c)
	}
	e.record("open")

	// 一轮：流式回答，答完起标题
	e.send(t, "你好，介绍一下自己")
	e.until(t, "第一轮答完", func() bool { return e.finished(t, chat.OutcomeDone) })
	e.until(t, "起好标题", func() bool { return e.state.Title == "假 Claude 起的标题" })
	if got := e.texts(); !slices.Equal(got, []string{"user:你好，介绍一下自己", "thought:想一想", "answer:你好，我是按剧本回话的假 Claude"}) {
		t.Fatalf("条目：%v", got)
	}
	if e.state.Busy || !e.state.Process || e.state.Session == "" || e.state.Usage.Model == "" {
		t.Fatalf("状态：%+v", e.state)
	}
	e.record("turn")

	// 工具确认：允许以后工具跑完、接着回答
	e.send(t, "看看有什么文件")
	e.until(t, "工具确认", func() bool {
		return len(e.state.Prompts) == 1 && len(e.shown) > 0 && e.shown[len(e.shown)-1].Kind == items.Work
	})
	p := e.state.Prompts[0]
	if p.Kind != prompt.KindPermission || p.ToolName != "Bash" || len(p.SuggestionLines) == 0 {
		t.Fatalf("确认：%+v", p)
	}
	e.record("permission")
	e.do(t, func(conv *chat.Conversation) error {
		return conv.Answer(e.ctx(), p.RequestID, prompt.Reply{Kind: prompt.ReplyAllow})
	})
	e.until(t, "确认以后答完", func() bool { return e.finished(t, chat.OutcomeDone) })
	if got := e.texts(); got[len(got)-1] != "answer:有一个 a.txt" {
		t.Fatalf("确认以后的条目：%v", got)
	}
	e.record("permission-answered")

	// 回答中再发一条：排队；立即插话以后这一轮收尾，排队的那条接着开始
	e.send(t, "说慢点")
	e.until(t, "开始回答", func() bool { return e.state.Busy && strings.HasPrefix(e.last(), "answer:慢") })
	e.send(t, "先说重点")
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

	// 停止
	e.send(t, "等一下")
	e.until(t, "开始", func() bool { return e.state.Busy })
	e.turns = nil
	e.do(t, func(conv *chat.Conversation) error { return conv.Interrupt(e.ctx()) })
	e.until(t, "停下", func() bool { return e.finished(t, chat.OutcomeStopped) })
	e.record("stopped")

	// 断线：重连以后接着这个会话重新打开，条目整份再来一份，且原托管进程继续接下一轮
	session, before := e.state.Session, e.texts()
	pid := e.hostedPid(t)
	dialed := e.server.Dialed()
	e.server.DropAll()
	e.until(t, "看到断线", func() bool { return h.ConvLinkProblem(convID) != "" })
	e.until(t, "重连以后重新打开", func() bool { return h.ConvLinkProblem(convID) == "" && e.connected && e.fulls == 2 })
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

	// 结束进程、关掉对话
	e.do(t, func(conv *chat.Conversation) error { return conv.End(e.ctx()) })
	e.until(t, "进程结束", func() bool { return !e.state.Process })
	h.CloseChat()
	e.flush(t)
	if os.Getenv("ZETA_RECORD_DIR") == "" {
		e.verifyRecorded(t)
	}
}

// e2e 是一次端到端测试：真的 serve 和核心，中枢的 run 在后台跑，post 排进 posts 由测试的 goroutine 执行（像窗口的主线程）。
type e2e struct {
	hub    *Hub
	server *sshtest.Server
	posts  chan func()
	// another 起同一台设备的另一个客户端（自己的设置、自己的 SSH 连接），推来的同样排进 posts
	another func(t *testing.T) *Hub

	// 下面只在测试的 goroutine 上动：像界面那样按游标 ReadSince 读下来、套上增量拼出来的样子
	conv      *chat.Conversation
	itemSeq   uint64
	turnSeq   uint64
	state     chat.State
	connected bool
	shown     []items.Item
	turns     []chat.Turn
	fulls     int // 收到过几次整份的条目：打开一次，重连后重新打开再一次

	mu       sync.Mutex
	lines    []string // 收到的推送，还没写出去的
	recorded map[string][]string
}

var (
	e2eHelperOnce sync.Once
	e2eHelperTmpl *hostlink.Program
	e2eHelperErr  error
)

func loadE2EHelper(t testing.TB) *hostlink.Program {
	t.Helper()
	e2eHelperOnce.Do(func() {
		e2eHelperTmpl, e2eHelperErr = host.LoadProgram(testasset.ReadHelperAsset, hostlink.ZetaHelper)
	})
	if e2eHelperErr != nil {
		t.Fatal(e2eHelperErr)
	}
	return e2eHelperTmpl.Clone()
}

func newE2E(t *testing.T, scenario string) *e2e {
	t.Helper()
	if testing.Short() {
		t.Skip("hub SSH/fake-claude e2e tests run only in full gate")
	}
	program := loadE2EHelper(t)
	key := sshtest.NewKey(t)
	server := sshtest.Start(t, sshtest.ShortHome(t), key.PublicKey())
	fake, err := os.ReadFile("../tools/fake-claude/fake-claude.sh")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(server.Home, ".local/bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	// 登录 shell 的 PATH 补上了 ~/.local/bin，host-run 起的 claude 就是它；剧本放在它旁边（fake-claude 默认在自己的目录里找）
	if err := os.WriteFile(filepath.Join(bin, "claude"), fake, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "scenario.jsonl"), []byte(scenario), 0o644); err != nil {
		t.Fatal(err)
	}
	x := sshlink.Host{ID: "r-e2e", Target: "zeta@127.0.0.1:" + strconv.Itoa(server.Port), Home: server.Home,
		DefaultCwd: server.Home, Via: sshlink.ViaDirect, HostKey: sshlink.EncodeHostKey(server.HostKey.PublicKey())}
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
	e.hub = New(s, Ports{Conn: devices, Files: devices}, run, post)
	e.another = func(t *testing.T) *Hub {
		s, err := settings.Load(t.TempDir())
		if err == nil {
			err = s.SetHosts([]sshlink.Host{x})
		}
		if err != nil {
			t.Fatal(err)
		}
		other := &host.Devices{Links: sshlink.NewLinks(sshlink.KeyAuth{Signer: key}, time.Minute), Helper: program}
		return New(s, Ports{Conn: other, Files: other}, run, post)
	}
	t.Cleanup(func() { hubtest.StopCore(server.Home) })
	return e
}

// teeDevices 在真设备之外记下对话连接上收到的每一行推送。
type teeDevices struct {
	*host.Devices
	tee func(line []byte)
}

func (d *teeDevices) OpenChat(h sshlink.Host, push func([]byte), hello func(hostlink.Hello), problem func(string)) host.ChatLink {
	return d.Devices.OpenChat(h, func(line []byte) { d.tee(line); push(line) }, hello, problem)
}

// received 只记对话的推送（带 conv 的）：录下的各段给别的测试重放一段对话用，连接上的其他推送（订阅额度推来的
// quota.snapshot 这类）重放时会改掉中枢里和对话无关的状态。
func (e *e2e) received(line []byte) {
	var head struct {
		Conv *string `json:"conv"`
	}
	if json.Unmarshal(line, &head) != nil || head.Conv == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lines = append(e.lines, string(line))
}

// until 执行交回主线程的事、像界面那样取走对话的变化，直到 done 为真；限时 30 秒。
func (e *e2e) until(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.After(30 * time.Second)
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
			t.Fatalf("30 秒内没等到%s；条目 %v，状态 busy %v queued %d prompts %d，连接 %q，会话列表 %q", what, e.texts(), e.state.Busy,
				len(e.state.Queued), len(e.state.Prompts), e.hub.ConvLinkProblem(e.hub.ForegroundID()), e.hub.Problem())
		}
	}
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
	e.state, e.connected = u.State, u.Connected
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

// finished：收到过以 outcome 结束的一轮（取走它，下一轮重新等）；那一轮以别的结果结束时测试失败。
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

// ctx 是一个请求的限时（到点自己释放）。
func (e *e2e) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	go func() { <-ctx.Done(); cancel() }()
	return ctx
}

// do 在测试的 goroutine 上对对话做一件事（真界面里经 RunOnConv 放到后台）。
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

// turn 发 text，等这一轮答完、最后一条回答是 answer。
func (e *e2e) turn(t *testing.T, text, answer string) {
	t.Helper()
	e.send(t, text)
	e.until(t, text+" 答完", func() bool { return e.finished(t, chat.OutcomeDone) })
	if got := e.last(); got != "answer:"+answer {
		t.Fatalf("%s 的回答：%q（条目 %v）", text, got, e.texts())
	}
}

// hostedPid 是那台设备上唯一一个托管目录里 meta.json 记的进程号。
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

// sessionLike 是录下的推送里每次不同的会话号、消息号这类 UUID。
var (
	sessionLike  = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	fakeMsgLike  = regexp.MustCompile(`msg_fake_[0-9a-f]+`)
	fakeToolLike = regexp.MustCompile(`toolu_fake_[0-9a-f]+`)
)

var recordedStages = []string{
	"open", "turn", "permission", "permission-answered",
	"queued", "steered", "stopped", "reopened",
}

type noopChatCaller struct{}

func (noopChatCaller) Call(context.Context, string, map[string]any) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

type recordedStageSnapshot struct {
	State chat.State   `json:"state"`
	Items []items.Item `json:"items"`
}

// replayStageSnapshots 用真实 chat.Client 依次重放各段推送，返回每个阶段结束时归一化后的终态 JSON 快照，
// 屏蔽流式切分时序、时间戳、耗时、家目录与随机编号，用于检测仓内 hubtest/recorded 录音与真实核心协议漂移。
func replayStageSnapshots(t *testing.T, stages []string, linesByStage map[string][]string, home string) map[string]string {
	t.Helper()
	cl := chat.NewClient(noopChatCaller{}, func() {})
	conv, err := cl.Open(context.Background(), chat.Spec{})
	if err != nil {
		t.Fatalf("open replay conv: %v", err)
	}
	var shown []items.Item
	idMap := map[string]string{}
	msgMap := map[string]string{}
	toolMap := map[string]string{}
	mapToken := func(m map[string]string, prefix, raw string) string {
		if v, ok := m[raw]; ok {
			return v
		}
		v := fmt.Sprintf("%s%d", prefix, len(m)+1)
		m[raw] = v
		return v
	}

	var itemSeq uint64
	out := make(map[string]string, len(stages))
	for _, stage := range stages {
		for _, line := range linesByStage[stage] {
			if home != "" {
				line = strings.ReplaceAll(line, home, "/home/zeta")
			}
			cl.Handle([]byte(line))
		}
		u := conv.ReadSince(itemSeq, 0, false)
		itemSeq = u.ItemSeq
		shown = applyRecordedItemChanges(t, stage, shown, u.Items)
		snap := normalizeStageSnapshot(stage, u.State, shown)
		raw, err := json.Marshal(snap)
		if err != nil {
			t.Fatalf("marshal stage %s: %v", stage, err)
		}
		norm := sessionLike.ReplaceAllStringFunc(string(raw), func(s string) string { return mapToken(idMap, "UUID_", s) })
		norm = fakeMsgLike.ReplaceAllStringFunc(norm, func(s string) string { return mapToken(msgMap, "MSG_", s) })
		norm = fakeToolLike.ReplaceAllStringFunc(norm, func(s string) string { return mapToken(toolMap, "TOOL_", s) })
		out[stage] = norm
	}
	return out
}

func applyRecordedItemChanges(t *testing.T, stage string, shown []items.Item, changes []chat.ItemsChange) []items.Item {
	t.Helper()
	for _, ch := range changes {
		var err error
		switch {
		case ch.Full:
			shown = ch.Items
		case ch.StepPatch != nil:
			shown, err = items.ApplyStepPatch(shown, ch.At, *ch.StepPatch)
		case ch.Append != nil:
			shown, err = items.ApplyAppend(shown, ch.At, *ch.Append)
		default:
			shown, err = items.Splice(shown, ch.At, ch.Remove, ch.Items)
		}
		if err != nil {
			t.Fatalf("stage %s change: %v", stage, err)
		}
	}
	return shown
}

func normalizeStageSnapshot(stage string, st chat.State, list []items.Item) recordedStageSnapshot {
	st.LastActivity = 0
	if len(st.Usage.Turns) > 0 {
		turns := slices.Clone(st.Usage.Turns)
		for i := range turns {
			turns[i].DurationMs = nil
		}
		st.Usage.Turns = turns
	}
	cloned := slices.Clone(list)
	for i := range cloned {
		if len(cloned[i].Steps) > 0 {
			steps := slices.Clone(cloned[i].Steps)
			for j := range steps {
				if steps[j].StartedAt != 0 {
					steps[j].StartedAt = 1
				}
				if steps[j].EndedAt != 0 {
					steps[j].EndedAt = 1
				}
			}
			cloned[i].Steps = steps
		}
		// queued 阶段假 Claude 每 200ms 吐 2 字「慢慢说」，截断瞬间已吐出的前缀字数、streaming 标记与输出 token 取决于调度，
		// steered/stopped/reopened 会保留被打断前的那条回答，将其前缀统一折成「慢*」以免误报。
		if cloned[i].Kind == items.Answer && strings.HasPrefix(cloned[i].Text, "慢") && strings.HasPrefix("慢慢说", cloned[i].Text) {
			cloned[i].Text = "慢*"
			if stage == "queued" {
				cloned[i].Streaming = false
			}
		}
	}
	// queued 阶段中流式 token 计数随已吐出字数微调，且在 steered 后的总输出 token 也会随之偏移 1-2 个 token。
	if stage == "queued" || stage == "steered" || stage == "stopped" || stage == "reopened" {
		st.Usage.ContextTokens = nil
		st.Usage.Fraction = nil
		st.Usage.CostPartial = false
		st.Usage.Total = usage.Tokens{}
		for i := range st.Usage.Turns {
			st.Usage.Turns[i].Tokens = usage.Tokens{}
		}
	}
	return recordedStageSnapshot{State: st, Items: cloned}
}

func (e *e2e) verifyRecorded(t *testing.T) {
	t.Helper()
	e.mu.Lock()
	liveLines := maps.Clone(e.recorded)
	e.mu.Unlock()
	storedLines := make(map[string][]string, len(recordedStages))
	for _, stage := range recordedStages {
		storedLines[stage] = hubtest.Recorded(stage, hubtest.RecordedConv)
	}
	live := replayStageSnapshots(t, recordedStages, liveLines, e.server.Home)
	stored := replayStageSnapshots(t, recordedStages, storedLines, "")
	for _, stage := range recordedStages {
		if live[stage] != stored[stage] {
			t.Errorf("录音阶段 %q 终态与真实核心输出不一致（若协议有意变动，请跑 ZETA_RECORD_DIR=hubtest/recorded go test ./hub -run TestConversationThroughCore 更新录音）：\n实际：%s\n录音：%s",
				stage, live[stage], stored[stage])
		}
	}
}

// record 把上次以后收到的推送记成一段。
func (e *e2e) record(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.recorded[name] = e.lines
	e.lines = nil
}

// flush：设了 ZETA_RECORD_DIR 时把录下的各段写出去，家目录换成 /home/zeta，各个会话号、消息号按出现的先后换成固定的。
func (e *e2e) flush(t *testing.T) {
	dir := os.Getenv("ZETA_RECORD_DIR")
	if dir == "" {
		return
	}
	ids := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(e.recorded)) {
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
