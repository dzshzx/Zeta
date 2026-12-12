package main

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

func TestAHostedClaudeSessionIsNotExternalInLookup(t *testing.T) {
	e := testEnv(t)
	writeSession(t, e, handoffID, "托管着的")
	hosted(t, e, "zeta", handoffID, turnDone...)
	c := startSessions(t, e)
	got := asList(c.ok("sessions.lookup", `"sessions":["`+handoffID+`"]`))
	if len(got) != 1 {
		t.Fatalf("查：%v", got)
	}
	if item := asObj(got[0]); item["live"] != true || item["external"] != false {
		t.Fatalf("本包托管的：live %v external %v", item["live"], item["external"])
	}
	other := sessions.LookupSessions(newEnvAt(e.Home, "zeta-dev"), []string{handoffID})
	if len(other) != 1 || other[0]["external"] != true {
		t.Fatalf("另一个包查到的：%v", other)
	}
}
