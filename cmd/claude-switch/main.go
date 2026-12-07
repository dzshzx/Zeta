// claude-switch 是 Claude 账号冷切换命令行入口的过渡薄壳，直接路由至 helper/claudeswitch。
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/dzshzx/Zeta/cmd/internal/buildver"
	"github.com/dzshzx/Zeta/helper/claudeswitch"
)

// version 可在构建时经 -ldflags "-X main.version=…" 注入；没注入时取构建信息里本模块的版本。
var version = ""

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "version" {
		fmt.Fprintln(stdout, "claude-switch", buildver.Resolve(version))
		return 0
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(stderr, "claude-switch: 取不到 HOME：", err)
		return 2
	}
	return claudeswitch.New(home).Run(args, stdout, stderr)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
