package harnesscfg

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	corelocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo"
)

// 界面上的说法：模型、思考强度、权限模式、权限规则的表、闲置超时、文件大小。

// Option 是下拉里的一项：Value 写进配置，Label 是按界面当前的语言给人看的说法。
type Option struct {
	Value string
	Label func() string
}

func fixed(s string) func() string { return func() string { return s } }

// EffortLevels 是认得的思考强度档位与说法，从低到高（同 sessionproto.KnownEffortLevels）：按允许的档位过滤着用；
// 还不知道是哪个模型时的几档是工具描述里的 EffortMenu。
var EffortLevels = []Option{
	{"none", corelocales.EffortNone}, {"low", corelocales.EffortLow}, {"medium", corelocales.EffortMedium}, {"high", corelocales.EffortHigh},
	{"xhigh", corelocales.EffortXHigh}, {"max", corelocales.EffortMax},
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

// FastGUIEffortOptions 返回 FastGUI 端点思考强度下拉选项：首项为 ""（跟随默认），
// 其余从 EffortLevels 过滤掉协议不接受的档位（剔除 "max"）。
func FastGUIEffortOptions() []Option {
	out := make([]Option, 0, len(EffortLevels))
	out = append(out, Option{Value: "", Label: locales.HarnesscfgFastGUIEffortDefault})
	for _, opt := range EffortLevels {
		if sessionproto.ValidFastGUIReasoningEffort(opt.Value) {
			out = append(out, opt)
		}
	}
	return out
}

// FastGUIEffortLabel 返回 FastGUI 端点思考强度 v 的界面标签；空串返回「跟随默认」，其余复用 EffortLabel。
func FastGUIEffortLabel(v string) string {
	if strings.TrimSpace(v) == "" {
		return locales.HarnesscfgFastGUIEffortDefault()
	}
	return EffortLabel(v)
}

func sizeText(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	}
	return fmt.Sprintf("%.2f MiB", float64(n)/(1<<20))
}

func sizeLimitText(n int64) string {
	if n >= 1<<20 && n%(1<<20) == 0 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return sizeText(n)
}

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
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.HarnesscfgZipDialogTitle(), Filters: []mygo.FileFilter{{Name: "ZIP", Extensions: []string{"zip"}}}})
	if err != nil || len(paths) == 0 {
		return "", nil, err
	}
	st, err := os.Stat(paths[0])
	if err != nil {
		return "", nil, clientlocales.Err(locales.HarnesscfgZipUnreadable)
	}
	if st.Size() > coreapi.MaxSkillZip {
		return "", nil, clientlocales.Err(locales.HarnesscfgZipTooLarge)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		return "", nil, clientlocales.Err(locales.HarnesscfgZipUnreadable)
	}
	return filepath.Base(paths[0]), data, nil
}

var behaviors = []coreapi.Behavior{coreapi.Allow, coreapi.Ask, coreapi.Deny}

func behaviorLabel(b coreapi.Behavior) string {
	switch b {
	case coreapi.Allow:
		return locales.HarnesscfgBehaviorAllow()
	case coreapi.Ask:
		return locales.HarnesscfgBehaviorAsk()
	case coreapi.Deny:
		return locales.HarnesscfgBehaviorDeny()
	}
	return locales.HarnesscfgBehaviorNone()
}

func idleLabel(minutes int) string {
	switch {
	case minutes == 0:
		return locales.HarnesscfgIdleNever()
	case minutes%1440 == 0:
		return locales.HarnesscfgIdleDays(minutes / 1440)
	case minutes%60 == 0:
		return locales.HarnesscfgIdleHours(minutes / 60)
	}
	return locales.HarnesscfgIdleMinutes(minutes)
}
