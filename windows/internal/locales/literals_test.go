package locales

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/locales/literalcheck"
)

// 界面上的字从文字表来（docs/i18n.md「怎么加一句话」）：扫桌面版界面一侧的非测试 Go 文件（中枢一侧由 hub/locales 的同名测试扫），
// 含汉字的字符串字面量只能是下面例外清单里的。新加的给人看的话进文字表；确实不该翻译的（日志、交给 Claude 或主机的、文件名）加一条例外，写明理由。

var scanned = []string{"internal/ui", "internal/update", "cmd/zeta"}

const (
	whyRunlog  = "运行日志里的一行，日志不翻译"
	whyTestAid = "测试辅助包（uitest）里的失败信息，不进程序"
)

var literalExceptions = []literalcheck.Exception{
	{"internal/ui/chatpage/drafts.go", "zeta: 读草稿：%v", literalcheck.WhyLog},
	{"internal/ui/chatview/viewerdrag.go", "chat: 拖出去用的图片文件没写成：%v", literalcheck.WhyLog},
	{"internal/ui/chatview/viewerdrag.go", "chat: 拖出图片：%v", literalcheck.WhyLog},
	{"internal/ui/chatview/images.go", "chat: 看大图的图片没写进临时文件：%v", literalcheck.WhyLog},
	{"cmd/zeta/main.go", "zeta: 找不到放设置的目录：%v", literalcheck.WhyLog},
	{"cmd/zeta/tray.go", "zeta: 托盘图标启动失败，关窗口就退出：%v", literalcheck.WhyLog},
	{"cmd/zeta/window.go", "zeta: 通知没发出去：%v", literalcheck.WhyLog},
	{"cmd/zeta/main.go", " 启动", whyRunlog},
	{"cmd/zeta/main.go", "启动失败：", whyRunlog},
	{"cmd/zeta/endsession.go", "系统要求结束（注销、关机或安装程序要换文件），退出", whyRunlog},
	{"internal/ui/chatview/images.go", "没有取图片的办法", literalcheck.WhyInner + "（调用方没给取这种图的函数）"},
	{"internal/ui/chatview/images.go", "不认识的图片种类 %q", literalcheck.WhyInner + "（条目里的图片种类只有那几种）"},
	{"internal/ui/uitest/uitest.go", "%v 内没等到%s；界面上：%q", whyTestAid},
	{"internal/ui/uitest/screen.go", "菜单里没有 %q", whyTestAid},
	{"internal/ui/uitest/screen.go", "没有名叫 %q 的 %v", whyTestAid},
	{"internal/ui/uitest/screen.go", "没有 %q；%q", whyTestAid},
	{"internal/ui/uitest/screen.go", "右键 %q：%v", whyTestAid},
	{"internal/ui/uitest/screen.go", "菜单 %q：%v；有 %q", whyTestAid},
	{"internal/ui/uitest/menus.go", "菜单项 %q 已禁用", whyTestAid},
	{"internal/ui/uitest/menus.go", "菜单项 %q 在窗口外", whyTestAid},
	{"internal/ui/uitest/menus.go", "当前菜单里没有 %q", whyTestAid},
	{"internal/ui/uitest/tester/tester.go", "tester: 缺字体 %s，先装：sudo apt install fonts-noto-cjk", whyTestAid},
	{"internal/ui/uitest/tester/tester.go", "tester: 交不出 fontconfig 配置：%v", whyTestAid},
}

func TestNoHanLiteralsOutsideTheCatalog(t *testing.T) {
	literalcheck.Check(t, "../..", scanned, literalExceptions)
}
