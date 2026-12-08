package mobile

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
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
	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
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
	if fg.Handoff == nil || fg.Handoff.Title == "" || fg.Handoff.Summary == "" || fg.Handoff.Button == "" || !fg.Handoff.Enabled || fg.Handoff.EndSummary == "" {
		t.Fatalf("占着时应下发本地化 Handoff 卡片：%+v", fg.Handoff)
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

// 聊天页结束外部占用会话时应经 sessions.end_elsewhere 停掉外部进程，而不是只发 conv.end。
func TestChatEndExternalCallsEndElsewhere(t *testing.T) {
	c, d, l, changed := openChat(t, nil)
	l.Push(`{"type":"conv.state","conv":"w1","session":"s1","blocked":true,"occupant":{"status":"idle","hands_over":true,"app":"terminal"}}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.State().Blocked })
	call[map[string]bool](t, c, "chat.end", nil)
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
