package agystore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Antigravity 给直接调的 MCP 工具起名是 mcp_<服务器>_<工具>，服务器名照原样拼进去（它的程序里是 "mcp_%s_%s"），
// 服务器名和工具名都可能带下划线，只凭名字分不出服务器名在哪结束。这里按这台主机上配的服务器名切：
// 用户级配置 ~/.gemini/config/mcp_config.json 的 mcpServers，加上 Zeta 自己给的 phone。

// phoneServer 是 Zeta 给 Antigravity 的手机工具 MCP 服务器名。
const phoneServer = "phone"

// mcpServerCache 记着读过的配置：路径、修改时间和大小都没变时不重读。
var mcpServerCache struct {
	sync.Mutex
	path  string
	mod   time.Time
	size  int64
	names []string
}

// configuredMCPServers 是用户级配置里的服务器名；文件没有或读不出时为空。
func configuredMCPServers() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	path := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	c := &mcpServerCache
	c.Lock()
	defer c.Unlock()
	fi, err := os.Stat(path)
	if err != nil {
		c.path, c.names = "", nil
		return nil
	}
	if c.path == path && c.mod.Equal(fi.ModTime()) && c.size == fi.Size() {
		return c.names
	}
	c.path, c.mod, c.size, c.names = path, fi.ModTime(), fi.Size(), nil
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cfg struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return nil
	}
	for name := range cfg.Servers {
		c.names = append(c.names, name)
	}
	return c.names
}

// splitMCPName 把 mcp_ 之后的部分 rest 按已知的服务器名切成服务器和工具：取对得上的最长服务器名，
// 所以服务器 phone_notes 的工具 search（rest 是 phone_notes_search）不会被当成手机工具 notes_search。
func splitMCPName(rest string, servers []string) (srv, tool string, ok bool) {
	for _, s := range append([]string{phoneServer}, servers...) {
		if len(s) > len(srv) && len(rest) > len(s)+1 && strings.HasPrefix(rest, s+"_") {
			srv = s
		}
	}
	if srv == "" {
		return "", "", false
	}
	return srv, rest[len(srv)+1:], true
}
