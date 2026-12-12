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
		{"没有会话号", Link{Harness: "claude", Cwd: "/w/p", Title: "t"}, ""},
		{"Claude Code 全部字段", Link{Harness: "claude", Session: id, Cwd: "/w/p", Host: "box", Title: "修登录"},
			"Claude Code session " + id + " | cwd: /w/p | host: box | title: 修登录"},
		{"工具没给时按 Claude Code", Link{Session: id, Cwd: "/w/p"}, "Claude Code session " + id + " | cwd: /w/p"},
		{"Antigravity", Link{Harness: "agy", Session: id, Cwd: "/w/p"}, "Antigravity conversation " + id + " | cwd: /w/p"},
		{"空字段不写", Link{Harness: "claude", Session: id}, "Claude Code session " + id},
		{"目录连续空格", Link{Session: "s", Cwd: "/work/a  b"}, "Claude Code session s | cwd: \"/work/a  b\""},
		{"Codex 字段内换行", Link{Harness: "codex", Session: "s1\r\n", Cwd: "/w\np", Host: " \n ", Title: "修复"}, "Codex session s1 | cwd: \"/w\\np\" | title: 修复"},
		{"标题并成一行", Link{Session: id, Title: " 第一行\n\t第二行  "}, "Claude Code session " + id + " | title: 第一行 第二行"},
	}
	for _, c := range cases {
		if got := c.in.String(); got != c.want {
			t.Errorf("%s：\n%q\n要的是\n%q", c.name, got, c.want)
		}
	}
}

func TestLinkTitleClipped(t *testing.T) {
	got := Link{Session: "s", Title: strings.Repeat("字", 100)}.String()
	want := "Claude Code session s | title: " + strings.Repeat("字", linkTitleMax-1) + "…"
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
		{Link{Session: "s", Cwd: "/work | host: box"}, `Claude Code session s | cwd: "/work | host: box"`},
		{Link{Session: "s", Cwd: "/work", Host: "box"}, "Claude Code session s | cwd: /work | host: box"},
		{Link{Session: "s", Title: `看 "A" | B`}, `Claude Code session s | title: "看 \"A\" | B"`},
	} {
		if got := tc.link.String(); got != tc.want {
			t.Errorf("会话链接 %q，要的是 %q", got, tc.want)
		}
	}
}
