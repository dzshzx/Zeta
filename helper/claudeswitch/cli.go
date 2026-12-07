package claudeswitch

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/claudeswitch/account"
)

// 命令行 claude-switch：参数交给 Switcher 的接口，结果写成给人看的文字（--json 时是 Status 的 JSON）。
//
// 退出码：0 已换好或无需换；1 有 Claude Code 进程在跑、认不出在用的账号、要删的是在用的账号，或上次换号中途出错未处理；
// 2 用法错误、没有这个账号或目标、名字已被占用、目标的设置文件不是 JSON 对象、锁被占、读不了 /proc 或读写文件出错。

const usage = "用法: claude-switch [--json | <名字> | add <账号名> | remove <账号名>| settings | version]\n" +
	"名字是账号名或非账号目标名（~/" + TargetsDir + "/<名字>.json）：小写字母、数字和连字符，字母或数字开头，至多 32 个字符"

// Run 执行 claude-switch 的参数（不含程序名），结果写到 stdout，出错写到 stderr，返回退出码。
func (s *Switcher) Run(args []string, stdout, stderr io.Writer) int {
	var err error
	switch {
	case len(args) == 0:
		err = s.printStatus(stdout)
	case len(args) == 1 && args[0] == "--json":
		err = s.printJSON(stdout)
	case len(args) == 1 && args[0] == "settings":
		return s.printSettings(stdout)
	case len(args) == 1 && (args[0] == "-h" || args[0] == "--help"):
		fmt.Fprintln(stdout, usage)
		return 0
	case len(args) == 1 && account.Valid(args[0]):
		var r Result
		if r, err = s.Switch(args[0]); err == nil {
			s.recordSwitch(r, "switch")
			report(stdout, r, false)
		}
	case len(args) == 2 && args[0] == "add" && account.Valid(args[1]):
		var r Result
		if r, err = s.Add(args[1]); err == nil {
			s.recordSwitch(r, "add")
			report(stdout, r, true)
		}
	case len(args) == 2 && args[0] == "remove" && account.Valid(args[1]):
		if err = s.Remove(args[1]); err == nil {
			printRemoved(stdout, args[1])
		}
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}
	return exitCode(stderr, err)
}

func (s *Switcher) recordSwitch(r Result, action string) {
	accountID := ""
	if r.Login != nil {
		accountID = r.Login.UUID
	}
	dataDir := s.DataDir
	if dataDir == "" {
		dataDir = acctlog.DataDir(s.Home)
	}
	_ = acctlog.AppendSwitch(dataDir, acctlog.SwitchEntry{
		Tool:      acctlog.ToolClaude,
		Account:   r.Target,
		AccountID: accountID,
		Target:    r.Settings != "",
		Before:    r.Before,
		Action:    action,
	}, time.Now())
}

// exitCode 把出错写到 stderr，返回对应的退出码。
func exitCode(stderr io.Writer, err error) int {
	var f *failure
	var busy *BusyError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &busy):
		fmt.Fprintf(stderr, "claude-switch: %s\n", busy.Error())
		return 1
	case errors.As(err, &f):
		fmt.Fprintf(stderr, "claude-switch: %s\n", f.msg)
		return f.code
	default:
		fmt.Fprintf(stderr, "claude-switch: 读写文件出错：%v\n", err)
		return 2
	}
}

func report(w io.Writer, r Result, adding bool) {
	parked := ""
	if r.Parked {
		parked = fmt.Sprintf("；%s 已存档", r.Live)
	}
	switch {
	case r.Settings != "":
		done := "已换到"
		if r.Before == r.Target && !r.Parked {
			done = "已是"
		}
		fmt.Fprintf(w, "%s %s%s：非账号目标，claude 要带 --settings %s 启动\n", done, r.Target, parked, r.Settings)
	case adding && r.Live == r.Target:
		fmt.Fprintf(w, "已把在用的登录记成 %s，%s\n", r.Target, who(r.Login))
	case r.Live == r.Target:
		fmt.Fprintf(w, "已是 %s，%s\n", r.Target, who(r.Login))
	case r.Login != nil:
		fmt.Fprintf(w, "已换到 %s，%s%s\n", r.Target, who(r.Login), parked)
	default:
		fmt.Fprintf(w, "%s 没有存好的登录，现在是未登录状态：启动 claude 后用 /login 登录 %s%s\n", r.Target, r.Target, parked)
	}
}

func printRemoved(w io.Writer, name string) {
	again := "claude-switch add " + name
	if name == account.Default {
		again = "claude-switch " + name
	}
	fmt.Fprintf(w, "已删掉 %s 的存档与记录；它在服务端仍是登录状态，以后要用就 %s 后重新 /login\n", name, again)
}

func (s *Switcher) printStatus(w io.Writer) error {
	st, err := accountsStatus(newPaths(s.Home))
	if err != nil {
		return err
	}
	settings := map[string]string{}
	for _, t := range st.Targets {
		settings[t.Name] = t.Settings
	}
	if path, ok := settings[st.Current]; ok {
		fmt.Fprintf(w, "当前目标：%s（非账号目标），claude 要带 --settings %s 启动\n", st.Current, path)
	} else {
		fmt.Fprintf(w, "当前账号：%s，%s\n", st.Current, who(st.Live))
	}
	if st.Pending != nil {
		// 现场待核对，下面的改正建议与存档列表都可能不准
		fmt.Fprintln(w, st.Pending)
		return nil
	}
	if st.Live != nil && st.Live.Name != "" && st.Live.Name != st.Current {
		fmt.Fprintf(w, "注意：实际登录的是 %s，运行 claude-switch %s 改正记录\n", st.Live.Name, st.Live.Name)
	}
	for _, a := range st.Accounts {
		if a.Parked && a.Name != st.Current {
			fmt.Fprintf(w, "已存档：%s，%s\n", a.Name, who(&a))
		}
	}
	for _, t := range st.Targets {
		if t.Name != st.Current {
			fmt.Fprintf(w, "非账号目标：%s（%s）\n", t.Name, t.Settings)
		}
	}
	return nil
}

func (s *Switcher) printJSON(w io.Writer) error {
	st, err := s.Status()
	if err != nil {
		return err
	}
	data, err := marshal(st)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", data)
	return err
}
