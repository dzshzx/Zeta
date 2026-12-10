package claudeswitch

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/claudeswitch/account"
)

// Account 是一个账号：只有身份与套餐，没有令牌。
type Account struct {
	// Name 是账号名；在用的登录还没记过、认不出是哪个号时为空。
	Name    string `json:"name"`
	Current bool   `json:"current"`
	Parked  bool   `json:"parked"`
	// UUID 是登录编号（~/.claude.json 的 oauthAccount.accountUuid）。
	UUID         string `json:"uuid,omitempty"`
	Email        string `json:"email,omitempty"`
	Organization string `json:"organization,omitempty"`
	DisplayName  string `json:"displayName,omitempty"`
	// Subscription 是订阅类型（pro、max、team、enterprise），同一类里的档位（Max 与 Ultra）分不开。
	Subscription string `json:"subscription,omitempty"`
	// Plan 是套餐的展示名（Pro、Max、Ultra…），Claude Code 照服务器的账号资料写进 ~/.claude.json；没有时为空，调用方回落到
	// Subscription。
	Plan string `json:"plan,omitempty"`
	// RefreshExpiresAt 是续期凭证的到期时间（Unix 毫秒），过了就要重新 /login；凭据里没有时为 0。
	RefreshExpiresAt int64 `json:"refreshExpiresAt,omitempty"`
	// LoginEnded 是 Claude Code 已经结束了这份登录：凭据里的续期令牌是空字符串（见 loginEnded），只能重新 /login。
	LoginEnded bool `json:"loginEnded,omitempty"`
}

// Expired 报告这份登录在 now 时已经用不了、只能重新 /login：Claude Code 结束了它（LoginEnded），或续期凭证过了到期时刻。
// 两种对用户是一回事，给人看的都说「登录已失效」。
func (a Account) Expired(now time.Time) bool {
	return a.LoginEnded || (a.RefreshExpiresAt > 0 && a.RefreshExpiresAt <= now.UnixMilli())
}

// Target 是一个非账号目标。
type Target struct {
	Name string `json:"name"`
	// Settings 是它的设置文件。
	Settings string `json:"settings"`
}

// Interrupted 是上次换号中途出错留下的现场：Target 是那次要换到的名字（读不出时是「未知」），File 是现场文件。
// 有它时换号、删号一律拒绝。
type Interrupted struct {
	Target string `json:"target"`
	File   string `json:"file"`
}

// Status 是一台主机上的账号状态。
type Status struct {
	// Current 是切换记录里的名字（账号名或非账号目标名）。
	Current string `json:"current"`
	// Live 是在用的登录，未登录为 nil；Name 为空表示认不出是哪个号（换号会拒绝，要先 Add）。
	Live *Account `json:"live"`
	// Accounts 是已知账号：默认账号、记过的、切换记录里的、有存档的；在用的那个 Current 为真，有存档的 Parked 为真。
	// 默认账号没登录过时不列。
	Accounts []Account `json:"accounts"`
	// Targets 是非账号目标，按名字排。
	Targets []Target `json:"targets"`
	// Pending 不为 nil 时上次换号中途出错、现场待核对。
	Pending *Interrupted `json:"pending"`
	// Running 是用默认配置目录的 Claude Code 进程；不为空时换号会拒绝。
	Running []Process `json:"running"`
}

func describe(name string, config, credentials *object) Account {
	info := Account{Name: name}
	info.UUID = accountUUID(config)
	info.Email = str(oauthField(config, "emailAddress"))
	info.Organization = str(oauthField(config, "organizationName"))
	info.DisplayName = str(oauthField(config, "displayName"))
	info.Plan = str(oauthField(config, "planDisplayName"))
	if oauth, err := credentials.child("claudeAiOauth"); err == nil {
		raw, _ := oauth.get("subscriptionType")
		info.Subscription = str(raw)
		if raw, ok := oauth.get("refreshTokenExpiresAt"); ok {
			var at int64
			if json.Unmarshal(raw, &at) == nil && at > 0 {
				info.RefreshExpiresAt = at
			}
		}
		info.LoginEnded = loginEnded(oauth)
	}
	return info
}

// loginEnded 是 Claude Code 结束了凭据里这份 claude.ai 登录（claudeAiOauth）的标记：续期令牌字段还在、值是空字符串（续期
// 失败后它这样清掉，之后的请求都要重新登录）。没有这个字段的（走密钥的登录）、是 null 的不算。
func loginEnded(oauth *object) bool {
	raw, ok := oauth.get("refreshToken")
	return ok && strings.TrimSpace(string(raw)) == `""`
}

// CurrentAccountID 轻量读取 home/.claude.json 的 oauthAccount.accountUuid；未登录或文件不可读时返回空串。
func CurrentAccountID(home string) string {
	return readAccountUUID(filepath.Join(home, ".claude.json"))
}

// CurrentAccountIDForEnv 按当前进程的 CLAUDE_CONFIG_DIR 轻量读取对应 .claude.json 的 oauthAccount.accountUuid；
// 当 CLAUDE_CONFIG_DIR 指向 ~/.claude 之外的独立配置目录时，只读该目录下的 .claude.json，不回退到主目录。
func CurrentAccountIDForEnv(home string) string {
	if resolved, custom := account.CustomConfigDir(home); custom {
		return readAccountUUID(filepath.Join(resolved, ".claude.json"))
	}
	return CurrentAccountID(home)
}

// CurrentAccount 返回默认配置目录下当前生效的 Claude 账号或非账号目标名称、稳定账号 ID 与是否为目标。
func CurrentAccount(home string) (name, accountID string, isTarget bool) {
	name = account.Current(home)
	isTarget = account.IsTarget(home, name)
	if !isTarget {
		accountID = CurrentAccountID(home)
		name = ResolveAccountName(home, name, accountID)
	}
	return name, accountID, isTarget
}

// CurrentSessionAccount 返回当前进程（结合 CLAUDE_CONFIG_DIR）所属的 Claude 账号或目标名称、稳定账号 ID 与是否为目标。
// 独立 CLAUDE_CONFIG_DIR 只解析一次目录，不参与默认配置目录的 accounts.json 映射。
func CurrentSessionAccount(home string) (name, accountID string, isTarget bool) {
	if resolved, custom := account.CustomConfigDir(home); custom {
		name = strings.TrimLeft(filepath.Base(resolved), ".")
		isTarget = account.IsTarget(home, name)
		if !isTarget {
			accountID = readAccountUUID(filepath.Join(resolved, ".claude.json"))
		}
		return name, accountID, isTarget
	}
	return CurrentAccount(home)
}

// ResolveCurrentAccount 在已知当前登录 accountID 的场景下返回默认配置目录对应的槽位名与是否为非账号目标。
func ResolveCurrentAccount(home, accountID string) (name string, isTarget bool) {
	name = account.Current(home)
	if account.IsTarget(home, name) {
		return name, true
	}
	return ResolveAccountName(home, name, accountID), false
}

// ResolveAccountName 对照 accounts.json 校核 fallback 槽位与 accountID 的归属关系：
// 若 accountID 已登记在某个已知槽位则返回该槽位名；若未命中但 fallback 已被另一账号占用，
// 返回空串以避免未归档新号污染旧槽位。无 accountID 或无 accounts.json 时保持 fallback。
func ResolveAccountName(home, fallback, accountID string) string {
	if home == "" || accountID == "" {
		return fallback
	}
	data, err := os.ReadFile(newPaths(home).accounts)
	if err != nil {
		return fallback
	}
	var known map[string]string
	if json.Unmarshal(data, &known) != nil || len(known) == 0 {
		return fallback
	}
	if known[fallback] == accountID {
		return fallback
	}
	best := ""
	for name, id := range known {
		if id == accountID && account.Valid(name) && (best == "" || name < best) {
			best = name
		}
	}
	if best != "" {
		return best
	}
	if known[fallback] != "" {
		return ""
	}
	return fallback
}

func readAccountUUID(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var cfg struct {
		OAuth *struct {
			UUID string `json:"accountUuid"`
		} `json:"oauthAccount"`
	}
	if json.Unmarshal(data, &cfg) != nil || cfg.OAuth == nil {
		return ""
	}
	return cfg.OAuth.UUID
}

// LoginEnded 报告 Claude Code 已经结束了在用的登录（Account.LoginEnded）；未登录时为假。不看进程，比 Status 快，额度这类要常问的
// 地方用它：先读凭据文件，续期令牌被清空了才读大得多的 ~/.claude.json 确认还登录着。
func (s *Switcher) LoginEnded() (bool, error) {
	p := newPaths(s.Home)
	credentials, err := readJSON(p.credentials)
	if err != nil {
		return false, err
	}
	if oauth, err := credentials.child("claudeAiOauth"); err != nil || !loginEnded(oauth) {
		return false, nil
	}
	config, err := readJSON(p.config)
	if err != nil {
		return false, err
	}
	return accountUUID(config) != "", nil
}

// liveInfo 是在用的登录；未登录为 nil。认不出是哪个号时 name 为空串，这里只报告，不拒绝。
func liveInfo(p paths, known *object) (*Account, error) {
	config, err := readJSON(p.config)
	if err != nil {
		return nil, err
	}
	if accountUUID(config) == "" {
		return nil, nil
	}
	credentials, err := readJSON(p.credentials)
	if err != nil {
		return nil, err
	}
	name, _ := liveAccount(p, config, known, "", false)
	live := describe(name, config.filter(isAccountKey), credentials.filter(isAccountCredential))
	live.Current = name != ""
	return &live, nil
}

// listAccounts 是 Status.Accounts：在用的、有存档的、记过的与切换记录里的；总能用的号没登录过时不列。
func listAccounts(p paths, live *Account, known *object, names []string, current string) ([]Account, error) {
	out := []Account{}
	for _, name := range names {
		parked := exists(p.slot(name))
		info := Account{Name: name}
		switch {
		case live != nil && name == live.Name:
			info = *live
		case parked:
			slot, err := parkedPart(p, name)
			if err != nil {
				return nil, err
			}
			info = describe(name, slot.config, slot.credentials)
		default:
			if _, recorded := known.get(name); !recorded && name != current {
				continue
			}
		}
		info.Parked = parked
		out = append(out, info)
	}
	return out, nil
}

// Status 读账号状态。读不了 /proc（确认不了有没有 Claude Code 在跑）时出错。
func (s *Switcher) Status() (Status, error) {
	p := newPaths(s.Home)
	known, names, err := knownAccounts(p)
	if err != nil {
		return Status{}, err
	}
	st := Status{Current: account.Current(p.home), Targets: []Target{}}
	if exists(p.pending) {
		st.Pending = &Interrupted{Target: pendingTarget(p), File: p.pending}
	}
	if st.Live, err = liveInfo(p, known); err != nil {
		return Status{}, err
	}
	if st.Accounts, err = listAccounts(p, st.Live, known, names, st.Current); err != nil {
		return Status{}, err
	}
	targets, err := targetNames(p)
	if err != nil {
		return Status{}, err
	}
	for _, name := range targets {
		st.Targets = append(st.Targets, Target{Name: name, Settings: p.settings(name)})
	}
	if st.Running, err = s.running(p.home); err != nil {
		return Status{}, err
	}
	return st, nil
}

// Remove 删掉一个不在用的账号 name 的存档与 accounts.json 里的记录（只删本机这一份，不在服务端退出登录）。
// 没有这个账号时 errors.Is(err, ErrNotFound)。
func (s *Switcher) Remove(name string) error {
	if !account.Valid(name) {
		return notFound("%q 不是能用的账号名，未改动", name)
	}
	p := newPaths(s.Home)
	return s.locked([]lockDir{p.refreshLock, p.configLock}, func() error {
		if exists(p.pending) {
			return fail("%s", interrupted(p))
		}
		config, err := readJSON(p.config)
		if err != nil {
			return err
		}
		known, _, err := knownAccounts(p)
		if err != nil {
			return err
		}
		recorded, err := readJSON(p.accounts)
		if err != nil {
			return err
		}
		_, isRecorded := recorded.get(name)
		switch {
		case !isRecorded && !exists(p.slot(name)) && p.isTarget(name):
			return fail("%s 是非账号目标，没有存档可删，未改动；不用它了就删掉 %s", name, p.settings(name))
		case !isRecorded && !exists(p.slot(name)):
			return notFound("没有叫 %s 的账号存档或记录，未改动", name)
		case name == account.Current(p.home) || name == nameFor(accountUUID(config), known):
			return fail("%s 是在用的账号，未改动；先换到别的号再删", name)
		}
		if isRecorded {
			if err := s.write(p.accounts, recorded.filter(func(k string) bool { return k != name }), 0o600); err != nil {
				return err
			}
		}
		if err := os.Remove(p.slot(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
}
