package phonehub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
)

// CacheFileName 是核心目录下保存最近一次手机工具定义的缓存文件名。
const CacheFileName = "phone-tools-cache.json"

// DeviceCacheDirName 是按设备分槽保存手机工具定义的子目录名。
const DeviceCacheDirName = "phone-tools-cache"

// ServerName 是独立手机工具 MCP 服务器的固定名称。
const ServerName = "zeta-phone-use"

// DefaultInstructions 是缓存尚未保存且手机未连上时的兜底说明。
const DefaultInstructions = "Operate the user's Android phone through Zeta. " +
	"When the phone is offline or disconnected, tool calls will report an error until Zeta reconnects."

// ToolCache 是在主机核心目录保存的手机工具清单快照，供 zeta-phone-use 离线无阻塞应答 initialize 与 tools/list。
type ToolCache struct {
	DeviceID     string            `json:"device_id,omitempty"`
	Device       string            `json:"device,omitempty"`
	Tools        []json.RawMessage `json:"tools"`
	Instructions string            `json:"instructions"`
	UpdatedAt    int64             `json:"updated_at,omitempty"`
}

// SanitizeDeviceID 规范化设备 ID 用于文件名与目录名：转小写、仅保留 [a-z0-9_-]，空则回退 "default"。
func SanitizeDeviceID(id string) string {
	lower := strings.ToLower(strings.TrimSpace(id))
	var b strings.Builder
	b.Grow(len(lower))
	for i := 0; i < len(lower); i++ {
		c := lower[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "default"
	}
	return b.String()
}

// CachePath 返回核心目录 coreDir 下的兼容指针手机工具缓存文件路径。
func CachePath(coreDir string) string {
	return filepath.Join(coreDir, CacheFileName)
}

// DeviceCachePath 返回核心目录 coreDir 下按设备分槽的手机工具缓存文件路径。
func DeviceCachePath(coreDir, deviceID string) string {
	return filepath.Join(coreDir, DeviceCacheDirName, SanitizeDeviceID(deviceID)+".json")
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

// CacheCandidates 返回读取手机工具缓存的候选路径列表（deviceID 非空时优先按设备分槽，再回退兼容指针）。
func CacheCandidates(coreDir, deviceID string) []string {
	compat := CachePath(coreDir)
	if strings.TrimSpace(deviceID) != "" {
		return []string{DeviceCachePath(coreDir, deviceID), compat}
	}
	return []string{compat}
}

// ReadCacheForDevice 优先按设备分槽读取手机工具缓存（deviceID 非空时），未命中时回退至兼容指针 CachePath(coreDir)。
func ReadCacheForDevice(coreDir, deviceID string) (ToolCache, error) {
	var lastErr error
	for _, path := range CacheCandidates(coreDir, deviceID) {
		c, err := ReadCache(path)
		if err == nil {
			return c, nil
		}
		lastErr = err
	}
	return ToolCache{}, lastErr
}

func marshalToolCache(cache ToolCache) ([]byte, error) {
	if cache.Tools == nil {
		cache.Tools = []json.RawMessage{}
	}
	if cache.UpdatedAt == 0 {
		cache.UpdatedAt = time.Now().UnixMilli()
	}
	data, err := json.Marshal(cache)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func writeCacheBytes(path string, data []byte) error {
	return atomicfile.Write(path, data, 0o600)
}

// WriteCache 将手机工具缓存原子写入 path（含文件与父目录同步，目录 0700、文件 0600）。
func WriteCache(path string, cache ToolCache) error {
	data, err := marshalToolCache(cache)
	if err != nil {
		return err
	}
	return writeCacheBytes(path, data)
}
