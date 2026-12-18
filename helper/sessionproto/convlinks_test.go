package sessionproto

import (
	"reflect"
	"testing"
)

func TestParseConversationURL(t *testing.T) {
	cases := []struct {
		raw  string
		want string
		ok   bool
	}{
		{"conversation://12345678-aaaa-bbbb-cccc-1234567890ab", "12345678-aaaa-bbbb-cccc-1234567890ab", true},
		{"CONVERSATION://ABCDEF12-3456", "ABCDEF12-3456", true},
		{"  conversation://12345678  ", "12345678", true},
		{"conversation://short", "", false},
		{"conversation://12345678/sub", "", false},
		{"conversation://../etc/passwd", "", false},
		{"https://example.com/12345678", "", false},
		{"conversation://", "", false},
	}
	for _, tc := range cases {
		got, ok := ParseConversationURL(tc.raw)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseConversationURL(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestRewriteConversationLinks(t *testing.T) {
	const (
		idExist   = "11112222-aaaa-bbbb-cccc-1234567890ab"
		idMissing = "deadbeef-aaaa-bbbb-cccc-1234567890ab"
	)
	exists := func(id string) bool { return id == idExist }

	src := "见 [已有会话](conversation://" + idExist + ")、<" + "conversation://" + idExist + ">，" +
		"以及 [缺失会话](conversation://" + idMissing + ")、[deadbeef](conversation://" + idMissing + ")、" +
		"[" + idMissing + "](conversation://" + idMissing + ")、<" + "conversation://" + idMissing + ">。" +
		"\n行内 `[忽略](conversation://" + idMissing + ")` 与 `` `<conversation://" + idMissing + ">` ``" +
		"\n```\n[代码块](conversation://" + idMissing + ")\n```\n" +
		"![图片](conversation://" + idMissing + ")"

	ids := ExtractConversationLinkIDs(src)
	if !reflect.DeepEqual(ids, []string{idExist, idMissing}) {
		t.Fatalf("ExtractConversationLinkIDs = %v, want [%s %s]", ids, idExist, idMissing)
	}

	got, links := RewriteConversationLinks(src, exists)
	want := "见 [已有会话](conversation://" + idExist + ")、[11112222](conversation://" + idExist + ")，" +
		"以及 缺失会话 (deadbeef)、deadbeef、" +
		"deadbeef、deadbeef。" +
		"\n行内 `[忽略](conversation://" + idMissing + ")` 与 `` `<conversation://" + idMissing + ">` ``" +
		"\n```\n[代码块](conversation://" + idMissing + ")\n```\n" +
		"![图片](conversation://" + idMissing + ")"
	if got != want {
		t.Fatalf("RewriteConversationLinks:\n got: %s\nwant: %s", got, want)
	}
	wantLinks := []ConversationLink{
		{ID: idExist, Label: "已有会话", Exists: true},
		{ID: idMissing, Label: "缺失会话", Exists: false},
	}
	if !reflect.DeepEqual(links, wantLinks) {
		t.Fatalf("links = %+v, want %+v", links, wantLinks)
	}
}

func TestRewriteConversationLinksNoMatchKeepsOriginal(t *testing.T) {
	src := "普通文本与 `[代码](conversation://deadbeef)`、[文件](out/a.zip) 及 ![[内链](conversation://deadbeef)](out/a.png) 不变"
	if ids := ExtractConversationLinkIDs(src); len(ids) != 0 {
		t.Fatalf("ExtractConversationLinkIDs = %v, want empty", ids)
	}
	got, links := RewriteConversationLinks(src, func(string) bool { return false })
	if got != src || links != nil {
		t.Fatalf("got=(%q, %+v), want original with nil links", got, links)
	}
}

func TestConversationLinkReferencesAndCode(t *testing.T) {
	const src = "    [示例](conversation://aaaaaaaa)\n\n[旧会话][s]\n\n[s]: conversation://deadbeef"
	if got := ExtractConversationLinkIDs(src); !reflect.DeepEqual(got, []string{"deadbeef"}) {
		t.Errorf("会话引用 = %v", got)
	}
	got, _ := RewriteConversationLinks(src, nil)
	if want := "    [示例](conversation://aaaaaaaa)\n\n旧会话 (deadbeef)\n\n[s]: conversation://deadbeef"; got != want {
		t.Fatalf("展示正文 = %q，期望 %q", got, want)
	}
}

func TestConversationLinkEntity(t *testing.T) {
	const src = "[会话](conversation&#58;//deadbeef)"
	if got := ExtractConversationLinkIDs(src); !reflect.DeepEqual(got, []string{"deadbeef"}) {
		t.Errorf("未识别转义的会话号：%v", got)
	}
	if got, _ := RewriteConversationLinks(src, func(string) bool { return true }); got != "[会话](conversation://deadbeef)" {
		t.Errorf("预览中的会话链接未转换：%s", got)
	}
}

func TestMarkdownNestedAutolink(t *testing.T) {
	const src = "[<conversation://deadbeef>](out/pkg.zip) [<conversation://deadbeef>](conversation://aaaaaaaa)"
	p := ParseMarkdownLinks(src)
	if ids := p.ConversationIDs(); !reflect.DeepEqual(ids, []string{"aaaaaaaa"}) {
		t.Errorf("内层链接被重复采集：%v", ids)
	}
	got, links := p.Rewrite("/w", "", map[string]bool{"aaaaaaaa": true})
	if got != "[<conversation://deadbeef>](file:///w/out/pkg.zip) [<conversation://deadbeef>](conversation://aaaaaaaa)" || len(links) != 1 {
		t.Fatalf("嵌套链接改写为 %q，引用 %v", got, links)
	}
}
