package claudecfg

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/egoist/mygo/i18n"
)

// 界面上认得的档位和核心认得的一样多、顺序一样（none 在 low 前），none 有中英文说法。
func TestEffortLevelsMatchCoreAndLabelNone(t *testing.T) {
	if len(EffortLevels) != len(sessionproto.KnownEffortLevels) {
		t.Fatalf("EffortLevels 有 %d 档，核心认得 %d 档", len(EffortLevels), len(sessionproto.KnownEffortLevels))
	}
	for i, lv := range sessionproto.KnownEffortLevels {
		if EffortLevels[i].Value != lv {
			t.Errorf("第 %d 档 = %q，want %q", i, EffortLevels[i].Value, lv)
		}
	}
	if got := EffortLabel("none"); got != "不思考" {
		t.Errorf("EffortLabel(none) = %q，want 不思考", got)
	}
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "en" })
	if got := EffortLabel("none"); got != "None" {
		t.Errorf("英文 EffortLabel(none) = %q，want None", got)
	}
}
