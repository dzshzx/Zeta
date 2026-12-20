// Package phonewake 实现零常驻 SSH 心跳的手机按需唤醒通道（zeta-helper phone-wake）：
//   - hub：在远程主机侧监听极轻量 TCP 长连并暴露仅限本机回环的 /wake 控制接口；
//   - agent：在 Android root 侧出站长连 hub，不持 WakeLock、低频心跳保活，收到 WAKE 后
//     仅执行固定白名单广播唤醒 Zeta 建立短时手机工具租约；
//   - send：供 phonehub 的 phone-wake.json 调用，经本机回环控制口触发唤醒。
package phonewake

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultHeartbeat 是手机唤醒长连的默认低频心跳间隔（3 分钟），
	// 在蜂窝射频尾态耗电与连接存活之间取平衡。
	DefaultHeartbeat = 180 * time.Second

	DefaultWakeDurationSec = 120
	MinWakeDurationSec     = 15
	MaxWakeDurationSec     = 600

	DefaultControlAddr = "127.0.0.1:19877"

	authTimeout       = 10 * time.Second
	wakeAckTimeout    = 5 * time.Second
	maxLineBytes      = 4096
	defaultDeviceID   = "default"
	minTokenLen       = 16
	wakeBroadcastAct  = "com.dzshzx.zeta.action.WAKE_PHONE_TOOLS"
	wakeReceiverClass = "com.dzshzx.zeta.phone.PhoneBridgeReceiver"
)

var (
	packagePattern  = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z][a-zA-Z0-9_]*)+$`)
	deviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
)

// ValidatePackage 校验 Android 应用包名合法性，避免命令参数注入。
func ValidatePackage(pkg string) error {
	if !packagePattern.MatchString(pkg) {
		return fmt.Errorf("invalid Android package name %q", pkg)
	}
	return nil
}

// NormalizeDeviceID 校验并规范化设备标识；为空时回退 "default"。
func NormalizeDeviceID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return defaultDeviceID, nil
	}
	if !deviceIDPattern.MatchString(id) {
		return "", fmt.Errorf("invalid device_id %q", id)
	}
	return id, nil
}

func deviceKey(id string) string {
	k := strings.ToLower(strings.TrimSpace(id))
	if k == "" {
		return defaultDeviceID
	}
	return k
}

// ClampDurationSec 将唤醒租约时长钳位到 15..600 秒（<=0 时取默认值 120 秒）。
func ClampDurationSec(sec int) int {
	if sec <= 0 {
		return DefaultWakeDurationSec
	}
	if sec < MinWakeDurationSec {
		return MinWakeDurationSec
	}
	if sec > MaxWakeDurationSec {
		return MaxWakeDurationSec
	}
	return sec
}

// LoadTokenFile 读取并校验共享鉴权密钥文件（去除首尾空白，长度不少于 16 字节）。
func LoadTokenFile(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("token file path is required")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read token file: %w", err)
	}
	token := strings.TrimSpace(string(b))
	if len(token) < minTokenLen {
		return "", fmt.Errorf("token must be at least %d bytes", minTokenLen)
	}
	return token, nil
}

func newNonce() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func computeAuthMAC(token, nonce, deviceID string) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte(nonce))
	mac.Write([]byte{':'})
	mac.Write([]byte(deviceID))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyAuthMAC(token, nonce, deviceID, got string) bool {
	want := computeAuthMAC(token, nonce, deviceID)
	return hmac.Equal([]byte(want), []byte(strings.ToLower(strings.TrimSpace(got))))
}

func verifyBearerToken(header, token string) bool {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	got := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	return hmac.Equal([]byte(token), []byte(got))
}

// IsLoopbackAddr 校验 host:port 地址是否为本机回环地址，防止控制口误暴露到外部网络。
func IsLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

type lineWriter struct {
	mu   sync.Mutex
	conn net.Conn
}

func (w *lineWriter) writeLine(line string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := io.WriteString(w.conn, line+"\n")
	return err
}

func readBoundedLine(r *bufio.Reader) (string, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(buf)+len(chunk) > maxLineBytes {
			return "", errors.New("line too long")
		}
		buf = append(buf, chunk...)
		if err != bufio.ErrBufferFull {
			if err != nil && len(buf) == 0 {
				return "", err
			}
			return strings.TrimRight(string(buf), "\r\n"), err
		}
	}
}

func parseDurationArg(raw string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, err
	}
	return ClampDurationSec(n), nil
}
