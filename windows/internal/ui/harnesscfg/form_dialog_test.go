package harnesscfg

import (
	"errors"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/ui"
)

func TestSubmittingServerRetainsDraft(t *testing.T) {
	f := newMemFixture(t, Options{Harness: sessionproto.HarnessAgy})
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		switch method {
		case "config.mcp.list":
			return []coreapi.McpServer{}, true, nil
		case "config.mcp.status":
			return coreapi.McpStatus{}, true, nil
		case "config.mcp.addHttp":
			return nil, true, errors.New("保存失败")
		}
		return nil, false, nil
	})
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgMcpServers()))
	f.click(locales.HarnesscfgMcpAdd())
	f.typeInto(locales.HarnesscfgName(), "docs")
	f.typeInto(locales.HarnesscfgMcpURL(), "https://docs.invalid/mcp")
	q := f.queued()
	f.click(locales.CommonAdd())
	m := &f.page.mcp
	if !m.form.working {
		t.Fatal("表单未进入提交状态")
	}
	f.tt.Key(0, ui.KeyEscape)
	f.refresh()
	if !m.adding {
		t.Fatal("提交中按 Esc 关闭了窗口")
	}
	f.tt.ClickAt(ui.Point{X: 4, Y: 4})
	f.refresh()
	if !m.adding {
		t.Fatal("提交中点击遮罩关闭了窗口")
	}
	f.drain(q)
	if !m.adding || m.form.working || m.form.name != "docs" || m.form.problem == nil {
		t.Fatal("提交失败未保留表单和错误信息")
	}
	f.tt.Key(0, ui.KeyEscape)
	f.refresh()
	if m.adding {
		t.Fatal("请求结束后仍不能关闭")
	}
}

func TestSmallHookDialogKeepsActionsVisible(t *testing.T) {
	f := newAgyFixture(t, &fakeAgy{})
	f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgHooks()))
	f.click(locales.HarnesscfgHookAdd())
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.tt.Resize(420, 280)
	f.refresh()
	area, ok := f.tt.AccessByRole(ui.RoleScroll, "")
	if !ok || area.Bounds.Empty() {
		t.Fatal("表单没有可滚动的正文")
	}
	f.tt.Scroll(area.Bounds.Center(), 0, 1000)
	f.tt.Frame()
	if last, ok := f.tt.AccessByRole(ui.RoleTextField, locales.HarnesscfgHookFieldTimeout()); !ok || last.Bounds.H < 28 {
		t.Fatalf("滚动后最后一项仍不可编辑：%v", last.Bounds)
	}
	uitest.CheckDialogButtons(t, f.tt, locales.CommonSave(), locales.CommonCancel())
}

func TestConfigEditRetriesAfterFailure(t *testing.T) {
	for _, kind := range []string{"config.hooks.save", "config.plugins.install"} {
		t.Run(kind, func(t *testing.T) {
			a := &fakeAgy{}
			f := newAgyFixture(t, a)
			attempts := 0
			f.script(func(method string, params map[string]any) (any, bool, error) {
				if method == kind {
					attempts++
					if attempts == 1 {
						return nil, true, errors.New("提交未完成")
					}
				}
				return a.answer(method, params)
			})
			var open *bool
			var submit, field, want string
			if kind == "config.hooks.save" {
				f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgHooks()))
				f.click(locales.HarnesscfgHookAdd())
				f.typeInto(locales.HarnesscfgHookFieldName(), "check")
				submit, field, want = locales.CommonSave(), locales.HarnesscfgHookFieldCommand(), "echo check"
				open = &f.page.hooks.editOpen
			} else {
				f.press(locales.HarnesscfgOpenEntry(locales.HarnesscfgPlugins()))
				f.click(locales.HarnesscfgPluginInstall())
				submit, field, want = locales.HarnesscfgPluginInstall(), locales.HarnesscfgPluginTarget(), "lint-kit"
				open = &f.page.plugins.addOpen
			}
			f.typeInto(field, want)
			f.clickButtonN(submit, 0)
			f.see("提交未完成")
			if entry, ok := f.tt.AccessByRole(ui.RoleTextField, field); !*open || !ok || entry.Value != want {
				t.Fatal("提交失败丢失输入")
			}
			f.clickButtonN(submit, 0)
			f.refresh()
			if *open || attempts != 2 {
				t.Fatal("重试成功后没有关闭表单")
			}
		})
	}
}
