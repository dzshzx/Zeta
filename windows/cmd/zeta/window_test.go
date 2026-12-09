package main

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func TestClipUTF16(t *testing.T) {
	if got := clipUTF16("短标题", 63); got != "短标题" {
		t.Fatalf("short string changed: %q", got)
	}
	longTitle := strings.Repeat("字", 70)
	got := clipUTF16(longTitle, winNotifyMaxTitleUTF16)
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("missing ellipsis: %q", got)
	}
	if n := len(utf16.Encode([]rune(got))); n > winNotifyMaxTitleUTF16 {
		t.Fatalf("UTF-16 units = %d > %d", n, winNotifyMaxTitleUTF16)
	}
	// 包含代理对（每个 emoji 占 2 个 UTF-16 码元）：不得切坏码点或超上限
	emojis := strings.Repeat("🚀", 40)
	gotEmoji := clipUTF16(emojis, 10)
	if n := len(utf16.Encode([]rune(gotEmoji))); n > 10 {
		t.Fatalf("emoji UTF-16 units = %d > 10 (%q)", n, gotEmoji)
	}
	if !strings.HasSuffix(gotEmoji, "…") {
		t.Fatalf("emoji missing ellipsis: %q", gotEmoji)
	}
}
