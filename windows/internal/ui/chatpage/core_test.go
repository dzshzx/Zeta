package chatpage

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/coretest"
)

// coreFixture 是整条链路的测试窗口：连一台经 SSH 连的设备（coretest.Core），中枢和界面交回主线程的函数由 until 一个个跑。
type coreFixture struct {
	*fixture
	core *coretest.Core
}

// newCoreFixture 建 1280×height 的窗口和它连的设备；还不连，测试点了什么才连。
func newCoreFixture(t *testing.T, height int) *coreFixture {
	t.Helper()
	core := coretest.NewCore(t)
	return &coreFixture{fixture: newWindow(t, core.Hub, core.Run, core.Post, height), core: core}
}

// until 跑交回主线程的函数、画帧，直到 done；90 秒没等到就失败。
func (f *coreFixture) until(t *testing.T, what string, done func() bool) {
	t.Helper()
	uitest.Until(t, f.tt, f.core.Posts, what, 90*time.Second, done)
}

// fakeClaude 把假 Claude（tools/fake-claude）装成设备上的 claude，按 scenario 一行一轮回话。
func (f *coreFixture) fakeClaude(t *testing.T, scenario string) {
	t.Helper()
	f.core.FakeClaude(t, "../../../../tools/fake-claude/fake-claude.sh", scenario)
}
