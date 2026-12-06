package main

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
)

// 闲置超时（多久结束闲着的进程）：经真的 serve 和核心读写，写下的值 host-run 守护进程（host.ReadIdleLimit）读得到。
func TestSystemIdleThroughServe(t *testing.T) {
	t.Setenv("ZETA_IDLE_LIMIT", "")
	e := testEnv(t)
	c := startSessions(t, e)
	got := asObj(c.ok("system.idle", ""))
	if num(t, got["minutes"]) != sysops.DefaultIdleMinutes {
		t.Fatalf("没设时：%v", got)
	}
	if got := asObj(c.ok("system.set_idle", `"minutes":30`)); num(t, got["minutes"]) != 30 {
		t.Fatalf("设成 30：%v", got)
	}
	if got := asObj(c.ok("system.idle", "")); num(t, got["minutes"]) != 30 {
		t.Fatalf("读回：%v", got)
	}
	if got := host.ReadIdleLimit(e.Home, e.Name); got != 30 {
		t.Fatalf("守护进程读到 %d", got)
	}
	c.ok("system.set_idle", `"minutes":0`)
	if got := host.ReadIdleLimit(e.Home, e.Name); got != 0 {
		t.Fatalf("不自动结束：守护进程读到 %d", got)
	}
	for _, bad := range []string{``, `"minutes":-1`, `"minutes":1441`, `"minutes":"5"`} {
		if r := c.call("system.set_idle", bad); r["ok"] != false {
			t.Fatalf("%s：%v", bad, r)
		}
	}
	if got := asObj(c.ok("system.idle", "")); num(t, got["minutes"]) != 0 {
		t.Fatalf("不合要求的没写进去：%v", got)
	}
}

// 文件没有或写坏了时，守护进程和核心都按默认的 10 分钟算。
func TestIdleLimitFallsBack(t *testing.T) {
	t.Setenv("ZETA_IDLE_LIMIT", "")
	e := testEnv(t)
	if got := host.ReadIdleLimit(e.Home, e.Name); got != sysops.DefaultIdleMinutes {
		t.Fatalf("没设：%d", got)
	}
	writeFile(t, e.Idle, "半小时\n")
	if got := host.ReadIdleLimit(e.Home, e.Name); got != sysops.DefaultIdleMinutes || sysops.ReadIdleMinutes(e.Idle) != sysops.DefaultIdleMinutes {
		t.Fatalf("写坏了：%d %d", got, sysops.ReadIdleMinutes(e.Idle))
	}
}
