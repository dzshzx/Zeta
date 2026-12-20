// Package accounts 定义一台主机上各引擎共用的账号、中转、进程锁与额度快照数据结构及辅助函数。
package accounts

import (
	"regexp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/locales"
)

// PlanUnknown 是 Account.PlanCode、Snapshot.PlanCode 的种类码（核心文字表的键）：还不知道套餐，界面说「套餐未知」。
const PlanUnknown = "planUnknown"

// Account 是记下的一个账号：身份和套餐，没有令牌。
type Account struct {
	// AccountKey 是当前账号的匿名标识，供账号列表与额度读数核对归属。
	AccountKey string `json:"accountKey,omitempty"`
	// Name 是账号名（agy-a、codex-a…）；在用的登录还没记过、认不出是哪个号时为空。
	Name         string `json:"name"`
	Email        string `json:"email,omitempty"`
	Organization string `json:"organization,omitempty"`
	DisplayName  string `json:"displayName,omitempty"`
	// Subscription 是订阅类型（pro、plus、team…）。
	Subscription string `json:"subscription,omitempty"`
	// Plan 是套餐的展示名；存档里没有时为空，界面回落到 Subscription。
	Plan string `json:"plan,omitempty"`
	// PlanCode 是套餐名的种类码：PlanUnknown 表示还不知道套餐，Plan 只是占位的默认名。
	PlanCode string `json:"planCode,omitempty"`
	// RefreshExpiresAt 是续期凭证的到期时刻（Unix 毫秒），过了只能重新登录；不知道时为 0。
	RefreshExpiresAt int64 `json:"refreshExpiresAt,omitempty"`
	// LoginEnded 表示当前登录已失效，只能重新登录。
	LoginEnded bool `json:"loginEnded,omitempty"`
	Current    bool `json:"current"`
	Parked     bool `json:"parked"`
}

// Title 是给人看的名字：邮箱，没有时是显示名，再没有是账号名。
func (a Account) Title() string {
	for _, s := range []string{a.Email, a.DisplayName} {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return a.Name
}

// Proc 是一个还活着的引擎进程。Owner 是托管它的 Zeta 包（zeta、zeta-dev…），别处起的为空。
type Proc struct {
	PID    int    `json:"pid"`
	Owner  string `json:"owner"`
	Status string `json:"status"`
	Kind   string `json:"kind"`
}

// Busy 报告它在忙（不是闲着）。
func (p Proc) Busy() bool { return p.Status != "" && p.Status != "idle" }

// State 是一台主机上某个引擎的账号状态，也是 accounts.list 的结果。
type State struct {
	// Current 是在用的登录，未登录时为 nil；认不出是哪个号时 Name 为空。
	Current *Account `json:"current"`
	// Accounts 是界面列的账号：在用的在前，再是存着的其他账号，按名字排。
	Accounts []Account `json:"accounts"`
	// Procs 是开着的引擎进程。
	Procs []Proc `json:"procs"`
	// Blocker 说明别的进程挡着换号，没有时为空。
	Blocker string `json:"blocker,omitempty"`
	// Relays 是中转列表，按名字排。切换记录指着其中一个时 Current 为 nil、那一项的 Current 为真。
	Relays []Relay `json:"relays"`
}

// BusyError 是还有引擎进程开着，没有换。
type BusyError struct {
	// Blocker 是能认出的挡着的进程（BlockerFor），认不出时 Key 为空；Message 是底层原话。
	Blocker locales.Msg
	Message string
	Own     bool // 只剩调用方自己的对话进程还没退出
}

func (e *BusyError) Error() string {
	if said := e.said(); said != nil {
		return said.Error()
	}
	return e.Message
}

// Unwrap 是核心自己说的那句（core.Client.Reply 按客户端的语言出字），说的是底层原话时为 nil。
func (e *BusyError) Unwrap() error {
	if said := e.said(); said != nil {
		return said
	}
	return nil
}

func (e *BusyError) said() *locales.Error {
	switch {
	case e.Blocker.Key != "":
		return &locales.Error{Msg: e.Blocker}
	case e.Own || e.Message == "":
		return locales.Err("errSwitchOwnBusy")
	}
	return nil
}

// ErrMissing 是要换、要删的号已经不在了。
var ErrMissing = locales.Err("errAccountMissing")

var slotNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

var reservedSlotNames = []string{"add", "remove", "version", "update", "accounts", "pending", "settings"}

// ValidSlotName 报告 name 能不能当账号槽位名或中转名。
func ValidSlotName(name string) bool {
	return slotNamePattern.MatchString(name) && !slices.Contains(reservedSlotNames, name)
}

// LastLine 返回 s 里最后一个非空行（去掉首尾空白），全空时返回空串。
func LastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

// FreeNameWith 按 prefix 挑第一个不在 taken 里的账号名（prefix-a、prefix-b……prefix-z、prefix-27……）。
func FreeNameWith(prefix string, taken map[string]bool) string {
	return acctlog.NextFreeSlot(prefix, taken)
}

// BlockerFor 按指定的本地化构造器组装换号阻碍提示（供 agy 与 codex 共用）。
func BlockerFor(
	procs []Proc,
	mine string,
	bothMsg func(apps []locales.Msg, count, busy, others, othersBusy int) locales.Msg,
	elsewhereMsg func(others, othersBusy int) locales.Msg,
) locales.Msg {
	var zeta, elsewhere []Proc
	for _, p := range procs {
		switch {
		case p.Owner == mine:
		case p.Owner != "":
			zeta = append(zeta, p)
		default:
			elsewhere = append(elsewhere, p)
		}
	}
	var names []locales.Msg
	var owners []string
	for _, p := range zeta {
		if !slices.Contains(owners, p.Owner) {
			owners = append(owners, p.Owner)
			names = append(names, zetaName(p.Owner))
		}
	}
	switch {
	case len(zeta) > 0 && len(elsewhere) > 0:
		return bothMsg(names, len(zeta), busyCount(zeta), len(elsewhere), busyCount(elsewhere))
	case len(zeta) > 0:
		return locales.M("errSwitchBlockedZeta", "apps", names, "count", len(zeta), "busy", busyCount(zeta))
	case len(elsewhere) > 0:
		return elsewhereMsg(len(elsewhere), busyCount(elsewhere))
	}
	return locales.Msg{}
}

// OwnerFromMark 从 ZETA_HOST 环境变量值（<pkg>/<key>）中提取所属 Zeta 包名。
func OwnerFromMark(mark string) string {
	if mark == "" {
		return ""
	}
	if m := hostMark.FindStringSubmatch("ZETA_HOST=" + mark); m != nil {
		return m[1]
	}
	return ""
}

func busyCount(procs []Proc) int {
	n := 0
	for _, p := range procs {
		if p.Busy() {
			n++
		}
	}
	return n
}

// zetaName 是 Zeta 包的叫法：zeta 是正式版，zeta-dev 是测试版（后面多出的照原样），别的照包名。
func zetaName(owner string) locales.Msg {
	switch {
	case owner == "zeta":
		return locales.M("zetaRelease")
	case strings.HasPrefix(owner, "zeta-dev"):
		return locales.M("zetaDev", "suffix", strings.TrimPrefix(owner, "zeta-dev"))
	}
	return locales.M("zetaOther", "name", owner)
}

// hostMark 是 host-run 给托管子进程设的环境变量（helper/host/env.go 的 buildChildEnv），值是 <包>/<托管目录名>：
// 包名以 zeta 开头，托管目录名不空、不含 /、不以 . 开头。
var hostMark = regexp.MustCompile(`^ZETA_HOST=(zeta[^/]*)/[^/.][^/]*$`)
