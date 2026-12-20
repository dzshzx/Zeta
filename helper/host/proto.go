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
func dialUnixSocket(sockPath string, deadline time.Time) (net.Conn, error) {
	// 至少留一半给请求和应答。只剩很少时间时也不能把零超时传给 DialTimeout。
	d := net.Dialer{Timeout: dialTimeout, Deadline: deadline.Add(-time.Until(deadline) / 2)}
	if len(sockPath) <= maxDirectSockPath {
		return d.Dial("unix", sockPath)
	}
	dirFile, err := os.Open(filepath.Dir(sockPath))
	if err != nil {
		return nil, err
	}
	defer dirFile.Close()
	return d.Dial("unix", fmt.Sprintf("/proc/self/fd/%d/%s", dirFile.Fd(), filepath.Base(sockPath)))
}

const (
	frameAttach   = "attach"
	frameAttached = "attached"
	frameInput    = "input"
	frameInputAck = "input_ack"
	frameLine     = "line"
	frameExit     = "exit"
	frameStop     = "stop"
	frameRelease  = "release"
	frameMeta     = "meta"
	frameSnapshot = "snapshot"
	frameOK       = "ok"
	frameError    = "error"
)

type sockReq struct {
	Type  string          `json:"type"`
	From  int             `json:"from,omitempty"`
	Seq   uint64          `json:"seq,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
	Patch *MetaPatch      `json:"patch,omitempty"`
	Wait  bool            `json:"wait,omitempty"`
}

type sockResp struct {
	Type        string          `json:"type"`
	BusProtocol int             `json:"bus_protocol,omitempty"`
	From        int             `json:"from,omitempty"`
	Key         string          `json:"key,omitempty"`
	N           int             `json:"n,omitempty"`
	Seq         uint64          `json:"seq,omitempty"`
	Data        json.RawMessage `json:"data,omitempty"`
	Code        int             `json:"code,omitempty"`
	Reason      string          `json:"reason,omitempty"`
	Stderr      string          `json:"stderr,omitempty"`
	Meta        *Meta           `json:"meta,omitempty"`
	Snapshot    *Snapshot       `json:"snapshot,omitempty"`
	Error       string          `json:"error,omitempty"`
}

func writeFrame(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}
