package hostlink

import (
	"strings"
	"testing"
	"time"
)

// Windows 上 time.Local 只叫 Local，TZ 没设时 LocalTimeZone 要给出系统的 IANA 名字，不能落到 POSIX 固定偏移
// （那边的 Go 程序不认 <+08>-8、按 UTC 算，从桌面版起的 agy 往协同工作板写的时间因此差了时区）。
// 合入检查只为 Windows 编译和静态检查本包，不运行它；改 LocalTimeZone 的 Windows 部分时到 Windows 上跑这一条。
func TestLocalTimeZoneWindowsGivesIANAName(t *testing.T) {
	t.Setenv("TZ", "")
	if time.Local.String() != "Local" {
		t.Skipf("time.Local 已有名字 %q，走不到问系统这一步", time.Local.String())
	}
	got := LocalTimeZone()
	if !strings.Contains(got, "/") && got != "UTC" {
		t.Fatalf("LocalTimeZone() = %q，不是系统给的 IANA 名字", got)
	}
}
