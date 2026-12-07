package settings

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/appversion"
)

// 设置文件里的键，同 app/.../core/Settings.kt。
const (
	keyHosts        = "remoteHosts"    // 设备清单（JSON 数组的字符串，见 sshlink.EncodeHosts）
	keyBackend      = "backend"        // 侧栏正看着哪台设备
	keyPaneAll      = "paneAll"        // 侧栏列全部设备的会话
	keyPins         = "pinnedSessions" // 从前置顶的会话（PinKey），只剩迁到核心用，删的时机见 hub/pins.go
	keyRemoteClaude = "remoteClaude"   // 各台设备的自动压缩、自动标题（「设备编号/项=值」）
	keyLocalName    = "localName"      // 手机本机的自定义设备名
	keyLocalCwd     = "localCwd"       // 手机本机新对话的默认工作目录
)

// Local 是手机本机那台的编号；桌面版没有这一台，存着它时当作没选。
const Local = "local"

// Settings 是桌面版用到的各项设置。写不成（盘满、没权限）时返回错误，内存里的照样换成新值。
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
	store, err := Open(filepath.Join(dir, "zeta.json"))
	return &Settings{store: store}, err
}

// Hosts 是设备清单。
func (s *Settings) Hosts() []sshlink.Host {
	text := s.store.StringOr(keyHosts, "")
	return sshlink.DecodeHosts(text)
}

// SetHosts 存设备清单；删掉的设备在别的设置里的项（自动压缩）一起去掉，同 Kotlin 版。
func (s *Settings) SetHosts(hosts []sshlink.Host) error {
	if err := s.store.SetString(keyHosts, sshlink.EncodeHosts(hosts)); err != nil {
		return err
	}
	kept := map[string]bool{Local: true}
	for _, h := range hosts {
		kept[h.ID] = true
	}
	entries := s.store.StringsOr(keyRemoteClaude, nil)
	var left []string
	for _, entry := range entries {
		name, _, _ := strings.Cut(entry, "=")
		if kept[hostOf(name)] {
			left = append(left, entry)
		}
	}
	if len(left) == len(entries) {
		return nil
	}
	return s.store.SetStrings(keyRemoteClaude, left)
}

// LocalName 是用户给手机本机起的自定义设备名；没起是空。
func (s *Settings) LocalName() string {
	return strings.TrimSpace(s.store.StringOr(keyLocalName, ""))
}

// SetLocalName 存手机本机的自定义设备名；空串时删掉该键。
func (s *Settings) SetLocalName(name string) error {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return s.store.Delete(keyLocalName)
	}
	return s.store.SetString(keyLocalName, clean)
}

// LocalCwd 是手机本机新对话的默认工作目录；没设是空。
func (s *Settings) LocalCwd() string {
	return strings.TrimSpace(s.store.StringOr(keyLocalCwd, ""))
}

// SetLocalCwd 存手机本机的默认工作目录；空串时删掉该键。
func (s *Settings) SetLocalCwd(cwd string) error {
	clean := strings.TrimSpace(cwd)
	if clean == "" {
		return s.store.Delete(keyLocalCwd)
	}
	return s.store.SetString(keyLocalCwd, clean)
}

// Backend 是侧栏正看着的设备编号；没存过是 Local。
func (s *Settings) Backend() string {
	return s.store.StringOr(keyBackend, Local)
}

// SetBackend 存侧栏正看着的设备。
func (s *Settings) SetBackend(id string) error { return s.store.SetString(keyBackend, id) }

// PaneAll 是侧栏列全部设备的会话（不只列 Backend 那台）。
func (s *Settings) PaneAll() bool {
	return s.store.BoolOr(keyPaneAll, false)
}

// SetPaneAll 存侧栏列不列全部设备。
func (s *Settings) SetPaneAll(all bool) error { return s.store.SetBool(keyPaneAll, all) }

// Pins 是置顶的会话（PinKey），按存的先后。
func (s *Settings) Pins() []string {
	return s.store.StringsOr(keyPins, nil)
}

// SetPins 存置顶的会话。
func (s *Settings) SetPins(pins []string) error { return s.store.SetStrings(keyPins, pins) }

// PinKey 是置顶记的键：手机本机的就是会话号，远程设备的前面加设备编号和 /（同 Kotlin 的 SessionSummary.pinKey），各台的置顶分得开。
func PinKey(backend, sessionID string) string {
	if backend == Local {
		return sessionID
	}
	return backend + "/" + sessionID
}

// hostOf 是按设备记的键（PinKey 的写法）属于哪台设备。
func hostOf(key string) string {
	if id, _, ok := strings.Cut(key, "/"); ok {
		return id
	}
	return Local
}

// 更新用到的三项（update.Prefs），键和手机版的一样。
const (
	keyAutoUpdateCheck = "autoUpdateCheck" // 每天最多自动检查一次新版本，默认开
	keyUpdateCheckedAt = "updateCheckedAt" // 上次检查的时间（Unix 毫秒，Kotlin 的 Long）
	keyUpdateNotified  = "updateNotified"  // 已经提示过的新版本（versionCode，Kotlin 的 Int）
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

// logSave 记下没存上的设置：这几项没存上只是下次多查一次、多提示一次，不打扰用户。
func logSave(err error) {
	if err != nil {
		log.Printf("zeta: 设置没存上：%v", err)
	}
}

// Store 是底下的设置文件：按键读写的部件（Claude Code 配置页的 claudecfg.Prefs）直接用它。
func (s *Settings) Store() *Store { return s.store }

// keyDark 是外观（同 Settings.kt 的 darkTheme）：true 深色、false 浅色，没有这个键是跟随系统。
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

// keyAutoLoadRemoteImages 是回答里的网络图片不等点击就加载（同 Settings.kt 的 autoLoadRemoteImages），没设过是关着。
const keyAutoLoadRemoteImages = "autoLoadRemoteImages"

// AutoLoadRemoteImages 是回答里的网络图片不等点击就加载。
func (s *Settings) AutoLoadRemoteImages() bool {
	return s.store.BoolOr(keyAutoLoadRemoteImages, false)
}

// SetAutoLoadRemoteImages 存自动加载网络图片的开关。
func (s *Settings) SetAutoLoadRemoteImages(on bool) error {
	return s.store.SetBool(keyAutoLoadRemoteImages, on)
}

// keyTranslucent 是半透明（桌面版自己的）：毛玻璃（widget.Frost）透不透出底下的界面，没设过是开着。
const keyTranslucent = "desktopTranslucent"

// Translucent 是毛玻璃透出底下的界面。
func (s *Settings) Translucent() bool {
	return s.store.BoolOr(keyTranslucent, true)
}

// SetTranslucent 存半透明的开关。
func (s *Settings) SetTranslucent(on bool) error {
	return s.store.SetBool(keyTranslucent, on)
}

// 桌面版自己的窗口布局（手机版没有这两项）。
const (
	keySidebarWidth  = "desktopSidebarWidth"  // 侧栏宽度（DIP，用户拖过才有）
	keySidebarHidden = "desktopSidebarHidden" // 侧栏收起来了（Ctrl+B）
)

// DefaultSidebarWidth 是侧栏没拖过时的宽度。
const DefaultSidebarWidth = 280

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

// keySessionSort 是侧栏会话列表的排序（桌面版自己的，每台电脑各设各的）：SessionSort 的值，没存过是最新回答。
const keySessionSort = "desktopSessionSort"

// SessionSort 是侧栏会话列表的排序。
type SessionSort string

// 三种排序（docs/desktop.md「界面」）。
const (
	SortReplied SessionSort = "replied" // 最新回答：按最后一次回答完的时间，新的在上
	SortCreated SessionSort = "created" // 发起时间：按发起的时间，新的在上
	SortManual  SessionSort = "manual"  // 手动排序：按核心记的位置（rank），大的在上
)

// SessionSort 是侧栏会话列表的排序，没存过或存的不认识时是最新回答。
func (s *Settings) SessionSort() SessionSort {
	if v := s.store.StringOr(keySessionSort, ""); SessionSort(v) == SortCreated || SessionSort(v) == SortManual {
		return SessionSort(v)
	}
	return SortReplied
}

// SetSessionSort 存侧栏会话列表的排序。
func (s *Settings) SetSessionSort(v SessionSort) {
	logSave(s.store.SetString(keySessionSort, string(v)))
}

// keyZoom 是界面缩放（桌面版自己的，手机版没有）：百分数，在系统的 DPI 缩放之上再乘它；没存过是 100。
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

// keyBusySendMode 是回复进行中发新消息的默认行为（跨端跨引擎统一）：queue（排队等待，默认）或 steer（立即插话）。
const keyBusySendMode = "busySendMode"

// BusySendMode 是回复进行中发新消息的默认行为。
type BusySendMode string

const (
	BusySendQueue BusySendMode = "queue" // 排队等待（默认）
	BusySendSteer BusySendMode = "steer" // 立即插话
)

// ParseBusySendMode 规整字符串为合法的 BusySendMode；不认识或为空时回退为 BusySendQueue。
func ParseBusySendMode(v string) BusySendMode {
	if BusySendMode(strings.TrimSpace(v)) == BusySendSteer {
		return BusySendSteer
	}
	return BusySendQueue
}

// BusySendMode 返回回复进行中发新消息的默认行为，没存过或存的不认识时是排队等待。
func (s *Settings) BusySendMode() BusySendMode {
	return ParseBusySendMode(s.store.StringOr(keyBusySendMode, ""))
}

// SetBusySendMode 存回复进行中发新消息的默认行为。
func (s *Settings) SetBusySendMode(v BusySendMode) error {
	return s.store.SetString(keyBusySendMode, string(ParseBusySendMode(string(v))))
}
