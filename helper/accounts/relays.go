package accounts

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"unicode"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
)

// Relay 是一个中转（非账号目标），accounts.list 的 relays 一项。没有密钥的值。
type Relay struct {
	Name string `json:"name"`
	// BaseURL 是中转接口地址；没写时为空。
	BaseURL string `json:"baseUrl"`
	// Model 是这个中转上新对话的默认模型；没写时为空。
	Model string `json:"model"`
	// HasKey 报告是否已配置密钥。
	HasKey bool `json:"hasKey"`
	// KeyEditable 报告 Zeta 能否修改其密钥。
	KeyEditable bool `json:"keyEditable"`
	// Current 报告当前是否正在使用该中转。
	Current bool `json:"current"`
}

// RelayInput 是添加、修改一个中转的参数。
type RelayInput struct {
	Name    string
	BaseURL string
	// Key 是新的密钥；修改时为空表示不改。
	Key string
	// Model 是默认模型，空是不设。
	Model string
	// Create 为真是添加（名字不能已被占用），否则是修改已有的。
	Create bool
}

var (
	// ErrRelayMissing 是要改、要删的中转已经不在了。
	ErrRelayMissing = locales.Err("errRelayMissing")
	// ErrRelayInUse 是要删的中转正在用。
	ErrRelayInUse = locales.Err("errRelayInUse")
)

// RelayProvider 是单个引擎在中转状态与模型目录上的读写能力（供核心统一装配 harnesscfg.RelayOps）。
type RelayProvider interface {
	CurrentRelay(home string) string
	ReadModelCatalog(ctx context.Context, home string) (ModelCatalog, error)
	RelayDefaultModel(ctx context.Context, home string) (string, error)
	SetRelayDefaultModel(ctx context.Context, home, model string) (bool, error)
}

// WithFileLock 拿着 path 这把跨进程文件锁运行 fn；锁拿不到时报 errRelayWrite，fn 的出错原样返回。
func WithFileLock(path string, fn func() error) error {
	unlock, err := fsutil.LockFile(path)
	if err != nil {
		return locales.Err("errRelayWrite", "path", path)
	}
	defer unlock()
	return fn()
}

// ValidBaseURL 核对中转地址：http(s)、有主机、不带用户名密码。
func ValidBaseURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return locales.Err("errRelayURL")
	}
	return nil
}

// ValidRelayModel 核对中转默认模型名长度与合法字符。
func ValidRelayModel(model string) error {
	if len(model) > 200 || strings.ContainsFunc(model, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return locales.Err("errRelayModel")
	}
	return nil
}

// Removed 删掉 path，本来就不在也算删了。
func Removed(path string) bool {
	err := os.Remove(path)
	return err == nil || errors.Is(err, fs.ErrNotExist)
}
