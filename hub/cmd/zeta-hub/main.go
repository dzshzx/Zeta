// zeta-hub 是 Android 版调用 Go 共用中枢的子进程入口：经标准输入/输出收发 JSON-line 协议（见 hub/androidbridge）。
// 构建精简 Android 二进制时带 -tags "no_embed_assets no_mathtex"，不内嵌 gen/ 资产且不链接 wazero/ratex.wasm。
package main

import (
	"fmt"
	"log"
	"os"
	"runtime/debug"

	"github.com/dzshzx/Zeta/hub/androidbridge"
)

func main() {
	log.SetOutput(os.Stderr)
	log.SetFlags(0)
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "zeta-hub: panic: %v\n%s", r, debug.Stack())
			os.Exit(2)
		}
	}()
	if err := androidbridge.Run(os.Stdin, os.Stdout, androidbridge.Options{}); err != nil {
		fmt.Fprintf(os.Stderr, "zeta-hub: %v\n", err)
		os.Exit(1)
	}
}
