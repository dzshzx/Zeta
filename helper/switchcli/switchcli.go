// Package switchcli 实现 `zeta-helper switch [...]` 统一多工具账号与中转冷切换命令行入口，
// 复用 helper/internal/acctrpc.Host 驱动 claude / codex / agy 同一套状态机、锁机制与状态目录。
package switchcli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/claudeswitch/account"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
	"github.com/dzshzx/Zeta/helper/locales"
)

const (
	// cliPackage 使用不会命中任何终端进程（""）或 Zeta 托管包（zeta / zeta-dev）的标识，
	// 使终端冷切换遇任何活跃会话进程时立即拒绝而非空等。
	cliPackage = "zeta-switch-cli"

	usageText = `用法:
  zeta-helper switch [--json]                                列出全部工具的账号与中转
  zeta-helper switch <工具> [list] [--json]                  列出指定工具（claude|codex|agy）的账号与中转
  zeta-helper switch <工具> [use] <名字> [--json]            切换到已保存账号或中转
  zeta-helper switch <工具> save [--json]                    归档当前未命名登录
  zeta-helper switch <工具> add [--json]                     归档当前登录并准备登录新账号
  zeta-helper switch <工具> remove <名字> [--json]           删除未在用的已保存账号
  zeta-helper switch <工具> logout [--json]                  退出当前登录或中转
  zeta-helper switch <工具> relay add <名字> --key <密钥> [--url <地址>] [--model <模型>] [--json]
  zeta-helper switch <工具> relay set <名字> [--url <地址>] [--key <密钥>] [--model <模型>] [--json]
  zeta-helper switch <工具> relay remove <名字> [--json]
  zeta-helper switch claude settings                         打印 Claude 中转启动参数用的 --settings 路径`
)

// Tools 是统一账号切换支持的全部工具列表。
var Tools = []string{acctlog.ToolClaude, acctlog.ToolCodex, acctlog.ToolAgy}

// AllStatus 是不指定工具时 `switch --json` 的输出结构。
type AllStatus struct {
	Claude accounts.State `json:"claude"`
	Codex  accounts.State `json:"codex"`
	Agy    accounts.State `json:"agy"`
}

// ActionResult 是切号、归档、增删号、退出与中转写操作在 `--json` 模式下的输出结构。
type ActionResult struct {
	Tool      string          `json:"tool"`
	Action    string          `json:"action"`
	Name      string          `json:"name,omitempty"`
	Target    string          `json:"target,omitempty"`
	Relay     bool            `json:"relay,omitempty"`
	AccountID string          `json:"accountId,omitempty"`
	State     *accounts.State `json:"state,omitempty"`
}

// Runner 持有单次 `zeta-helper switch` 执行的家目录、语言与宿主构造器。
type Runner struct {
	Home    string
	Lang    string
	Package string
	Wait    time.Duration
	Now     func() time.Time
	HostFor func(tool string) acctrpc.Host
}

// New 返回以 home 为家目录的默认命令行切换器。
func New(home string) *Runner {
	return &Runner{
		Home:    home,
		Lang:    "zh-Hans",
		Package: cliPackage,
		Wait:    time.Millisecond,
		Now:     time.Now,
	}
}

// Run 使用当前用户的 HOME 执行 `zeta-helper switch [...]`。
func Run(args []string, stdout, stderr io.Writer) int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(stderr, "zeta-helper switch: 取不到 HOME：%v\n", err)
		return 2
	}
	return RunAt(home, args, stdout, stderr)
}

// RunAt 在指定家目录 home 下执行 `zeta-helper switch [...]`。
func RunAt(home string, args []string, stdout, stderr io.Writer) int {
	return New(home).Run(context.Background(), args, stdout, stderr)
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Runner) host(tool string) acctrpc.Host {
	if r.HostFor != nil {
		return r.HostFor(tool)
	}
	lang := cmp.Or(r.Lang, "zh-Hans")
	pkg := cmp.Or(r.Package, cliPackage)
	wait := cmp.Or(r.Wait, time.Millisecond)
	gate := accounts.NewGate()
	switch tool {
	case acctlog.ToolCodex:
		h := codex.NewHost(r.Home, lang, pkg, gate, nil, nil)
		h.Wait = wait
		return h
	case acctlog.ToolAgy:
		h := agy.NewHost(r.Home, lang, pkg, gate, nil, nil)
		h.Wait = wait
		return h
	default:
		return claudeCLIHost{
			Host: &accounts.Host{
				Home:    r.Home,
				Lang:    lang,
				Package: pkg,
				Gate:    gate,
				Wait:    wait,
			},
		}
	}
}

type claudeCLIHost struct {
	*accounts.Host
}

func (claudeCLIHost) LoginStart(context.Context) (any, error) {
	return nil, errors.New("终端子命令不支持交互式登录流，请使用 add 后在 claude 中运行 /login")
}
func (claudeCLIHost) LoginSubmit(context.Context, string) (any, error) {
	return nil, errors.New("终端子命令不支持交互式登录流")
}
func (claudeCLIHost) LoginCancel()      {}
func (claudeCLIHost) LoginActive() bool { return false }
func (h claudeCLIHost) Logout(ctx context.Context) error {
	return acctrpc.LogoutClaude(ctx, h.Home)
}

// Run 解析参数并执行对应工具的账号与中转操作，返回进程退出码（0 成功，1 业务失败/被进程阻断，2 用法错误）。
func (r *Runner) Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Fprintln(stdout, usageText)
		return 0
	}
	asJSON, rest := extractJSONFlag(args)
	if len(rest) == 0 {
		return r.runListAll(ctx, asJSON, stdout, stderr)
	}
	tool, ok := parseTool(rest[0])
	if !ok {
		fmt.Fprintln(stderr, usageText)
		return 2
	}
	sub := rest[1:]
	if len(sub) == 0 || (len(sub) == 1 && sub[0] == "list") {
		return r.runList(ctx, tool, asJSON, stdout, stderr)
	}
	switch sub[0] {
	case "save":
		if len(sub) != 1 {
			fmt.Fprintln(stderr, usageText)
			return 2
		}
		return r.runSave(ctx, tool, asJSON, stdout, stderr)
	case "add":
		if len(sub) != 1 {
			fmt.Fprintln(stderr, usageText)
			return 2
		}
		return r.runAdd(ctx, tool, asJSON, stdout, stderr)
	case "remove":
		if len(sub) != 2 || strings.HasPrefix(sub[1], "-") {
			fmt.Fprintln(stderr, usageText)
			return 2
		}
		return r.runRemove(ctx, tool, sub[1], asJSON, stdout, stderr)
	case "logout":
		if len(sub) != 1 {
			fmt.Fprintln(stderr, usageText)
			return 2
		}
		return r.runLogout(ctx, tool, asJSON, stdout, stderr)
	case "use":
		if len(sub) != 2 || strings.HasPrefix(sub[1], "-") {
			fmt.Fprintln(stderr, usageText)
			return 2
		}
		return r.runSwitch(ctx, tool, sub[1], asJSON, stdout, stderr)
	case "relay":
		return r.runRelay(ctx, tool, sub[1:], asJSON, stdout, stderr)
	case "settings":
		if tool != acctlog.ToolClaude || len(sub) != 1 || asJSON {
			fmt.Fprintln(stderr, usageText)
			return 2
		}
		if s := account.Environ().Settings(r.Home); s != "" {
			fmt.Fprintln(stdout, s)
		}
		return 0
	default:
		if len(sub) == 1 && !strings.HasPrefix(sub[0], "-") {
			return r.runSwitch(ctx, tool, sub[0], asJSON, stdout, stderr)
		}
		fmt.Fprintln(stderr, usageText)
		return 2
	}
}

func parseTool(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case acctlog.ToolClaude:
		return acctlog.ToolClaude, true
	case acctlog.ToolCodex:
		return acctlog.ToolCodex, true
	case acctlog.ToolAgy:
		return acctlog.ToolAgy, true
	default:
		return "", false
	}
}

// extractJSONFlag 抽取任意位置的 --json 开关，同时跳过带值参数（--url/--key/--model）后面的值。
func extractJSONFlag(args []string) (asJSON bool, rest []string) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--json" {
			asJSON = true
			continue
		}
		rest = append(rest, a)
		if (a == "--url" || a == "--key" || a == "--model") && i+1 < len(args) {
			i++
			rest = append(rest, args[i])
		}
	}
	return asJSON, rest
}

func (r *Runner) runListAll(ctx context.Context, asJSON bool, stdout, stderr io.Writer) int {
	claudeSt, err := r.host(acctlog.ToolClaude).List(ctx)
	if err != nil {
		return r.fail(stderr, err)
	}
	codexSt, err := r.host(acctlog.ToolCodex).List(ctx)
	if err != nil {
		return r.fail(stderr, err)
	}
	agySt, err := r.host(acctlog.ToolAgy).List(ctx)
	if err != nil {
		return r.fail(stderr, err)
	}
	if asJSON {
		return r.writeJSON(stdout, stderr, AllStatus{Claude: claudeSt, Codex: codexSt, Agy: agySt})
	}
	for i, item := range []struct {
		tool string
		st   accounts.State
	}{
		{acctlog.ToolClaude, claudeSt},
		{acctlog.ToolCodex, codexSt},
		{acctlog.ToolAgy, agySt},
	} {
		if i > 0 {
			fmt.Fprintln(stdout)
		}
		fmt.Fprintf(stdout, "[%s]\n", item.tool)
		printState(stdout, item.st)
	}
	return 0
}

func (r *Runner) runList(ctx context.Context, tool string, asJSON bool, stdout, stderr io.Writer) int {
	st, err := r.host(tool).List(ctx)
	if err != nil {
		return r.fail(stderr, err)
	}
	if asJSON {
		return r.writeJSON(stdout, stderr, st)
	}
	printState(stdout, st)
	return 0
}

func (r *Runner) runSwitch(ctx context.Context, tool, target string, asJSON bool, stdout, stderr io.Writer) int {
	before, _, _ := acctrpc.CurrentAccount(r.Home, tool)
	h := r.host(tool)
	if err := h.Switch(ctx, target); err != nil {
		return r.fail(stderr, err)
	}
	if err := acctrpc.RecordSwitch(r.Home, tool, target, before, "switch", r.now()); err != nil {
		fmt.Fprintf(stderr, "zeta-helper switch: 记录账号切换日志失败：%v\n", err)
	}
	name, accountID, isRelay := acctrpc.CurrentAccount(r.Home, tool)
	st, err := h.List(ctx)
	if err != nil {
		return r.fail(stderr, err)
	}
	if asJSON {
		return r.writeJSON(stdout, stderr, ActionResult{
			Tool:      tool,
			Action:    "switch",
			Target:    cmp.Or(name, target),
			Relay:     isRelay,
			AccountID: accountID,
			State:     &st,
		})
	}
	if isRelay {
		fmt.Fprintf(stdout, "已切换到 %s 中转 %s\n", tool, cmp.Or(name, target))
	} else {
		fmt.Fprintf(stdout, "已切换到 %s 账号 %s\n", tool, cmp.Or(name, target))
	}
	return 0
}

func (r *Runner) runSave(ctx context.Context, tool string, asJSON bool, stdout, stderr io.Writer) int {
	before, _, _ := acctrpc.CurrentAccount(r.Home, tool)
	name, err := r.host(tool).Save(ctx)
	if err != nil {
		return r.fail(stderr, err)
	}
	if name != "" {
		if err := acctrpc.RecordSwitch(r.Home, tool, name, before, "save", r.now()); err != nil {
			fmt.Fprintf(stderr, "zeta-helper switch: 记录账号切换日志失败：%v\n", err)
		}
	}
	if asJSON {
		return r.writeJSON(stdout, stderr, ActionResult{Tool: tool, Action: "save", Name: name})
	}
	if name == "" {
		fmt.Fprintf(stdout, "%s 当前未登录，无需归档\n", tool)
	} else {
		fmt.Fprintf(stdout, "已将当前 %s 登录归档为 %s\n", tool, name)
	}
	return 0
}

func (r *Runner) runAdd(ctx context.Context, tool string, asJSON bool, stdout, stderr io.Writer) int {
	name, err := r.host(tool).PrepareLogin(ctx)
	if err != nil {
		return r.fail(stderr, err)
	}
	if asJSON {
		return r.writeJSON(stdout, stderr, ActionResult{Tool: tool, Action: "add", Name: name})
	}
	if name == "" {
		fmt.Fprintf(stdout, "%s 当前未登录，请直接登录新账号\n", tool)
		return 0
	}
	fmt.Fprintf(stdout, "已为 %s 预留新账号 %s，请完成登录（%s）\n", tool, name, loginHint(tool))
	return 0
}

func loginHint(tool string) string {
	switch tool {
	case acctlog.ToolCodex:
		return "运行 codex login 后可执行 zeta-helper switch codex save"
	case acctlog.ToolAgy:
		return "运行 agy auth login 后可执行 zeta-helper switch agy save"
	default:
		return "启动 claude 并运行 /login"
	}
}

func (r *Runner) runRemove(ctx context.Context, tool, name string, asJSON bool, stdout, stderr io.Writer) int {
	if err := r.host(tool).Remove(ctx, name); err != nil {
		return r.fail(stderr, err)
	}
	if asJSON {
		return r.writeJSON(stdout, stderr, ActionResult{Tool: tool, Action: "remove", Name: name})
	}
	fmt.Fprintf(stdout, "已删除 %s 账号 %s\n", tool, name)
	return 0
}

func (r *Runner) runLogout(ctx context.Context, tool string, asJSON bool, stdout, stderr io.Writer) int {
	if err := r.host(tool).Logout(ctx); err != nil {
		return r.fail(stderr, err)
	}
	if asJSON {
		return r.writeJSON(stdout, stderr, ActionResult{Tool: tool, Action: "logout"})
	}
	fmt.Fprintf(stdout, "已退出当前 %s 登录\n", tool)
	return 0
}

func (r *Runner) runRelay(ctx context.Context, tool string, args []string, asJSON bool, stdout, stderr io.Writer) int {
	if len(args) < 2 {
		fmt.Fprintln(stderr, usageText)
		return 2
	}
	op, name := args[0], args[1]
	if strings.HasPrefix(name, "-") {
		fmt.Fprintln(stderr, usageText)
		return 2
	}
	switch op {
	case "remove":
		if len(args) != 2 {
			fmt.Fprintln(stderr, usageText)
			return 2
		}
		if err := r.host(tool).RemoveRelay(ctx, name); err != nil {
			return r.fail(stderr, err)
		}
		if asJSON {
			return r.writeJSON(stdout, stderr, ActionResult{Tool: tool, Action: "relay_remove", Name: name})
		}
		fmt.Fprintf(stdout, "已删除 %s 中转 %s\n", tool, name)
		return 0
	case "add", "set":
		in, ok := parseRelayFlags(name, op == "add", args[2:])
		if !ok {
			fmt.Fprintln(stderr, usageText)
			return 2
		}
		if err := r.host(tool).SaveRelay(ctx, in); err != nil {
			return r.fail(stderr, err)
		}
		action := "relay_set"
		verb := "更新"
		if op == "add" {
			action = "relay_add"
			verb = "添加"
		}
		if asJSON {
			return r.writeJSON(stdout, stderr, ActionResult{Tool: tool, Action: action, Name: name})
		}
		fmt.Fprintf(stdout, "已%s %s 中转 %s\n", verb, tool, name)
		return 0
	default:
		fmt.Fprintln(stderr, usageText)
		return 2
	}
}

func parseRelayFlags(name string, create bool, args []string) (accounts.RelayInput, bool) {
	in := accounts.RelayInput{Name: name, Create: create}
	for i := 0; i < len(args); i++ {
		if i+1 >= len(args) {
			return accounts.RelayInput{}, false
		}
		switch args[i] {
		case "--url":
			in.BaseURL = args[i+1]
		case "--key":
			in.Key = args[i+1]
		case "--model":
			in.Model = args[i+1]
		default:
			return accounts.RelayInput{}, false
		}
		i++
	}
	return in, true
}

func printState(w io.Writer, st accounts.State) {
	activeRelay := ""
	for _, r := range st.Relays {
		if r.Current {
			activeRelay = r.Name
			break
		}
	}
	switch {
	case activeRelay != "":
		fmt.Fprintf(w, "当前中转：%s\n", activeRelay)
	case st.Current != nil:
		name := cmp.Or(st.Current.Name, "(未归档)")
		fmt.Fprintf(w, "当前账号：%s（%s）\n", name, accountSummary(*st.Current))
	default:
		fmt.Fprintln(w, "当前状态：未登录")
	}
	for _, a := range st.Accounts {
		if a.Current {
			continue
		}
		fmt.Fprintf(w, "已存档账号：%s（%s）\n", a.Name, accountSummary(a))
	}
	for _, r := range st.Relays {
		if r.Current {
			continue
		}
		if r.BaseURL != "" {
			fmt.Fprintf(w, "中转：%s（%s）\n", r.Name, r.BaseURL)
		} else {
			fmt.Fprintf(w, "中转：%s\n", r.Name)
		}
	}
	if st.Blocker != "" {
		fmt.Fprintf(w, "换号阻碍：%s\n", st.Blocker)
	}
}

func accountSummary(a accounts.Account) string {
	parts := []string{}
	if title := a.Title(); title != "" && title != a.Name {
		parts = append(parts, title)
	}
	// 终端里的话都是中文；套餐名的说法同各端界面（还不知道套餐时说「套餐未知」）
	if plan := coreapi.PlanText("zh-Hans", a.PlanCode, a.Plan, a.Subscription); plan != "" {
		parts = append(parts, plan)
	}
	if len(parts) == 0 {
		return "已登录"
	}
	return strings.Join(parts, " · ")
}

func (r *Runner) writeJSON(stdout, stderr io.Writer, v any) int {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "zeta-helper switch: 编码 JSON 失败：%v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "%s\n", data)
	return 0
}

func (r *Runner) fail(stderr io.Writer, err error) int {
	lang := cmp.Or(r.Lang, "zh-Hans")
	var busy *accounts.BusyError
	var said *locales.Error
	switch {
	case errors.As(err, &busy) && busy.Blocker.Key != "":
		fmt.Fprintf(stderr, "zeta-helper switch: %s\n", busy.Blocker.In(lang))
	case errors.As(err, &said):
		fmt.Fprintf(stderr, "zeta-helper switch: %s\n", said.In(lang))
	default:
		fmt.Fprintf(stderr, "zeta-helper switch: %v\n", err)
	}
	return 1
}
