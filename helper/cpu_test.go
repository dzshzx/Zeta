package main

import "testing"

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
