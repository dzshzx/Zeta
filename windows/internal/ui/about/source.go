package about

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
)

// credit 是鸣谢里的一项：名字、它在桌面版里是什么（带许可证），都按界面当时的语言取；点了打开的主页。
type credit struct {
	name, summary func() string
	url           string
	module        string // 仓根 go.mod 里直接依赖的第三方模块（Go 依赖才有），TestCreditsMatchGoMod 拿它和 go.mod 对
}

// credits 是桌面版依靠的项目（同手机版的「鸣谢」，只列桌面版用到的）：
// mygo、x/crypto、x/image、x/net、x/text、wazero、klauspost/compress、go-toml、modernc.org/sqlite 是仓根 go.mod 直接依赖的第三方模块；
// 5 个文件类型图标的路径取自 Miuix 的 MiuixSymbolIcons（见 widget/icons.go）；公式用 RaTeX 的 wasm 和 KaTeX 字体（见 mathtex）；
// 桌面端界面正文内嵌小米官方 MiSans 可变字体（见 widget/theme.go）。
var credits = []credit{
	{fixed("Claude Code"), locales.AboutCreditClaudeCode, "https://github.com/anthropics/claude-code", ""},
	{fixed("Antigravity CLI"), locales.AboutCreditAntigravity, "https://antigravity.google", ""},
	{fixed("Codex CLI"), locales.AboutCreditCodex, "https://github.com/openai/codex", ""},
	{fixed("mygo"), locales.AboutCreditMygo, "https://github.com/egoist/mygo", "github.com/egoist/mygo"},
	{fixed("Go x/crypto"), locales.AboutCreditCrypto, "https://github.com/golang/crypto", "golang.org/x/crypto"},
	{fixed("Go x/image"), locales.AboutCreditImage, "https://github.com/golang/image", "golang.org/x/image"},
	{fixed("Go x/net"), locales.AboutCreditNet, "https://github.com/golang/net", "golang.org/x/net"},
	{fixed("Go x/text"), locales.AboutCreditText, "https://github.com/golang/text", "golang.org/x/text"},
	{fixed("Miuix"), locales.AboutCreditMiuix, "https://github.com/compose-miuix-ui/miuix", ""},
	{fixed("MiSans"), locales.AboutCreditMisans, "https://hyperos.mi.com/font", ""},
	{fixed("RaTeX"), locales.AboutCreditRatex, "https://github.com/erweixin/RaTeX", ""},
	{locales.AboutCreditKatexFonts, locales.AboutCreditKatex, "https://github.com/KaTeX/KaTeX", ""},
	{fixed("Mermaid"), locales.AboutCreditMermaid, "https://mermaid.js.org", ""},
	{fixed("wazero"), locales.AboutCreditWazero, "https://github.com/tetratelabs/wazero", "github.com/tetratelabs/wazero"},
	{fixed("klauspost/compress"), locales.AboutCreditCompress, "https://github.com/klauspost/compress", "github.com/klauspost/compress"},
	{fixed("go-toml"), locales.AboutCreditGoToml, "https://github.com/pelletier/go-toml", "github.com/pelletier/go-toml/v2"},
	{fixed("modernc.org/sqlite"), locales.AboutCreditSqlite, "https://gitlab.com/cznic/sqlite", "modernc.org/sqlite"},
}

func fixed(s string) func() string { return func() string { return s } }
