package mobile

import (
	"path"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

// 设置首页的设备一组、设备页（改名、默认工作目录）和「常规」（见 docs/ios.md「设置」）。连接开关和删除是 mobile.go 的
// connect、remove。

// DeviceInfo 是设置里的一台设备：设备页要的全部，和首页那一行右边写的（额度已用比例或在用的中转）。
type DeviceInfo struct {
	ID string `json:"id"`
	// Name 是界面上的名字；CustomName 是用户起的（没起是空），Original 是没起名字时的名字（改名框的占位）。
	Name       string `json:"name"`
	CustomName string `json:"custom_name"`
	Original   string `json:"original"`
	Target     string `json:"target"`
	Home       string `json:"home"`
	DefaultCwd string `json:"default_cwd"`
	Via        string `json:"via"`
	Hostname   string `json:"hostname"`
	Key        string `json:"key"`
	// Fingerprint 是记下的主机指纹。
	Fingerprint    string `json:"fingerprint"`
	Off            bool   `json:"off"`
	DefaultHarness string `json:"default_harness"`
	// Relay 是在用的中转名（这时不写额度）；Used 是最要紧的额度窗口用了百分之几，没有数、不显示额度时是 -1。
	Relay       string `json:"relay"`
	Used        int    `json:"used"`
	ClaudeRelay string `json:"claude_relay,omitempty"`
	ClaudeUsed  int    `json:"claude_used"`
	AgyRelay    string `json:"agy_relay,omitempty"`
	AgyUsed     int    `json:"agy_used"`
}

func (c *Core) deviceInfo(x sshlink.Host, now time.Time) DeviceInfo {
	original := x
	original.CustomName = ""
	dh := c.hub.DefaultHarness(x.ID)
	d := DeviceInfo{ID: x.ID, Name: x.Name(), CustomName: x.CustomName, Original: original.Name(), Target: x.Target,
		Home: x.Home, DefaultCwd: x.DefaultCwd, Via: x.Via, Hostname: x.Hostname, Key: x.Key, Fingerprint: x.Fingerprint(), Off: x.Off,
		DefaultHarness: dh, Used: -1, ClaudeUsed: -1, AgyUsed: -1}
	r := c.hub.Remote(x.ID)
	if r == nil {
		return d
	}
	readQuota := func(h string) (string, int) {
		q := r.QuotaFor(h)
		relay := q.Relay()
		used := -1
		if s, ok := q.Snapshot(); ok && relay == "" && q.Shown() {
			if s = s.At(now); !s.Unavailable {
				if w, ok := s.Headline(); ok {
					used = w.Percent()
				}
			}
		}
		return relay, used
	}
	d.ClaudeRelay, d.ClaudeUsed = readQuota(sessionproto.HarnessClaude)
	d.AgyRelay, d.AgyUsed = readQuota(sessionproto.HarnessAgy)
	if dh == sessionproto.HarnessAgy {
		d.Relay, d.Used = d.AgyRelay, d.AgyUsed
	} else {
		d.Relay, d.Used = d.ClaudeRelay, d.ClaudeUsed
	}
	return d
}

type (
	deviceRenameParams struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	deviceKeyParams struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	cwdParams struct {
		ID   string `json:"id"`
		Path string `json:"path"`
	}
	prefsParams struct {
		AutoLoadRemoteImages bool `json:"auto_load_remote_images"`
	}
	devicesSyncParams struct {
		Hosts string `json:"hosts"`
	}
	settingsSyncParams struct {
		Backend              *string   `json:"backend,omitempty"`
		PaneAll              *bool     `json:"pane_all,omitempty"`
		SessionSort          *string   `json:"session_sort,omitempty"`
		DarkSet              bool      `json:"dark_set,omitempty"`
		Dark                 *bool     `json:"dark,omitempty"`
		AutoLoadRemoteImages *bool     `json:"auto_load_remote_images,omitempty"`
		AutoUpdateCheck      *bool     `json:"auto_update_check,omitempty"`
		UpdateCheckedAt      *int64    `json:"update_checked_at,omitempty"`
		UpdateNotified       *int      `json:"update_notified,omitempty"`
		RemoteClaude         *[]string `json:"remote_claude,omitempty"`
		PinnedSessions       *[]string `json:"pinned_sessions,omitempty"`
	}
)

// CwdCheck 是 device.checkcwd 的结果。Path 是换成绝对路径的目录；Problem 是进不去的原因（输入框留着让改）；
// Unchecked 是核对不了的原因（连不上），Off 是「连接」关着：这两种界面问仍然保存还是取消。都没有时进得去，已经存好。
type CwdCheck struct {
	Path      string `json:"path"`
	Problem   string `json:"problem"`
	Unchecked string `json:"unchecked"`
	Off       bool   `json:"off"`
}

// Prefs 是「常规」里存在设置文件里的几项。
type Prefs struct {
	AutoLoadRemoteImages bool `json:"auto_load_remote_images"`
}

func init() {
	// devices 是设置里的各台（只读）；settings.open 在打开设置时让各台还没读过的账号、额度读一遍（首页那一行右边要写）。
	reading("devices", func(c *Core, _ none) (any, error) {
		out := []DeviceInfo{}
		now := time.Now()
		for _, x := range c.hub.Hosts() {
			out = append(out, c.deviceInfo(x, now))
		}
		return out, nil
	})
	onLoop("settings.open", func(c *Core, _ none) (any, error) {
		for _, x := range c.hub.Hosts() {
			c.refreshDeviceAll(x.ID)
		}
		return ok, nil
	})
	onLoop("device.setharness", func(c *Core, p deviceParams) (any, error) {
		if _, found := c.hub.Host(p.ID); !found && p.ID != settings.Local {
			return nil, locales.Err(locales.MobileDeviceGone)
		}
		if err := c.hub.SetDefaultHarness(p.ID, p.Harness); err != nil {
			return nil, err
		}
		c.refreshDeviceDefault(p.ID)
		return ok, nil
	})
	onLoop("device.rename", func(c *Core, p deviceRenameParams) (any, error) {
		x, found := c.hub.Host(p.ID)
		if !found {
			return nil, locales.Err(locales.MobileDeviceGone)
		}
		if problem := sshlink.NameProblem(p.Name, c.hub.OtherNames(p.ID)); problem != "" {
			return nil, locales.Err(func() string { return problem })
		}
		x.CustomName = strings.TrimSpace(p.Name)
		return ok, c.hub.UpdateHost(x)
	})
	onLoop("device.setkey", func(c *Core, p deviceKeyParams) (any, error) {
		x, found := c.hub.Host(p.ID)
		if !found || p.ID == settings.Local {
			return nil, locales.Err(locales.MobileDeviceGone)
		}
		key := strings.TrimSpace(p.Key)
		switch {
		case key == "", key == sshlink.KeyZeta:
		case c.auth != nil && c.auth.has(key):
		default:
			return nil, locales.Err(locales.SshImportedKeyInvalid)
		}
		if x.Via != sshlink.ViaDirect || x.Key == key {
			return ok, nil
		}
		x.Key = key
		return ok, c.hub.UpdateHost(x)
	})
	blocking("device.checkcwd", func(c *Core, p cwdParams) (any, error) { return c.checkCwd(p) })
	onLoop("device.setcwd", func(c *Core, p cwdParams) (any, error) {
		x, found := c.hub.Host(p.ID)
		if !found {
			return nil, locales.Err(locales.MobileDeviceGone)
		}
		cwd, valid := normalizeCwd(p.Path, x.Home)
		if !valid {
			return nil, locales.Err(locales.MobileCwdNotAbsolute)
		}
		x.DefaultCwd = cwd
		return ok, c.hub.UpdateHost(x)
	})
	reading("prefs", func(c *Core, _ none) (any, error) {
		return Prefs{AutoLoadRemoteImages: c.hub.Settings().AutoLoadRemoteImages()}, nil
	})
	onLoop("prefs.set", func(c *Core, p prefsParams) (any, error) {
		c.hub.Settings().SetAutoLoadRemoteImages(p.AutoLoadRemoteImages)
		return ok, nil
	})
	onLoop("devices.sync", func(c *Core, p devicesSyncParams) (any, error) {
		hosts := sshlink.DecodeHosts(p.Hosts)
		return ok, c.hub.SyncHosts(hosts)
	})
	onLoop("settings.sync", func(c *Core, p settingsSyncParams) (any, error) {
		return ok, c.syncSettings(p)
	})
}

func (c *Core) syncSettings(p settingsSyncParams) error {
	s := c.hub.Settings()
	refresh := false
	if p.Backend != nil {
		if err := s.SetBackend(*p.Backend); err != nil {
			return err
		}
		refresh = true
	}
	if p.PaneAll != nil {
		if err := s.SetPaneAll(*p.PaneAll); err != nil {
			return err
		}
		refresh = true
	}
	if p.SessionSort != nil {
		c.hub.SetSort(settings.SessionSort(*p.SessionSort))
	}
	if p.DarkSet {
		if err := s.SetDark(p.Dark); err != nil {
			return err
		}
	}
	if p.AutoLoadRemoteImages != nil {
		if err := s.SetAutoLoadRemoteImages(*p.AutoLoadRemoteImages); err != nil {
			return err
		}
	}
	if p.AutoUpdateCheck != nil {
		s.SetAutoUpdateCheck(*p.AutoUpdateCheck)
	}
	if p.UpdateCheckedAt != nil {
		s.SetUpdateCheckedAt(time.UnixMilli(*p.UpdateCheckedAt))
	}
	if p.UpdateNotified != nil {
		s.SetUpdateNotified(*p.UpdateNotified)
	}
	if p.RemoteClaude != nil {
		if err := s.Store().SetStrings("remoteClaude", *p.RemoteClaude); err != nil {
			return err
		}
	}
	if p.PinnedSessions != nil {
		if err := c.hub.SyncPins(*p.PinnedSessions); err != nil {
			return err
		}
	}
	if refresh {
		c.hub.Refresh()
	}
	return nil
}

func (c *Core) refreshDeviceAll(id string) {
	c.refreshDeviceHarness(id, sessionproto.HarnessClaude)
	c.refreshDeviceHarness(id, sessionproto.HarnessAgy)
}

func (c *Core) refreshDeviceDefault(id string) {
	c.refreshDeviceHarness(id, c.hub.DefaultHarness(id))
}

func (c *Core) refreshDeviceHarness(id, h string) {
	r := c.hub.Remote(id)
	if r == nil {
		return
	}
	acct, q := r.AccountsFor(h), r.QuotaFor(h)
	if _, ok := acct.State(); !ok && acct.Working() == "" {
		acct.Refresh()
	}
	if _, ok := q.Snapshot(); !ok && !q.Refreshing() {
		q.Refresh(false)
	}
}

// checkCwd 把默认工作目录改成 p.Path（同桌面版）：先到那台设备上看进不进得去，进得去才存；进不去时答原因、不存；
// 连不上或「连接」关着时答核对不了，不存，由界面问仍然保存（device.setcwd）还是取消。没改时直接答进得去。
func (c *Core) checkCwd(p cwdParams) (CwdCheck, error) {
	var x sshlink.Host
	var found bool
	var check func(string) (string, error)
	c.Do(func() {
		x, found = c.hub.Host(p.ID)
		check = c.hub.DirChecker(p.ID)
	})
	if !found {
		return CwdCheck{}, locales.Err(locales.MobileDeviceGone)
	}
	cwd, valid := normalizeCwd(p.Path, x.Home)
	if !valid {
		return CwdCheck{}, locales.Err(locales.MobileCwdNotAbsolute)
	}
	out := CwdCheck{Path: cwd}
	if cwd == x.DefaultCwd {
		return out, nil
	}
	if x.Off {
		out.Off = true
		return out, nil
	}
	problem, err := check(cwd)
	switch {
	case err != nil:
		out.Unchecked = sshlink.Describe(err)
	case problem != "":
		out.Problem = problem
	default:
		var saveErr error
		c.Do(func() {
			if cur, ok := c.hub.Host(p.ID); ok {
				cur.DefaultCwd = cwd
				saveErr = c.hub.UpdateHost(cur)
			}
		})
		return out, saveErr
	}
	return out, nil
}

// normalizeCwd 把输入的目录换成绝对路径：~ 换成家目录 home；不是绝对路径的不行（同桌面版）。
func normalizeCwd(text, home string) (string, bool) {
	p := strings.TrimSpace(text)
	switch {
	case p == "~":
		p = home
	case strings.HasPrefix(p, "~/"):
		p = home + p[1:]
	case !strings.HasPrefix(p, "/"):
		return "", false
	}
	return path.Clean(p), true
}
