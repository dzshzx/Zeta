package host

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"github.com/dzshzx/Zeta/helper/atomicfile"
)

const (
	// MetaFile 是托管目录内的元信息文件名。
	MetaFile = "meta.json"
	// SockFile 是托管目录内的 Unix 套接字文件名。
	SockFile = "host.sock"
	// OutputFile 是托管目录内的 CLI 标准输出日志文件名。
	OutputFile = "out.jsonl"
	// ErrFile 是托管目录内的 CLI 标准错误日志文件名。
	ErrFile = "err.log"
)

// Device 表示最近操作该会话的客户端设备标识。
type Device struct {
	Name  string `json:"name,omitempty"`
	Local bool   `json:"local,omitempty"`
}

// Meta 是托管目录 meta.json 的完整内容，由 host-run 经原子替换写入。
type Meta struct {
	PID          int      `json:"pid"`
	Harness      string   `json:"harness"`
	Session      string   `json:"session,omitempty"`
	Cwd          string   `json:"cwd"`
	Title        string   `json:"title,omitempty"`
	UserMode     string   `json:"user_mode,omitempty"`
	UserEffort   string   `json:"user_effort,omitempty"`
	AllowAll     bool     `json:"allow_all,omitempty"`
	Client       Device   `json:"client,omitempty"`
	PhoneClients []string `json:"phone_clients,omitempty"`
}

// MetaPatch 是对 Meta 的增量补丁，nil 字段保持原值不变。
type MetaPatch struct {
	UserMode     *string   `json:"user_mode,omitempty"`
	UserEffort   *string   `json:"user_effort,omitempty"`
	AllowAll     *bool     `json:"allow_all,omitempty"`
	Client       *Device   `json:"client,omitempty"`
	Title        *string   `json:"title,omitempty"`
	PhoneClients *[]string `json:"phone_clients,omitempty"`
}

// Apply 把非空补丁字段合并到 m，并返回是否有字段发生变更。
func (m *Meta) Apply(p MetaPatch) bool {
	changed := false
	if p.UserMode != nil && m.UserMode != *p.UserMode {
		m.UserMode = *p.UserMode
		changed = true
	}
	if p.UserEffort != nil && m.UserEffort != *p.UserEffort {
		m.UserEffort = *p.UserEffort
		changed = true
	}
	if p.AllowAll != nil && m.AllowAll != *p.AllowAll {
		m.AllowAll = *p.AllowAll
		changed = true
	}
	if p.Client != nil && m.Client != *p.Client {
		m.Client = *p.Client
		changed = true
	}
	if p.Title != nil && m.Title != *p.Title {
		m.Title = *p.Title
		changed = true
	}
	if p.PhoneClients != nil && !slices.Equal(m.PhoneClients, *p.PhoneClients) {
		m.PhoneClients = slices.Clone(*p.PhoneClients)
		changed = true
	}
	return changed
}

// ReadMeta 读取托管目录 dir 中的 meta.json。
func ReadMeta(dir string) (Meta, error) {
	data, err := os.ReadFile(filepath.Join(dir, MetaFile))
	if err != nil {
		return Meta{}, err
	}
	var m Meta
	if err := json.Unmarshal(data, &m); err != nil {
		return Meta{}, err
	}
	return m, nil
}

// WriteMeta 将 m 原子写入托管目录 dir 中的 meta.json。
func WriteMeta(dir string, m Meta) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicfile.Write(filepath.Join(dir, MetaFile), data, 0o644)
}
