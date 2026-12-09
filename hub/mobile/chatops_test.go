package mobile

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// openChat 加一台假设备、在上面开新对话并等它打开；answer 答对话连接上的请求（nil 是都答空）。
func openChat(t *testing.T, answer func(hubtest.Call) (json.RawMessage, error)) (*Core, *hubtest.Devices, *hubtest.ChatLink, chan struct{}) {
	t.Helper()
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(x hubtest.Call) (json.RawMessage, error) {
			if x.Method == "conv.open" {
				for _, line := range hubtest.Recorded("open", x.Conv()) {
					l.Push(line)
				}
				return nil, nil
			}
			if answer != nil {
				return answer(x)
			}
			return nil, nil
		})
	}
	p := call[Probed](t, c, "probe.via", map[string]string{"target": "me@box"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	id := fullState(t, c).Devices[0].ID
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && ch.Conv != nil && !ch.Opening })
	for {
		fg := fullState(t, c).ForegroundChat()
		if fg != nil && fg.Connected {
			break
		}
		<-changed
	}
	return c, d, d.Chat(id), changed
}

// tookCall 等到对话连接上收到 method，返回它。
func tookCall(t *testing.T, c *Core, changed chan struct{}, l *hubtest.ChatLink, method string) hubtest.Call {
	t.Helper()
	var got *hubtest.Call
	until(t, c, changed, func() bool {
		for _, x := range l.Took() {
			if x.Method == method {
				got = &x
			}
		}
		return got != nil
	})
	return *got
}

// 改写、重新生成、删除一轮、还原代码各交给核心对应的请求。
func TestRoundActions(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	fg := fullState(t, c).ForegroundChat()
	if fg == nil || !fg.CanRewind {
		t.Fatalf("打开后 can_rewind 为假：%+v", fg)
	}
	call[map[string]bool](t, c, "rewrite", map[string]any{"target": "u1", "text": "改过的"})
	if x := tookCall(t, c, changed, l, "conv.rewrite"); x.Str("target") != "u1" || x.Str("text") != "改过的" {
		t.Fatalf("改写 %s", x.JSON())
	}
	// 带回原消息里的图：是图片的照带（Original 跟着），认不出的不带
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n0000"))
	call[map[string]bool](t, c, "rewrite", map[string]any{"target": "u5", "text": "带图", "images": []map[string]string{
		{"data": png, "original": "/w/a.png"}, {"data": base64.StdEncoding.EncodeToString([]byte("不是图"))}}})
	var x hubtest.Call
	until(t, c, changed, func() bool {
		for _, y := range l.Took() {
			if y.Method == "conv.rewrite" && y.Str("target") == "u5" {
				x = y
				return true
			}
		}
		return false
	})
	var sent struct {
		Images []coreapi.Image `json:"images"`
	}
	if err := json.Unmarshal([]byte(x.JSON()), &sent); err != nil || len(sent.Images) != 1 ||
		sent.Images[0].MediaType != "image/png" || sent.Images[0].Original != "/w/a.png" {
		t.Fatalf("改写带的图 %s", x.JSON())
	}
	call[map[string]bool](t, c, "drop", map[string]any{"target": "u2"})
	if x := tookCall(t, c, changed, l, "conv.drop"); x.Str("target") != "u2" {
		t.Fatalf("删除 %s", x.JSON())
	}
	call[map[string]bool](t, c, "restorecode", map[string]any{"target": "u3", "drop": true})
	if x := tookCall(t, c, changed, l, "conv.restore_code"); x.Str("target") != "u3" || x.Params["drop"] != true {
		t.Fatalf("还原代码 %s", x.JSON())
	}
	call[map[string]bool](t, c, "regenerate", map[string]any{"target": "u4"})
	until(t, c, changed, func() bool {
		for _, x := range l.Took() {
			if x.Method == "conv.rewrite" && x.Str("target") == "u4" && x.Params["resend"] == true {
				return true
			}
		}
		return false
	})
}

// codechanges 答核心说的会改动的文件；没有可还原的时答 null。
func TestCodeChanges(t *testing.T) {
	c, _, _, _ := openChat(t, func(x hubtest.Call) (json.RawMessage, error) {
		if x.Method == "conv.code_changes" && x.Str("target") == "u1" {
			return json.RawMessage(`{"files":["/h/a.go"],"insertions":3,"deletions":1}`), nil
		}
		return nil, nil
	})
	got := call[*struct {
		Files      []string `json:"files"`
		Insertions int      `json:"insertions"`
	}](t, c, "codechanges", map[string]string{"target": "u1"})
	if got == nil || len(got.Files) != 1 || got.Insertions != 3 {
		t.Fatalf("改动 %+v", got)
	}
	if none := call[*struct{}](t, c, "codechanges", map[string]string{"target": "u2"}); none != nil {
		t.Fatalf("没有可还原的却答了 %+v", none)
	}
}

// fork 交 conv.fork，分成后聊天页换成新对话。
func TestFork(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	var before any
	c.Do(func() { before = c.hub.Conv(c.hub.ForegroundID()).Conv })
	call[OpenReply](t, c, "fork", map[string]string{"last": "a1"})
	if x := tookCall(t, c, changed, l, "conv.fork"); x.Str("last") != "a1" {
		t.Fatalf("分支 %s", x.JSON())
	}
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(c.hub.ForegroundID())
		return ch != nil && ch.Conv != nil && any(ch.Conv) != before
	})
}

// 会话被别处占着时 state 带着那边的样子；handover 请核心把会话接过来。
func TestHandover(t *testing.T) {
	c, d, l, changed := openChat(t, nil)
	l.Push(`{"type":"conv.state","conv":"w1","session":"s1","blocked":true,"occupant":{"status":"idle","hands_over":true,"app":"terminal"}}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.State().Blocked })
	fg := fullState(t, c).ForegroundChat()
	if fg == nil || !fg.Blocked || fg.Occupant == nil || !fg.Occupant.HandsOver || fg.Occupant.App != "terminal" {
		t.Fatalf("占着时 %+v", fg)
	}
	if fg.Handoff == nil || fg.Handoff.Title == "" || fg.Handoff.Summary == "" || fg.Handoff.Button == "" || !fg.Handoff.Enabled {
		t.Fatalf("占着时应下发本地化 Handoff 卡片：%+v", fg.Handoff)
	}
	if !fg.CanEnd {
		t.Fatalf("外部占用会话应标记 can_end：%+v", fg)
	}
	call[map[string]bool](t, c, "handover", nil)
	until(t, c, changed, func() bool {
		for _, s := range d.TakeCallStrings("sessions.") {
			if s == l.Host+` sessions.handoff {"session":"s1"}` {
				return true
			}
		}
		return false
	})
}

// 聊天页结束外部占用会话时未确认返回确认文案、确认后经 sessions.end_elsewhere 停掉外部进程；
// 聊天框经 chat.send 发 /exit 时同样按忙闲分发。
func TestChatEndExternalCallsEndElsewhere(t *testing.T) {
	c, d, l, changed := openChat(t, nil)
	l.Push(`{"type":"conv.state","conv":"w1","session":"s1","blocked":true,"occupant":{"status":"idle","hands_over":true,"app":"terminal"}}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.State().Blocked })

	ask := call[ActionReply](t, c, "chat.end", nil)
	if ask.OK || ask.Confirm == nil || ask.Confirm.Title == "" || ask.Confirm.Button == "" || !strings.Contains(ask.Confirm.Summary, "终端中") {
		t.Fatalf("外部占用未确认 chat.end 应返回确认文案：%+v", ask)
	}
	if got := d.TakeCallStrings("sessions."); len(got) != 0 {
		t.Fatalf("未确认前不应发 sessions.*：%v", got)
	}

	done := call[ActionReply](t, c, "chat.end", map[string]any{"confirmed": true})
	if !done.OK || done.Confirm != nil {
		t.Fatalf("确认后 chat.end 应直接成功：%+v", done)
	}
	got := d.TakeCallStrings("sessions.")
	want := l.Host + ` sessions.end_elsewhere {"session":"s1"}`
	found := false
	for _, s := range got {
		if s == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("外部占用 chat.end 应发 %s，实际 %v", want, got)
	}
}

// chat.send 拦截纯 /exit、/quit：未运行静默忽略，空闲直接结束，进行中返回 ActionConfirm 不发给模型。
func TestChatSendExitDispatch(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	countMethod := func(method string) int {
		n := 0
		for _, call := range l.Took() {
			if call.Method == method {
				n++
			}
		}
		return n
	}

	// 1. 进程未运行：静默返回 ok，不发 conv.send/conv.end
	_ = l.Took()
	if got := call[ActionReply](t, c, "chat.send", map[string]any{"text": "/exit"}); !got.OK || got.Confirm != nil {
		t.Fatalf("未运行时 /exit：%+v", got)
	}
	for _, call := range l.Took() {
		if call.Method == "conv.send" || call.Method == "conv.end" {
			t.Fatalf("未运行时不应发 %s", call.Method)
		}
	}

	// 2. 空闲进程：直接 conv.end
	l.Push(`{"type":"conv.state","conv":"w1","session":"s1","process":true,"busy":false}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.State().Process })
	_ = l.Took()
	if got := call[ActionReply](t, c, "chat.send", map[string]any{"text": " /quit \n"}); !got.OK || got.Confirm != nil {
		t.Fatalf("空闲时 /quit：%+v", got)
	}
	if got := countMethod("conv.end"); got != 1 {
		t.Fatalf("空闲时 /quit 应发 conv.end，实际 %d", got)
	}

	// 3. 回答中：返回 Confirm，不发 conv.end 也不发 conv.send
	l.Push(`{"type":"conv.state","conv":"w1","session":"s1","process":true,"busy":true}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.State().Busy })
	_ = l.Took()
	got := call[ActionReply](t, c, "chat.send", map[string]any{"text": "/exit"})
	if got.OK || got.Confirm == nil || got.Confirm.Title == "" || got.Confirm.Summary == "" || got.Confirm.Button == "" {
		t.Fatalf("回答中 /exit 应返回确认信息：%+v", got)
	}
	for _, call := range l.Took() {
		if call.Method == "conv.end" || call.Method == "conv.send" {
			t.Fatalf("确认前不应发 %s", call.Method)
		}
	}

	// 4. 输入栏挂有未上传成功的附件芯片（attachment_count > 0 但 files/images 为空）：不视为纯 /exit，按普通消息发给 conv.send
	_ = l.Took()
	gotWithAtt := call[ActionReply](t, c, "chat.send", map[string]any{"text": "/exit", "attachment_count": 1})
	if !gotWithAtt.OK || gotWithAtt.Confirm != nil {
		t.Fatalf("带附件占位数的 /exit 应按普通消息发送：%+v", gotWithAtt)
	}
	if sent := countMethod("conv.send"); sent != 1 {
		t.Fatalf("带附件占位数的 /exit 应发 conv.send，实际 %d", sent)
	}
}

// elicit：表单填得不对时答各项的原因，填对了答空。
func TestElicit(t *testing.T) {
	c, _, l, changed := openChat(t, func(x hubtest.Call) (json.RawMessage, error) {
		if x.Method == "conv.elicit" && fmt.Sprint(x.Params["action"]) == "accept" {
			return json.RawMessage(`{"errors":{"port":"要填整数"}}`), nil
		}
		return nil, nil
	})
	got := call[Elicited](t, c, "elicit", map[string]any{"request_id": "e1", "action": "accept", "values": map[string][]string{"port": {"x"}}})
	if got.Problems["port"] != "要填整数" {
		t.Fatalf("表单的问题 %+v", got)
	}
	if got := call[Elicited](t, c, "elicit", map[string]any{"request_id": "e1", "action": "decline"}); len(got.Problems) != 0 {
		t.Fatalf("拒绝时 %+v", got)
	}
	if x := tookCall(t, c, changed, l, "conv.elicit"); x.Str("request_id") != "e1" {
		t.Fatalf("交给核心的 %s", x.JSON())
	}
}

// image 按图的种类取：会话记录里的经 sessions.image，回答里写的主机路径经 images.file。
func TestImage(t *testing.T) {
	c, d, _, _ := openChat(t, nil)
	d.Handle("sessions.image", func(_ *hubtest.ChatLink, call hubtest.Call) (json.RawMessage, error) {
		if call.Str("ref") == "thumb" && (fmt.Sprint(call.Params["min_edge"]) != "600" || fmt.Sprint(call.Params["max_edge"]) != "1800") {
			return nil, fmt.Errorf("unexpected thumbnail params: min=%v max=%v", call.Params["min_edge"], call.Params["max_edge"])
		}
		return hubtest.PNG([]byte("png1"))
	})
	d.Handle("images.file", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if c.Str("path") == "~/a.png" {
			return hubtest.PNG([]byte("png2"))
		}
		return nil, nil
	})
	thumbGot := call[Picture](t, c, "image", map[string]any{"kind": "session", "file": "/p/s.jsonl", "ref": "thumb", "min_edge": 600, "max_edge": 1800})
	if data, _ := base64.StdEncoding.DecodeString(thumbGot.Data); string(data) != "png1" {
		t.Fatalf("会话记录里的缩略图 %q", data)
	}
	got := call[Picture](t, c, "image", map[string]string{"kind": "session", "file": "/p/s.jsonl", "ref": "3.0"})
	if data, _ := base64.StdEncoding.DecodeString(got.Data); string(data) != "png1" {
		t.Fatalf("会话记录里的图 %q", data)
	}
	got = call[Picture](t, c, "image", map[string]string{"kind": "linked", "url": "~/a.png"})
	if data, _ := base64.StdEncoding.DecodeString(got.Data); string(data) != "png2" {
		t.Fatalf("主机上的图 %q", data)
	}
	got = call[Picture](t, c, "image", map[string]string{"kind": "file", "path": "~/a.png"})
	if data, _ := base64.StdEncoding.DecodeString(got.Data); string(data) != "png2" {
		t.Fatalf("file 种类取图 %q", data)
	}
}

// file 取图在主机文件被删除后，经 hub/chat 回退到主对话或对应子代理中最近一次 ReadFrom 同路径的工具图。
func TestImageFileFallbackReadFrom(t *testing.T) {
	c, d, l, changed := openChat(t, nil)
	d.Handle("images.file", func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		return nil, fmt.Errorf("文件不存在")
	})
	var convName string
	c.Do(func() { convName = c.hub.Conv(c.hub.ForegroundID()).Conv.Name() })
	mainB64 := base64.StdEncoding.EncodeToString([]byte("main-fallback"))
	l.Push(`{"type":"conv.items","conv":"` + convName + `","full":true,"items":[` +
		`{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"t1","name":"Read","status":"ok","images":[{"kind":"inline","data":"` + mainB64 + `","read_from":"/tmp/deleted.png"}]}]}` +
		`]}`)
	until(t, c, changed, func() bool { return len(c.hub.Conv(c.hub.ForegroundID()).Conv.Items()) == 1 })

	got := call[Picture](t, c, "image", map[string]string{"kind": "file", "path": "/tmp/deleted.png"})
	if data, _ := base64.StdEncoding.DecodeString(got.Data); string(data) != "main-fallback" {
		t.Fatalf("主对话删图回退失败：%q", data)
	}

	// 子代理删图回退。
	call[OKReply](t, c, "watch", map[string]any{"kind": "subagent", "id": "sub-1", "on": true})
	until(t, c, changed, func() bool { _, ok := c.hub.Conv(c.hub.ForegroundID()).Conv.Subagent("sub-1"); return ok })
	subB64 := base64.StdEncoding.EncodeToString([]byte("sub-fallback"))
	l.Push(`{"type":"conv.subagent","conv":"` + convName + `","tool_use_id":"sub-1","full":true,"items":[` +
		`{"kind":"work","id":"sw1","steps":[{"kind":"tool","id":"st1","name":"Read","status":"ok","images":[{"kind":"inline","data":"` + subB64 + `","read_from":"/tmp/sub-deleted.png"}]}]}` +
		`]}`)
	until(t, c, changed, func() bool {
		s, ok := c.hub.Conv(c.hub.ForegroundID()).Conv.Subagent("sub-1")
		return ok && len(s.Items) == 1
	})

	got = call[Picture](t, c, "image", map[string]string{"kind": "file", "path": "/tmp/sub-deleted.png", "subagent_id": "sub-1"})
	if data, _ := base64.StdEncoding.DecodeString(got.Data); string(data) != "sub-fallback" {
		t.Fatalf("子代理删图回退失败：%q", data)
	}
}

// 取内联图时对话被关掉（含并发关闭）：返回未打开错误，不发生空指针解引用崩溃。
func TestInlineImageAfterCloseNoPanic(t *testing.T) {
	c, _, _, _ := openChat(t, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			_ = c.Call("image", []byte(`{"kind":"inline","key":"k1"}`))
		}
	}()
	call[map[string]bool](t, c, "close", nil)
	<-done

	raw := c.Call("image", []byte(`{"kind":"inline","key":"k1"}`))
	var fail struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &fail); err != nil || fail.Error == "" {
		t.Fatalf("关掉对话后取内联图应返回错误，实际 %s", raw)
	}
}

func TestChatProjectsTurnActivity(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	l.Push(`{"type":"conv.state","conv":"w1","session":"s1","process":true,"busy":true}`)
	l.Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"t1","name":"run_command","icon":"terminal","title":"go test ./...","status":"running","started_at":12345}]}]}`)
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(c.hub.ForegroundID())
		return ch != nil && ch.Conv != nil && ch.Conv.State().Busy && len(ch.Conv.Items()) == 1
	})
	st := fullState(t, c)
	var fg *Chat
	for i := range st.Conversations {
		if st.Conversations[i].ConvID == st.ForegroundConvID {
			fg = &st.Conversations[i]
			break
		}
	}
	if fg == nil || fg.TurnActivity == nil {
		t.Fatalf("missing foreground TurnActivity: %+v", fg)
	}
	act := fg.TurnActivity
	if act.Kind != "tool" || act.Text != "正在执行第 1 步 · go test ./..." || act.QueueNote != "等待当前命令完成后发送" || act.StartedAt != 12345 || act.WorkRow != 0 || act.Target != "work" {
		t.Fatalf("unexpected TurnActivity projection: %+v", act)
	}
}
