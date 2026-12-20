// Command fake-agy 是零外部依赖的纯 Go Antigravity ACP 测试替身二进制，
// 与 helper/tests/contract/fakeagy 共享全部协议与场景实现。
package main

import (
	"os"

	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

func main() {
	os.Exit(fakeagy.RunCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
