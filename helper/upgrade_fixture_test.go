package main

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

func TestReadsPinsFromPreviousRelease(t *testing.T) {
	e := newEnvAt("../hub/settings/testdata/upgrade-v0.7.35/home", "zeta-dev")
	pinned := sessions.PinnedSessions(e)
	if len(pinned) != 1 || !pinned["0a7c3e5d-1b2f-4c6a-9d8e-7f6a5b4c3d2e"] {
		t.Fatalf("置顶：%v", pinned)
	}
}
