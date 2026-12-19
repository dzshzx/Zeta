package chatview

import (
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/ui"
)

// 核心给了种类码的提示按界面语言出字，换语言跟着换；没有码的（旧核心、Claude Code 的原文）照 text 画。
func TestNoticeSaysTheUILanguage(t *testing.T) {
	ch := New()
	ch.SetItems(decodeItems(t, `[
		{"kind":"notice","id":"n1","text":"已停止","code":"noticeStopped"},
		{"kind":"notice","id":"n2","text":"API Error: 529","error":true}]`))
	tt := newTester(t, ch, 900, 600, false)
	tt.SetLocale("en")
	tt.Frame()
	for _, s := range []string{"Stopped", "API Error: 529"} {
		if !tt.HasText(s) {
			t.Fatalf("英文界面没有 %q：%q", s, tt.Texts())
		}
	}
	tt.SetLocale("zh-Hans")
	tt.Frame()
	if !tt.HasText("已停止") || tt.HasText("Stopped") {
		t.Fatalf("换回中文后：%q", tt.Texts())
	}
}

func TestNoticeCopiesFullText(t *testing.T) {
	hook := "SessionStart hook 附加上下文：\n第一行\n第二行"
	failure := "API Error: 529\n第二行\n第三行\n第四行\n第五行"
	ch := New()
	ch.SetItems(decodeItems(t, `[
		{"kind":"notice","id":"n1","text":`+jsonString(hook)+`},
		{"kind":"notice","id":"n2","text":`+jsonString(failure)+`,"error":true}]`))
	tt := newTester(t, ch, 900, 600, false)
	tt.Frame()
	for _, want := range []string{hook, failure} {
		tt.SetClipboard("")
		if err := tt.RightClick(want); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("复制"); err != nil {
			t.Fatal(err)
		}
		if got := tt.Clipboard(); got != want {
			t.Errorf("复制了 %q，要 %q", got, want)
		}
	}
}

func TestCompactionCapsulePureSuccessOnly(t *testing.T) {
	var opened []items.Item
	ch := New()
	ch.OpenCompaction = func(it items.Item) { opened = append(opened, it) }
	ch.SetItems(decodeItems(t, `[
		{"kind":"notice","id":"n-ok","text":"上下文已压缩（压缩前 120K）","code":"noticeCompactedFrom","args":{"tokens":"120K"},"compaction":{"trigger":"auto","pre_tokens":120000,"post_tokens":18000,"post_tokens_excludes_system":true,"covered_turns":7,"has_summary":true}},
		{"kind":"notice","id":"n-legacy","text":"上下文已压缩","code":"noticeCompacted"},
		{"kind":"notice","id":"n-fail","text":"压缩上下文失败","code":"noticeCompactFailed","error":true},
		{"kind":"notice","id":"n-stop","text":"已停止","code":"noticeStopped"}
	]`))
	tt := newTester(t, ch, 900, 600, false)
	tt.Frame()

	// 成功态（新协议带 compaction 与旧记录无 compaction）均渲染为居中可点胶囊按钮。
	okBtn, ok1 := tt.AccessByRole(ui.RoleButton, "上下文已压缩（压缩前 120K）")
	legacyBtn, ok2 := tt.AccessByRole(ui.RoleButton, "上下文已压缩")
	if !ok1 || !ok2 {
		t.Fatalf("成功态压缩提示应为可点胶囊按钮 (ok=%v legacy=%v)：%v", ok1, ok2, tt.AccessAll())
	}
	// 居中检查：胶囊中心落在聊天列表中心附近。
	centerX := float32(900) / 2
	if diff := okBtn.Bounds.Center().X - centerX; diff < -20 || diff > 20 {
		t.Fatalf("压缩胶囊应居中：centerX=%.1f, bounds=%+v", centerX, okBtn.Bounds)
	}
	_ = legacyBtn

	// 失败态与普通提示绝不能渲染为可点胶囊按钮。
	if _, bad := tt.AccessByRole(ui.RoleButton, "压缩上下文失败"); bad {
		t.Fatalf("压缩失败提示不应渲染为胶囊按钮：%v", tt.AccessAll())
	}
	if _, bad := tt.AccessByRole(ui.RoleButton, "已停止"); bad {
		t.Fatalf("普通提示不应渲染为胶囊按钮：%v", tt.AccessAll())
	}

	// 点击新协议胶囊与旧记录胶囊均可触发 OpenCompaction 回调。
	uitest.Click(t, tt, "上下文已压缩（压缩前 120K）")
	uitest.Click(t, tt, "上下文已压缩")
	if len(opened) != 2 || opened[0].ID != "n-ok" || opened[1].ID != "n-legacy" {
		t.Fatalf("OpenCompaction = %+v, want [n-ok n-legacy]", opened)
	}

	// 右键压缩胶囊仍支持复制文字。
	tt.SetClipboard("")
	uitest.Menu(t, tt, "上下文已压缩（压缩前 120K）", "复制")
	if got := tt.Clipboard(); got != "上下文已压缩（压缩前 120K）" {
		t.Fatalf("右键复制压缩胶囊文字 = %q", got)
	}
}
