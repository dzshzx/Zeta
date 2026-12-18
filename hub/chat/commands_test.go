package chat

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestSlashAtFor(t *testing.T) {
	for typed, want := range map[string]string{
		"/|": " 0-1", "/Com|": "com 0-4", "/compact x|": "-", "x/|": "-", "|": "-", "/a\nb|": "-",
		"hello /co|": "co 6-9", "你好 /co|": "co 3-6", "你好，/co|": "-", "hello/co|": "-",
		"hello /co| world": "co 6-9", "hello /c|o world": "c 6-9", "a\n/c|": "c 2-4", "hello /copy x|": "-", "hello |": "-",
		"/compact| foo": "compact 0-8", "/sim|已有的话 还有": "sim 0-4", "/si|mp已有的话": "si 0-5", "/a|b:c-d_e.f，后面": "a 0-11",
	} {
		caret := len([]rune(typed[:strings.Index(typed, "|")]))
		text := strings.Replace(typed, "|", "", 1)
		got := "-"
		if s, ok := SlashAtFor(text, caret, ""); ok {
			got = fmt.Sprintf("%s %d-%d", s.Prefix, s.Start, s.End)
		}
		if got != want {
			t.Errorf("%q: %q，要 %q", typed, got, want)
		}
	}
	if _, ok := SlashAtFor("/x", 3, ""); ok {
		t.Error("光标越界也提示了")
	}
}

func TestSlashComplete(t *testing.T) {
	for _, c := range []struct{ text, name, want string }{
		{"/co|", "compact", "/compact |"},
		{"hello /co|", "copy", "hello /copy |"},
		{"hello /co| world", "copy", "hello /copy |world"},
		{"hello /c|o world", "copy", "hello /copy |world"},
		{"你好 /c|x", "clear", "你好 /clear |"},
		{"/co|\n下一行", "copy", "/copy\n|下一行"},
		{"/simplify|已有的话，没有空格", "simplify", "/simplify |已有的话，没有空格"},
		{"/sim|已有的话 还有", "simplify", "/simplify |已有的话 还有"},
		{"前面 /si|mp已有的话", "simplify", "前面 /simplify |已有的话"},
		{"/周|报", "周报", "/周报 |"},
		{"/周|报后面的话", "周报", "/周报 |后面的话"},
		{"/周|报 后面", "周报", "/周报 |后面"},
		{"/周|末的事", "周报", "/周报 |末的事"},
	} {
		caret := len([]rune(c.text[:strings.Index(c.text, "|")]))
		text := strings.Replace(c.text, "|", "", 1)
		s, ok := SlashAtFor(text, caret, "")
		if !ok {
			t.Fatalf("%q 没认出", c.text)
		}
		out, at := s.Complete(text, c.name)
		r := []rune(out)
		if got := string(r[:at]) + "|" + string(r[at:]); got != c.want {
			t.Errorf("%q 选 %s：%q，要 %q", c.text, c.name, got, c.want)
		}
	}
}

func TestSuggestOrdersPrefixFirst(t *testing.T) {
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","commands":[{"name":"review"},{"name":"compact","description":"压缩"},{"name":"Code"}]}`))
	list := conv.State().Commands
	if len(list) != 3 || list[1].Description != "压缩" {
		t.Fatalf("解出 %+v", list)
	}
	var names []string
	for _, c := range Suggest(list, "c") {
		names = append(names, c.Name)
	}
	if len(names) != 2 || names[0] != "compact" || names[1] != "Code" {
		t.Fatalf("提示 %v", names)
	}
	if got := Suggest(list, "e"); len(got) != 2 || got[0].Name != "review" || got[1].Name != "Code" {
		t.Fatalf("含 e：%+v", got)
	}
	if got := Suggest(list, ""); len(got) != 3 {
		t.Fatalf("前缀是空的全列：%+v", got)
	}
	withInternal := append([]Command{{Name: ""}, {Name: "__internal_cmd"}}, list...)
	if got := Suggest(withInternal, ""); len(got) != 3 {
		t.Fatalf("内部命令或空名不应进入候选：%+v", got)
	}
	if got := Suggest(withInternal, "__"); len(got) != 0 {
		t.Fatalf("__ 前缀不应匹配内部命令：%+v", got)
	}
}

func TestCodexDollarSkillTriggerAndSuggest(t *testing.T) {
	if _, ok := SlashAtFor("$gr", 3, "claude"); ok {
		t.Fatal("claude 不应触发 $ 提示")
	}
	if _, ok := SlashAtFor("$gr", 3, "agy"); ok {
		t.Fatal("agy 不应触发 $ 提示")
	}

	s, ok := SlashAtFor("请用 $gr", 6, "codex")
	if !ok || s.TriggerChar() != '$' || s.Prefix != "gr" {
		t.Fatalf("codex $ 识别不对：%+v ok=%v", s, ok)
	}
	out, at := s.Complete("请用 $gr", "grill-me")
	if out != "请用 $grill-me " || at != len([]rune(out)) {
		t.Fatalf("$ 补全不对：%q at=%d", out, at)
	}

	cmds := []Command{
		{Name: "compact", Description: "压缩"},
		{Name: "grill-me", Description: "追问", Kind: "skill"},
		{Name: "simplify", Description: "精简", Kind: "skill"},
	}
	local := SettingsCommandsFor("codex")
	if got := SuggestFor(cmds, Slash{Trigger: '/', Prefix: ""}, local...); len(got) != 4 {
		t.Fatalf("/ 应列出内置+技能+本地：%+v", got)
	}
	dollarAll := SuggestFor(cmds, Slash{Trigger: '$', Prefix: ""}, local...)
	if len(dollarAll) != 2 || dollarAll[0].Name != "grill-me" || dollarAll[1].Name != "simplify" {
		t.Fatalf("$ 应只列技能：%+v", dollarAll)
	}
	if got := SuggestFor(cmds, Slash{Trigger: '$', Prefix: "home"}, local...); len(got) != 0 {
		t.Fatalf("$HOME 不应返回候选：%+v", got)
	}
}

func TestSuggestShortNameTiersAndFrequencyOrder(t *testing.T) {
	// 输入顺序模拟 CommandStore 按使用频次降序排好的结果
	cmds := []Command{
		{Name: "ops:deploy-all"},
		{Name: "alpha:deploy"},
		{Name: "deploy-other"},
		{Name: "beta:deploy"},
		{Name: "redeploy"},
		{Name: "deploy"},
		{Name: "other:sub-deploy"},
		{Name: "a:b:rev"},
		{Name: "trailing:"},
	}

	// prefix 为空时保持原顺序不变
	empty := Suggest(cmds, "")
	if len(empty) != len(cmds) {
		t.Fatalf("empty len=%d, want %d", len(empty), len(cmds))
	}
	for i := range cmds {
		if empty[i].Name != cmds[i].Name {
			t.Fatalf("prefix 空未保持原顺序：%v", empty)
		}
	}

	// prefix == "deploy" 按 5 档排序，且同档内严格保持原有使用频次顺序
	got := Suggest(cmds, "DEPLOY")
	var gotNames []string
	for _, c := range got {
		gotNames = append(gotNames, c.Name)
	}
	wantNames := []string{
		"deploy",           // 1. 全名精确
		"alpha:deploy",     // 2. 短名精确（频次高在前）
		"beta:deploy",      // 2. 短名精确
		"deploy-other",     // 3. 全名前缀
		"ops:deploy-all",   // 4. 短名前缀
		"redeploy",         // 5. 子串包含（频次高在前）
		"other:sub-deploy", // 5. 子串包含
	}
	if !slices.Equal(gotNames, wantNames) {
		t.Fatalf("Suggest(deploy) = %v, want %v", gotNames, wantNames)
	}

	// 多级冒号取最后一个 : 后的子串
	rev := Suggest(cmds, "rev")
	if len(rev) != 1 || rev[0].Name != "a:b:rev" {
		t.Fatalf("多级冒号短名匹配失败：%v", rev)
	}
}
