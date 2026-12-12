package claudecfg

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/claudecfg/cfgtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// noopCore 是纯内存测试用的核心桩，对未拦截的方法返回空 JSON 对象。
type noopCore struct{}

func (noopCore) Call(context.Context, string, map[string]any) (json.RawMessage, error) {
	return json.RawMessage("{}"), nil
}

// fixture 是嵌在一个假设备页里的这部分界面，默认接跑在临时 HOME 里的真 zeta-helper serve，传入 opts.Core 时仅走内存桩。后台的活同步跑完。
type fixture struct {
	t     *testing.T
	serve *cfgtest.Serve
	base  coreapi.Caller
	prefs *settings.Store
	page  *Page
	host  *Host // 整台主机一份的闲置超时，画在各组后面
	tt    *ui.Tester
}

func resolveFixtureCore(t *testing.T, opts Options) (*cfgtest.Serve, coreapi.Caller, *coreapi.Client) {
	t.Helper()
	if opts.Core == nil {
		serve := cfgtest.Start(t)
		return serve, serve, coreapi.New(serve).WithHarness(opts.Harness)
	}
	base := opts.Core.Caller()
	if s, ok := base.(*cfgtest.Serve); ok && s == nil {
		base = nil
	}
	if base == nil {
		base = noopCore{}
	}
	return nil, base, coreapi.New(base).WithHarness(opts.Harness)
}

func newFixture(t *testing.T, opts Options) *fixture {
	t.Helper()
	serve, base, core := resolveFixtureCore(t, opts)
	opts.Core = core
	prefs, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	opts.Device = cfg.DeviceSettings(prefs, "dev1")
	opts.Run = func(f func()) { f() }
	opts.Post = func(f func()) { f() }
	if opts.Describe == nil { // 没给时照中枢编进去的那份，同没连上过的设备
		opts.Describe = func(name string) sessionproto.HarnessInfo {
			info, _ := sessionproto.FindHarness(hub.BuiltinHarnesses(), name)
			return info
		}
	}
	page := New(opts)
	page.Load()
	host := NewHost(opts.Core, opts.Run, opts.Post)
	host.Load()
	view := func(c *ui.Context) {
		if page.Open() {
			ui.Column(c).Grow(1).Children(func() { page.SubPage(c) })
			return
		}
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(24).Gap(20).Children(func() {
				page.Sections(c, nil)
				widget.Group(c, "", "", host.IdleRow)
				host.Dialogs(c)
			})
		})
	}
	f := &fixture{t: t, serve: serve, base: base, prefs: prefs, page: page, host: host, tt: tester.New(view, 1280, 1600)}
	f.tt.Frame()
	return f
}

// newMemFixture 建纯内存核心桩的夹具，不启动 zeta-helper serve，可在 -short 下运行。
func newMemFixture(t *testing.T, opts Options) *fixture {
	t.Helper()
	if opts.Core == nil {
		opts.Core = coreapi.New(noopCore{})
	}
	return newFixture(t, opts)
}

// press 点无障碍名字是 name 的那个控件（不算同名的一段字）。
func (f *fixture) press(name string) {
	f.t.Helper()
	f.tt.Frame()
	for _, a := range f.tt.AccessAll() {
		if a.Name == name && a.Role != ui.RoleText {
			f.tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			f.tt.Frame()
			return
		}
	}
	f.t.Fatalf("没有 %q；%q", name, f.tt.Texts())
}

// click 点写着 text 的东西。
func (f *fixture) click(text string) {
	f.t.Helper()
	f.tt.Frame()
	if err := f.tt.Click(text); err != nil {
		f.t.Fatalf("点 %q：%v；%q", text, err, f.tt.Texts())
	}
	f.tt.Frame()
}

// pick 在下拉 name 里选 option。
func (f *fixture) pick(name, option string) {
	f.t.Helper()
	f.press(name)
	f.click(option)
}

// typeInto 把 text 打进无障碍名字是 name 的输入框。
func (f *fixture) typeInto(name, text string) {
	f.t.Helper()
	f.press(name)
	f.tt.Type(text)
	f.tt.Frame()
}

func (f *fixture) see(texts ...string) {
	f.t.Helper()
	f.tt.Frame()
	for _, text := range texts {
		if !f.tt.HasText(text) {
			f.t.Errorf("没有 %q；%q", text, f.tt.Texts())
		}
	}
}

func TestDefaultsAndDeviceSettings(t *testing.T) {
	f := newFixture(t, Options{})
	f.serve.Write(t, ".claude/settings.json", "{\n  \"model\": \"sonnet\"\n}\n")
	f.page.Load()
	f.see("新对话默认设置", "默认权限模式", "Claude Code 配置", "自动压缩上下文")

	f.pick("默认权限模式", "完全放行")
	if got := f.serve.Read(".claude/settings.json"); !strings.Contains(got, `"defaultMode": "bypassPermissions"`) || !strings.Contains(got, `"model": "sonnet"`) {
		t.Errorf("settings.json：%s", got)
	}
	f.pick("上下文窗口", "400K")
	if got := f.serve.Read(".claude/settings.json"); !strings.Contains(got, "400000") {
		t.Errorf("settings.json：%s", got)
	}

	f.press("自动压缩上下文")
	f.press("自动生成对话标题")
	got := strings.Join(f.prefs.StringsOr("remoteClaude", nil), ",")
	if got != "dev1/autoCompact=false,dev1/autoTitle=false" {
		t.Errorf("remoteClaude %q", got)
	}

	// 闲置超时存在那台主机上：没设时是 10 分钟，选了写进那边的文件，别的客户端设的不在几档里的值也列出来
	f.see("10 分钟")
	f.pick("闲置超时", "不自动结束")
	if got := f.serve.Read(".config/zeta-dev/idle-minutes"); got != "0\n" {
		t.Errorf("idle-minutes %q", got)
	}
	f.serve.Write(t, ".config/zeta-dev/idle-minutes", "45\n")
	f.host.Load()
	f.see("45 分钟")
}

// Claude Code 一行：右边是那台主机上的版本，点「更新」在那边跑 claude update，说明里写新旧版本。
func TestClaudeCodeUpdate(t *testing.T) {
	f := newFixture(t, Options{})
	f.page.Load()
	f.see("Claude Code", "2.1.330")
	f.serve.Write(t, "fake-claude-next", "2.1.331\n")
	f.press("更新")
	f.see("已从 2.1.330 更新到 2.1.331")
	f.press("更新")
	f.see("已是最新")
}

func TestMemoryEditorAsksBeforeOverwriting(t *testing.T) {
	f := newFixture(t, Options{})
	f.press("打开记忆")
	f.see("用户指令", "尚未创建，打开即可编辑")
	f.press("打开CLAUDE.md")
	f.typeInto("CLAUDE.md", "回答用中文")
	f.click("保存")
	if got := f.serve.Read(".claude/CLAUDE.md"); got != "回答用中文" {
		t.Fatalf("CLAUDE.md %q", got)
	}

	// 编辑期间文件被改过：先问，确认后覆盖
	f.typeInto("CLAUDE.md", "。")
	f.serve.Write(t, ".claude/CLAUDE.md", "别处改的")
	f.click("保存")
	f.see("文件已发生变更")
	f.click("仍然保存")
	if got := f.serve.Read(".claude/CLAUDE.md"); got != "回答用中文。" {
		t.Errorf("CLAUDE.md %q", got)
	}
}

func TestSkillImportAndReplace(t *testing.T) {
	pkg := skillZip(t, "---\nname: tidy\ndescription: 整理代码\n---\n正文\n")
	f := newFixture(t, Options{OpenZip: func() (string, []byte, error) { return "tidy.zip", pkg, nil }})
	f.press("打开Skills")
	f.see("暂无 Skill")
	f.click("选择文件")
	f.see("已安装")
	f.click("知道了")
	f.see("整理代码")
	if !strings.Contains(f.serve.Read(".claude/skills/tidy/SKILL.md"), "整理代码") {
		t.Fatal("没装进 ~/.claude/skills/tidy")
	}

	f.click("选择文件")
	f.see("替换 Skill？")
	f.click("替换")
	f.see("已替换")
}

func skillZip(t *testing.T, skill string) []byte {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	fw, err := w.Create("tidy/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte(skill)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// 新建的 Subagent 存好后出现在列表里；点开是从设备上重新读到的那份，填的各项都在。文件怎么写在 helper/claudecfg 的测试里。
func TestNewSubagent(t *testing.T) {
	f := newFixture(t, Options{})
	f.press("打开子代理")
	f.press("新建子代理")
	f.typeInto("名称", "code-reviewer")
	f.typeInto("适用场景", "改完代码后审查")
	f.press("全部工具")
	f.press("读取文件")
	f.pick("思考强度", "高")
	f.typeInto("系统提示词", "你是审查员")
	f.click("保存")
	f.see("code-reviewer")
	f.press("打开code-reviewer")
	for name, want := range map[string]string{"名称": "code-reviewer", "适用场景": "改完代码后审查", "系统提示词": "你是审查员"} {
		if got := f.fieldValue(name); got != want {
			t.Errorf("%s：%q，要 %q", name, got, want)
		}
	}
	if got := f.dropdownValue("思考强度"); got != "高" {
		t.Errorf("思考强度：%q", got)
	}
	if f.checked("全部工具") || !f.checked("读取文件") {
		t.Errorf("工具：全部工具 %v，读取文件 %v", f.checked("全部工具"), f.checked("读取文件"))
	}
}

// 工具权限页的改动（整个工具的下拉、加规则、删规则）返回再进来时照样在：页面重新从设备上读。文件怎么写在 helper/claudecfg 的测试里。
func TestToolPermissions(t *testing.T) {
	f := newFixture(t, Options{})
	f.serve.Write(t, ".claude/settings.json", `{"permissions":{"allow":["Bash(npm test)"]}}`)
	f.press("打开工具权限")
	f.see("另有 1 条带参数的规则", "Bash(npm test)")

	f.pick("Bash", "拒绝")
	f.click("添加规则")
	f.typeInto("规则", "Read(./.env)")
	f.click("保存")
	f.press("删除：Bash(npm test)")
	f.click("删除")

	f.press("返回")
	f.press("打开工具权限")
	if got := f.dropdownValue("Bash"); got != "拒绝" {
		t.Errorf("Bash：%q", got)
	}
	f.see("Read(./.env)")
	if f.tt.HasText("Bash(npm test)") {
		t.Errorf("没删掉：%q", f.tt.Texts())
	}
}

func TestMcpServers(t *testing.T) {
	f := newFixture(t, Options{})
	f.press("打开MCP 服务器")
	f.see("暂无 MCP 服务器")
	// 账号的连接器用核心给的显示名，标题、说明照工具描述的短名和网站
	f.see("Claude 账号的连接器", "Gmail", "由 claude.ai 管理，此处仅可查看。")
	if f.tt.HasText("claude.ai Gmail") {
		t.Errorf("连接器名带着前缀：%q", f.tt.Texts())
	}
	f.click("添加服务器")
	f.click("添加")
	f.see(locales.ClaudecfgMcpNameMissing())

	f.typeInto("名称", "bad name")
	f.typeInto("服务器地址", "https://mcp.invalid/mcp")
	f.click("添加")
	f.see("名称只能包含字母、数字、下划线和连字符")

	f.press("名称")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type("docs")
	f.typeInto("Bearer Token", "secret-token")
	f.click("添加")
	f.see("docs", "https://mcp.invalid/mcp")
	if strings.Contains(strings.Join(f.tt.Texts(), "\n"), "secret-token") {
		t.Error("界面上露出了 Token")
	}

	f.press("打开docs")
	f.see("Bearer Token", "所有项目")
	f.click("删除")
	f.see("删除服务器")
	f.press("删除")
	f.see("暂无 MCP 服务器")
}

// 有内容的文件打开时先预览：照聊天里回答的样子排（标题、列表、加粗都排出来），没有输入框；切到编辑改了再切回预览，看到的是改过的。
func TestMemoryDocumentPreview(t *testing.T) {
	f := newFixture(t, Options{})
	f.serve.Write(t, ".claude/CLAUDE.md", "# 规矩\n\n- 回答用中文\n- **先跑测试**\n")
	f.press("打开记忆")
	f.press("打开CLAUDE.md")
	f.see("规矩", "回答用中文", "先跑测试", "预览", "编辑")
	if f.hasEditor() {
		t.Fatal("预览时不该有输入框")
	}
	f.press("编辑")
	if !f.hasEditor() {
		t.Fatal("切到编辑要有输入框")
	}
	f.typeInto("CLAUDE.md", "\n- 改完说一声\n")
	f.press("预览")
	f.see("改完说一声", "未保存的更改")
	if f.hasEditor() {
		t.Fatal("切回预览后不该有输入框")
	}
}

// 记忆文档页顶栏支持一键复制全文与全局折行开关（默认开启，预览与编辑共用并写回全局配置）。
func TestMemoryDocumentCopyAndWrap(t *testing.T) {
	const content = "# 规矩\n\n这是一段较长的规则说明，用来验证记忆文档页关闭折行和一键复制全文的功能。\n"
	globalWrap := true
	f := newFixture(t, Options{
		WrapLines:    func() bool { return globalWrap },
		SetWrapLines: func(on bool) { globalWrap = on },
	})
	f.serve.Write(t, ".claude/CLAUDE.md", content)
	f.press("打开记忆")
	f.press("打开CLAUDE.md")
	f.see("规矩")

	f.press("复制全文")
	if f.tt.Clipboard() != content {
		t.Errorf("复制全文 = %q，期望 %q", f.tt.Clipboard(), content)
	}
	f.press("取消折行")
	if globalWrap {
		t.Fatal("点取消折行后应写回全局开关为 false")
	}
	f.press("自动折行")
	if !globalWrap {
		t.Fatal("点自动折行后应写回全局开关为 true")
	}
}

// 空文件打开时直接编辑；预览里没有内容时点一下去编辑。
func TestMemoryDocumentEmptyStartsEditing(t *testing.T) {
	f := newFixture(t, Options{})
	f.press("打开记忆")
	f.press("打开CLAUDE.md")
	if !f.hasEditor() {
		t.Fatal("空文件要直接编辑")
	}
	f.press("预览")
	f.see("暂无内容")
	f.press("暂无内容，点击编辑")
	if !f.hasEditor() {
		t.Fatal("点了要回到编辑")
	}
}

// 几何回归：记忆文档加载态卡片与正文编辑器等宽（不叠加双重 16 DIP 留白），且顶栏删除按钮与 32 DIP 图标按钮等高。
func TestMemoryDocumentLoadingMatchesEditorWidth(t *testing.T) {
	f := newFixture(t, Options{})
	f.serve.Write(t, ".claude/CLAUDE.md", "# 规矩\n\n保持等宽。\n")
	f.press("打开记忆")

	// 拦截打开文件时的异步回主线程回调，先观测加载态布局再放行。
	var pending []func()
	origPost := f.page.opts.Post
	f.page.opts.Post = func(fn func()) { pending = append(pending, fn) }
	f.press("打开CLAUDE.md")
	f.tt.Frame()

	loadText, ok := f.tt.Find("正在读取…")
	if !ok {
		t.Fatalf("加载态未显示「正在读取…」：%q", f.tt.Texts())
	}
	var spinner ui.Rect
	for _, a := range f.tt.AccessAll() {
		if a.Name == "正在读取…" && a.Role != ui.RoleText {
			spinner = a.Bounds
			break
		}
	}
	if spinner.W == 0 {
		t.Fatalf("加载态未找到加载圈：%v", f.tt.AccessAll())
	}
	// 加载卡片内部行左右内边距各 16 DIP：文字左缘 - 16 为卡片左缘，加载圈右缘 + 16 为卡片右缘。
	loadingLeft := loadText.X - 16
	loadingWidth := (spinner.X + spinner.W + 16) - loadingLeft

	f.page.opts.Post = origPost
	for _, fn := range pending {
		fn()
	}
	f.tt.Frame()
	f.press("编辑")

	editor, ok := f.tt.AccessByRole(ui.RoleTextField, "CLAUDE.md")
	if !ok {
		t.Fatalf("未找到正文编辑器：%q", f.tt.Texts())
	}
	if math.Abs(float64(loadingLeft-editor.Bounds.X)) > 1 || math.Abs(float64(loadingWidth-editor.Bounds.W)) > 1 {
		t.Errorf("加载态卡片 [%.1f, w=%.1f] 与编辑器 [%.1f, w=%.1f] 不等宽", loadingLeft, loadingWidth, editor.Bounds.X, editor.Bounds.W)
	}

	// 验证可删除文档顶栏中「删除」按钮与「复制全文」图标按钮同为 32 DIP。
	f.page.doc.doc.deletable = true
	f.tt.Frame()
	copyBtn, ok := f.tt.AccessByRole(ui.RoleButton, "复制全文")
	if !ok {
		t.Fatalf("未找到复制全文按钮：%q", f.tt.Texts())
	}
	delBtn, ok := f.tt.AccessByRole(ui.RoleButton, "删除")
	if !ok {
		t.Fatalf("未找到删除按钮：%q", f.tt.Texts())
	}
	if math.Abs(float64(delBtn.Bounds.H-widget.ControlMD)) > 0.5 || math.Abs(float64(delBtn.Bounds.H-copyBtn.Bounds.H)) > 0.5 {
		t.Errorf("文档顶栏按钮高度不一致：删除=%.1f 复制=%.1f（期望 %.0f）", delBtn.Bounds.H, copyBtn.Bounds.H, widget.ControlMD)
	}
}

// hasEditor：页上有正文的输入框（无障碍名字是文件名的文本框）。
func (f *fixture) hasEditor() bool {
	f.tt.Frame()
	for _, a := range f.tt.AccessAll() {
		if a.Name == "CLAUDE.md" && a.Role == ui.RoleTextField {
			return true
		}
	}
	return false
}

func TestStripFrontmatter(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"---\nname: x\ntype: user\n---\n\n正文\n", "正文\n"},
		{"正文", "正文"},
		{"---\n没有收尾", "---\n没有收尾"},
		{"--- 不是前言\n正文", "--- 不是前言\n正文"},
	} {
		if got := stripFrontmatter(c.in); got != c.want {
			t.Errorf("stripFrontmatter(%q) = %q，要 %q", c.in, got, c.want)
		}
	}
}

// 默认模型的下拉：上层是不设和各系列最新的，旧版本收在「更多模型」的二级菜单里；选了旧版本存到设备上，
// 之后下拉上写它（重新读一遍也是）、「更多模型」右边也写它；选回不设，重新读后下拉上是内置默认。
func TestDefaultModelMoreModels(t *testing.T) {
	f := newFixture(t, Options{})
	f.page.SetModelChoices([]Model{
		{Value: "opus", Label: "Opus 5.5"}, {Value: "sonnet", Label: "Sonnet 5.5"},
		{Value: "claude-opus-4-6", Label: "Opus 4.6", Older: true}, {Value: "claude-sonnet-4-6", Label: "Sonnet 4.6", Older: true},
	}, ModelSourceHarness, false)
	f.see(locales.ClaudecfgModelBuiltin("Claude Code"))
	f.press("默认模型")
	f.see("Opus 5.5", "Sonnet 5.5", "更多模型")
	if f.tt.HasText("Opus 4.6") {
		t.Fatal("旧版本不该在上层")
	}
	f.click("更多模型")
	f.click("Opus 4.6")
	f.see("Opus 4.6")
	f.page.Load() // 从设备上重新读
	f.see("Opus 4.6")
	f.press("默认模型")
	f.see("更多模型", "Opus 4.6") // 选中的旧版本写在「更多模型」右边
	f.tt.Key(0, ui.KeyEscape)

	// 选回不设
	f.press("默认模型")
	f.click(locales.ClaudecfgModelBuiltin("Claude Code"))
	f.page.Load()
	f.see(locales.ClaudecfgModelBuiltin("Claude Code"))
	if f.tt.HasText("Opus 4.6") {
		t.Errorf("选回不设后还写着旧版本：%q", f.tt.Texts())
	}
}

// 正在要 Claude Code 的模型清单时说一声、先列给的常用别名（备用别名由调用方给，见 ui 包的 modelSource.choices）；
// 要到了换上，说明去掉。
func TestDefaultModelWhileAskingForModels(t *testing.T) {
	f := newMemFixture(t, Options{})
	f.page.SetModelChoices([]Model{{Value: "opus", Label: "Opus"}, {Value: "haiku", Label: "Haiku"}}, ModelSourceHarness, true)
	f.see("正在读取该设备的模型清单。")
	f.press("默认模型")
	f.see("Opus", "Haiku")
	f.tt.Key(0, ui.KeyEscape)
	f.page.SetModelChoices([]Model{{Value: "opus", Label: "Opus 5.5"}}, ModelSourceHarness, false)
	f.tt.Frame()
	if f.tt.HasText("正在读取该设备的模型清单。") {
		t.Fatal("要到了还在说")
	}
	f.press("默认模型")
	f.see("Opus 5.5")
}

// 思考强度页按 hub/claudecfg.BuildEffortConfig 统一规则生成行：按模型清单顺序对 Model.ID 去重，没有 ID 的与未单独配置的旧版模型不列，末尾附「其他模型」。
func TestEffortRowsByModelID(t *testing.T) {
	f := newMemFixture(t, Options{})
	f.page.SetModelChoices([]Model{
		{Value: "opus", Label: "Opus 5.5", ID: "claude-opus-5-5"},
		{Value: "opus[1m]", Label: "Opus 5.5 (1M)", ID: "claude-opus-5-5"},
		{Value: "fable", Label: "Fable 5.2", ID: "claude-fable-5-2"},
		{Value: "haiku", Label: "Haiku"},
		{Value: "claude-opus-4-6", Label: "Opus 4.6", ID: "claude-opus-4-6", Older: true},
		{Value: "claude-opus-4-5", Label: "Opus 4.5", ID: "claude-opus-4-5", Older: true},
	}, ModelSourceHarness, false)
	d := coreapi.Defaults{
		Effort: "medium",
		Efforts: []coreapi.ModelEffort{
			{Model: "claude-fable-5-2", Level: "high"},
			{Model: "claude-opus-4-5", Level: "low"},
		},
	}
	var got []string
	for _, r := range f.page.effortConfig(d).Rows {
		got = append(got, r.Model+"="+r.Value)
	}
	want := []string{"claude-opus-5-5=", "claude-fable-5-2=high", "claude-opus-4-5=low", "=medium"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("行：%v，要 %v", got, want)
	}
}

// 思考强度页：跳过显式声明不支持思考强度（非 nil 空切片）的模型；有模型级档位时按该模型过滤；超出可选范围的已设值以本地化名称展示并选中。
func TestEffortPageModelLevelsSkipAndOutOfRange(t *testing.T) {
	f := newFixture(t, Options{})
	f.serve.Write(t, ".claude/settings.json", `{"modelSettings":{"claude-opus-5-5":{"effortLevel":"ultra"}}}`)
	f.page.SetModelChoices([]Model{
		{Value: "opus", Label: "Opus 5.5", ID: "claude-opus-5-5", EffortLevels: []string{"low", "medium", "high"}},
		{Value: "sonnet", Label: "Sonnet 5.5", ID: "claude-sonnet-5-5", EffortLevels: nil},
		{Value: "haiku", Label: "Haiku 4.5", ID: "claude-haiku-4-5", EffortLevels: []string{}},
	}, ModelSourceHarness, false)
	f.page.Load()
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgDefaultEffort()))

	f.see("Opus 5.5", "Sonnet 5.5")
	if f.tt.HasText("Haiku 4.5") {
		t.Fatalf("显式声明不支持思考强度的模型不应出现在思考强度页：%q", f.tt.Texts())
	}
	// 已设值 ultra 不在 Opus 5.5 的 3 档内，仍应选中本地化「极高」而非静默显示「跟随」
	if got := f.dropdownValue("Opus 5.5"); got != locales.ClaudecfgEffortUltra() {
		t.Fatalf("Opus 5.5 下拉当前选中 = %q，期望 %q", got, locales.ClaudecfgEffortUltra())
	}
	// Opus 5.5 使用模型级档位（含追加的 ultra），不含 max
	f.press("Opus 5.5")
	if f.tt.HasText(locales.ClaudecfgEffortMax()) {
		t.Fatalf("Opus 5.5 下拉不应出现未支持的 max：%q", f.tt.Texts())
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
}

// per_model 工具（如 Codex）的默认思考强度行按 Model.ID 匹配默认模型，并在已配置值超出当前模型档位时保留展示。
func TestModelEffortRowByIDAndOutOfRange(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessCodex})
	f.serve.Write(t, ".codex/config.toml", "model = \"gpt-5.4\"\nmodel_reasoning_effort = \"ultra\"\n")
	f.page.SetModelChoices([]Model{
		{Value: "gpt-alias", Label: "GPT-5.4", ID: "gpt-5.4", EffortLevels: []string{"low", "medium", "high"}},
	}, ModelSourceHarness, false)
	f.page.Load()
	if got := f.dropdownValue(locales.ClaudecfgDefaultEffort()); got != locales.ClaudecfgEffortUltra() {
		t.Fatalf("默认思考强度当前选中 = %q，期望 %q", got, locales.ClaudecfgEffortUltra())
	}
}

// Codex 独立思考强度（EffortStandalone）：未指定默认模型或走中转时仍展示下拉，且选择「跟随 Codex」会清除 config.toml 的 model_reasoning_effort。
func TestCodexStandaloneEffortUnsetModelRelayAndClear(t *testing.T) {
	f := newFixture(t, Options{Harness: sessionproto.HarnessCodex})
	f.serve.Write(t, ".codex/config.toml", "model_reasoning_effort = \"high\"\n")
	f.page.SetModelChoices([]Model{
		{Value: "custom-codex", Label: "Custom Codex", ID: "custom-codex"},
	}, ModelSourceRelay, false)
	f.page.Load()
	if got := f.dropdownValue(locales.ClaudecfgDefaultEffort()); got != locales.ClaudecfgEffortHigh() {
		t.Fatalf("Codex 未设默认模型且走中转时应展示默认思考强度 高，实际 %q", got)
	}
	f.pick(locales.ClaudecfgDefaultEffort(), locales.ClaudecfgEffortFollow("Codex"))
	if got := f.serve.Read(".codex/config.toml"); strings.Contains(got, "model_reasoning_effort") {
		t.Fatalf("选择跟随 Codex 后应删除 model_reasoning_effort：%s", got)
	}
	if got := f.dropdownValue(locales.ClaudecfgDefaultEffort()); got != locales.ClaudecfgEffortFollow("Codex") {
		t.Fatalf("清除后下拉应选中跟随 Codex，实际 %q", got)
	}
}

// Antigravity 设备页默认模型里的多预设 Orchestrator 收进二级菜单；高级设置里的双模型编排选模型与思考强度即选即存。
func TestAgyOrchestratorMenuAndAdvancedSettings(t *testing.T) {
	f := newFixture(t, Options{Harness: "agy"})
	f.serve.Write(t, ".local/state/zeta-agy-accounts/model-catalog.json", `{
  "updatedAt": 4102444800,
  "models": [
    {
      "id": "gemini-4-neon",
      "displayName": "Gemini 4 Neon",
      "defaultEffort": "high",
      "supportedEffortLevels": ["low", "medium", "high", "xhigh"],
      "variants": [
        {"id": "gemini-4-neon-low", "displayName": "Gemini 4 Neon (Low)"},
        {"id": "gemini-4-neon-medium", "displayName": "Gemini 4 Neon (Medium)"},
        {"id": "gemini-4-neon-high", "displayName": "Gemini 4 Neon (High)"},
        {"id": "gemini-4-neon-xhigh", "displayName": "Gemini 4 Neon (Extra High)"}
      ]
    },
    {
      "id": "gemini-4-carbon",
      "displayName": "Gemini 4 Carbon",
      "defaultEffort": "medium",
      "supportedEffortLevels": ["low", "medium", "high"],
      "variants": [
        {"id": "gemini-4-carbon-low", "displayName": "Gemini 4 Carbon (Low)"},
        {"id": "gemini-4-carbon-medium", "displayName": "Gemini 4 Carbon (Medium)"},
        {"id": "gemini-4-carbon-high", "displayName": "Gemini 4 Carbon (High)"}
      ]
    },
    {
      "id": "gemini-pro-orchestrator-neon",
      "displayName": "Orchestrator (Neon)",
      "supportedEffortLevels": []
    },
    {
      "id": "gemini-pro-orchestrator",
      "displayName": "Orchestrator (Carbon)",
      "supportedEffortLevels": []
    }
  ]
}`)
	f.page.SetModelChoices([]Model{
		{Value: "gemini-4-neon", Label: "Gemini 4 Neon", ID: "gemini-4-neon", EffortLevels: []string{"low", "medium", "high", "xhigh"}},
		{Value: "gemini-4-carbon", Label: "Gemini 4 Carbon", ID: "gemini-4-carbon", EffortLevels: []string{"low", "medium", "high"}},
		{Value: "gemini-pro-orchestrator-neon", Label: "Orchestrator (Neon)", ID: "gemini-pro-orchestrator-neon"},
		{Value: "gemini-pro-orchestrator", Label: "Orchestrator (Carbon)", ID: "gemini-pro-orchestrator"},
	}, ModelSourceHarness, false)
	f.page.Load()

	// 默认模型下拉里 Orchestrator 收进二级菜单，选中 Neon 后关闭态显示 Orchestrator (Neon)
	f.press("默认模型")
	f.see("Orchestrator", "Gemini 4 Neon")
	f.click("Orchestrator")
	f.click("Neon")
	if got := f.serve.Read(".gemini/antigravity-cli/settings.json"); !strings.Contains(got, `"model": "Orchestrator (Neon)"`) {
		t.Fatalf("settings.json：%s", got)
	}
	f.see("Orchestrator (Neon)")

	// 打开 Antigravity 高级设置：结构化双模型编排先改草稿，点「保存」后一次性写入
	f.press("打开Antigravity 高级设置")
	f.see("双模型编排（Orchestrator）", "规划模型", "执行模型", "自定义模型与 GCP")
	f.pick("规划模型", "Gemini 4 Neon")
	f.see("规划思考强度", "高")
	if got := f.serve.Read(".gemini/antigravity-cli/settings.json"); strings.Contains(got, `"planner"`) {
		t.Fatalf("未点保存不应写入 planner：%s", got)
	}
	f.pick("规划思考强度", "中")
	f.pick("执行模型", "Gemini 4 Carbon")
	f.pick("执行思考强度", "低")
	f.click(locales.CommonSave())
	got := f.serve.Read(".gemini/antigravity-cli/settings.json")
	if !strings.Contains(got, `"planner": "Gemini 4 Neon (Medium)"`) || !strings.Contains(got, `"executor": "Gemini 4 Carbon (Low)"`) {
		t.Fatalf("settings.json orchestrator：%s", got)
	}
}

// Antigravity 的「默认模式」（四项，没写时是自动判断）和紧挨着的「默认工具放行」（没写时是逐项审核）各写各的那一项；
// 高级设置页不再有工具权限策略。
func TestAgyDefaultModeAndToolPermission(t *testing.T) {
	f := newFixture(t, Options{Harness: "agy"})
	f.serve.Write(t, ".gemini/antigravity-cli/settings.json", `{"model":"Gemini 4 Neon"}`)
	f.page.Load()
	f.see("默认模式", "自动判断", "默认工具放行", "逐项审核")
	if f.tt.HasText("默认权限模式") {
		t.Fatal("Antigravity 还叫默认权限模式")
	}

	f.press("默认模式")
	f.see("逐项确认", "自动接受编辑", "计划模式")
	if f.tt.HasText("完全放行") {
		t.Fatal("默认模式里有完全放行")
	}
	f.click("计划模式")
	f.pick("默认工具放行", "全部放行")
	got := f.serve.Read(".gemini/antigravity-cli/settings.json")
	if !strings.Contains(got, `"agentMode": "plan"`) || !strings.Contains(got, `"toolPermission": "always-proceed"`) {
		t.Fatalf("settings.json：%s", got)
	}
	f.see("计划模式", "全部放行")

	// 改模式不动工具放行，反过来也一样；逐项确认在 agy 设置里写成空串（核心的写法：显式写空串才以 default 启动）
	f.pick("默认模式", "逐项确认")
	f.pick("默认工具放行", "沙箱内放行")
	got = f.serve.Read(".gemini/antigravity-cli/settings.json")
	if !strings.Contains(got, `"agentMode": ""`) || !strings.Contains(got, `"toolPermission": "proceed-in-sandbox"`) {
		t.Fatalf("settings.json：%s", got)
	}
	f.see("逐项确认", "沙箱内放行")

	f.press("打开Antigravity 高级设置")
	f.see("终端沙箱")
	if f.tt.HasText("工具权限策略") {
		t.Fatal("高级设置页还有工具权限策略")
	}
}

// 编辑已有的 Subagent：文件里不认得的思考强度照原样显示；选「跟随对话」保存后 effort 那一行没了。Antigravity 的编辑页没有这一行。
func TestSubagentEffort(t *testing.T) {
	f := newFixture(t, Options{})
	f.serve.Write(t, ".claude/agents/fast.md", "---\nname: fast\ndescription: 快速检查\neffort: turbo\ncolor: green\n---\n快一点\n")
	f.press("打开子代理")
	f.press(locales.ClaudecfgOpenEntry("fast"))
	f.see("turbo")
	f.pick("思考强度", "跟随对话")
	f.click("保存")
	if got := f.serve.Read(".claude/agents/fast.md"); strings.Contains(got, "effort") || !strings.Contains(got, "color: green") {
		t.Errorf("保存后：%s", got)
	}

	agy := newFixture(t, Options{Harness: "agy"})
	agy.press("打开子代理")
	agy.press("新建子代理")
	if agy.tt.HasText("思考强度") {
		t.Error("Antigravity 的编辑页有思考强度")
	}
}

// 仅关闭「全部工具」开关（未勾选任何工具）也算有未保存改动，离开时应提示放弃更改。
func TestAgentAllToolsToggleMarksDirty(t *testing.T) {
	orig := draftOfTools(&coreapi.Subagent{Name: "fast", Description: "快速检查"}, nil)
	closed := orig
	closed.allTools = false
	if agentDraftEqual(orig, closed) {
		t.Fatal("仅关闭 allTools 后 agentDraftEqual 应返回 false")
	}

	f := newFixture(t, Options{})
	f.serve.Write(t, ".claude/agents/fast.md", "---\nname: fast\ndescription: 快速检查\n---\n快一点\n")
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgSubagents()))
	f.press(locales.ClaudecfgOpenEntry("fast"))
	f.press(locales.ClaudecfgAllTools())
	f.press(locales.WidgetBack())
	f.see(locales.ClaudecfgDiscardTitle())
}

// controlDisabled 是无障碍名字为 name（非纯文本）的控件是否禁用。
func (f *fixture) controlDisabled(name string) bool {
	f.t.Helper()
	f.tt.Frame()
	for _, a := range f.tt.AccessAll() {
		if a.Name == name && a.Role != ui.RoleText {
			return a.Disabled
		}
	}
	f.t.Fatalf("没有控件 %q；%q", name, f.tt.Texts())
	return false
}

// New 创建页面时模型来源默认为 ModelSourceUnknown，未同步模型清单前默认模型下拉应禁用。
func TestNewPageInitialModelSourceUnknown(t *testing.T) {
	f := newMemFixture(t, Options{})
	if f.page.modelSource != ModelSourceUnknown {
		t.Fatalf("初始 modelSource = %v, want ModelSourceUnknown", f.page.modelSource)
	}
	if !f.controlDisabled(locales.ClaudecfgDefaultModel()) {
		t.Fatal("未设置模型来源时默认模型下拉应禁用")
	}
}

// fieldValue 是无障碍名字是 name 的输入框里的字。
func (f *fixture) fieldValue(name string) string {
	f.t.Helper()
	f.tt.Frame()
	for _, a := range f.tt.AccessAll() {
		if a.Name == name && a.Role == ui.RoleTextField {
			return a.Value
		}
	}
	f.t.Fatalf("没有输入框 %q；%q", name, f.tt.Texts())
	return ""
}

// dropdownValue 是无障碍名字是 name 的下拉选着的那一项：点开它，看打着勾的那项，再按 Esc 收起。
func (f *fixture) dropdownValue(name string) string {
	f.t.Helper()
	f.press(name)
	defer func() { f.tt.Key(0, ui.KeyEscape); f.tt.Frame() }()
	for _, a := range f.tt.AccessAll() {
		if a.Role == ui.RoleMenuItemRadio && a.Checked {
			return a.Name
		}
	}
	f.t.Fatalf("下拉 %q 里没有选着的一项；%q", name, f.tt.Texts())
	return ""
}

// checked 是无障碍名字是 name 的勾选框、开关是否选中。
func (f *fixture) checked(name string) bool {
	f.t.Helper()
	f.tt.Frame()
	for _, a := range f.tt.AccessAll() {
		if a.Name == name && a.Role != ui.RoleText {
			return a.Checked
		}
	}
	f.t.Fatalf("没有 %q；%q", name, f.tt.Texts())
	return false
}
