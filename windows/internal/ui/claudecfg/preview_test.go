package claudecfg

import (
	"image"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// TestPreviews 把设备页上的三组和点进去的各页画成 PNG 写到 $ZETA_PREVIEW_DIR，改界面时人工看：简体中文画浅色、深色两套，
// 英文（文件名带 -en）画浅色一套，看译文有没有挤爆。没设时只按浅色中文把各页走一遍、不画。
func TestPreviews(t *testing.T) {
	dir := uitest.PreviewDir(t)
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	for _, look := range uitest.PreviewLooks(dir) {
		i18n.SetLocaleFunc(func() string { return look.Lang })
		f := newFixture(t, Options{})
		f.serve.Write(t, ".claude/settings.json", `{"model":"sonnet","permissions":{"allow":["Bash(npm test)"]}}`)
		f.serve.Write(t, ".claude/skills/tidy/SKILL.md", "---\nname: tidy\ndescription: 整理代码，统一格式和命名\n---\n正文\n")
		f.serve.Write(t, ".claude/agents/code-reviewer.md", "---\nname: code-reviewer\ndescription: 改完代码后审查改动\nmodel: sonnet\neffort: high\n---\n你是审查员\n")
		f.page.Load()
		page := f.page
		// 和设置窗口里一样：使用 widget 主题；设备页的几组画在 widget.Body 里，子页自己带顶栏和内容
		f.tt = ui.NewTesterWith(func(c *ui.Context) {
			c.SetTheme(widget.Theme(c.Theme().Dark))
			ui.Column(c).Fill().Background(widget.Of(c).Page).Children(func() {
				if page.Open() {
					page.SubPage(c)
					return
				}
				widget.Body(c, "device", func() { page.Sections(c, nil) })
			})
		}, 900, 1000, ui.TesterOptions{Dark: look.Dark})
		f.tt.SetLocale(look.Lang)
		shot := func(name string) {
			t.Helper()
			f.tt.Frame()
			uitest.SavePreview(t, dir, "claudecfg-"+name+"-"+look.Suffix()+".png", func() image.Image { return f.tt.Image() })
		}
		shot("device")
		f.press(locales.ClaudecfgDefaultMode())
		shot("menu")
		f.tt.Key(0, ui.KeyEscape)

		f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgDefaultEffort()))
		shot("effort")
		f.press(locales.WidgetBack())

		f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMemory()))
		shot("memory")
		f.press(locales.ClaudecfgOpenEntry("CLAUDE.md"))
		f.typeInto("CLAUDE.md", "# 规矩\n\n- 回答用中文\n- **先跑测试**，再说做完了\n\n```go\nfmt.Println(\"hi\")\n```\n")
		shot("document")
		f.press(locales.ClaudecfgDocumentPreview())
		shot("document-preview")
		f.click(locales.CommonSave())
		f.press(locales.WidgetBack())
		f.press(locales.WidgetBack())

		f.press(locales.ClaudecfgOpenEntry("Skills"))
		shot("skills")
		f.press(locales.WidgetBack())

		f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
		f.click(locales.ClaudecfgMcpAdd())
		shot("mcp-add")
		f.typeInto(locales.ClaudecfgName(), "docs")
		f.typeInto(locales.ClaudecfgMcpURL(), "https://mcp.invalid/mcp")
		f.click(locales.CommonAdd())
		shot("mcp")
		f.press(locales.ClaudecfgOpenEntry("docs"))
		shot("mcp-server")
		f.press(locales.WidgetBack())
		f.press(locales.WidgetBack())

		f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgSubagents()))
		shot("agents")
		f.press(locales.ClaudecfgOpenEntry("code-reviewer"))
		shot("agent-edit")
		f.press(locales.ClaudecfgAgentEffort())
		shot("agent-effort-menu")
		f.tt.Key(0, ui.KeyEscape)
		f.press(locales.WidgetBack())
		f.press(locales.ClaudecfgAgentNew())
		f.typeInto(locales.ClaudecfgName(), "code-reviewer")
		f.press(locales.ClaudecfgAllTools())
		f.press(f.page.agentToolList()[0].Label()) // 常用工具的第一个（读取文件）
		shot("agent")
		f.press(locales.WidgetBack())
		f.click(locales.ClaudecfgDiscard())
		f.press(locales.WidgetBack())

		f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgPermissions()))
		shot("permissions")
		f.click(locales.ClaudecfgPermAddRule())
		shot("rule")
	}
}
