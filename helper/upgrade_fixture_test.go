package main

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

// 从上一个正式版（v0.7.35）升上来：它记在 ~/.config/zeta-dev/pinned 的置顶，现在的核心照样认。样例和它的来历见
// hub/settings 的 UpgradeFixture。
func TestReadsPinsFromPreviousRelease(t *testing.T) {
	e := newEnvAt("../hub/settings/testdata/upgrade-v0.7.35/home", "zeta-dev")
	pinned := sessions.PinnedSessions(e)
	if len(pinned) != 1 || !pinned["0a7c3e5d-1b2f-4c6a-9d8e-7f6a5b4c3d2e"] {
		t.Fatalf("置顶：%v", pinned)
	}
}
