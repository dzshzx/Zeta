package phonehub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
)

// CacheFileName 是核心目录下保存最近一次手机工具定义的缓存文件名。
const CacheFileName = "phone-tools-cache.json"

// ServerName 是独立手机工具 MCP 服务器的固定名称。
const ServerName = "zeta-phone-use"

// DefaultInstructions 是缓存尚未保存且手机未连上时的兜底说明。
const DefaultInstructions = "Operate the user's Android phone through Zeta. " +
	"When the phone is offline or disconnected, tool calls will report an error until Zeta reconnects."

// ToolCache 是在主机核心目录保存的手机工具清单快照，供 zeta-phone-use 离线无阻塞应答 initialize 与 tools/list。
type ToolCache struct {
	Tools        []json.RawMessage `json:"tools"`
	Instructions string            `json:"instructions"`
	UpdatedAt    int64             `json:"updated_at,omitempty"`
}

// CachePath 返回核心目录 coreDir 下的手机工具缓存文件路径。
func CachePath(coreDir string) string {
	return filepath.Join(coreDir, CacheFileName)
}

// ReadCache 读取磁盘上的手机工具缓存；文件不存在或损坏时返回错误。
func ReadCache(path string) (ToolCache, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return ToolCache{}, err
	}
	var c ToolCache
	if err := json.Unmarshal(b, &c); err != nil {
		return ToolCache{}, err
	}
	if c.Tools == nil {
		c.Tools = []json.RawMessage{}
	}
	return c, nil
}

// WriteCache 将手机工具缓存原子写入 path（含文件与父目录同步）。
func WriteCache(path string, cache ToolCache) error {
	if cache.Tools == nil {
		cache.Tools = []json.RawMessage{}
	}
	if cache.UpdatedAt == 0 {
		cache.UpdatedAt = time.Now().UnixMilli()
	}
	data, err := json.Marshal(cache)
	if err != nil {
		return err
	}
	return atomicfile.Write(path, append(data, '\n'), 0o600)
}
