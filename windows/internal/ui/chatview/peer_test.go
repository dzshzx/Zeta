package chatview

import (
	"encoding/json"
	"strings"
	"testing"
)

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestPeerMessage(t *testing.T) {
	long := strings.Repeat("一行说明\n", 6) + "最后一行"
	ch := New()
	ch.SetItems(decodeItems(t, `[
		{"kind":"user","id":"p1","peer":"home-repo-e8","text":"README 已改正"},
		{"kind":"user","id":"p2","peer":"fleet-state-1","text":`+quote(long)+`},
		{"kind":"user","id":"u","text":"我自己说的"}]`))
	tt := newTester(t, ch, 900, 1400, false)
	tt.Frame()
	for _, s := range []string{"来自对话 home-repo-e8", "README 已改正", "来自对话 fleet-state-1", "我自己说的"} {
		if !tt.HasText(s) {
			t.Fatalf("没有 %q：%q", s, tt.Texts())
		}
	}
	short, _ := tt.AccessNamed("README 已改正")
	mine, _ := tt.AccessNamed("我自己说的")
	if short.Bounds.X+short.Bounds.W < 600 || mine.Bounds.X+mine.Bounds.W < 600 {
		t.Errorf("会话消息、用户消息都该靠右：%v %v", short.Bounds, mine.Bounds)
	}
	if _, ok := tt.AccessNamed("来自对话 home-repo-e8"); !ok {
		t.Fatal("短的没有标题")
	}
	if b, ok := tt.AccessNamed("展开或收起全文"); ok && b.Name == "来自对话 home-repo-e8" {
		t.Error("短的不该能展开")
	}
	folded, _ := tt.AccessNamed(long)
	if err := tt.Click("来自对话 fleet-state-1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if opened, _ := tt.AccessNamed(long); opened.Bounds.H <= folded.Bounds.H {
		t.Errorf("展开后正文没变高：%v → %v", folded.Bounds, opened.Bounds)
	}
	if err := tt.RightClick("README 已改正"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("复制"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "README 已改正" {
		t.Errorf("复制了 %q", got)
	}
}

func TestPeerMessageFindExpandsTemporarily(t *testing.T) {
	long := strings.Repeat("一行说明\n", 6) + "独一无二的尾行"
	ch := New()
	ch.SetItems(decodeItems(t, `[{"kind":"user","id":"p1","peer":"fleet-state-1","text":`+quote(long)+`}]`))
	tt := newTester(t, ch, 900, 1400, false)
	tt.Frame()
	folded, _ := tt.AccessNamed(long)

	ch.SetFind("独一无二的尾行")
	tt.Frame()
	hit, _ := tt.AccessNamed(long)
	if hit.Bounds.H <= folded.Bounds.H {
		t.Fatalf("查找命中时未展开：%v → %v", folded.Bounds, hit.Bounds)
	}

	ch.SetFind("")
	tt.Frame()
	restored, _ := tt.AccessNamed(long)
	if restored.Bounds.H != folded.Bounds.H {
		t.Fatalf("取消查找后未恢复折叠：%v → %v", folded.Bounds, restored.Bounds)
	}

	// 用户手动展开后，即使再经历查找与取消查找，仍保持展开
	if err := tt.Click("来自对话 fleet-state-1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	manual, _ := tt.AccessNamed(long)
	ch.SetFind("独一无二的尾行")
	tt.Frame()
	ch.SetFind("")
	tt.Frame()
	after, _ := tt.AccessNamed(long)
	if after.Bounds.H != manual.Bounds.H {
		t.Fatalf("手动展开的消息被意外折叠：%v → %v", manual.Bounds, after.Bounds)
	}
}

func TestPeerMessageHarnessBadgeAndOpenLink(t *testing.T) {
	ch := New()
	var opened string
	ch.OpenConversation = func(id string) { opened = id }
	ch.HarnessShort = func(h string) string {
		if h == "codex" {
			return "Codex"
		}
		return ""
	}
	ch.SetItems(decodeItems(t, `[{"kind":"user","id":"p1","peer":"后端审查","peer_session":"55555555-5555-4555-8555-555555555555","peer_harness":"codex","text":"已补单测"}]`))
	tt := newTester(t, ch, 900, 1400, false)
	tt.Frame()
	if !tt.HasText("来自 Codex 对话 后端审查") {
		t.Fatalf("应显示跨 CLI 工具来源标题：%q", tt.Texts())
	}
	if err := tt.Click("查看对话"); err != nil {
		t.Fatal(err)
	}
	if opened != "55555555-5555-4555-8555-555555555555" {
		t.Fatalf("点击应跳转目标会话，got=%q", opened)
	}
}
