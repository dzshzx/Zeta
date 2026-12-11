package claudecfg

import (
	"os"
	"testing"

	"github.com/dzshzx/Zeta/hub/claudecfg/cfgtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/uifonts"
)

// 文字排版与机器无关（uifonts.Pin）；测试进程结束时删掉 cfgtest 编出来的 zeta-helper。
func TestMain(m *testing.M) {
	uifonts.Pin()
	os.Exit(cfgtest.Main(m))
}
