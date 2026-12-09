package claudecfg

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo"
)

// 界面上的说法：模型、思考强度、权限模式、权限规则的表、闲置超时、token 数、文件大小。

// Option 是下拉里的一项：Value 写进配置，Label 是按界面当前的语言给人看的说法。
type Option struct {
	Value string
	Label func() string
}

// fixed 是不分语言的说法（服务器类型这类）。
func fixed(s string) func() string { return func() string { return s } }

// EffortLevels 是认得的思考强度档位与说法，从低到高（同 sessionproto.KnownEffortLevels）：按允许的档位过滤着用；
// 没声明档位时的默认几档是 sessionproto.FallbackEffortLevels。
var EffortLevels = []Option{
	{"none", locales.ClaudecfgEffortNone}, {"low", locales.ClaudecfgEffortLow}, {"medium", locales.ClaudecfgEffortMedium}, {"high", locales.ClaudecfgEffortHigh},
	{"xhigh", locales.ClaudecfgEffortXHigh}, {"max", locales.ClaudecfgEffortMax}, {"ultra", locales.ClaudecfgEffortUltra},
}

// EffortLabel 返回思考强度档位 v 对应的界面标签，未知值原样返回。
func EffortLabel(v string) string {
	for _, l := range EffortLevels {
		if l.Value == v {
			return l.Label()
		}
	}
	return v
}

// sizeText 是文件大小。
func sizeText(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	}
	return fmt.Sprintf("%.2f MiB", float64(n)/(1<<20))
}

// sizeLimitText 是上限的文件大小说法，整 MiB 时省去小数（如 1 MiB）。
func sizeLimitText(n int64) string {
	if n >= 1<<20 && n%(1<<20) == 0 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return sizeText(n)
}

// clipLine 把多行压成一行、截到 n 个字符。
func clipLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// openZipDialog 用系统的文件对话框选一个 ZIP。
func openZipDialog() (string, []byte, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.ClaudecfgZipDialogTitle(), Filters: []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}}})
	if err != nil || len(paths) == 0 {
		return "", nil, err
	}
	st, err := os.Stat(paths[0])
	if err != nil {
		return "", nil, errors.New(locales.ClaudecfgZipUnreadable())
	}
	if st.Size() > coreapi.MaxSkillZip {
		return "", nil, errors.New(locales.ClaudecfgZipTooLarge())
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		return "", nil, errors.New(locales.ClaudecfgZipUnreadable())
	}
	return filepath.Base(paths[0]), data, nil
}

// behaviors 是权限下拉里的三张表，按页面上的顺序。
var behaviors = []coreapi.Behavior{coreapi.Allow, coreapi.Ask, coreapi.Deny}

// behaviorLabel 是规则所在的表的叫法；空是没设。
func behaviorLabel(b coreapi.Behavior) string {
	switch b {
	case coreapi.Allow:
		return locales.ClaudecfgBehaviorAllow()
	case coreapi.Ask:
		return locales.ClaudecfgBehaviorAsk()
	case coreapi.Deny:
		return locales.ClaudecfgBehaviorDeny()
	}
	return locales.ClaudecfgBehaviorNone()
}

// idleLabel 是闲置超时的说法：「不自动结束」「30 分钟」「2 小时」。
func idleLabel(minutes int) string {
	switch {
	case minutes == 0:
		return locales.ClaudecfgIdleNever()
	case minutes%1440 == 0:
		return locales.ClaudecfgIdleDays(minutes / 1440)
	case minutes%60 == 0:
		return locales.ClaudecfgIdleHours(minutes / 60)
	}
	return locales.ClaudecfgIdleMinutes(minutes)
}

// managedOn 是账号同步来的那一组（Skill、MCP 连接器）下面的说明：在账号的网站（工具描述的 names.site）上管、这里只能看；
// 描述里没有网站时为空。
func managedOn(site string) string {
	if site == "" {
		return ""
	}
	return locales.ClaudecfgManagedOnSite(site)
}

// compactPercentLabel 是压缩时机的说法：0 是默认（快满时）。
func compactPercentLabel(p int) string {
	if p == 0 {
		return locales.ClaudecfgCompactAtDefault()
	}
	return locales.ClaudecfgCompactAtPercent(p)
}
