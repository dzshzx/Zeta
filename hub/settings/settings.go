package settings

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/appversion"
)

const (
	settingsFile = "zeta.json"

	keyHosts   = "remoteHosts"
	keyBackend = "backend"
	keyPaneAll = "paneAll"
	keyPins    = "pinnedSessions"
)

// Settings 是客户端用到的各项设置。写不成（盘满、没权限）时返回错误，内存里的照样换成新值。
type Settings struct {
	store *Store
}

// Dir 是设置所在的目录：Windows 上是 %APPDATA%\<应用名>（正式版 Zeta，测试版 Zeta Dev，见 appversion.Version.AppName；
// 也是 mygo 自己存窗口位置、所选语言的目录），别的系统上是 $XDG_CONFIG_HOME/zeta-desktop（测试版 zeta-desktop-dev）。
func Dir() (string, error) {
	config, err := os.UserConfigDir() // Windows 上是 %APPDATA%
	if err != nil {
		return "", err
	}
	return filepath.Join(config, dirName(runtime.GOOS, appversion.Current())), nil
}

func dirName(goos string, v appversion.Version) string {
	switch {
	case goos == "windows":
		return v.AppName()
	case v.Release():
		return "zeta-desktop"
	}
	return "zeta-desktop-dev"
}

// Load 打开目录 dir 里的设置文件 zeta.json。读不成时给一份空的能用的设置，同时返回原因。
func Load(dir string) (*Settings, error) {
	store, err := Open(filepath.Join(dir, settingsFile))
	return &Settings{store: store}, err
}

// SchemaVersion 返回设置文件记录的架构版本号；未写入时返回 0。
func (s *Settings) SchemaVersion() int {
	if s == nil || s.store == nil {
		return 0
	}
	return int(s.store.IntOr(keySchemaVersion, 0))
}

// LoadError 返回启动读设置文件时的错误；未出错或已被重新保存有效主机清单后为 nil。
func (s *Settings) LoadError() error {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store.LoadError()
}

// Hosts 是设备清单。
func (s *Settings) Hosts() []sshlink.Host {
	text := s.store.StringOr(keyHosts, "")
	return sshlink.DecodeHosts(text)
}

// SetHosts 存设备清单；同时清掉已删除设备和无主机前缀的历史残留配置与会话工作区。
func (s *Settings) SetHosts(hosts []sshlink.Host) error {
	if err := s.store.SetString(keyHosts, sshlink.EncodeHosts(hosts)); err != nil {
		return err
	}
	s.store.ClearLoadError()
	kept := make(map[string]bool, len(hosts))
	for _, h := range hosts {
		kept[h.ID] = true
	}
	entries := s.store.StringsOr(keyRemoteClaude, nil)
	var left []string
	for _, entry := range entries {
		name, _, _ := strings.Cut(entry, "=")
		if host := hostOf(name); host != "" && kept[host] {
			left = append(left, entry)
		}
	}
	var err error
	if len(left) != len(entries) {
		err = s.store.SetStrings(keyRemoteClaude, left)
	}
	return errors.Join(err, s.filterWorkspaces(func(k workspaceKey) bool { return kept[k.Backend] }))
}

// Backend 是存着的侧栏正看着的设备编号，没存过是空；那台不在清单里时选哪台由 hub.Hub.Backend 定。
func (s *Settings) Backend() string { return s.store.StringOr(keyBackend, "") }

// SetBackend 存侧栏正看着的设备。
func (s *Settings) SetBackend(id string) error { return s.store.SetString(keyBackend, id) }

// PaneAll 是侧栏列全部设备的会话（不只列 Backend 那台）。
func (s *Settings) PaneAll() bool {
	return s.store.BoolOr(keyPaneAll, false)
}

// SetPaneAll 存侧栏列不列全部设备。
func (s *Settings) SetPaneAll(all bool) error { return s.store.SetBool(keyPaneAll, all) }

// Pins 是置顶的会话（PinKey），按存的先后；旧版手机本机的（不带设备前缀）读到就丢。
func (s *Settings) Pins() []string {
	return slices.DeleteFunc(slices.Clone(s.store.StringsOr(keyPins, nil)), func(k string) bool { return !ValidPin(k) })
}

// SetPins 存置顶的会话。
func (s *Settings) SetPins(pins []string) error { return s.store.SetStrings(keyPins, pins) }

// PinKey 是置顶记的键：统一带设备编号和 / 前缀，各台的置顶分得开。
func PinKey(backend, sessionID string) string {
	return backend + "/" + sessionID
}

// ValidPin 判断 key 是不是 PinKey 的写法（设备编号和会话号都有）。
func ValidPin(key string) bool {
	backend, id, _ := strings.Cut(key, "/")
	return backend != "" && id != ""
}

func hostOf(key string) string {
	if id, _, ok := strings.Cut(key, "/"); ok {
		return id
	}
	return ""
}

const (
	keyAutoUpdateCheck = "autoUpdateCheck"
	keyUpdateCheckedAt = "updateCheckedAt"
	keyUpdateNotified  = "updateNotified"
)

// AutoUpdateCheck 是每天最多自动检查一次新版本，没设过是开着。
func (s *Settings) AutoUpdateCheck() bool {
	return s.store.BoolOr(keyAutoUpdateCheck, true)
}

// SetAutoUpdateCheck 存自动检查的开关。
func (s *Settings) SetAutoUpdateCheck(on bool) { logSave(s.store.SetBool(keyAutoUpdateCheck, on)) }

// UpdateCheckedAt 是上次检查更新的时间（手动、自动都算）；没查过是零值。
func (s *Settings) UpdateCheckedAt() time.Time {
	ms := s.store.IntOr(keyUpdateCheckedAt, 0)
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

// SetUpdateCheckedAt 存上次检查更新的时间。
func (s *Settings) SetUpdateCheckedAt(t time.Time) {
	logSave(s.store.SetLong(keyUpdateCheckedAt, t.UnixMilli()))
}

// UpdateNotified 是已经提示过的新版本；0 是还没提示过。
func (s *Settings) UpdateNotified() int {
	v := s.store.IntOr(keyUpdateNotified, 0)
	return int(v)
}

// SetUpdateNotified 存已经提示过的新版本。
func (s *Settings) SetUpdateNotified(versionCode int) {
	logSave(s.store.SetInt(keyUpdateNotified, versionCode))
}

func logSave(err error) {
	if err != nil {
		log.Printf("zeta: 设置没存上：%v", err)
	}
}

// Store 是底下的设置文件：按键读写的部件直接用它。
func (s *Settings) Store() *Store { return s.store }

const keyDark = "dark"

// Dark 是选的深浅色；跟随系统时 set 为 false。
func (s *Settings) Dark() (dark, set bool) { return s.store.Bool(keyDark) }

// SetDark 存深浅色：nil 是跟随系统。
func (s *Settings) SetDark(dark *bool) error {
	if dark == nil {
		return s.store.Delete(keyDark)
	}
	return s.store.SetBool(keyDark, *dark)
}

const keyAutoLoadRemoteImages = "autoLoadRemoteImages"

// AutoLoadRemoteImages 是回答里的网络图片不等点击就加载。
func (s *Settings) AutoLoadRemoteImages() bool {
	return s.store.BoolOr(keyAutoLoadRemoteImages, false)
}

// SetAutoLoadRemoteImages 存自动加载网络图片的开关。
func (s *Settings) SetAutoLoadRemoteImages(on bool) error {
	return s.store.SetBool(keyAutoLoadRemoteImages, on)
}

const keyWrapLines = "wrapLines"

// WrapLines 是代码与等宽文本框是否按容器宽度自动折行。
func (s *Settings) WrapLines() bool {
	return s.store.BoolOr(keyWrapLines, true)
}

// SetWrapLines 存代码与等宽文本框自动折行的全局开关。
func (s *Settings) SetWrapLines(on bool) error {
	return s.store.SetBool(keyWrapLines, on)
}

const keyTranslucent = "desktopTranslucent"

// Translucent 是毛玻璃透出底下的界面。
func (s *Settings) Translucent() bool {
	return s.store.BoolOr(keyTranslucent, true)
}

// SetTranslucent 存半透明的开关。
func (s *Settings) SetTranslucent(on bool) error {
	return s.store.SetBool(keyTranslucent, on)
}

const (
	keySidebarWidth  = "desktopSidebarWidth"
	keySidebarHidden = "desktopSidebarHidden"
)

// DefaultSidebarWidth 是侧栏没拖过时的宽度。
const DefaultSidebarWidth = 260

// SidebarWidth 是侧栏的宽度，没拖过时是 DefaultSidebarWidth。
func (s *Settings) SidebarWidth() float32 {
	if v := s.store.IntOr(keySidebarWidth, 0); v > 0 {
		return float32(v)
	}
	return DefaultSidebarWidth
}

// SetSidebarWidth 存侧栏的宽度。
func (s *Settings) SetSidebarWidth(w float32) { logSave(s.store.SetInt(keySidebarWidth, int(w+0.5))) }

// SidebarHidden 是侧栏收起来了。
func (s *Settings) SidebarHidden() bool {
	return s.store.BoolOr(keySidebarHidden, false)
}

// SetSidebarHidden 存侧栏收没收起来。
func (s *Settings) SetSidebarHidden(hidden bool) { logSave(s.store.SetBool(keySidebarHidden, hidden)) }

const keyZoom = "desktopZoom"

// Zoom 是界面缩放的百分数，没存过或存坏了是 100。
func (s *Settings) Zoom() int {
	if v := s.store.IntOr(keyZoom, 0); v > 0 {
		return int(v)
	}
	return 100
}

// SetZoom 存界面缩放的百分数。
func (s *Settings) SetZoom(percent int) { logSave(s.store.SetInt(keyZoom, percent)) }

const keyBusySendMode = "busySendMode"

// BusySendMode 是回复进行中发新消息的默认行为。
type BusySendMode = sessionproto.BusySendMode

const (
	BusySendAfterStep = sessionproto.BusySendAfterStep
	BusySendInterrupt = sessionproto.BusySendInterrupt
	BusySendAfterTurn = sessionproto.BusySendAfterTurn
)

// ParseBusySendMode 规整字符串为合法的 BusySendMode；历史值 "queue"、空值与不认识的值回退为 BusySendAfterStep，"steer" 迁入 BusySendInterrupt。
func ParseBusySendMode(v string) BusySendMode {
	return sessionproto.ParseBusySendMode(v)
}

// BusySendMode 返回回复进行中发新消息的默认行为，没存过或存的不认识时是当前步骤结束后发送。
func (s *Settings) BusySendMode() BusySendMode {
	return ParseBusySendMode(s.store.StringOr(keyBusySendMode, ""))
}

// SetBusySendMode 存回复进行中发新消息的默认行为。
func (s *Settings) SetBusySendMode(v BusySendMode) error {
	return s.store.SetString(keyBusySendMode, string(ParseBusySendMode(string(v))))
}
