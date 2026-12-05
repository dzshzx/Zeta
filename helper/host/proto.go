package host

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

const maxDirectSockPath = 104

// ListenUnixSocket 在 sockPath 上监听 Unix 套接字；路径超过 sun_path 限制时经 /proc/self/fd/<dirfd> 绕开长度上限。
func ListenUnixSocket(sockPath string) (net.Listener, error) {
	if len(sockPath) <= maxDirectSockPath {
		return net.Listen("unix", sockPath)
	}
	dirFile, err := os.Open(filepath.Dir(sockPath))
	if err != nil {
		return nil, err
	}
	defer dirFile.Close()
	return net.Listen("unix", fmt.Sprintf("/proc/self/fd/%d/%s", dirFile.Fd(), filepath.Base(sockPath)))
}

// dialUnixSocket 连接到 sockPath 处的 Unix 套接字；路径超过 sun_path 限制时经 /proc/self/fd/<dirfd> 连接。
func dialUnixSocket(sockPath string, timeout time.Duration) (net.Conn, error) {
	if len(sockPath) <= maxDirectSockPath {
		return net.DialTimeout("unix", sockPath, timeout)
	}
	dirFile, err := os.Open(filepath.Dir(sockPath))
	if err != nil {
		return nil, err
	}
	defer dirFile.Close()
	return net.DialTimeout("unix", fmt.Sprintf("/proc/self/fd/%d/%s", dirFile.Fd(), filepath.Base(sockPath)), timeout)
}

// host.sock 帧类型。
const (
	frameAttach   = "attach"
	frameAttached = "attached"
	frameInput    = "input"
	frameLine     = "line"
	frameExit     = "exit"
	frameStop     = "stop"
	frameRelease  = "release"
	frameMeta     = "meta"
	frameSnapshot = "snapshot"
	frameOK       = "ok"
	frameError    = "error"
)

// sockReq 是客户端发往 host.sock 的单行 JSON 帧。
type sockReq struct {
	Type  string          `json:"type"`
	From  int             `json:"from,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
	Patch *MetaPatch      `json:"patch,omitempty"`
	Wait  bool            `json:"wait,omitempty"`
}

// sockResp 是 host.sock 返回给客户端的单行 JSON 帧。
type sockResp struct {
	Type     string          `json:"type"`
	From     int             `json:"from,omitempty"`
	Key      string          `json:"key,omitempty"`
	N        int             `json:"n,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
	Code     int             `json:"code,omitempty"`
	Reason   string          `json:"reason,omitempty"`
	Stderr   string          `json:"stderr,omitempty"`
	Meta     *Meta           `json:"meta,omitempty"`
	Snapshot *Snapshot       `json:"snapshot,omitempty"`
	Error    string          `json:"error,omitempty"`
}

// writeFrame 将一帧 JSON 编码并附带换行写入 w。
func writeFrame(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}
