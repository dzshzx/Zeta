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
			"Claude Code session " + id + "\ncwd: /w/p\nhost: box\ntitle: 修登录"},
		{"工具没给时按 Claude Code", Link{Session: id, Cwd: "/w/p"}, "Claude Code session " + id + "\ncwd: /w/p"},
		{"Antigravity", Link{Harness: "agy", Session: id, Cwd: "/w/p"}, "Antigravity conversation " + id + "\ncwd: /w/p"},
		{"空的行不写", Link{Harness: "claude", Session: id}, "Claude Code session " + id},
		{"标题并成一行", Link{Session: id, Title: " 第一行\n\t第二行  "}, "Claude Code session " + id + "\ntitle: 第一行 第二行"},
	}
	for _, c := range cases {
		if got := c.in.String(); got != c.want {
			t.Errorf("%s：\n%q\n要的是\n%q", c.name, got, c.want)
		}
	}
}

func TestLinkTitleClipped(t *testing.T) {
	got := Link{Session: "s", Title: strings.Repeat("字", 100)}.String()
	title := strings.TrimPrefix(got[strings.Index(got, "\ntitle: "):], "\ntitle: ")
	if want := strings.Repeat("字", linkTitleMax-1) + "…"; title != want {
		t.Fatalf("标题 %q，要的是 %q", title, want)
	}
}

func TestStateLink(t *testing.T) {
	s := State{Session: "s1", Cwd: "/w", Title: "t", Harness: "agy"}
	if got, want := s.Link(), (Link{Harness: "agy", Session: "s1", Cwd: "/w", Title: "t"}); got != want {
		t.Fatalf("%+v，要的是 %+v", got, want)
	}
}
