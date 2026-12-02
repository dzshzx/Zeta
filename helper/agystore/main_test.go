package agystore

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
)

// holdEnv 不为空时本测试程序打开其中以冒号分隔的各个文件并一直开着，打印一行 ready，等标准输入关上就退出：
// holdLocks 拿它冒充开着 presence/<id>.lock 的 agy 进程。
const holdEnv = "ZETA_AGYSTORE_TEST_HOLD"

// 工具名的规范化会读家目录里 Antigravity 的 MCP 配置（agystore 的 configuredMCPServers）。
// 测试一律用空的临时家目录，结果不随这台机器上配了哪些服务器变；要配服务器的测试自己再设 HOME。
func TestMain(m *testing.M) {
	if paths := os.Getenv(holdEnv); paths != "" {
		var held []*os.File
		for _, p := range strings.Split(paths, ":") {
			f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE, 0o600)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			held = append(held, f)
		}
		fmt.Println("ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		runtime.KeepAlive(held) // 不让回收器提前关掉
		os.Exit(0)
	}
	home, err := os.MkdirTemp("", "agystore-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
