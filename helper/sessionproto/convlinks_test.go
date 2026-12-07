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
	src := "普通文本与 `[代码](conversation://deadbeef)` 不变"
	got, links := RewriteConversationLinks(src, func(string) bool { return false })
	if got != src || links != nil {
		t.Fatalf("got=(%q, %+v), want original with nil links", got, links)
	}
}
