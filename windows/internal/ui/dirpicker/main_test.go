package dirpicker

import (
	"os"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/uifonts"
)

// 文字排版与机器无关，见 uifonts.Pin。
func TestMain(m *testing.M) {
	uifonts.Pin()
	os.Exit(m.Run())
}
