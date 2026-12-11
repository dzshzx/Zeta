package main

import (
	"strings"
	"testing"
)

// 桌面版交给设备的时区要是 IANA 名字：POSIX 固定偏移（<+08>-8）那边的 Go 程序不认，
// 从桌面版起的 agy 往协同工作板写的时间因此成了 UTC。
func TestSystemTimeZoneIsIANAName(t *testing.T) {
	got := systemTimeZone()
	if got == "" {
		t.Fatal("systemTimeZone() 为空：没从系统 ICU 取到时区")
	}
	if strings.HasPrefix(got, "<") || (!strings.Contains(got, "/") && got != "UTC") {
		t.Fatalf("systemTimeZone() = %q，不像 IANA 名字", got)
	}
}
