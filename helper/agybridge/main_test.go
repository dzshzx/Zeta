package agybridge

import (
	"os"
	"testing"
)

// 工具名的规范化会读家目录里 Antigravity 的 MCP 配置（agystore 的 configuredMCPServers）。
// 测试一律用空的临时家目录，结果不随这台机器上配了哪些服务器变；要配服务器的测试自己再设 HOME。
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "agybridge-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
