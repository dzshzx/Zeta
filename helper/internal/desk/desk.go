package desk

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

const (
	Session     = "zeta"
	Stale       = 7 * 24 * time.Hour
	FirstRecord = 10 * time.Minute
	ReleaseWait = 30 * time.Minute
	// 这两段和 ResumeCodex 都在用户交互 shell 里跑，命令名写成裸字面量，用户 rc 里给 claude/agy/codex 配的 alias 才会生效
	// （带引号的 ${ZETA_*_BIN:-x} 展开不再匹配 alias）。
	resumeScript = harnessdef.ShellPath + `if [ -n "$2" ] && [ -z "${ANTHROPIC_BASE_URL:-}" ]; then claude --resume "$1" --settings "$2"; else claude --resume "$1"; fi`
	agyScript    = harnessdef.ShellPath + `if [ -n "$2" ] && [ -z "${GEMINI_API_KEY:-}" ]; then
  export GEMINI_API_KEY="$2"
  [ -n "$3" ] && export GOOGLE_GEMINI_BASE_URL="$3"
fi
agy --conversation "$1"`
)

// Tick 是窗口闲着时多久看一次会话还在不在、旧没旧、标题变没变（测试可改短）。
var Tick = 30 * time.Second

// TmuxPresent：这台机器上有 tmux；测试里可替换。
var TmuxPresent = func() bool {
	_, err := exec.LookPath("tmux")
	return err == nil
}

// TmuxRun 跑一条 tmux 命令，给出标准输出（去掉末尾换行）；测试里可替换。
var TmuxRun = func(args ...string) (string, error) {
	out, err := exec.Command("tmux", args...).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
	}
	return strings.TrimRight(string(out), "\n"), err
}

// Windows 是 tmux 里记着 @zeta_session 的窗口：会话 id → 窗口 id。
func Windows() map[string]string {
	out, err := TmuxRun("list-windows", "-a", "-F", "#{window_id} #{@zeta_session}")
	windows := map[string]string{}
	if err != nil {
		return windows
	}
	for _, line := range strings.Split(out, "\n") {
		if window, session, ok := strings.Cut(line, " "); ok && session != "" {
			windows[session] = window
		}
	}
	return windows
}

// Title 是窗口名：标题压成一行，最多 24 个字；没有标题时用会话 id 的前 8 位。
func Title(title, id string) string {
	if t := fsutil.RunePrefix(fsutil.Squash(title), 24); t != "" {
		return t
	}
	return id[:8]
}

// ShellQuote 给 sh 用的单引号写法。
func ShellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Open 给会话 id 在 tmux 会话 zeta 里开窗口，已经有就不动；给出窗口 id，没有 tmux 时是 nil。
func Open(home, pkgName, id, cwd string) (*string, error) {
	if !TmuxPresent() {
		return nil, nil
	}
	if window, ok := Windows()[id]; ok {
		return &window, nil
	}
	command := ShellQuote(home+"/.cache/"+pkgName+"/bin/zeta-helper") + " desk " + ShellQuote(id) + " " + ShellQuote(cwd)
	args := []string{"new-session", "-d", "-s", Session}
	if _, err := TmuxRun("has-session", "-t", "="+Session); err == nil {
		args = []string{"new-window", "-d", "-t", "=" + Session + ":"}
	}
	args = append(args, "-P", "-F", "#{window_id}", "-n", Title("", id), "-c", cwd, command)
	window, err := TmuxRun(args...)
	if err != nil {
		return nil, fmt.Errorf("tmux 开不了窗口：%w", err)
	}
	_, _ = TmuxRun("set-option", "-w", "-t", window, "@zeta_session", id)
	_, _ = TmuxRun("set-option", "-w", "-t", window, "automatic-rename", "off")
	return &window, nil
}

// Close 关掉这些会话在 tmux 会话 zeta 里的窗口，给出关了几个；没有 tmux、没有窗口时是 0。
func Close(ids []string) int {
	windows := Windows()
	closed := 0
	for _, id := range ids {
		if window, ok := windows[id]; ok {
			if _, err := TmuxRun("kill-window", "-t", window); err == nil {
				closed++
			}
		}
	}
	return closed
}

// RunHooks 提供 desk 交互循环所需的会话检查、标题跟读、释放与恢复回调。
type RunHooks struct {
	SessionFilesNamed func(id string) []string
	ReadTitle         func(file string) string
	ResumeCommand     func(id, file string) string
	Resume            func(w io.Writer, id, file, cwd string)
	Release           func(id string, wait time.Duration) (released int, busy bool)
}

// Gone 判断会话是否已删或过久未动。
func Gone(files []string, seen *bool, opened time.Time) (file string, gone bool) {
	if len(files) == 0 {
		return "", *seen || time.Since(opened) > FirstRecord
	}
	*seen = true
	fi, err := os.Stat(files[0])
	return files[0], err == nil && time.Since(fi.ModTime()) > Stale
}

func waitEnter(limit time.Duration) (entered, eof bool) {
	var fds syscall.FdSet
	fds.Bits[0] = 1
	tv := syscall.NsecToTimeval(limit.Nanoseconds())
	n, err := syscall.Select(1, &fds, nil, nil, &tv)
	if err != nil || n == 0 {
		return false, false
	}
	buf := make([]byte, 4096)
	k, err := os.Stdin.Read(buf)
	return k > 0, k == 0 || err == io.EOF
}

// Run 是 desk 窗口里的主循环，窗口关了、会话没了或旧了才返回。
func Run(w io.Writer, id, cwd string, hooks RunHooks) error {
	interrupts := make(chan os.Signal, 1)
	seen, opened := false, time.Now()
	shown, prompt := "", true
	for {
		file, gone := Gone(hooks.SessionFilesNamed(id), &seen, opened)
		if gone {
			fmt.Fprintln(w, "这个会话已经删除或很久没用，窗口关掉。")
			return nil
		}
		if title := hooks.ReadTitle(file); title != shown || prompt {
			if title != shown {
				RenameOwnWindow(Title(title, id))
			}
			shown, prompt = title, false
			fmt.Fprintf(w, "\n%s\n按回车在终端里接管会话（%s）；Ctrl+C 关掉这个窗口。\n", Header(title, id), hooks.ResumeCommand(id, file))
		}
		entered, eof := waitEnter(Tick)
		if eof {
			return nil
		}
		if !entered || !release(w, id, hooks.Release) {
			continue
		}
		signal.Notify(interrupts, syscall.SIGINT)
		hooks.Resume(w, id, file, cwd)
		signal.Stop(interrupts)
		prompt = true
	}
}

func RenameOwnWindow(name string) {
	if pane := os.Getenv("TMUX_PANE"); pane != "" {
		_, _ = TmuxRun("rename-window", "-t", pane, name)
	}
}

func Header(title, id string) string {
	if title != "" {
		return "「" + title + "」"
	}
	return "会话 " + id[:8]
}

func release(w io.Writer, id string, fn func(string, time.Duration) (int, bool)) bool {
	if _, busy := fn(id, 0); !busy {
		return true
	}
	fmt.Fprintln(w, "Zeta 一侧的本轮回答尚未结束，结束后自动接管……")
	if _, busy := fn(id, ReleaseWait); busy {
		fmt.Fprintln(w, "等待超时，Zeta 一侧仍在回答。请稍后再按回车。")
		return false
	}
	return true
}

// ResumeArgs 是 ResumeClaude 交给 shell 的参数。
func ResumeArgs(id, settings string) []string {
	return []string{"-ic", resumeScript, "zeta-desk", id, settings}
}

// ResumeClaude 经用户交互 shell 恢复 Claude Code 会话。
func ResumeClaude(w io.Writer, id, cwd, settings string) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	cmd := exec.Command(shell, ResumeArgs(id, settings)...)
	cmd.Dir = cwd
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if _, exited := err.(*exec.ExitError); !exited {
			fmt.Fprintf(w, "起不了 claude：%v\n", err)
		}
	}
}

// ResumeAgy 经用户交互 shell 恢复 Antigravity 会话。
func ResumeAgy(w io.Writer, home, id, cwd string) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	relayEnv := agy.ActiveRelayEnv(home)
	cmd := exec.Command(shell, "-ic", agyScript, "zeta-desk", id, relayEnv["GEMINI_API_KEY"], relayEnv["GOOGLE_GEMINI_BASE_URL"])
	cmd.Dir = cwd
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if _, exited := err.(*exec.ExitError); !exited {
			fmt.Fprintf(w, "起不了 agy：%v\n", err)
		}
	}
}

// ResumeCodex 经用户交互 shell 恢复 Codex 会话。
func ResumeCodex(w io.Writer, id, cwd string) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	cmd := exec.Command(shell, "-ic", harnessdef.ShellPath+`codex resume "$1"`, "zeta-desk", id)
	cmd.Dir = cwd
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if _, exited := err.(*exec.ExitError); !exited {
			fmt.Fprintf(w, "起不了 codex：%v\n", err)
		}
	}
}
