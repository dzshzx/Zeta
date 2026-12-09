package ui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/i18n"
)

func previewPNGData(w, h int, top, bottom color.NRGBA) string {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		t := float64(y) / float64(max(h-1, 1))
		r := uint8(float64(top.R)*(1-t) + float64(bottom.R)*t)
		g := uint8(float64(top.G)*(1-t) + float64(bottom.G)*t)
		b := uint8(float64(top.B)*(1-t) + float64(bottom.B)*t)
		for x := range w {
			c := color.NRGBA{r, g, b, 255}
			if (x%44 < 2 || y%28 < 2) && x > 14 && x < w-14 && y > 24 && y < h-14 {
				c = color.NRGBA{uint8(max(int(r)-16, 0)), uint8(max(int(g)-16, 0)), uint8(max(int(b)-16, 0)), 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func setupLongImagesCommandScene(t *testing.T, f *chatFixture) {
	t.Helper()
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Harness: sessionproto.HarnessAgy, Title: "Searching DingTalk For Incentive Policy", Cwd: "/home/box/project", Updated: at(14)},
		{ID: "s2", Harness: sessionproto.HarnessClaude, Title: "Agent 文本审计与消融", Cwd: "/home/box/project", Updated: at(13)},
	}})
	f.tt.Frame()
	f.click(t, "Searching DingTalk For Incentive Policy")
	palettes := [][2]color.NRGBA{
		{{235, 241, 248, 255}, {214, 226, 238, 255}},
		{{242, 245, 240, 255}, {222, 232, 218, 255}},
		{{247, 242, 236, 255}, {234, 222, 208, 255}},
		{{238, 240, 249, 255}, {216, 222, 240, 255}},
		{{244, 239, 246, 255}, {228, 216, 235, 255}},
		{{236, 246, 244, 255}, {212, 232, 228, 255}},
	}
	steps := make([]items.Step, 0, 73)
	for i := 1; i <= 72; i++ {
		st := items.Step{
			Kind:   items.Tool,
			ID:     fmt.Sprintf("t-%d", i),
			Name:   "run_command",
			Icon:   "terminal",
			Title:  fmt.Sprintf("Search DingTalk docs step %d", i),
			Status: items.ToolSuccess,
		}
		if i >= 49 && i <= 54 {
			idx := i - 49
			st.Name = "read_file"
			st.Icon = "file"
			st.Title = fmt.Sprintf("Read policy_page_%d.png", idx+1)
			st.Images = []items.Image{{
				Kind: items.Inline,
				Key:  fmt.Sprintf("policy-%d", idx),
				Data: previewPNGData(240, 340, palettes[idx][0], palettes[idx][1]),
			}}
		}
		steps = append(steps, st)
	}
	startedAt := now.Add(-6 * time.Second).UnixMilli()
	steps = append(steps, items.Step{
		Kind:      items.Tool,
		ID:        "t-73",
		Name:      "run_command",
		Icon:      "terminal",
		Title:     "Inspect formulas in Nov 2026 salary template",
		Status:    items.ToolRunning,
		StartedAt: startedAt,
	})
	rawItems, err := json.Marshal([]items.Item{
		{Kind: items.User, ID: "u1", Text: "在钉钉里搜索是否存在对投表中产品销售后只有对投激励、没有 8% 销售提成的说法"},
		{Kind: items.Answer, ID: "a1", Text: "我先查一下钉钉搜索工具的使用方法，然后在钉钉的消息、文档、知识库等渠道里搜一下有没有相关说法。"},
		{Kind: items.Work, ID: "w-main", Steps: steps},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.link().Push(`{"type":"conv.state","conv":"w1","full":true,"session":"s1","harness":"agy","title":"Searching DingTalk For Incentive Policy","cwd":"/home/box/project","process":true,"busy":true,"mode":{"process":"auto"},"reported_model":"gemini-4-neon-medium"}`)
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":` + string(rawItems) + `}`)
	f.tt.Frame()
}

func setupSubagentQueueScene(t *testing.T, f *chatFixture) {
	t.Helper()
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Harness: sessionproto.HarnessAgy, Title: "侧边栏列表、归档、多选与文本拖选滚动核对", Cwd: "/home/box/zeta", Updated: at(14)},
	}})
	f.tt.Frame()
	f.click(t, "侧边栏列表、归档、多选与文本拖选滚动核对")
	secs := 7
	rawItems, err := json.Marshal([]items.Item{
		{Kind: items.User, ID: "u1", Text: "核对移动端与桌面端的侧边栏列表、归档、多选和文本拖选滚动实现"},
		{Kind: items.Work, ID: "w-done", Steps: []items.Step{
			{Kind: items.Tool, ID: "s1", Name: "read_file", Icon: "file", Title: "读取 AGENTS.md", Status: items.ToolSuccess},
			{Kind: items.Tool, ID: "s2", Name: "mcp_agy-fast_batch_search", Icon: "search", Title: "agy-fast · batch_search", Status: items.ToolSuccess},
			{Kind: items.Thinking, ID: "s3", Text: "分析调研范围", Seconds: &secs},
			{Kind: items.Tool, ID: "s4", Name: "read_file", Icon: "file", Title: "读取 TODO.md", Status: items.ToolSuccess},
			{Kind: items.Tool, ID: "s5", Name: "invoke_subagent", Icon: "agent", Title: "子代理：Android Sidebar Researcher", Status: items.ToolSuccess, Subagent: true},
			{Kind: items.Tool, ID: "s6", Name: "invoke_subagent", Icon: "agent", Title: "子代理：Windows Desktop Researcher", Status: items.ToolSuccess, Subagent: true},
		}},
		{Kind: items.Answer, ID: "a1", Text: "已派出两个调研代理分别核对移动端与桌面端的侧边栏列表、归档、多选和文本拖选滚动实现，完成后我一并汇总。\n\n移动端（Android）的现状已经核对清楚，还在等桌面端（Windows）的调研结果。"},
	})
	if err != nil {
		t.Fatal(err)
	}
	subStarted := now.Add(-24 * time.Second).UnixMilli()
	f.link().Push(fmt.Sprintf(`{"type":"conv.state","conv":"w1","full":true,"session":"s1","harness":"agy","key":"k-tree","title":"侧边栏列表、归档、多选与文本拖选滚动核对","cwd":"/home/box/zeta","process":true,"busy":true,"mode":{"process":"auto"},"reported_model":"gemini-4-neon-medium","queued":[{"uuid":"q-1","text":"用cbm+rg完整排查"}],"tasks":[{"id":"sub-win","tool_use_id":"s6","kind":"agent","type":"local_agent","description":"Windows Desktop Researcher","progress":"Read hub.go","started_at":%d,"state":"running"}],"agent_tree":{"totalNodes":2,"activeCount":1,"activeLabel":"Windows Desktop Researcher","activeAction":"Read hub.go","roots":[{"id":"sub-android","typeName":"explore","role":"Android Sidebar Researcher","label":"Android Sidebar Researcher","status":"completed"},{"id":"sub-win","typeName":"explore","role":"Windows Desktop Researcher","label":"Windows Desktop Researcher","status":"running"}]}}`, subStarted))
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":` + string(rawItems) + `}`)
	f.tt.Frame()
	// 展开工作组，与截图里状态一致
	f.click(t, "已完成 5 个步骤")
	f.tt.Frame()
}

func TestTurnStatusPreview(t *testing.T) {
	dir := uitest.PreviewDir(t)
	if dir == "" {
		t.Skip("set ZETA_PREVIEW_DIR to render turn status previews")
	}
	scenes := map[string]func(t *testing.T, f *chatFixture){
		"turn-long-images":    setupLongImagesCommandScene,
		"turn-subagent-queue": setupSubagentQueueScene,
	}
	looks := []uitest.Look{
		{Lang: "zh-Hans", Dark: false},
		{Lang: "zh-Hans", Dark: true},
	}
	for name, setup := range scenes {
		for _, look := range looks {
			i18n.SetLocaleFunc(nil)
			f := newChatFixture(t)
			setup(t, f)
			look.Speak(t, f.tt)
			f.tt.SetTitleBar(uitest.WindowTitleBar)
			f.tt.SetDark(look.Dark)
			f.tt.Move(1275, 5)
			uitest.SettlePreview(f.tt, dir, 2*time.Second)
			f.tt.Frame()
			uitest.SavePreview(t, dir, name+"-"+look.Suffix()+".png", func() image.Image {
				return uitest.WithCaptionButtons(f.tt.Image(), look.Dark)
			})
		}
	}
}
