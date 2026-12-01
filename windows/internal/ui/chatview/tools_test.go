package chatview

import (
	"strings"
	"testing"
)

func TestStepDetail(t *testing.T) {
	if got := stepDetail("  ls  ", "\n结果\n"); got != "ls\n\n结果" {
		t.Errorf("详情 %q", got)
	}
	if got := stepDetail("", "结果"); got != "结果" {
		t.Errorf("没有说明时 %q", got)
	}
	long := strings.Repeat("长", maxResultRunes+5)
	if got := stepDetail("", long); !strings.HasSuffix(got, "\n…") || len([]rune(got)) != maxResultRunes+2 {
		t.Errorf("长结果没截断：%d 字", len([]rune(got)))
	}
}

func TestBaseName(t *testing.T) {
	for in, want := range map[string]string{"/a/b/": "b", "c": "c", "": "", "/": ""} {
		if got := baseName(in); got != want {
			t.Errorf("baseName(%q) = %q", in, got)
		}
	}
}
