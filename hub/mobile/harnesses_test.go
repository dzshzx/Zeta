package mobile

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/egoist/mygo/i18n"
)

// 工具描述：不给设备时是中枢自带的；设备连上核心后 state 的设备项带着那台下发的，叫法按界面语言说好；
// 描述和语言没变时设备项里是同一个指针（state.delta 靠 == 判断设备变没变），换了语言跟着换。
func TestHarnesses(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "en" })
	c, d, changed := newWatchedCore(t)

	builtin := call[sessionproto.HarnessesReply](t, c, "harnesses", nil).Harnesses
	agy, ok := sessionproto.FindHarness(builtin, sessionproto.HarnessAgy)
	if !ok || agy.Relay.KeyHint != "AIza…" {
		t.Fatalf("中枢自带的：%+v", builtin)
	}
	if i := slices.IndexFunc(agy.Tools, func(t sessionproto.HarnessTool) bool { return t.Name == "read_file" }); i < 0 || agy.Tools[i].Label != "Read files" {
		t.Errorf("自带的叫法没按界面语言说：%+v", agy.Tools)
	}

	d.OnChat = func(l *hubtest.ChatLink) {
		l.SetHarnesses(func() (json.RawMessage, error) {
			return json.RawMessage(`{"harnesses":[{"name":"claude","names":{"title":"Claude Code"},"future":true,
				"tools":[{"name":"Read","label":"读取文件","label_code":"harnessToolRead","common":true}]}]}`), nil
		})
		l.Connect()
	}
	p := call[Probed](t, c, "probe.via", map[string]string{"target": "me@box"})
	id := call[AddReply](t, c, "add", map[string]string{"token": p.Token}).ID
	call[OKReply](t, c, "settings.open", nil) // 打开设置时连上那台
	var first *[]sessionproto.HarnessInfo
	until(t, c, changed, func() bool {
		first = c.stateDelta(0, "").State.Devices[0].Harnesses
		return len(*first) == 1
	})
	if got := (*first)[0].Tools[0].Label; got != "Read files" {
		t.Errorf("设备项的叫法：%q", got)
	}
	if got := call[sessionproto.HarnessesReply](t, c, "harnesses", map[string]string{"backend": id}).Harnesses; len(got) != 1 {
		t.Errorf("按设备取：%+v", got)
	}
	c.Do(func() {
		if again := c.stateDelta(0, "").State.Devices[0].Harnesses; again != first {
			t.Error("描述和语言都没变，设备项该是同一个指针")
		}
		i18n.SetLocaleFunc(func() string { return "zh-Hans" })
		if zh := c.stateDelta(0, "").State.Devices[0].Harnesses; zh == first || (*zh)[0].Tools[0].Label != "读取文件" {
			t.Errorf("换了语言：%+v", *zh)
		}
	})
	// 删设备后 OnHostRemoved 清理 said 缓存，不留在读路径
	call[OKReply](t, c, "remove", map[string]string{"id": id})
	var residual bool
	c.Do(func() { _, residual = c.said[id] })
	if residual {
		t.Error("删设备后 c.said 仍残留已删除设备的缓存")
	}
}
