// zeta-helper：Zeta 在 Linux 一侧（手机的 Debian、远程主机）用的小程序：常驻的核心（core）和连接它的 serve 管会话、对话、配置与存储页，
// 另有几个单独起的子命令。
//
// 用法 zeta-helper <命令> [参数]，输出一行一个 JSON：
//
//	session-start        Claude Code 的 SessionStart hook：终端里接着一个会话时让 Zeta 那边放手（见 handoff.go）
//	desk <id> <工作目录>   电脑那边 tmux 窗口里跑的提示与接续循环（见 desk.go）
//	file-image <路径>     读取 Linux 环境里的一个图片文件
//	ls <目录>             文件浏览：列出一个目录（第一行概要，之后一行一项）
//	read <文件> <字节数>   文件浏览：读一个文本文件的开头，最多这么多字节
//	mounts <名字…>        共享文件夹：/mnt/shared 下各项有没有挂上、当前用户能不能读写
//	phone-mcp <包名> [<标识>] 把标准输入输出接到这个包的 Zeta 手机工具（MCP），要 root，见 phonemcp.go
//	host-run [参数] -- [CLI 参数] 独立托管守护进程，负责管理单个 CLI 或进程内桥接的生命周期与 host.sock，见 helper/host
//	mcp-sock <套接字>     agy / codex 的 MCP 服务器：把标准输入输出转到桥接进程听的这个套接字
//	serve                常驻连接：一行一个 JSON 的请求和推送，除 ping 外都转给核心，见 serve.go
//	core                 常驻的核心进程：在 ~/.cache/<ZETA_NAME>/core/core.sock 上听，管对话、会话列表、配置、账号与额度（见 helper/core、corehandlers.go）；
//	                     由 serve 拉起，不用手动起。已有核心在听时直接退出（退出码 0）
//	core-takeover        换一个看得到新挂载的核心（见 takeover.go）
//
// 参数不对时把用法写到标准错误、退出码 1；命令自己出错（文件不在等）也是退出码 1。
// 用到的环境变量：HOME，ZETA_NAME（Zeta 自己的目录名，正式版 zeta、测试版 zeta-dev，默认 zeta），
// ZETA_CORE_DIR（核心的套接字、锁、日志放在哪个目录，盖过 ~/.cache/<ZETA_NAME>/core，测试用）。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/agyacct"
	"github.com/dzshzx/Zeta/helper/agybridge"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/codexacct"
	"github.com/dzshzx/Zeta/helper/codexbridge"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const usageText = "usage: session-start | desk <id> <cwd> | file-image <path>" +
	" | ls <dir> | read <file> <bytes> | mounts <name…>" +
	" | phone-mcp <package> [<client key>] | host-run [flags] -- [args] | mcp-sock <sock> | serve | core | core-takeover"

var (
	sessionIDPattern = regexp.MustCompile(`^[0-9a-fA-F-]{8,64}$`)
	mountNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,48}$`)
	errUsage         = errors.New(usageText)
)

func main() {
	agybridge.ClientVersion = buildInfo().Version
	// phone-mcp、host-run、mcp-sock 一直转发或常驻，输出不走 run 的缓冲
	if len(os.Args) > 1 && os.Args[1] == "phone-mcp" {
		os.Exit(runPhoneMCP(realPhoneBridge, os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "host-run" {
		os.Exit(runHostDaemon(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp-sock" {
		if len(os.Args) < 3 {
			os.Exit(1)
		}
		os.Exit(bridgekit.RunMCPSock(os.Args[2], os.Stdin, os.Stdout))
	}
	// serve 一直跑到客户端走了，输出边推边写
	if len(os.Args) == 2 && os.Args[1] == "serve" {
		_ = cmdServe(newEnv(), serveIdle, os.Stdin, os.Stdout)
		os.Exit(0)
	}
	if len(os.Args) == 2 && os.Args[1] == "core" {
		e := newEnv()
		os.Exit(runCore(e, coreHandler, coreIdle))
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// runHostDaemon 运行独立的托管守护进程，并在进程内直接接入 agy 与 codex 桥接。
func runHostDaemon(args []string) int {
	cfg, err := host.ParseDaemonArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ver := buildInfo().Version
	exe, _ := os.Executable()
	cfg.Bridges = map[string]host.BridgeFunc{
		sessionproto.HarnessAgy: func(ctx context.Context, bridgeArgs []string, stdin io.Reader, stdout, stderr io.Writer) int {
			opts := agybridge.RunOptions{
				Options:      bridgekit.ParseFlags(bridgeArgs),
				TierReporter: agyacct.SaveCurrentPlan,
			}
			opts.ClientVersion = ver
			opts.UsageQuery = agyacct.QueryUsageJSON
			if exe != "" {
				opts.HelperBin = exe
			}
			return agybridge.RunWithOptions(ctx, opts, stdin, stdout, stderr)
		},
		sessionproto.HarnessCodex: func(ctx context.Context, bridgeArgs []string, stdin io.Reader, stdout, stderr io.Writer) int {
			opts := codexbridge.RunOptions{
				Options: bridgekit.ParseFlags(bridgeArgs),
			}
			opts.ClientVersion = ver
			opts.UsageQuery = codexacct.QueryUsageJSON
			if exe != "" {
				opts.HelperBin = exe
			}
			return codexbridge.RunWithOptions(ctx, opts, stdin, stdout, stderr)
		},
	}
	return host.RunDaemon(cfg)
}

// coreIdle：核心没有连接、处理器也闲着这么久就退出。
const coreIdle = 60 * time.Second

// runCore 跑核心进程，直到闲满 idle 或收到 SIGTERM，返回退出码。标准错误是拉起它的 serve 给的日志文件。
// newHandler 在拿到锁、开始听以后才调：已有核心在跑时这个进程什么也不碰就退出。
func runCore(e *env, newHandler func(*env) core.Handler, idle time.Duration) int {
	log.SetPrefix(fmt.Sprintf("core[%d] ", os.Getpid()))
	p, err := core.Locate(e.home, e.name)
	if err != nil {
		log.Print(err)
		return 1
	}
	info := buildInfo()
	s, err := core.Listen(p, info)
	if errors.Is(err, core.ErrRunning) {
		return 0
	}
	if err != nil {
		log.Print(err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	log.Printf("listening on %s (build %d, version %s)", p.Socket, info.Build, info.Version)
	if err := s.Serve(ctx, newHandler(e), idle); err != nil {
		log.Print(err)
		return 1
	}
	log.Print("exiting")
	return 0
}

// run 跑一个命令，返回退出码。输出先进缓冲，退出前写出。
func run(args []string, stdout, stderr io.Writer) int {
	e := newEnv()
	o := newEmitter(stdout)
	err := runCommand(e, o, args)
	o.flush()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// noArgCommands 是不带参数的子命令，先于 dispatch 查（hosts_hosttest.go 在测试构建里往这里加）。
var noArgCommands = map[string]func(*env, *emitter) error{
	"core-takeover": cmdCoreTakeover,
}

func runCommand(e *env, o *emitter, args []string) error {
	if len(args) == 1 {
		if cmd, ok := noArgCommands[args[0]]; ok {
			return cmd(e, o)
		}
	}
	return dispatch(e, o, args)
}

func dispatch(e *env, o *emitter, args []string) error {
	if len(args) == 0 {
		return errUsage
	}
	rest := args[1:]
	switch args[0] {
	case "session-start":
		if len(rest) == 0 {
			return cmdSessionStart(e, o, os.Stdin)
		}
	case "desk":
		if len(rest) == 2 && isSessionID(rest[0]) {
			return cmdDesk(e, os.Stdout, rest[0], rest[1])
		}
	case "file-image":
		if len(rest) == 1 {
			return cmdFileImage(e, o, rest[0])
		}
	case "ls":
		if len(rest) == 1 && len(rest[0]) > 0 && rest[0][0] == '/' {
			cmdLs(o, rest[0])
			return nil
		}
	case "read":
		if len(rest) == 2 && len(rest[0]) > 0 && rest[0][0] == '/' && isDigits(rest[1]) {
			cmdRead(o, rest[0], parseCount(rest[1]))
			return nil
		}
	case "mounts":
		var names []string
		for _, n := range rest {
			if mountNamePattern.MatchString(n) && n != "." && n != ".." {
				names = append(names, n)
			}
		}
		cmdMounts(o, names)
		return nil
	}
	return errUsage
}

func isSessionID(s string) bool { return sessionIDPattern.MatchString(s) }

func allOf(items []string, ok func(string) bool) bool {
	for _, s := range items {
		if !ok(s) {
			return false
		}
	}
	return true
}

// isDigits：非空、全是 ASCII 数字。
func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// parseCount 把一串数字转成整数；大到装不下时取 int64 的上限（这样的位置、字节数都只会被当成“超出范围”）。
func parseCount(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return math.MaxInt64
	}
	return n
}
