package main

import (
	"path/filepath"
	"strconv"
	"testing"
)

// 本包托管着的 Claude Code，claude 被包了一层（pid 文件记的是外面那层、登记的是里面的进程，认人只靠记号）：经核心按会话号查
// （sessions.lookup），这一项在跑、不标 external（侧栏的「在别处运行」看它）；另一个包查同一个会话是别处占着。
func TestAHostedClaudeSessionIsNotExternalInLookup(t *testing.T) {
	e := testEnv(t)
	writeSession(t, e, handoffID, "托管着的")
	dir, _, _ := hosted(t, e, "zeta", handoffID, turnDone...)
	// 外面那层：活着、命令行里有 claude（包装脚本），核心起来扫托管目录时照样当它在跑
	outer, _ := stub(t, "while :; do sleep 1; done\n", dir)
	writeFile(t, filepath.Join(dir, "pid"), strconv.Itoa(outer))
	c := startSessions(t, e)
	got := asList(c.ok("sessions.lookup", `"sessions":["`+handoffID+`"]`))
	if len(got) != 1 {
		t.Fatalf("查：%v", got)
	}
	if item := asObj(got[0]); item["live"] != true || item["external"] != false {
		t.Fatalf("本包托管的：live %v external %v", item["live"], item["external"])
	}
	other := lookupSessions(newEnvAt(e.home, "zeta-dev"), []string{handoffID})
	if len(other) != 1 || other[0]["external"] != true {
		t.Fatalf("另一个包查到的：%v", other)
	}
}
