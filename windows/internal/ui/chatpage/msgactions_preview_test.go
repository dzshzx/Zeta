package chatpage

import (
	"encoding/json"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// TestMessageActionPreviews 在设了 ZETA_PREVIEW_DIR 时把消息操作的几个场景画成 PNG（浅色、深色）：回答下面的操作排、
// 用户消息的右键菜单（这里画成窗口里的菜单，真窗口里是系统的）、编辑中、还原代码的确认、看大图（多张、单张、图上的右键菜单、
// 存好后的提示）、聊天里图的右键菜单。
func TestMessageActionPreviews(t *testing.T) {
	dir := uitest.PreviewDir(t)
	scenes := map[string]func(t *testing.T, f *chatFixture){
		"msgactions-answer-row": func(*testing.T, *chatFixture) {},
		"msgactions-user-menu": func(t *testing.T, f *chatFixture) {
			if err := f.tt.RightClick("先说重点"); err != nil {
				t.Fatal(err)
			}
		},
		"msgactions-editing": func(t *testing.T, f *chatFixture) {
			_ = f.tt.RightClick("说慢点")
			if err := f.tt.ChooseMenuItem("编辑"); err != nil {
				t.Fatal(err)
			}
		},
		"msgactions-restore": func(t *testing.T, f *chatFixture) {
			f.answers["conv.code_changes"] = `{"files":["/home/zeta/web/login.go","/home/zeta/web/login_test.go","/etc/nginx/sites-enabled/web.conf"],"insertions":42,"deletions":7}`
			_ = f.tt.RightClick("说慢点")
			if err := f.tt.ChooseMenuItem("还原代码"); err != nil {
				t.Fatal(err)
			}
		},
		"msgactions-regenerate": func(t *testing.T, f *chatFixture) {
			f.answers["conv.code_changes"] = `{"files":["/home/zeta/web/login.go"],"insertions":3,"deletions":1}`
			f.clickButton(t, "重新生成", 3)
		},
		"msgactions-viewer": func(t *testing.T, f *chatFixture) {
			shot := picture(1600, 1000, color.NRGBA{R: 70, G: 120, B: 210, A: 255}, color.NRGBA{R: 230, G: 170, B: 90, A: 255})
			f.devices.Handle("sessions.image", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
				return hubtest.PNG(shot)
			})
			f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"user","id":"u-1","uuid":"x1","text":"这几张截图里登录页哪里不对？",
				"images":[{"kind":"session","file":"/s.jsonl","ref":"1"},{"kind":"session","file":"/s.jsonl","ref":"2"},{"kind":"session","file":"/s.jsonl","ref":"3"}]}]}`)
			waitFor(t, f, func() bool {
				n := 0
				for _, a := range f.tt.AccessAll() {
					if a.Role == ui.RoleImage && a.Name == "图片" {
						n++
					}
				}
				return n == 3
			})
			f.click(t, "图片")
			f.tt.Key(0, ui.KeyRight)
			waitFor(t, f, func() bool { return f.tt.HasText("2 / 3") })
		},
		"msgactions-viewer-single": func(t *testing.T, f *chatFixture) { openOneImage(t, f) },
		"msgactions-viewer-menu": func(t *testing.T, f *chatFixture) {
			openOneImage(t, f)
			f.tt.RightClickAt(560, 360)
		},
		"msgactions-viewer-saved": func(t *testing.T, f *chatFixture) {
			openOneImage(t, f)
			testSystem(f.app).Save = func(_, name string, _ []mygo.FileFilter, _ []byte) (string, error) {
				return `C:\Users\me\Pictures\` + name, nil
			}
			f.click(t, "保存")
			waitFor(t, f, func() bool { return f.tt.HasText("在文件夹中显示") })
		},
		"msgactions-image-menu": func(t *testing.T, f *chatFixture) {
			pushOneImage(t, f)
			at, _ := f.tt.AccessByRole(ui.RoleImage, "图片")
			f.tt.RightClickAt(at.Bounds.X+at.Bounds.W/2, at.Bounds.Y+at.Bounds.H/2)
		},
	}
	for name, setup := range scenes {
		for _, look := range uitest.PreviewLooks(dir) {
			i18n.SetLocaleFunc(nil) // 场景按源语言的文字点控件，画之前再换语言
			dark := look.Dark
			f := openedForActions(t)
			// 右键菜单画在窗口里，预览里看得到
			f.tt = ui.NewTesterWith(func(c *ui.Context) { c.SetMenuPresentation(ui.PopoverMenus); f.view(c) }, uitest.PreviewWidth, 860, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: dir == ""}})
			f.tt.SetTitleBar(uitest.WindowTitleBar)
			f.tt.SetDark(dark)
			f.tt.Advance(2 * time.Second)
			f.tt.Frame()
			setup(t, f)
			uitest.SettlePreview(f.tt, dir, 2*time.Second)
			f.tt.Frame()
			look.Speak(t, f.tt)
			f.tt.Frame()
			f.tt.Frame()
			uitest.SavePreview(t, dir, name+"-"+look.Suffix()+".png", func() image.Image { return uitest.WithCaptionButtons(f.tt.Image(), dark || f.shell.buttonsOverDark) })
		}
	}
}

// pushOneImage 让对话里有一条带一张截图（1600×1000）的用户消息，等它画出来。
func pushOneImage(t *testing.T, f *chatFixture) {
	t.Helper()
	shot := picture(1600, 1000, color.NRGBA{R: 70, G: 120, B: 210, A: 255}, color.NRGBA{R: 230, G: 170, B: 90, A: 255})
	f.devices.Handle("sessions.image", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		return hubtest.PNG(shot)
	})
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"user","id":"u-1","uuid":"x1","text":"登录页这样对吗？",
		"images":[{"kind":"session","file":"/s.jsonl","ref":"1"}]}]}`)
	waitFor(t, f, func() bool { _, ok := f.tt.Access("图片"); return ok })
	f.tt.Advance(time.Second)
}

// openOneImage 在 pushOneImage 之后点那张图看大图，等放大出来的动画放完。
func openOneImage(t *testing.T, f *chatFixture) {
	t.Helper()
	pushOneImage(t, f)
	f.click(t, "图片")
	f.tt.Advance(time.Second)
}
