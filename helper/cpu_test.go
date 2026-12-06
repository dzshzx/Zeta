package main

import "testing"

// 经真的 serve 和核心问一次：这台机器的 /proc/stat 读得到，数在 0 到 100 之间，有核数。
func TestSystemCPUThroughServe(t *testing.T) {
	e := testEnv(t)
	c := startSessions(t, e)
	got := asObj(c.ok("system.cpu", ""))
	if pct := num(t, got["percent"]); pct < 0 || pct > 100 || num(t, got["cores"]) < 1 {
		t.Fatalf("system.cpu：%v", got)
	}
	if r := c.call("system.nope", ""); r["ok"] != false {
		t.Fatalf("不认识的方法：%v", r)
	}
}
