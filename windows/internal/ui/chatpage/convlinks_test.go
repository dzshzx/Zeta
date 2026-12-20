package chatpage

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

func clickLink(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if info, ok := tt.AccessByRole(ui.RoleLink, label); ok {
		b := info.Bounds
		tt.ClickAt(b.Center())
		return
	}
	if r, ok := tt.Find(label); ok {
		tt.ClickAt(ui.Point{X: r.X + 12, Y: r.Y + r.H/2})
		return
	}
	t.Fatalf("找不到链接 %q；屏上的字=%q", label, tt.Texts())
}

func TestOpenConversationLink(t *testing.T) {
	const (
		cachedID  = "cafef00d-1111-2222-3333-444455556666"
		remoteID  = "11112222-aaaa-bbbb-cccc-1234567890ab"
		missingID = "deadbeef-aaaa-bbbb-cccc-1234567890ab"
	)
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: cachedID, Harness: "agy", File: "/home/box/.gemini/antigravity-cli/conversations/" + cachedID + ".pb", Title: "缓存会话", Cwd: "/home/box/web", Updated: at(15)},
	}})
	f.tt.Frame()

	f.click(t, "修登录页")
	opens := f.sent("conv.open")
	if len(opens) != 1 {
		t.Fatalf("conv.open = %v", opens)
	}
	var openParams struct {
		Conv string `json:"conv"`
	}
	if err := json.Unmarshal([]byte(opens[0]), &openParams); err != nil || openParams.Conv == "" {
		t.Fatalf("bad conv.open params: %v (%v)", opens[0], err)
	}
	f.link().Push(`{"type":"conv.items","conv":"` + openParams.Conv + `","full":true,"items":[{"kind":"answer","id":"a1","text":"[远端链接](conversation://` + remoteID + `)\n\n[缺失链接](conversation://` + missingID + `)\n\n[缓存链接](conversation://` + cachedID + `)"}]}`)
	f.tt.Frame()
	f.see(t, "远端链接", "缺失链接", "缓存链接")
	f.devices.TakeCallStrings("sessions.")

	// 1. 缺失会话：sessions.lookup 返回空数组，不发 conv.open 并弹出本地化轻提示。
	f.answers["sessions.lookup"] = `[]`
	clickLink(t, f.tt, "缺失链接")
	if calls := f.devices.TakeCallStrings("sessions.lookup"); len(calls) != 1 || !strings.Contains(calls[0], missingID) {
		t.Fatalf("缺失会话应先查询 sessions.lookup：%v", calls)
	}
	if got := f.sent("conv.open"); len(got) != 0 {
		t.Fatalf("缺失会话不应发起 conv.open：%v", got)
	}
	f.see(t, locales.ChatConversationNotFound())

	// 2. 列表里没有的会话：经 sessions.lookup 确认存在后再打开。
	f.answers["sessions.lookup"] = `[{"id":"` + remoteID + `","file":"/tmp/r.pb","harness":"agy","cwd":"/home/box/web","title":"远端会话","live":true}]`
	clickLink(t, f.tt, "远端链接")
	if calls := f.devices.TakeCallStrings("sessions.lookup"); len(calls) != 1 || !strings.Contains(calls[0], remoteID) {
		t.Fatalf("远端会话 sessions.lookup = %v", calls)
	}
	opens2 := f.sent("conv.open")
	if len(opens2) != 1 || !strings.Contains(opens2[0], remoteID) {
		t.Fatalf("应打开远端会话：%v", opens2)
	}
	var open2 struct {
		Conv string `json:"conv"`
	}
	if err := json.Unmarshal([]byte(opens2[0]), &open2); err != nil || open2.Conv == "" {
		t.Fatalf("bad second conv.open: %v", opens2[0])
	}

	// 3. 侧栏缓存里已有的会话（cachedID）：直接打开，不再发 sessions.lookup。
	f.tt.Frame()
	f.link().Push(`{"type":"conv.items","conv":"` + open2.Conv + `","full":true,"items":[{"kind":"answer","id":"a2","text":"点开 [缓存链接](conversation://` + cachedID + `)"}]}`)
	f.tt.Frame()
	clickLink(t, f.tt, "缓存链接")
	if calls := f.devices.TakeCallStrings("sessions.lookup"); len(calls) != 0 {
		t.Fatalf("命中缓存不应再调 sessions.lookup：%v", calls)
	}
	if opens3 := f.sent("conv.open"); len(opens3) != 1 || !strings.Contains(opens3[0], `"session":"`+cachedID+`"`) {
		t.Fatalf("应直接打开缓存会话：%v", opens3)
	}
}

func TestPlanCardOpenConversationLink(t *testing.T) {
	const (
		cachedID  = "cafef00d-1111-2222-3333-444455556666"
		missingID = "deadbeef-aaaa-bbbb-cccc-1234567890ab"
	)
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: cachedID, Harness: "agy", File: "/home/box/.gemini/antigravity-cli/conversations/" + cachedID + ".pb", Title: "缓存会话", Cwd: "/home/box/web", Updated: at(15)},
	}})
	f.tt.Frame()

	f.click(t, "修登录页")
	opens := f.sent("conv.open")
	if len(opens) != 1 {
		t.Fatalf("conv.open = %v", opens)
	}
	var openParams struct {
		Conv string `json:"conv"`
	}
	if err := json.Unmarshal([]byte(opens[0]), &openParams); err != nil || openParams.Conv == "" {
		t.Fatalf("bad conv.open params: %v (%v)", opens[0], err)
	}

	plan := "参考 [缺失计划](conversation://" + missingID + ") 与 [缓存计划](conversation://" + cachedID + ")"
	planJSON, _ := json.Marshal(plan)
	f.link().Push(`{"type":"conv.state","conv":"` + openParams.Conv + `","busy":true,"prompts":[{"kind":"permission","request_id":"p1","tool_name":"ExitPlanMode","input":{"plan":` + string(planJSON) + `},"is_plan":true}]}`)
	f.tt.Frame()
	f.see(t, locales.PromptPlanTitle(), "缺失计划", "缓存计划")
	f.devices.TakeCallStrings("sessions.")

	f.answers["sessions.lookup"] = `[]`
	clickLink(t, f.tt, "缺失计划")
	if calls := f.devices.TakeCallStrings("sessions.lookup"); len(calls) != 1 || !strings.Contains(calls[0], missingID) {
		t.Fatalf("计划卡缺失会话应先查 sessions.lookup：%v", calls)
	}
	if got := f.sent("conv.open"); len(got) != 0 {
		t.Fatalf("计划卡缺失会话不应打开：%v", got)
	}
	f.see(t, locales.ChatConversationNotFound())

	clickLink(t, f.tt, "缓存计划")
	if opens2 := f.sent("conv.open"); len(opens2) != 1 || !strings.Contains(opens2[0], `"session":"`+cachedID+`"`) {
		t.Fatalf("计划卡应直接打开缓存会话：%v", opens2)
	}
}
