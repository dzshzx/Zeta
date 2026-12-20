package agybridge

import (
	"context"
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

// 工具名的规范化会读家目录里 Antigravity 的 MCP 配置（agystore 的 configuredMCPServers）。
// 测试一律用空的临时家目录，结果不随这台机器上配了哪些服务器变；要配服务器的测试自己再设 HOME。
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "host-run" {
		cfg, err := host.ParseDaemonArgs(os.Args[2:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		exe, _ := os.Executable()
		cfg.Bridges = map[string]host.BridgeFunc{
			bridgeproto.HarnessAgy: func(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
				opts := RunOptions{
					Options: bridgekit.Options{
						Home:          os.Getenv("HOME"),
						Cwd:           cfg.Cwd,
						ClientVersion: "e2e-test",
					},
					AgyBin: exe,
				}
				return RunWithOptions(ctx, opts, stdin, stdout, stderr)
			},
		}
		os.Exit(host.RunDaemon(cfg))
	}
	if os.Getenv(fakeagy.EnvReexec) == "1" {
		os.Exit(fakeagy.RunCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}

	home, err := os.MkdirTemp("", "agybridge-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
