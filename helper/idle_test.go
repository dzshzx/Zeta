package main

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
)

func TestSystemSettingsThroughServe(t *testing.T) {
	t.Setenv("ZETA_IDLE_LIMIT", "")
	e := testEnv(t)
	inProcessCore(t, e, fastWatch)
	a := startServe(t, e, testIdle)
	b := startServe(t, e, testIdle)

	// 客户端 B 订阅设置变更，立即收到初始快照
	b.ok("system.settings_watch", "")
	initPushes := b.stashed("system.settings")
	if len(initPushes) == 0 {
		initPushes = []obj{b.next("system.settings")}
	}
	initSnap := asObj(initPushes[len(initPushes)-1]["settings"])
	if num(t, initSnap["idle_minutes"]) != sysops.DefaultIdleMinutes || initSnap["auto_title"] != true {
		t.Fatalf("初始快照不对：%v", initSnap)
	}

	got := asObj(a.ok("system.settings", ""))
	if num(t, got["idle_minutes"]) != sysops.DefaultIdleMinutes {
		t.Fatalf("没设时：%v", got)
	}
	if got := asObj(a.ok("system.set_settings", `"idle_minutes":30,"default_harness":"agy","auto_title":false,"auto_compact_percent":70,"default_cwd":"/workspace/demo"`)); num(t, got["idle_minutes"]) != 30 ||
		got["default_harness"] != "agy" || got["auto_title"] != false || num(t, got["auto_compact_percent"]) != 70 || got["default_cwd"] != "/workspace/demo" {
		t.Fatalf("批量写入后：%v", got)
	}
	// 客户端 B 应收到实时广播
	pushed := asObj(b.next("system.settings")["settings"])
	if pushed["default_harness"] != "agy" || num(t, pushed["idle_minutes"]) != 30 || pushed["default_cwd"] != "/workspace/demo" {
		t.Fatalf("未收到正确推送：%v", pushed)
	}
	if got := host.ReadIdleLimit(e.Home, e.Name); got != 30 {
		t.Fatalf("守护进程读到 %d", got)
	}

	// if_unset 不覆盖已显式设置的字段
	got = asObj(a.ok("system.set_settings", `"default_harness":"codex","idle_minutes":60,"default_cwd":"/other","if_unset":true`))
	if got["default_harness"] != "agy" || num(t, got["idle_minutes"]) != 30 || got["default_cwd"] != "/workspace/demo" {
		t.Fatalf("if_unset 不应覆盖已设项：%v", got)
	}

	a.ok("system.set_settings", `"idle_minutes":0`)
	if got := host.ReadIdleLimit(e.Home, e.Name); got != 0 {
		t.Fatalf("不自动结束：守护进程读到 %d", got)
	}
	for _, bad := range []string{`"idle_minutes":-1`, `"idle_minutes":1441`, `"default_harness":"unknown"`, `"auto_compact_percent":101`, `"default_cwd":"relative/path"`} {
		if r := a.call("system.set_settings", bad); r["ok"] != false {
			t.Fatalf("%s：%v", bad, r)
		}
	}
	if got := asObj(a.ok("system.settings", "")); num(t, got["idle_minutes"]) != 0 || got["default_harness"] != "agy" {
		t.Fatalf("不合要求的没写进去：%v", got)
	}
}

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
