package sessionproto

import (
	"slices"
	"testing"
)

func TestScanCommandTokens(t *testing.T) {
	if got := ScanCommandTokens("普通消息没有任何触发符", true); len(got) != 0 {
		t.Fatalf("无触发符应短路返回空：%v", got)
	}
	got := ScanCommandTokens("/plan 先看 /usr/local/bin 再用 $grill-me 和你好/skip 还有 $HOME/sub", true)
	want := []CommandToken{
		{Trigger: '/', Name: "plan"},
		{Trigger: '$', Name: "grill-me"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ScanCommandTokens(allowDollar=true) = %+v, want %+v", got, want)
	}
	gotNoDollar := ScanCommandTokens("/plan $grill-me", false)
	wantNoDollar := []CommandToken{{Trigger: '/', Name: "plan"}}
	if !slices.Equal(gotNoDollar, wantNoDollar) {
		t.Fatalf("ScanCommandTokens(allowDollar=false) = %+v, want %+v", gotNoDollar, wantNoDollar)
	}
}

func TestIsExitCommand(t *testing.T) {
	for _, tc := range []struct {
		text        string
		attachments int
		want        bool
	}{
		{"/exit", 0, true},
		{" /quit \n", 0, true},
		{"/exit", 1, false},
		{"/exit now", 0, false},
		{"/EXIT", 0, false},
		{"", 0, false},
	} {
		if got := IsExitCommand(tc.text, tc.attachments); got != tc.want {
			t.Fatalf("IsExitCommand(%q, %d) = %v, want %v", tc.text, tc.attachments, got, tc.want)
		}
	}
}

func TestCommandShortNameAndUniqueShortNames(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"i-have-adhd:i-have-adhd", "i-have-adhd"},
		{"a:b:Write-Page", "write-page"},
		{"plain", ""},
		{"ns:", ""},
		{"", ""},
	} {
		if got := CommandShortName(tc.in); got != tc.want {
			t.Fatalf("CommandShortName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	byFull := map[string]string{
		"pages:write-page": "pages:write-page",
		"foo:dup":          "foo:dup",
		"bar:dup":          "bar:dup",
		"top":              "top",
		"ns:top":           "ns:top",
	}
	got := UniqueShortNames(byFull)
	if len(got) != 1 || got["write-page"] != "pages:write-page" {
		t.Fatalf("UniqueShortNames = %+v, want only write-page", got)
	}
	if !IsSlowConfigMethod("config.plugins.list") || !IsSlowConfigMethod("config.models.read") || IsSlowConfigMethod("config.defaults.read") {
		t.Fatalf("IsSlowConfigMethod 判定异常")
	}
}
