package claudecfg

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// TestAgyPermPreviews 把 Antigravity 设备页的默认值一组、两个下拉展开和高级设置页画成 PNG（简体中文浅色）写到
// $ZETA_PREVIEW_DIR，给维护者看模式和工具放行拆开后的样子；没设时不画。设置是写进临时 HOME 的真文件，经真核心读出来。
func TestAgyPermPreviews(t *testing.T) {
	dir := os.Getenv("ZETA_PREVIEW_DIR")
	if dir == "" {
		t.Skip("ZETA_PREVIEW_DIR 没设：不画预览")
	}
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	f := newFixture(t, Options{Harness: "agy"})
	f.serve.Write(t, ".gemini/antigravity-cli/settings.json", `{"agentMode":"auto","toolPermission":"request-review","model":"Gemini 4 Neon"}`)
	f.page.SetModelChoices([]Model{
		{Value: "Gemini 4 Neon", Label: "Gemini 4 Neon", ID: "gemini-4-neon"},
		{Value: "Gemini 4 Carbon", Label: "Gemini 4 Carbon", ID: "gemini-4-carbon"},
	}, ModelSourceHarness, false)
	f.page.Load()
	page := f.page
	f.tt = ui.NewTesterWith(func(c *ui.Context) {
		c.SetTheme(widget.Theme(c.Theme().Dark))
		ui.Column(c).Fill().Background(widget.Of(c).Page).Children(func() {
			if page.Open() {
				page.SubPage(c)
				return
			}
			widget.Body(c, "device", func() { page.Sections(c) })
		})
	}, 900, 1000, ui.TesterOptions{})
	f.tt.SetLocale("zh-Hans")
	shot := func(name string) {
		t.Helper()
		f.tt.Frame()
		out, err := os.Create(filepath.Join(dir, "agy-"+name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(out, f.tt.Image()); err != nil {
			t.Fatal(err)
		}
		out.Close()
	}
	shot("device")
	for _, menu := range agyPermPreviewMenus {
		f.press(menu.name)
		shot(menu.file)
		f.tt.Key(0, ui.KeyEscape)
	}
	f.press("打开Antigravity 高级设置")
	shot("advanced")
}

// agyPermPreviewMenus 是要展开画的下拉：读屏名字和文件名。
var agyPermPreviewMenus = []struct{ name, file string }{
	{"默认模式", "mode-menu"},
	{"默认工具放行", "tool-perm-menu"},
}
