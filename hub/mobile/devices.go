package mobile

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/hub/host"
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
	HostKey    string `json:"host_key,omitempty"`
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
	CodexRelay  string `json:"codex_relay,omitempty"`
	CodexUsed   int    `json:"codex_used"`
}

func (c *Core) deviceInfo(x sshlink.Host, now time.Time) DeviceInfo {
	original := x
	original.CustomName = ""
	dh := c.hub.DefaultHarness(x.ID)
	d := DeviceInfo{ID: x.ID, Name: x.Name(), CustomName: x.CustomName, Original: original.Name(), Target: x.Target,
		Home: x.Home, DefaultCwd: x.DefaultCwd, Via: x.Via, Hostname: x.Hostname, Key: x.Key, HostKey: x.HostKey, Fingerprint: x.Fingerprint(), Off: x.Off,
		DefaultHarness: dh, Used: -1, ClaudeUsed: -1, AgyUsed: -1, CodexUsed: -1}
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
	d.CodexRelay, d.CodexUsed = readQuota(sessionproto.HarnessCodex)
	switch dh {
	case sessionproto.HarnessAgy:
		d.Relay, d.Used = d.AgyRelay, d.AgyUsed
	case sessionproto.HarnessCodex:
		d.Relay, d.Used = d.CodexRelay, d.CodexUsed
	default:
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
	deviceAddParams struct {
		Target   string `json:"target"`
		Via      string `json:"via,omitempty"`
		Home     string `json:"home"`
		Hostname string `json:"hostname,omitempty"`
		HostKey  string `json:"host_key,omitempty"`
		Key      string `json:"key,omitempty"`
		Claude   string `json:"claude,omitempty"`
		Agy      string `json:"agy,omitempty"`
		Codex    string `json:"codex,omitempty"`
		System   string `json:"system,omitempty"`
	}
	deviceSetViaParams struct {
		ID      string `json:"id"`
		Via     string `json:"via"`
		Target  string `json:"target"`
		HostKey string `json:"host_key,omitempty"`
		Key     string `json:"key,omitempty"`
	}
	deviceHostKeyParams struct {
		ID      string `json:"id"`
		HostKey string `json:"host_key"`
	}
	deviceClearKeyParams struct {
		Key string `json:"key"`
	}
	cwdParams struct {
		ID   string `json:"id"`
		Path string `json:"path"`
	}
	deviceSetHarnessParams struct {
		ID      string `json:"id"`
		Harness string `json:"harness"`
		IfUnset bool   `json:"if_unset,omitempty"`
	}
	prefsParams struct {
		Dark                 optBool `json:"dark"`
		AutoLoadRemoteImages *bool   `json:"auto_load_remote_images,omitempty"`
		AutoUpdateCheck      *bool   `json:"auto_update_check,omitempty"`
		UpdateCheckedAt      *int64  `json:"update_checked_at,omitempty"`
		UpdateNotified       *int    `json:"update_notified,omitempty"`
	}
	pinsImportParams struct {
		Pins []string `json:"pins"`
	}
)

// optBool 区分 JSON 字段未提供、显式 null（清空该键）与显式 bool 值，供三态 dark 使用。
type optBool struct {
	set bool
	val *bool
}

func (o *optBool) UnmarshalJSON(data []byte) error {
	o.set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		o.val = nil
		return nil
	}
	var b bool
	if err := json.Unmarshal(data, &b); err != nil {
		return err
	}
	o.val = &b
	return nil
}

// CwdCheck 是 device.checkcwd 的结果。Path 是换成绝对路径的目录；Problem 是进不去的原因（输入框留着让改）；
// Unchecked 是核对不了的原因（连不上），Off 是「连接」关着：这两种界面问仍然保存还是取消。都没有时进得去，已经存好。
type CwdCheck struct {
	Path      string `json:"path"`
	Problem   string `json:"problem"`
	Unchecked string `json:"unchecked"`
	Off       bool   `json:"off"`
}

// DeviceCheck 是 device.check 的结果：连上时给出探测摘要、最新主机信息与设备投影，指纹变了时给出新公钥与指纹。
type DeviceCheck struct {
	Summary        string  `json:"summary,omitempty"`
	Hostname       string  `json:"hostname,omitempty"`
	Home           string  `json:"home,omitempty"`
	Claude         string  `json:"claude,omitempty"`
	Agy            string  `json:"agy,omitempty"`
	Codex          string  `json:"codex,omitempty"`
	System         string  `json:"system,omitempty"`
	HostKey        string  `json:"host_key,omitempty"`
	Fingerprint    string  `json:"fingerprint,omitempty"`
	MatchedKey     string  `json:"matched_key,omitempty"`
	HostKeyChanged bool    `json:"host_key_changed,omitempty"`
	Device         *Device `json:"device,omitempty"`
}

// Prefs 是由中枢统一保存的用户偏好（外加只读的当前排序，写排序走 sort）。
type Prefs struct {
	Dark                 *bool  `json:"dark"`
	AutoLoadRemoteImages bool   `json:"auto_load_remote_images"`
	AutoUpdateCheck      bool   `json:"auto_update_check"`
	UpdateCheckedAt      int64  `json:"update_checked_at"`
	UpdateNotified       int    `json:"update_notified"`
	SessionSort          string `json:"session_sort"`
}

// PinsReply 是 pins.list 的结果。
type PinsReply struct {
	Pins []string `json:"pins"`
}

func init() {
	// devices 是设置里的各台（只读）；settings.open 在打开设置时让各台还没读过的账号、额度读一遍（首页那一行右边要写）。
	reading("devices", func(c *Core, _ none) (any, error) {
		out := []DeviceInfo{}
		now := c.Now()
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
	onLoop("device.setharness", func(c *Core, p deviceSetHarnessParams) (any, error) {
		if _, found := c.hub.Host(p.ID); !found && p.ID != settings.Local {
			return nil, locales.Err(locales.MobileDeviceGone)
		}
		if p.IfUnset && c.hub.HasDefaultHarness(p.ID) {
			return ok, nil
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
			if p.ID != settings.Local {
				return nil, locales.Err(locales.MobileDeviceGone)
			}
			x = sshlink.Host{ID: settings.Local}
		}
		if problem := sshlink.NameProblem(p.Name, c.hub.OtherNames(p.ID)); problem != "" {
			return nil, locales.Err(func() string { return problem })
		}
		x.CustomName = strings.TrimSpace(p.Name)
		return ok, c.hub.UpdateHost(x)
	})
	blocking("device.add", func(c *Core, p deviceAddParams) (any, error) { return c.addDevice(p) })
	blocking("device.setkey", func(c *Core, p deviceKeyParams) (any, error) { return c.setDeviceKey(p) })
	blocking("device.setvia", func(c *Core, p deviceSetViaParams) (any, error) { return c.setDeviceVia(p) })
	onLoop("device.trust_hostkey", func(c *Core, p deviceHostKeyParams) (any, error) { return c.trustDeviceHostKey(p) })
	blocking("device.clear_key", func(c *Core, p deviceClearKeyParams) (any, error) { return c.clearDeviceKey(p) })
	blocking("device.check", func(c *Core, p idParams) (any, error) { return c.checkDevice(p.ID) })
	blocking("device.checkcwd", func(c *Core, p cwdParams) (any, error) { return c.checkCwd(p) })
	onLoop("device.setcwd", func(c *Core, p cwdParams) (any, error) {
		x, found := c.hub.Host(p.ID)
		if !found {
			if p.ID != settings.Local {
				return nil, locales.Err(locales.MobileDeviceGone)
			}
			x = sshlink.Host{ID: settings.Local, CustomName: c.hub.Settings().LocalName()}
		}
		cwd, valid := hub.NormalizeCwd(p.Path, x.Home)
		if !valid {
			return nil, locales.Err(locales.MobileCwdNotAbsolute)
		}
		x.DefaultCwd = cwd
		return ok, c.hub.UpdateHost(x)
	})
	reading("prefs", func(c *Core, _ none) (any, error) {
		return c.prefs(), nil
	})
	onLoop("prefs.set", func(c *Core, p prefsParams) (any, error) {
		return ok, c.setPrefs(p)
	})
	reading("pins.list", func(c *Core, _ none) (any, error) {
		return PinsReply{Pins: c.hub.PinnedKeys()}, nil
	})
	onLoop("pins.import", func(c *Core, p pinsImportParams) (any, error) {
		return ok, c.hub.SyncPins(p.Pins)
	})
}

func (c *Core) hasDirectKey(key string) bool {
	if key == "" || key == sshlink.KeyZeta {
		return true
	}
	if c.hasKey != nil {
		return c.hasKey(key)
	}
	return c.auth != nil && c.auth.has(key)
}

func (c *Core) dropDirectKey(key string) {
	if key == "" || key == sshlink.KeyZeta {
		return
	}
	if c.dropKey != nil {
		c.dropKey(key)
	} else if c.links != nil {
		c.links.DropKey(key)
	}
}

func (c *Core) clearHostsKey(key string) error {
	var (
		closes    []func()
		updateErr error
	)
	c.Do(func() {
		for _, x := range slices.Clone(c.hub.Hosts()) {
			if x.Via == sshlink.ViaDirect && x.Key == key {
				x.Key = ""
				closeMasters, err := c.hub.PrepareUpdateHost(x)
				if closeMasters != nil {
					closes = append(closes, closeMasters)
				}
				if err != nil && updateErr == nil {
					updateErr = err
				}
			}
		}
	})
	for _, fn := range closes {
		fn()
	}
	return updateErr
}

func (c *Core) validateViaTarget(via, target, hostKey, key string) (string, string, error) {
	if via == sshlink.ViaDebian {
		if !sshlink.ValidOpenSSH(target) {
			return "", "", locales.Err(locales.HostProbeBadTarget)
		}
		return "", "", nil
	}
	if _, valid := sshlink.ParseTarget(target); !valid {
		return "", "", locales.Err(locales.HostProbeBadTarget)
	}
	if hostKey != "" {
		if sshlink.ParseHostKey(hostKey) == nil {
			return "", "", locales.Err(locales.SshInvalidAcceptHostKey)
		}
	}
	if !c.hasDirectKey(key) {
		return "", "", locales.Err(locales.SshImportedKeyInvalid)
	}
	return hostKey, key, nil
}

func (c *Core) addDevice(p deviceAddParams) (AddReply, error) {
	via := p.Via
	if via != sshlink.ViaDebian {
		via = sshlink.ViaDirect
	}
	target := strings.TrimSpace(p.Target)
	home := strings.TrimSpace(p.Home)
	if home == "" || !strings.HasPrefix(home, "/") {
		return AddReply{}, locales.Err(locales.MobileCwdNotAbsolute)
	}
	hostKey, key, err := c.validateViaTarget(via, target, strings.TrimSpace(p.HostKey), strings.TrimSpace(p.Key))
	if err != nil {
		return AddReply{}, err
	}
	f := host.Found{
		Home:       path.Clean(home),
		Hostname:   strings.TrimSpace(p.Hostname),
		HostKey:    hostKey,
		Claude:     strings.TrimSpace(p.Claude),
		Agy:        strings.TrimSpace(p.Agy),
		Codex:      strings.TrimSpace(p.Codex),
		System:     strings.TrimSpace(p.System),
		MatchedKey: key,
	}
	var (
		x      sshlink.Host
		dev    Device
		addErr error
	)
	c.Do(func() {
		x, addErr = c.hub.AddHostVia(target, via, key, f)
		if addErr == nil {
			dev = c.device(x)
		}
	})
	if addErr != nil {
		return AddReply{}, addErr
	}
	return AddReply{OK: true, ID: x.ID, Device: dev}, nil
}

func (c *Core) setDeviceKey(p deviceKeyParams) (any, error) {
	var (
		cur   sshlink.Host
		found bool
	)
	c.Do(func() {
		cur, found = c.hub.Host(p.ID)
	})
	if !found || p.ID == settings.Local {
		return nil, locales.Err(locales.MobileDeviceGone)
	}
	key := strings.TrimSpace(p.Key)
	if !c.hasDirectKey(key) {
		return nil, locales.Err(locales.SshImportedKeyInvalid)
	}
	if cur.Via != sshlink.ViaDirect || cur.Key == key {
		return ok, nil
	}
	var (
		closeMasters func()
		saveErr      error
	)
	c.Do(func() {
		x, still := c.hub.Host(p.ID)
		if !still || p.ID == settings.Local {
			saveErr = locales.Err(locales.MobileDeviceGone)
			return
		}
		if x.Via != sshlink.ViaDirect || x.Key == key {
			return
		}
		x.Key = key
		closeMasters, saveErr = c.hub.PrepareUpdateHost(x)
	})
	if closeMasters != nil {
		closeMasters()
	}
	if saveErr != nil {
		return nil, saveErr
	}
	return ok, nil
}

func (c *Core) setDeviceVia(p deviceSetViaParams) (any, error) {
	via := p.Via
	if via != sshlink.ViaDebian && via != sshlink.ViaDirect {
		return nil, locales.Err(locales.HostProbeBadTarget)
	}
	var found bool
	c.Do(func() {
		_, found = c.hub.Host(p.ID)
	})
	if !found || p.ID == settings.Local {
		return nil, locales.Err(locales.MobileDeviceGone)
	}
	target := strings.TrimSpace(p.Target)
	hostKey, key, err := c.validateViaTarget(via, target, strings.TrimSpace(p.HostKey), strings.TrimSpace(p.Key))
	if err != nil {
		return nil, err
	}
	var (
		closeMasters func()
		saveErr      error
	)
	c.Do(func() {
		x, still := c.hub.Host(p.ID)
		if !still || p.ID == settings.Local {
			saveErr = locales.Err(locales.MobileDeviceGone)
			return
		}
		if c.hub.Working(p.ID) {
			saveErr = locales.Err(locales.AccountsOwnBusy)
			return
		}
		x.Via = via
		x.Target = target
		x.HostKey = hostKey
		x.Key = key
		closeMasters, saveErr = c.hub.PrepareUpdateHost(x)
	})
	if closeMasters != nil {
		closeMasters()
	}
	if saveErr != nil {
		return nil, saveErr
	}
	return ok, nil
}

func (c *Core) trustDeviceHostKey(p deviceHostKeyParams) (any, error) {
	x, found := c.hub.Host(p.ID)
	if !found || p.ID == settings.Local {
		return nil, locales.Err(locales.MobileDeviceGone)
	}
	hostKey := strings.TrimSpace(p.HostKey)
	if hostKey == "" || sshlink.ParseHostKey(hostKey) == nil {
		return nil, locales.Err(locales.SshInvalidAcceptHostKey)
	}
	if x.Via != sshlink.ViaDirect || x.HostKey == hostKey {
		return ok, nil
	}
	x.HostKey = hostKey
	return ok, c.hub.UpdateHost(x)
}

func (c *Core) clearDeviceKey(p deviceClearKeyParams) (any, error) {
	key := strings.TrimSpace(p.Key)
	if key == "" || key == sshlink.KeyZeta {
		return ok, nil
	}
	c.dropDirectKey(key)
	if err := c.clearHostsKey(key); err != nil {
		return nil, err
	}
	return ok, nil
}

func (c *Core) checkDevice(id string) (DeviceCheck, error) {
	var (
		x     sshlink.Host
		found bool
	)
	c.Do(func() {
		x, found = c.hub.Host(id)
	})
	if !found || id == settings.Local {
		return DeviceCheck{}, locales.Err(locales.MobileDeviceGone)
	}
	f, err := c.hub.ProbeVia(x.Target, x.Via, x.HostKey, x.Key)
	if err != nil {
		return checkProbeError(err)
	}
	var (
		dev     Device
		matched string
		saveErr error
	)
	c.Do(func() {
		dev, matched, saveErr = c.applyCheckRefresh(id, f)
	})
	if saveErr != nil {
		return DeviceCheck{}, saveErr
	}
	return DeviceCheck{
		Summary:     f.Summary(),
		Hostname:    f.Hostname,
		Home:        f.Home,
		Claude:      f.Claude,
		Agy:         f.Agy,
		Codex:       f.Codex,
		System:      f.System,
		HostKey:     f.HostKey,
		Fingerprint: sshlink.Fingerprint(f.HostKey),
		MatchedKey:  matched,
		Device:      &dev,
	}, nil
}

func checkProbeError(err error) (DeviceCheck, error) {
	var changed *sshlink.HostKeyChangedError
	if errors.As(err, &changed) {
		return DeviceCheck{
			HostKey:        changed.Seen,
			Fingerprint:    sshlink.Fingerprint(changed.Seen),
			HostKeyChanged: true,
		}, nil
	}
	return DeviceCheck{}, err
}

func (c *Core) applyCheckRefresh(id string, f host.Found) (Device, string, error) {
	cur, still := c.hub.Host(id)
	if !still || id == settings.Local {
		return Device{}, "", locales.Err(locales.MobileDeviceGone)
	}
	updated, changed := refreshHostMetadata(cur, f)
	var saveErr error
	if changed {
		cur = updated
		saveErr = c.hub.UpdateHost(cur)
	}
	matched := ""
	if cur.Via == sshlink.ViaDirect {
		matched = cmp.Or(cur.Key, f.MatchedKey)
		if cur.Key == "" && f.MatchedKey != "" {
			if err := c.hub.SetHostMatchedKey(cur.ID, f.MatchedKey); err != nil && saveErr == nil {
				saveErr = err
			}
			if latest, ok := c.hub.Host(id); ok {
				cur = latest
			}
		}
	}
	return c.device(cur), matched, saveErr
}

func refreshHostMetadata(cur sshlink.Host, f host.Found) (sshlink.Host, bool) {
	changed := false
	if f.Home != "" && f.Home != cur.Home {
		oldHome := cur.Home
		cur.Home = f.Home
		if cur.DefaultCwd == oldHome || cur.DefaultCwd == "" {
			cur.DefaultCwd = f.Home
		}
		changed = true
	}
	if f.Hostname != "" && f.Hostname != cur.Hostname {
		cur.Hostname = f.Hostname
		changed = true
	}
	return cur, changed
}

func (c *Core) prefs() Prefs {
	s := c.hub.Settings()
	var dark *bool
	if v, set := s.Dark(); set {
		dark = &v
	}
	var checkedAt int64
	if t := s.UpdateCheckedAt(); !t.IsZero() {
		checkedAt = t.UnixMilli()
	}
	return Prefs{
		Dark:                 dark,
		AutoLoadRemoteImages: s.AutoLoadRemoteImages(),
		AutoUpdateCheck:      s.AutoUpdateCheck(),
		UpdateCheckedAt:      checkedAt,
		UpdateNotified:       s.UpdateNotified(),
		SessionSort:          string(s.SessionSort()),
	}
}

func (c *Core) setPrefs(p prefsParams) error {
	s := c.hub.Settings()
	if p.Dark.set {
		if err := s.SetDark(p.Dark.val); err != nil {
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
	return nil
}

func (c *Core) refreshDeviceAll(id string) {
	for _, h := range harnessdef.All {
		c.refreshDeviceHarness(id, h.Name())
	}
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
	changed := false
	if _, ok := acct.State(); !ok && acct.Working() == "" {
		acct.Refresh()
		changed = true
	}
	if _, ok := q.Snapshot(); !ok && !q.Refreshing() {
		q.Refresh(false)
		changed = true
	}
	if changed {
		c.accountsSeq++
	}
}

// probeDir 查设备 p.ID 并规整目录 p.Path，在非短路情形下经 DirCheck 核对进不进得去。
// skipIfDefault 为真且规整后的目录未改（等于设备当前 DefaultCwd）时直接通过且 needsSave 为 false。
func (c *Core) probeDir(p cwdParams, skipIfDefault bool) (out CwdCheck, needsSave bool, err error) {
	var (
		x     sshlink.Host
		found bool
		check func(string) dirpicker.CheckResult
	)
	c.Do(func() {
		x, found = c.hub.Host(p.ID)
		if found {
			check = c.hub.DirCheck(p.ID)
		}
	})
	if !found {
		return CwdCheck{}, false, locales.Err(locales.MobileDeviceGone)
	}
	cwd, valid := hub.NormalizeCwd(p.Path, x.Home)
	if !valid {
		return CwdCheck{}, false, locales.Err(locales.MobileCwdNotAbsolute)
	}
	out = CwdCheck{Path: cwd}
	if skipIfDefault && cwd == x.DefaultCwd {
		return out, false, nil
	}
	if x.Off {
		out.Off = true
		return out, false, nil
	}
	res := check(cwd)
	out.Problem = res.Problem
	out.Unchecked = res.Unchecked
	out.Off = res.Off
	return out, out.Problem == "" && out.Unchecked == "" && !out.Off, nil
}

// checkCwd 把默认工作目录改成 p.Path（同桌面版）：先到那台设备上看进不进得去，进得去才存；进不去时答原因、不存；
// 连不上或「连接」关着时答核对不了，不存，由界面问仍然保存（device.setcwd）还是取消。没改时直接答进得去。
func (c *Core) checkCwd(p cwdParams) (CwdCheck, error) {
	out, save, err := c.probeDir(p, true)
	if err != nil || !save {
		return out, err
	}
	var saveErr error
	c.Do(func() {
		if cur, ok := c.hub.Host(p.ID); ok {
			cur.DefaultCwd = out.Path
			saveErr = c.hub.UpdateHost(cur)
		}
	})
	return out, saveErr
}
