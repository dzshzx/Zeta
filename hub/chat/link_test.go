package chat

import (
	"strings"
	"testing"
)

func TestLinkString(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	cases := []struct {
		name string
		in   Link
		want string
	}{
		{"没有会话号", Link{Harness: "agy", Cwd: "/w/p", Title: "t"}, ""},
		{"AGY 全部字段", Link{Harness: "agy", Session: id, Cwd: "/w/p", Host: "box", Title: "修登录"},
			"Antigravity conversation " + id + " | cwd: /w/p | host: box | title: 修登录"},
		{"工具没给时用中性前缀", Link{Session: id, Cwd: "/w/p"}, "Conversation " + id + " | cwd: /w/p"},
		{"Antigravity", Link{Harness: "agy", Session: id, Cwd: "/w/p"}, "Antigravity conversation " + id + " | cwd: /w/p"},
		{"空字段不写", Link{Harness: "agy", Session: id}, "Antigravity conversation " + id},
		{"目录连续空格", Link{Session: "s", Cwd: "/work/a  b"}, "Conversation s | cwd: \"/work/a  b\""},
		{"Codex 字段内换行", Link{Harness: "codex", Session: "s1\r\n", Cwd: "/w\np", Host: " \n ", Title: "修复"}, "Codex session s1 | cwd: \"/w\\np\" | title: 修复"},
		{"标题并成一行", Link{Session: id, Title: " 第一行\n\t第二行  "}, "Conversation " + id + " | title: 第一行 第二行"},
	}
	for _, c := range cases {
		if got := c.in.String(); got != c.want {
			t.Errorf("%s：\n%q\n要的是\n%q", c.name, got, c.want)
		}
	}
}

func TestLinkTitleClipped(t *testing.T) {
	got := Link{Session: "s", Title: strings.Repeat("字", 100)}.String()
	want := "Conversation s | title: " + strings.Repeat("字", linkTitleMax-1) + "…"
	if got != want {
		t.Fatalf("会话链接 %q，要的是 %q", got, want)
	}
}

func TestStateLink(t *testing.T) {
	s := State{Session: "s1", Cwd: "/w", Title: "t", Harness: "agy"}
	if got, want := s.Link(), (Link{Harness: "agy", Session: "s1", Cwd: "/w", Title: "t"}); got != want {
		t.Fatalf("%+v，要的是 %+v", got, want)
	}
}

func TestLinkFieldSeparator(t *testing.T) {
	for _, tc := range []struct {
		link Link
		want string
	}{
		{Link{Session: "s", Cwd: "/work | host: box"}, `Conversation s | cwd: "/work | host: box"`},
		{Link{Session: "s", Cwd: "/work", Host: "box"}, "Conversation s | cwd: /work | host: box"},
		{Link{Session: "s", Title: `看 "A" | B`}, `Conversation s | title: "看 \"A\" | B"`},
	} {
		if got := tc.link.String(); got != tc.want {
			t.Errorf("会话链接 %q，要的是 %q", got, tc.want)
		}
	}
}
