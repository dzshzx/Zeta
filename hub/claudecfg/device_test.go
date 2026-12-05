package claudecfg_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/settings"
)

// 每台设备的自动压缩、自动标题存在 remoteClaude，没设过的照手机本机的那几项。
func TestDeviceSettings(t *testing.T) {
	p, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetBool("autoTitle", false); err != nil {
		t.Fatal(err)
	}
	if err := p.SetInt("autoCompactPercent", 70); err != nil {
		t.Fatal(err)
	}
	if err := p.SetStrings("remoteClaude", []string{"other/autoCompact=false"}); err != nil {
		t.Fatal(err)
	}
	d := claudecfg.DeviceSettings(p, "h1")
	if !d.AutoCompact() || d.AutoTitle() || d.CompactPercent() != 70 {
		t.Fatalf("fallbacks %v %v %v", d.AutoCompact(), d.AutoTitle(), d.CompactPercent())
	}
	if err := d.SetAutoCompact(false); err != nil {
		t.Fatal(err)
	}
	_ = d.SetCompactPercent(0)
	_ = d.SetAutoTitle(true)
	want := []string{"h1/autoCompact=false", "h1/autoCompactPercent=default", "h1/autoTitle=true", "other/autoCompact=false"}
	if got := p.StringsOr("remoteClaude", nil); !slices.Equal(got, want) {
		t.Errorf("stored %v", got)
	}
	if d.AutoCompact() || d.CompactPercent() != 0 || !d.AutoTitle() {
		t.Error("stored values not read back")
	}
}
