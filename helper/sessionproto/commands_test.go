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
