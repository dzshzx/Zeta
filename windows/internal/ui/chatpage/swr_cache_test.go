package chatpage

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/hubfix"
)

func testPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(40 + x), uint8(100 + y), 210, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSWRSwitchRenderAndZeroRefetchForImagesAndToolDetails(t *testing.T) {
	pngData := testPNGBytes(t, 24, 24)
	pngB64 := base64.StdEncoding.EncodeToString(pngData)

	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()

	var (
		mu          sync.Mutex
		gate        chan struct{}
		entered     chan struct{}
		unchanged   bool
		openCalls   []map[string]any
		imgCalls    int
		fileCalls   int
		detailCalls int
	)
	setOpenControl := func(g, ent chan struct{}, unc bool) {
		mu.Lock()
		gate = g
		entered = ent
		unchanged = unc
		mu.Unlock()
	}

	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
	}
	d.OnRPC = func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, bool, error) {
		switch c.Method {
		case "conv.open":
			mu.Lock()
			g := gate
			ent := entered
			unc := unchanged
			openCalls = append(openCalls, c.Params)
			entered = nil
			mu.Unlock()
			if ent != nil {
				close(ent)
			}
			if g != nil {
				<-g
			}
			convName := c.Conv()
			switch c.Str("session") {
			case "sA":
				if unc {
					l.Push(`{"type":"conv.state","conv":"` + convName + `","full":true,"session":"sA","key":"kA","title":"会话 Alpha","items_sync":"unchanged","items_epoch":"eA1","items_digest":"dA3","items_prev_digest":"dA2"}`)
				} else {
					l.Push(`{"type":"conv.state","conv":"` + convName + `","full":true,"session":"sA","key":"kA","title":"会话 Alpha"}`)
					l.Push(uitest.ToolLooks(`{"type":"conv.items","conv":"` + convName + `","full":true,"at":0,"remove":0,"epoch":"eA1","digest":"dA3","prev_digest":"dA2","items":[
						{"kind":"user","id":"uA","text":"Alpha 问题","images":[{"kind":"session","file":"/sA.jsonl","ref":"img-a"}]},
						{"kind":"work","id":"wA","steps":[{"kind":"tool","id":"stepA","name":"edit_file","input":{"file_path":"/w/a.go"},"status":"success","has_detail":true,"diff":{"path":"/w/a.go","numbered":true,"deferred":true,"added":1,"line_count":1}}]},
						{"kind":"answer","id":"aA","text":"Alpha 回答\n\n![pic](/w/pic-a.png)","answer_images":{"text":"Alpha 回答","groups":[[{"kind":"file","path":"/w/pic-a.png","version":"v1"}]]}}
					]}`))
				}
			case "sB":
				l.Push(`{"type":"conv.state","conv":"` + convName + `","full":true,"session":"sB","key":"kB","title":"会话 Beta"}`)
				l.Push(`{"type":"conv.items","conv":"` + convName + `","full":true,"at":0,"remove":0,"epoch":"eB1","digest":"dB1","items":[{"kind":"user","id":"uB","text":"Beta 问题"}]}`)
			}
			return nil, true, nil
		case "sessions.image":
			mu.Lock()
			imgCalls++
			mu.Unlock()
			return json.RawMessage(`{"media_type":"image/png","data":"` + pngB64 + `"}`), true, nil
		case "images.file":
			mu.Lock()
			fileCalls++
			mu.Unlock()
			return json.RawMessage(`{"media_type":"image/png","data":"` + pngB64 + `"}`), true, nil
		case "conv.tool_detail":
			mu.Lock()
			detailCalls++
			mu.Unlock()
			return json.RawMessage(`{"text":"编辑详单","diff":{"path":"/w/a.go","hunks":[{"lines":[{"kind":"added","text":"const cachedLine = 42"}]}]}}`), true, nil
		case "config.models.read":
			return json.RawMessage(`{}`), true, nil
		}
		return nil, false, nil
	}

	posted := make(chan func(), 256)
	h := hub.New(s, hub.Ports{Conn: d, Files: d, SSHConfig: d}, func(fn func()) { go fn() }, func(fn func()) { posted <- fn })
	h.SearchDelay = 0
	f := newWindow(t, h, func(fn func()) { go fn() }, func(fn func()) { posted <- fn }, 860)
	drain := func() {
		for {
			select {
			case fn := <-posted:
				tester.Post(f.tt, fn)
			default:
				return
			}
		}
	}

	f.devices = d
	f.app.now = func() time.Time { return now }
	h.Now = func() time.Time { return f.app.now() }
	h.Start()

	hosts := hubfix.AddHosts(t, h, d, "box")
	hostID := hosts[0].ID
	d.Push(hostID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "sA", File: "/sA.jsonl", Title: "会话 Alpha", Cwd: "/w/a", Updated: at(14)},
		{ID: "sB", File: "/sB.jsonl", Title: "会话 Beta", Cwd: "/w/b", Updated: at(13)},
	}})
	t.Cleanup(func() {
		h.CloseChat()
		drain()
		f.tt.Frame()
	})

	pumpUntil := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			drain()
			f.tt.Frame()
			if cond() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("等待超时：%s；当前文字=%q", desc, f.tt.Texts())
	}

	pumpUntil("侧栏会话列表就绪", func() bool {
		return f.tt.HasText("会话 Alpha") && f.tt.HasText("会话 Beta")
	})

	// 1. 打开会话 Alpha，展开 Edit 步骤触发 tool_detail，等待所有图片与 Diff 拉取完毕
	f.click(t, "会话 Alpha")
	pumpUntil("Alpha 条目与图片就绪", func() bool {
		drain()
		mu.Lock()
		ic, fc := imgCalls, fileCalls
		mu.Unlock()
		return f.tt.HasText("Alpha 回答") && ic == 1 && fc == 1 && len(uitest.ImageBounds(f.tt)) == 2
	})
	f.click(t, "编辑 a.go")
	pumpUntil("Alpha Diff 加载完成", func() bool {
		_, ok := f.tt.AccessNamed("const cachedLine = 42")
		return ok
	})
	mu.Lock()
	initImg, initFile, initDetail := imgCalls, fileCalls, detailCalls
	mu.Unlock()
	if initImg != 1 || initFile != 1 || initDetail != 1 {
		t.Fatalf("首次加载计数异常：img=%d file=%d detail=%d", initImg, initFile, initDetail)
	}

	// 2. 切到 Beta（Alpha 快照自动存入 Hub convCache）
	f.click(t, "会话 Beta")
	pumpUntil("Beta 就绪", func() bool {
		ch := h.Conv(h.ForegroundID())
		return ch != nil && !ch.Opening && f.tt.HasText("Beta 问题")
	})

	// 3. 卡住 conv.open 切回 Alpha：0ms SWR 立即渲染缓存消息与图片，绝不出现“正在打开”占位，也不额外拉图
	openGate := make(chan struct{})
	openEntered := make(chan struct{})
	setOpenControl(openGate, openEntered, true)

	f.click(t, "会话 Alpha")
	<-openEntered
	drain()
	f.tt.Frame()

	if f.tt.HasText(locales.ChatOpening()) {
		close(openGate)
		t.Fatalf("带 SWR 缓存切回不应退回“正在打开”空白占位：%q", f.tt.Texts())
	}
	if !f.tt.HasText("Alpha 问题") || !f.tt.HasText("Alpha 回答") {
		close(openGate)
		t.Fatalf("带 SWR 缓存切回应在 conv.open 返回前立即显示消息：%q", f.tt.Texts())
	}

	// 放行 unchanged 校验
	close(openGate)
	pumpUntil("Alpha unchanged 校验完成", func() bool {
		ch := h.Conv(h.ForegroundID())
		return ch != nil && !ch.Opening
	})

	// 展开工作组与 Diff 验证 0 次新增工具详情与图片拉取
	f.click(t, "编辑 a.go")
	pumpUntil("切回后缓存 Diff 立即展开", func() bool {
		_, ok := f.tt.AccessNamed("const cachedLine = 42")
		return ok
	})

	mu.Lock()
	afterImg, afterFile, afterDetail := imgCalls, fileCalls, detailCalls
	lastOpen := openCalls[len(openCalls)-1]
	mu.Unlock()
	if afterImg != initImg || afterFile != initFile || afterDetail != initDetail {
		t.Fatalf("切回 Alpha 不应重拉图片或工具详情：before=(%d,%d,%d) after=(%d,%d,%d)",
			initImg, initFile, initDetail, afterImg, afterFile, afterDetail)
	}
	if lastOpen["sync"] == nil {
		t.Fatalf("切回 Alpha 的 conv.open 应附带 sync hint：%v", lastOpen)
	}
}
