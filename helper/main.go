// zeta-helper：Zeta 在 Linux 一侧（手机的 Debian、远程主机）用的小程序：常驻的核心（core）和连接它的 serve 管会话、对话、配置与存储页，
// 另有几个单独起的子命令。
//
// 用法 zeta-helper <命令> [参数]，输出一行一个 JSON：
//
//	session-start        终端 CLI 的 SessionStart hook：登记会话归属并在终端接回时让 Zeta 放手
//	usage [...]          多工具用量统计、周期估算与跨机同步
//	switch [...]         统一管理 claude / codex / agy 账号与中转冷切换
//	file-asset <文档> <资源>  仅在文档目录内打开 HTML 资源，直接输出原始字节
//	file-image <路径>     读取 Linux 环境里的一个图片文件
//	ls <目录>             文件浏览：列出一个目录（第一行概要，之后一行一项）
//	read <文件> <字节数>   文件浏览：读一个文本文件的开头，最多这么多字节
//	mounts <名字…>        共享文件夹：/mnt/shared 下各项有没有挂上、当前用户能不能读写
//	phone-mcp <包名> [<标识>] 把标准输入输出接到这个包的 Zeta 手机工具（MCP），要 root
//	host-run [参数] -- [CLI 参数] 独立托管守护进程，负责管理单个 CLI 或进程内桥接的生命周期与 host.sock，见 helper/host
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
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/agybridge"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/codexbridge"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/files"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/peerhub"
	"github.com/dzshzx/Zeta/helper/internal/peeruse"
	"github.com/dzshzx/Zeta/helper/internal/phonehub"
	"github.com/dzshzx/Zeta/helper/internal/phonemcp"
	"github.com/dzshzx/Zeta/helper/internal/phoneuse"
	"github.com/dzshzx/Zeta/helper/internal/ready"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/switchcli"
	"github.com/dzshzx/Zeta/helper/usagestats"
)

const usageText = "usage: session-start | file-image <path> | file-asset <document> <asset>" +
	" | ls <dir> | read <file> <bytes> | mounts <name…>" +
	" | usage [...] | switch [...]" +
	" | phone-mcp <package> [<client key>] | phone-use | host-run [flags] -- [args] | serve | core | core-takeover"

var (
	mountNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,48}$`)
	errUsage         = errors.New(usageText)
)

func main() {
	info := buildInfo()
	agybridge.ClientVersion = info.Version
	if len(os.Args) > 0 && filepath.Base(os.Args[0]) == phonehub.ServerName {
		os.Exit(phoneuse.Run(phoneuse.Options{Version: info.Version}, os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 0 && filepath.Base(os.Args[0]) == peerhub.ServerName {
		os.Exit(peeruse.Run(peeruse.Options{Version: info.Version}, os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "phone-use" {
		os.Exit(phoneuse.Run(phoneuse.Options{Version: info.Version}, os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "peers-mcp" {
		os.Exit(peeruse.Run(peeruse.Options{Version: info.Version}, os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "phone-mcp" {
		os.Exit(phonemcp.Run(phonemcp.RealBridge, os.Args[2:], relayFile(os.Stdin, os.O_RDONLY), os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "host-run" {
		os.Exit(runHostDaemon(os.Args[2:]))
	}
	os.Exit(runWithIO(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// relayFile 让转发会话能用 Close 中断阻塞的管道读写。普通文件保留原来的偏移和打开模式。
func relayFile(f *os.File, mode int) *os.File {
	if info, err := f.Stat(); err == nil && info.Mode().IsRegular() {
		return f
	}
	fd := int(f.Fd())
	if stream, err := os.OpenFile(fmt.Sprintf("/proc/self/fd/%d", fd), mode|syscall.O_NONBLOCK, 0); err == nil {
		return stream
	}
	// 套接字无法通过 proc 重新打开。
	if syscall.SetNonblock(fd, true) == nil {
		return os.NewFile(uintptr(fd), f.Name())
	}
	return f
}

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
				TierReporter: agy.SaveCurrentPlan,
			}
			opts.ClientVersion = ver
			opts.UsageQuery = agy.QueryUsageJSON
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
			opts.UsageQuery = codex.QueryUsageJSON
			if exe != "" {
				opts.HelperBin = exe
			}
			return codexbridge.RunWithOptions(ctx, opts, stdin, stdout, stderr)
		},
	}
	return host.RunDaemon(cfg)
}

const coreIdle = 60 * time.Second

func runCore(e *harness.Env, newHandler func(*harness.Env) core.Handler, idle time.Duration) int {
	log.SetPrefix(fmt.Sprintf("core[%d] ", os.Getpid()))
	p, err := core.Locate(e.Home, e.Name)
	if err != nil {
		log.Print(err)
		return 1
	}
	notify, err := ready.Take()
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
	h := newHandler(e)
	notify()
	if err := s.Serve(ctx, h, idle); err != nil {
		log.Print(err)
		return 1
	}
	log.Print("exiting")
	return 0
}

func run(args []string, stdout, stderr io.Writer) int {
	return runWithIO(args, os.Stdin, stdout, stderr)
}

func runWithIO(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "file-asset":
			if len(args) != 3 {
				fmt.Fprintln(stderr, errUsage)
				return 1
			}
			if err := files.WriteHTMLAsset(stdout, args[1], args[2]); err != nil {
				// 标准输出只传文件字节，标准错误里的短码让预览区分资源缺失、拒绝访问和传输失败。
				switch {
				case errors.Is(err, os.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
					fmt.Fprintln(stderr, "missing")
				case errors.Is(err, os.ErrPermission):
					fmt.Fprintln(stderr, "denied")
				default:
					fmt.Fprintln(stderr, err)
				}
				return 1
			}
			return 0
		case "usage":
			return usagestats.Run(args[1:], buildInfo().Version, stdin, stdout, stderr)
		case "switch":
			return switchcli.Run(args[1:], stdout, stderr)
		case "session-start":
			if len(args) == 1 {
				e := harness.NewEnv()
				o := fsutil.NewEmitter(stdout)
				_ = sessions.CmdSessionStartWithStderr(e, o, stdin, stderr)
				o.Flush()
				return 0
			}
		}
	}
	e := harness.NewEnv()
	if len(args) == 1 {
		switch args[0] {
		case "serve", "core", "core-takeover":
			if err := checkInstallDir(e); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			if args[0] == "core" {
				return runCore(e, coreHandler, coreIdle)
			}
			if args[0] == "serve" {
				_ = cmdServe(e, serveIdle, relayFile(os.Stdin, os.O_RDONLY), relayFile(os.Stdout, os.O_WRONLY))
				return 0
			}
		}
	}
	o := fsutil.NewEmitter(stdout)
	err := runCommand(e, o, args)
	o.Flush()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

var noArgCommands = map[string]func(*harness.Env, *fsutil.Emitter) error{
	"core-takeover": cmdCoreTakeover,
}

func runCommand(e *harness.Env, o *fsutil.Emitter, args []string) error {
	if len(args) == 1 {
		if cmd, ok := noArgCommands[args[0]]; ok {
			return cmd(e, o)
		}
	}
	return dispatch(e, o, args)
}

func dispatch(e *harness.Env, o *fsutil.Emitter, args []string) error {
	if len(args) == 0 {
		return errUsage
	}
	rest := args[1:]
	switch args[0] {
	case "file-image":
		if len(rest) == 1 {
			return files.CmdFileImage(e.ExpandUser, o, rest[0])
		}
	case "ls":
		if len(rest) == 1 && len(rest[0]) > 0 && rest[0][0] == '/' {
			files.CmdLs(o, rest[0])
			return nil
		}
	case "read":
		if len(rest) == 2 && len(rest[0]) > 0 && rest[0][0] == '/' && fsutil.IsDigits(rest[1]) {
			files.CmdRead(o, rest[0], fsutil.ParseCount(rest[1]))
			return nil
		}
	case "mounts":
		var names []string
		for _, n := range rest {
			if mountNamePattern.MatchString(n) && n != "." && n != ".." {
				names = append(names, n)
			}
		}
		files.CmdMounts(o, names)
		return nil
	}
	return errUsage
}

// 交班会让正在运行的核心退出，必须在连接它之前核对当前程序的真实位置。
func checkInstallDir(e *harness.Env) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if !filepath.IsAbs(e.Home) || !filepath.IsLocal(e.Name) || filepath.Base(e.Name) != e.Name || e.Name == "." {
		return errors.New("拒绝启动，请检查 HOME 和 ZETA_NAME")
	}
	// 允许家目录和缓存目录使用别名，版本目录和 bin 不能指向另一版。
	cache, err := filepath.EvalSymlinks(filepath.Join(e.Home, ".cache"))
	if err != nil || filepath.Dir(exe) != filepath.Join(cache, e.Name, "bin") {
		return fmt.Errorf("拒绝启动，请从 %s 运行 zeta-helper", filepath.Join(e.Home, ".cache", e.Name, "bin"))
	}
	return nil
}

var coreExecutable = os.Executable
