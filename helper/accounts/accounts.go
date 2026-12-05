// Package accounts 是一台主机上的 Claude 账号与订阅额度，zeta-helper serve 的 accounts.*、quota.* 方法用它（见 docs/core.md
// 「账号与额度」）。
//
// 账号的存档、换号、加号、删号是仓根 cmd/claude-switch 的 claudeswitch 包的事（有 Claude Code 进程在跑时拒绝也是它），
// 这里在核心进程里直接调它，另外按 ~/.claude/sessions 的登记和进程身上的 ZETA_HOST 列出开着的 Claude Code 归哪个 Zeta 包，
// 好说清是谁挡着。读到的状态里没有令牌；这里也不读凭据文件。
//
// 额度都是 Claude Code 给的（get_usage 的应答、对话里的 rate_limit_event），由对话核心交来，存在 QuotaStore；这里不碰令牌、
// 不自己调接口。
package accounts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/cmd/claude-switch/claudeswitch"
	"github.com/dzshzx/Zeta/helper/locales"
)

// Account 是记下的一个账号：身份和套餐，没有令牌。
type Account struct {
	// Name 是账号名（claude、claude-b…）；在用的登录还没记过、认不出是哪个号时为空。
	Name         string `json:"name"`
	Email        string `json:"email,omitempty"`
	Organization string `json:"organization,omitempty"`
	DisplayName  string `json:"displayName,omitempty"`
	// Subscription 是订阅类型（pro、max、team…）；Max 与 Ultra 都是 max，分不开。
	Subscription string `json:"subscription,omitempty"`
	// Plan 是套餐的展示名（Pro、Max、Ultra…），Claude Code 照服务器的账号资料写的；存档里没有时为空，界面回落到 Subscription。
	Plan string `json:"plan,omitempty"`
	// RefreshExpiresAt 是续期凭证的到期时刻（Unix 毫秒），过了只能重新登录；不知道时为 0。
	RefreshExpiresAt int64 `json:"refreshExpiresAt,omitempty"`
	// LoginEnded 是 Claude Code 已经结束了这个号的登录（凭据里的续期令牌是空字符串，见 claudeswitch.Account），只能重新登录。
	LoginEnded bool `json:"loginEnded,omitempty"`
	Current    bool `json:"current"`
	Parked     bool `json:"parked"`
}

func accountFrom(a claudeswitch.Account) Account {
	return Account{Name: a.Name, Email: a.Email, Organization: a.Organization, DisplayName: a.DisplayName,
		Subscription: a.Subscription, Plan: a.Plan, RefreshExpiresAt: a.RefreshExpiresAt, LoginEnded: a.LoginEnded, Current: a.Current, Parked: a.Parked}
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

// Proc 是一个还活着的 Claude Code 进程（~/.claude/sessions 里登记的）。Owner 是托管它的 Zeta 包（zeta、zeta-dev…），别处起的为空。
type Proc struct {
	PID    int    `json:"pid"`
	Owner  string `json:"owner"`
	Status string `json:"status"`
	Kind   string `json:"kind"`
}

// Busy 报告它在忙（不是闲着）。
func (p Proc) Busy() bool { return p.Status != "" && p.Status != "idle" }

// State 是一台主机上的账号，也是 accounts.list 的结果。
type State struct {
	// Current 是在用的登录，未登录时为 nil；认不出是哪个号时 Name 为空。
	Current *Account `json:"current"`
	// Accounts 是界面列的账号：在用的在前，再是存着的其他账号，按名字排。
	Accounts []Account `json:"accounts"`
	// Procs 是开着的 Claude Code 进程。
	Procs []Proc `json:"procs"`
	// Blocker 说明别的 Claude Code 挡着换号（见 Blocker），没有时为空。
	Blocker string `json:"blocker,omitempty"`
	// Relays 是中转（非账号目标，见 relays.go），按名字排。切换记录指着其中一个时 Current 为 nil、那一项的 Current 为真。
	Relays []Relay `json:"relays"`
	// taken 是新账号、新中转不能用的名字：列出的账号、非账号目标和切换记录里的名字。
	taken map[string]bool
	// targets、record 是非账号目标名和切换记录，List 按它们读出 Relays。
	targets []string
	record  string
}

// Host 是一台主机上的账号。方法都阻塞（换号前等进程退出），可以并发调用：改登录状态的几个一个一个来。
type Host struct {
	// Home 是家目录。
	Home string
	// Lang 是发请求的客户端的语言：只回给它的字（State.Blocker）用它写；空是源语言。
	Lang string
	// Package 是调用方所属的 Zeta 包（ZETA_NAME）：它自己的对话由它先收掉，不算阻碍。
	Package string
	// Gate 是这个核心改登录状态的闸门（见 Gate）：核心退出前关上它，等手上的做完。
	Gate *Gate
	// Wait 是换号前等开着的 Claude Code 退出最多多久（调用方刚叫停的自己的对话要几秒）；0 是 8 秒。
	Wait time.Duration
	// EndIdle 在换号、存档前结束本包闲着的托管进程（它们平常留给看门狗按闲置超时收，开着时换不了号）；可以是 nil。
	EndIdle func()

	// writeJSON 交给 claudeswitch.Switcher.WriteJSON；测试用它停在换号中途。
	writeJSON func(path string, data any, mode os.FileMode) error
}

func (h *Host) switcher() *claudeswitch.Switcher {
	s := claudeswitch.New(h.Home)
	s.WriteJSON = h.writeJSON
	return s
}

// changing 让改登录状态的操作一个一个来（同一个进程里几个请求并发时）。
var changing sync.Mutex

// begin 开始一个改登录状态的操作：过 Gate，再拿 changing。返回的 ctx 在 Gate 关上时取消，done 在做完时调。
func (h *Host) begin(ctx context.Context) (context.Context, func(), error) {
	ctx, leave, err := h.Gate.Enter(ctx)
	if err != nil {
		return nil, nil, err
	}
	changing.Lock()
	return ctx, func() {
		changing.Unlock()
		leave()
	}, nil
}

// BusyError 是还有 Claude Code 进程开着，没有换。
type BusyError struct {
	// Blocker 是能认出的挡着的进程（Blocker），认不出时 Key 为空；Message 是账号逻辑的原话（列着它看到的进程）。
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

// Unwrap 是核心自己说的那句（core.Client.Reply 按客户端的语言出字），说的是账号逻辑的原话时为 nil。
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

// err 把账号逻辑的出错换成这里的：被进程挡着是 *BusyError，号不在了是 ErrMissing，别的原样。
func (h *Host) err(err error) error {
	var busy *claudeswitch.BusyError
	switch {
	case errors.As(err, &busy):
		procs := h.procs()
		return &BusyError{Blocker: Blocker(procs, h.Package), Message: busy.Error(), Own: len(procs) > 0}
	case errors.Is(err, claudeswitch.ErrNotFound):
		return ErrMissing
	}
	return err
}

// stateFrom 把账号逻辑读到的状态换成 accounts.list 的样子。
func stateFrom(st claudeswitch.Status) State {
	state := State{Accounts: []Account{}, Procs: []Proc{}, Relays: []Relay{}, taken: map[string]bool{}, record: st.Current}
	if st.Live != nil {
		live := accountFrom(*st.Live)
		state.Current = &live
	}
	var saved []Account
	for _, a := range st.Accounts {
		state.taken[a.Name] = true
		// 切换记录里刚 add、还没登录的号既不在用也没有存档，不列；在用的单独放在最前
		if a.Name != "" && (a.Parked || a.Current) && (st.Live == nil || a.Name != st.Live.Name) {
			saved = append(saved, accountFrom(a))
		}
	}
	for _, t := range st.Targets {
		state.taken[t.Name] = true
		state.targets = append(state.targets, t.Name)
	}
	state.taken[st.Current] = true
	delete(state.taken, "")
	slices.SortStableFunc(saved, func(a, b Account) int {
		return strings.Compare(strings.ToLower(a.Title()), strings.ToLower(b.Title()))
	})
	if state.Current != nil {
		state.Accounts = append(state.Accounts, *state.Current)
	}
	state.Accounts = append(state.Accounts, saved...)
	return state
}

// List 读这台主机上的账号和开着的 Claude Code 进程。
func (h *Host) List(context.Context) (State, error) {
	procs := h.procs()
	status, err := h.switcher().Status()
	if err != nil {
		return State{}, err
	}
	st := stateFrom(status)
	st.Relays = relays(h.Home, st.targets, st.record)
	if procs != nil {
		st.Procs = procs
	}
	if b := Blocker(procs, h.Package); b.Key != "" {
		st.Blocker = b.In(h.Lang)
	}
	return st, nil
}

// LoginEnded 报告 Claude Code 已经结束了这台主机在用的登录（Account.LoginEnded），未登录时为假：这时没有订阅额度可问，
// 核心不问、不存。先读凭据文件，续期令牌被清空了才读 ~/.claude.json，快。
func LoginEnded(home string) (bool, error) { return claudeswitch.New(home).LoginEnded() }

// Switch 换成存着的账号或中转（非账号目标） name。没换成时是 *BusyError、ErrMissing 或账号逻辑的出错。
func (h *Host) Switch(ctx context.Context, name string) error {
	if name == "" {
		return ErrMissing
	}
	ctx, done, err := h.begin(ctx)
	if err != nil {
		return err
	}
	defer done()
	return h.change(ctx, switchTo(name))
}

func switchTo(name string) func(*claudeswitch.Switcher) error {
	return func(s *claudeswitch.Switcher) error {
		_, err := s.Switch(name)
		return err
	}
}

func add(name string) func(*claudeswitch.Switcher) error {
	return func(s *claudeswitch.Switcher) error {
		_, err := s.Add(name)
		return err
	}
}

// Save 给还没记过（认不出是哪个号）的在用登录挑个空闲的名字记下（Add，不改登录）。在用的是记过的号、切换记录却指着别的
// 账号名时（登录时登回了记过的号，比如重新登录失效的号：PrepareLogin 给新号起的名字还留在切换记录里），把切换记录改回
// 这个号的名字（Switch 到在用的号，不搬令牌，顺带删掉它登录前存下的旧存档），用量和进程才记在它名下。返回在用的账号名；
// 没登录时为空。
func (h *Host) Save(ctx context.Context) (string, error) {
	ctx, done, err := h.begin(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	st, err := h.List(ctx)
	if err != nil || st.Current == nil {
		return "", err
	}
	if name := st.Current.Name; name != "" {
		if st.record == name || slices.Contains(st.targets, st.record) {
			return name, nil
		}
		return name, h.change(ctx, switchTo(name))
	}
	name := FreeName(withNames(st.taken, builtin))
	return name, h.change(ctx, add(name))
}

// PrepareLogin 为登录另一个号做准备：挑个空闲的名字，把在用的号存档并退出登录，登录后的新号由账号逻辑下次读状态、换号时
// 记成这个名字（固定的 claude 用 Switch，别的用 Add）。在用的登录还没记过时先 Add 一个名字把它记下，不丢它的令牌。
// 返回新号的名字；没登录时什么都不做，返回空。
func (h *Host) PrepareLogin(ctx context.Context) (string, error) {
	ctx, done, err := h.begin(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	st, err := h.List(ctx)
	if err != nil || st.Current == nil {
		return "", err
	}
	taken := withNames(st.taken)
	if st.Current.Name == "" {
		name := FreeName(withNames(taken, builtin))
		if err := h.change(ctx, add(name)); err != nil {
			return "", err
		}
		taken[name] = true
	}
	name := FreeName(taken)
	if name == builtin {
		return name, h.change(ctx, switchTo(name))
	}
	return name, h.change(ctx, add(name))
}

// Remove 删掉一个不在用的号的存档与记录（只删这台主机上的这一份，不注销那个账号）。
func (h *Host) Remove(ctx context.Context, name string) error {
	_, done, err := h.begin(ctx)
	if err != nil {
		return err
	}
	defer done()
	return h.err(h.switcher().Remove(name))
}

// change 做一个改登录状态的操作 op：开着的 Claude Code 都是调用方自己的（它刚叫停、几秒内会退出）时先等它们退出
// （最多 Wait）；有别人的就不等，那些不会自己退。不管等没等到都交给账号逻辑，它自己会拒绝。
//
// 等的是进程真退出，不只是登记没了：Claude Code 收到 end_session 先删 ~/.claude/sessions 里的登记，进程还要再活约半秒
// （2.1.330 实测：约 25 毫秒删登记，约 540 毫秒才退出），账号逻辑按 /proc 认进程，那时交给它会被拒。所以叫停前记下
// 本包登记着的进程，叫停后连它们一起等。
func (h *Host) change(ctx context.Context, op func(*claudeswitch.Switcher) error) error {
	// 不做、不再等的出错取 context.Cause：闸门关上时是 ErrClosing，请求到期时是 context.DeadlineExceeded
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	var mine []procID
	for _, p := range h.procs() {
		if start, ok := procStart(p.PID); ok && p.Owner == h.Package {
			mine = append(mine, procID{p.PID, start})
		}
	}
	if h.EndIdle != nil {
		h.EndIdle()
	}
	wait := h.Wait
	if wait == 0 {
		wait = 8 * time.Second
	}
	deadline := time.Now().Add(wait)
	for worthWaiting(h.procs(), mine, h.Package) && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(50 * time.Millisecond):
		}
	}
	return h.err(op(h.switcher()))
}

// procID 是一个进程：进程号和启动时刻（/proc/<pid>/stat 的第 22 项），进程号被复用时认得出不是同一个。
type procID struct {
	pid   int
	start string
}

// worthWaiting 是换号前还值得等：登记着的 Claude Code 都是 pkg 这个包的，且还有登记着的、或叫停前记下的本包进程 before
// 还活着。有别人的就不等，那些不会自己退。
func worthWaiting(procs []Proc, before []procID, pkg string) bool {
	if slices.ContainsFunc(procs, func(p Proc) bool { return p.Owner != pkg }) {
		return false
	}
	return len(procs) > 0 || slices.ContainsFunc(before, alive)
}

// alive 是进程 p 还在：同一个进程（启动时刻对得上），不是僵尸（账号逻辑读不到僵尸的可执行文件，不算它）。
func alive(p procID) bool {
	start, ok := procStart(p.pid)
	if !ok || start != p.start {
		return false
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(p.pid) + "/stat")
	if err != nil {
		return false
	}
	i := bytes.LastIndexByte(data, ')')
	return i < 0 || !strings.HasPrefix(strings.TrimSpace(string(data[i+1:])), "Z")
}

// builtin 是账号逻辑里总能用作目标的号（没有切换记录时默认配置目录里那个）：直接换过去，add 不收它。
const builtin = "claude"

// FreeName 是新号的名字：claude、claude-b……claude-z、claude-27……里第一个不在 taken 里的。
func FreeName(taken map[string]bool) string { return FreeNameWith(builtin, taken) }

// FreeNameWith 按 prefix 挑第一个不在 taken 里的账号名（prefix、prefix-b……prefix-z、prefix-27……）。
func FreeNameWith(prefix string, taken map[string]bool) string {
	for i := 0; ; i++ {
		var name string
		switch {
		case i == 0:
			name = prefix
		case i < 26:
			name = prefix + "-" + string(rune('a'+i))
		default:
			name = prefix + "-" + strconv.Itoa(i+1)
		}
		if !taken[name] {
			return name
		}
	}
}

// withNames 复制 m，再加上 extra。
func withNames(m map[string]bool, extra ...string) map[string]bool {
	out := make(map[string]bool, len(m)+len(extra))
	for k, v := range m {
		out[k] = v
	}
	for _, k := range extra {
		out[k] = true
	}
	return out
}

// Blocker 说明别的 Claude Code 进程挡着换号；没有时 Key 为空。mine 是调用方的包：它自己的对话由它先收掉，闲着的不算阻碍；
// 别的 Claude Code 进程哪怕闲着也不行：按账号统计用量的程序假定一个进程只属于一个账号，开着换号会把用量和额度读数分错账号（见 claude-switch 的 README「为什么是冷切换」）。
// 账号逻辑自己也会拒绝，这里只是为了说清是谁挡着、怎么让开。
func Blocker(procs []Proc, mine string) locales.Msg {
	return BlockerFor(procs, mine,
		func(apps []locales.Msg, count, busy, others, othersBusy int) locales.Msg {
			return locales.M("errSwitchBlockedBoth", "apps", apps, "count", count, "busy", busy, "others", others, "othersBusy", othersBusy)
		},
		func(others, othersBusy int) locales.Msg {
			return locales.M("errSwitchBlockedElsewhere", "others", others, "othersBusy", othersBusy)
		},
	)
}

// BlockerFor 按指定的本地化构造器组装换号阻碍提示（供 Claude 与 agy 共用）。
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

// busyCount 是 procs 里有几个在忙。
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

// ---------- 开着的 Claude Code 进程 ----------

// hostMark 是 host-run 给它起的 Claude Code 设的环境变量（helper/host/env.go 的 buildChildEnv），值是 <包>/<托管目录名>，样子同 zeta-helper 的 hostMark：
// 包名以 zeta 开头，托管目录名不空、不含 /、不以 . 开头。
var hostMark = regexp.MustCompile(`^ZETA_HOST=(zeta[^/]*)/[^/.][^/]*$`)

// procs 是 ~/.claude/sessions 里登记的、还活着的 Claude Code 进程；pid 被别的进程复用了（启动时刻对不上）的不算。
// 登记目录读不了时为 nil。
func (h *Host) procs() []Proc {
	files, err := filepath.Glob(filepath.Join(h.Home, ".claude", "sessions", "*.json"))
	if err != nil {
		return nil
	}
	var out []Proc
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var reg struct {
			PID       json.RawMessage `json:"pid"`
			ProcStart json.RawMessage `json:"procStart"`
			Status    string          `json:"status"`
			Kind      string          `json:"kind"`
		}
		if json.Unmarshal(data, &reg) != nil {
			continue
		}
		pid, err := strconv.Atoi(plain(reg.PID))
		if err != nil || pid <= 0 {
			continue
		}
		start, ok := procStart(pid)
		if !ok || (plain(reg.ProcStart) != "" && plain(reg.ProcStart) != start) {
			continue
		}
		out = append(out, Proc{PID: pid, Owner: owner(pid), Status: reg.Status, Kind: reg.Kind})
	}
	return out
}

// procStart 是进程的启动时刻（/proc/<pid>/stat 第 22 项，原样的文字）。
func procStart(pid int) (string, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", false
	}
	i := bytes.LastIndexByte(data, ')')
	if i < 0 {
		return "", false
	}
	fields := strings.Fields(string(data[i+1:]))
	if len(fields) < 20 {
		return "", false
	}
	return fields[19], true
}

// owner 是进程身上 ZETA_HOST 记的包；没有、读不了时为空。
func owner(pid int) string {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return ""
	}
	pkg := ""
	for item := range bytes.SplitSeq(data, []byte{0}) {
		if m := hostMark.FindSubmatch(item); m != nil {
			pkg = string(m[1])
		}
	}
	return pkg
}

// plain 是登记文件里一项的文字：字符串去掉引号，数原样；没有、是 null 时为空。
func plain(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	if t := strings.TrimSpace(string(raw)); t != "null" {
		return t
	}
	return ""
}
