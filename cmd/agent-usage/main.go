// agent-usage 是用量统计命令行入口的过渡薄壳，直接路由至 helper/usagestats。
package main

import (
	"io"
	"os"

	"github.com/dzshzx/Zeta/cmd/internal/buildver"
	"github.com/dzshzx/Zeta/helper/usagestats"
)

// version 可在构建时经 -ldflags "-X main.version=…" 注入；没注入时取构建信息里所属模块的版本。
var version = ""

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return usagestats.Run(args, buildver.Resolve(version), stdin, stdout, stderr)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
