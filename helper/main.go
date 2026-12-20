// zeta-helper：Zeta 在远程 Linux 主机一侧用的小程序：常驻的核心（core）和连接它的 serve 管会话、对话、配置与存储页，
// 另有几个单独起的子命令。
//
// 用法 zeta-helper <命令> [参数]，输出一行一个 JSON：
//
//	session-start        终端 CLI 的 SessionStart hook：登记会话归属并在终端接回时让 Zeta 放手
//	usage [...]          多工具用量统计、周期估算与跨机同步
//	switch [...]         统一管理 agy / codex 账号与中转冷切换
//	file-asset <文档> <资源>  仅在文档目录内打开 HTML 资源，直接输出原始字节
//	archive-entry <压缩包> <条目> [<上限>] 流式解压压缩包内的单个常规文件条目，直接输出原始字节
//	phone-mcp <包名> [<标识>] 把标准输入输出接到这个包的 Zeta 手机工具（MCP），要 root
//	phone-wake <hub|agent|send> 极轻量手机按需唤醒通道（主机常驻监听、手机 root 出站长连、本机回环触发）
//	host-run [参数] -- [CLI 参数] 独立托管守护进程，负责管理单个 CLI 或进程内桥接的生命周期与 host.sock，见 helper/host
//	serve                常驻连接：一行一个 JSON 的请求和推送，除 ping 外都转给核心，见 serve.go
//	core                 常驻的核心进程：在 ~/.cache/<ZETA_NAME>/core/core.sock 上听，管对话、会话列表、配置、账号与额度（见 helper/core、corehandlers.go）；
//	                     由 serve 拉起，不用手动起。已有核心在听时直接退出（退出码 0）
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
	"strconv"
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
	"github.com/dzshzx/Zeta/helper/internal/migratev2"
	"github.com/dzshzx/Zeta/helper/internal/peerhub"
	"github.com/dzshzx/Zeta/helper/internal/peeruse"
	"github.com/dzshzx/Zeta/helper/internal/phonehub"
	"github.com/dzshzx/Zeta/helper/internal/phonemcp"
	"github.com/dzshzx/Zeta/helper/internal/phoneuse"
	"github.com/dzshzx/Zeta/helper/internal/phonewake"
	"github.com/dzshzx/Zeta/helper/internal/ready"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/reading"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/switchcli"
	"github.com/dzshzx/Zeta/helper/usagestats"
)

const usageText = "usage: session-start | file-asset <document> <asset> | archive-entry <archive> <entry> [<limit>]" +
	" | usage [...] | switch [...]" +
	" | phone-mcp <package> [<client key>] | phone-use | phone-wake <hub|agent|send> | host-run [flags] -- [args] | serve | core"

var errUsage = errors.New(usageText)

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
	if len(os.Args) > 1 && os.Args[1] == "phone-wake" {
		os.Exit(phonewake.Run(os.Args[2:], os.Stdout, os.Stderr))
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

func runHostMigration(e *harness.Env, coreDir string) error {
	if e == nil || e.Home == "" || e.Name == "" {
		return nil
	}
	configDir := filepath.Join(e.Home, ".config", e.Name)
	if coreDir == "" {
		if p, err := core.Locate(e.Home, e.Name); err == nil {
			coreDir = filepath.Dir(p.Socket)
		} else {
			coreDir = filepath.Join(e.Home, ".cache", e.Name, "core")
		}
	}
	return migratev2.MigrateHost(configDir, migratev2.Options{
		ConfigDir: configDir,
		CacheDir:  coreDir,
		DataDir:   reading.Dir(e.Home),
	})
}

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
	// 在确认抢占 core.Listen 成功后再执行迁移检查，避免因 ErrRunning 立刻退出的重复进程白跑迁移。
	if err := runHostMigration(e, filepath.Dir(p.Socket)); err != nil {
		s.Close()
		log.Printf("host v2 migration failed: %v", err)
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
				fmt.Fprintln(stderr, files.AssetErrorText(err))
				return 1
			}
			return 0
		case "archive-entry":
			if len(args) != 3 && len(args) != 4 {
				fmt.Fprintln(stderr, errUsage)
				return 1
			}
			var limit int64
			if len(args) == 4 {
				n, err := strconv.ParseInt(args[3], 10, 64)
				if err != nil || n <= 0 {
					fmt.Fprintln(stderr, errUsage)
					return 1
				}
				limit = n
			}
			e := harness.NewEnv()
			if err := files.WriteArchiveEntry(stdout, e.ExpandUser, args[1], args[2], limit); err != nil {
				fmt.Fprintln(stderr, files.ArchiveErrorText(err))
				return 1
			}
			return 0
		case "usage":
			if err := runHostMigration(harness.NewEnv(), ""); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			return usagestats.Run(args[1:], buildInfo().Version, stdin, stdout, stderr)
		case "switch":
			if err := runHostMigration(harness.NewEnv(), ""); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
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
	if len(args) == 1 && (args[0] == "serve" || args[0] == "core") {
		e := harness.NewEnv()
		if err := checkInstallDir(e); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if args[0] == "core" {
			return runCore(e, coreHandler, coreIdle)
		}
		_ = cmdServe(e, serveIdle, relayFile(os.Stdin, os.O_RDONLY), relayFile(os.Stdout, os.O_WRONLY))
		return 0
	}
	fmt.Fprintln(stderr, errUsage)
	return 1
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
