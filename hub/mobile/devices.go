package mobile

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

type (
	deviceRenameParams struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	deviceKeyParams struct {
		ID  string `json:"id"`
		Key string `json:"key"`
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
	}
	prefsParams struct {
		Dark                 optBool `json:"dark"`
		AutoLoadRemoteImages *bool   `json:"auto_load_remote_images,omitempty"`
		BusySendMode         *string `json:"busy_send_mode,omitempty"`
		WrapLines            *bool   `json:"wrap_lines,omitempty"`
	}
	pinsImportParams struct {
		Pins []string `json:"pins"`
	}
	hostKeyFetchParams struct {
		Target string `json:"target"`
	}
	probeParams struct {
		Target   string `json:"target"`
		Expected string `json:"expected,omitempty"`
		Key      string `json:"key,omitempty"`
	}
)

const (
	probeTokenTTL  = 10 * time.Minute
	maxProbeTokens = 32
)

// HostKeyReply 是 hostkey.fetch（两步 TOFU 第一步）的应答，仅包含远端主机公钥与 SHA-256 指纹，不触发认证。
type HostKeyReply struct {
	Target      string `json:"target"`
	HostKey     string `json:"host_key"`
	Fingerprint string `json:"fingerprint"`
	Algorithm   string `json:"algorithm"`
}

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

// Prefs 是由中枢统一保存的用户偏好（纯 Android 更新配置存于 Android 本地 zeta.xml，不经此下发）。
type Prefs struct {
	Dark                 *bool  `json:"dark"`
	AutoLoadRemoteImages bool   `json:"auto_load_remote_images"`
	BusySendMode         string `json:"busy_send_mode"`
	WrapLines            bool   `json:"wrap_lines"`
}

// PinsReply 是 pins.list 的结果。
type PinsReply struct {
	Pins []string `json:"pins"`
}

// ArchivedAutomationsReply 是 settings.archived_automations 的只读结果：展示 v1 迁入的历史归档自动化（始终禁用，绝不执行）。
type ArchivedAutomationsReply struct {
	ScheduledTasks []settings.ArchivedAutomation `json:"scheduled_tasks"`
	NotifyRules    []settings.ArchivedAutomation `json:"notify_rules"`
}

func init() {
	onLoop("settings.open", func(c *Core, _ none) (any, error) {
		for _, x := range c.hub.Hosts() {
			c.refreshDeviceAll(x.ID)
		}
		return ok, nil
	})
	reading("settings.archived_automations", func(c *Core, _ none) (any, error) {
		s := c.hub.Settings()
		tasks := s.ArchivedScheduledTasks()
		if tasks == nil {
			tasks = []settings.ArchivedAutomation{}
		}
		rules := s.ArchivedNotifyRules()
		if rules == nil {
			rules = []settings.ArchivedAutomation{}
		}
		return ArchivedAutomationsReply{ScheduledTasks: tasks, NotifyRules: rules}, nil
	})
	blocking("device.setharness", func(c *Core, p deviceSetHarnessParams) (any, error) {
		val, err := sessionproto.ParseHarness(p.Harness)
		if err != nil {
			return nil, err
		}
		if _, err := c.setCoreSettings(p.ID, sessionproto.CoreSettingsPatch{DefaultHarness: &val}, func() { c.refreshDeviceDefault(p.ID) }); err != nil {
			return nil, err
		}
		return ok, nil
	})
	onLoop("device.rename", func(c *Core, p deviceRenameParams) (any, error) {
		if _, found := c.hub.Host(p.ID); !found {
			return nil, locales.Err(locales.MobileDeviceGone)
		}
		if problem := sshlink.NameProblem(p.Name, c.hub.OtherNames(p.ID)); problem != "" {
			return nil, locales.Err(func() string { return problem })
		}
		return ok, c.hub.RenameHost(p.ID, p.Name)
	})
	blocking("hostkey.fetch", func(c *Core, p hostKeyFetchParams) (any, error) { return c.fetchHostKey(p) })
	blocking("probe", func(c *Core, p probeParams) (any, error) { return c.probe(p) })
	blocking("device.setkey", func(c *Core, p deviceKeyParams) (any, error) { return c.setDeviceKey(p) })
	onLoop("device.trust_hostkey", func(c *Core, p deviceHostKeyParams) (any, error) { return c.trustDeviceHostKey(p) })
	blocking("device.clear_key", func(c *Core, p deviceClearKeyParams) (any, error) { return c.clearDeviceKey(p) })
	blocking("device.check", func(c *Core, p idParams) (any, error) { return c.checkDevice(p.ID) })
	blocking("device.setcwd", func(c *Core, p cwdParams) (any, error) {
		var (
			x     sshlink.Host
			found bool
		)
		c.Do(func() { x, found = c.hub.Host(p.ID) })
		if !found {
			return nil, locales.Err(locales.MobileDeviceGone)
		}
		var cwd string
		if strings.TrimSpace(p.Path) != "" {
			var valid bool
			cwd, valid = hub.NormalizeCwd(p.Path, x.Home)
			if !valid {
				return nil, locales.Err(locales.MobileCwdNotAbsolute)
			}
		}
		if _, err := c.writeCoreSettings(p.ID, sessionproto.CoreSettingsPatch{DefaultCwd: &cwd}, nil); err != nil {
			return nil, err
		}
		return ok, nil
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
	if c.keys == nil {
		return false
	}
	ids, err := c.keys.ImportedIDs()
	return err == nil && slices.Contains(ids, key)
}

func (c *Core) dropDirectKey(key string) {
	if key == "" || key == sshlink.KeyZeta {
		return
	}
	if c.keys != nil {
		c.keys.DropKey(key)
	}
}

func (c *Core) clearHostsKey(key string) error {
	var updateErr error
	c.Do(func() {
		for _, x := range c.hub.Hosts() {
			if x.Key == key {
				x.Key = ""
				if err := c.hub.UpdateHost(x); err != nil && updateErr == nil {
					updateErr = err
				}
			}
		}
	})
	return updateErr
}

func (c *Core) fetchHostKey(p hostKeyFetchParams) (HostKeyReply, error) {
	target := strings.TrimSpace(p.Target)
	if target == "" {
		return HostKeyReply{}, &sshlink.Error{Code: sshlink.CodeBadDirectTarget}
	}
	ctx, cancel := context.WithTimeout(context.Background(), sshlink.ProbeTimeout)
	defer cancel()
	info, err := c.hub.FetchHostKey(ctx, target)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return HostKeyReply{}, &sshlink.Error{Code: sshlink.CodeTimeout, Arg: sshlink.DisplayTarget(target)}
		}
		return HostKeyReply{}, err
	}
	if strings.TrimSpace(info.HostKey) == "" || strings.TrimSpace(info.Fingerprint) == "" {
		return HostKeyReply{}, &sshlink.Error{Code: sshlink.CodeMissingHostKey, Arg: sshlink.DisplayTarget(target)}
	}
	return HostKeyReply{
		Target:      target,
		HostKey:     info.HostKey,
		Fingerprint: info.Fingerprint,
		Algorithm:   info.Algorithm,
	}, nil
}

func (c *Core) probeVerified(target, expected, key string) (host.Found, error) {
	expected = strings.TrimSpace(expected)
	if expected == "" {
		return host.Found{}, &sshlink.Error{Code: sshlink.CodeMissingHostKey, Arg: sshlink.DisplayTarget(target)}
	}
	if sshlink.ParseHostKey(expected) == nil {
		return host.Found{}, &sshlink.Error{Code: sshlink.CodeCorruptHostKey}
	}
	// 拨号、多批认证与 45s 探测命令各自已有超时，此处不再叠加总超时以免提前截断。
	found, err := c.hub.ProbeVerified(context.Background(), target, expected, key)
	if errors.Is(err, context.DeadlineExceeded) {
		return host.Found{}, &sshlink.Error{Code: sshlink.CodeTimeout, Arg: sshlink.DisplayTarget(target)}
	}
	return found, err
}

func (c *Core) pruneProbesLocked(now time.Time) {
	for tok, p := range c.probes {
		if p.at.IsZero() || !now.Before(p.at.Add(probeTokenTTL)) {
			delete(c.probes, tok)
		}
	}
}

func (c *Core) storeProbeLocked(token string, p probed, now time.Time) {
	c.pruneProbesLocked(now)
	for len(c.probes) >= maxProbeTokens {
		var oldestTok string
		var oldestAt time.Time
		for tok, cur := range c.probes {
			if oldestTok == "" || cur.at.Before(oldestAt) || (cur.at.Equal(oldestAt) && tok < oldestTok) {
				oldestTok = tok
				oldestAt = cur.at
			}
		}
		delete(c.probes, oldestTok)
	}
	p.at = now
	c.probes[token] = p
}

func (c *Core) probe(p probeParams) (Probed, error) {
	target := strings.TrimSpace(p.Target)
	if target == "" {
		return Probed{}, &sshlink.Error{Code: sshlink.CodeBadDirectTarget}
	}
	f, err := c.probeVerified(target, p.Expected, p.Key)
	if err != nil {
		return probeError(err)
	}
	matched := cmp.Or(strings.TrimSpace(p.Key), f.MatchedKey)
	token := sshlink.NewID()
	now := time.Now()
	c.mu.Lock()
	c.storeProbeLocked(token, probed{target: target, key: matched, found: f}, now)
	c.mu.Unlock()
	return probedFromFound(f, token, matched, nil), nil
}

func (c *Core) setDeviceKey(p deviceKeyParams) (any, error) {
	var (
		cur   sshlink.Host
		found bool
	)
	c.Do(func() {
		cur, found = c.hub.Host(p.ID)
	})
	if !found {
		return nil, locales.Err(locales.MobileDeviceGone)
	}
	key := strings.TrimSpace(p.Key)
	if !c.hasDirectKey(key) {
		return nil, locales.Err(locales.SshImportedKeyInvalid)
	}
	if cur.Key == key {
		return ok, nil
	}
	var saveErr error
	c.Do(func() {
		x, still := c.hub.Host(p.ID)
		if !still {
			saveErr = locales.Err(locales.MobileDeviceGone)
			return
		}
		if x.Key == key {
			return
		}
		x.Key = key
		saveErr = c.hub.UpdateHost(x)
	})
	if saveErr != nil {
		return nil, saveErr
	}
	return ok, nil
}

func (c *Core) trustDeviceHostKey(p deviceHostKeyParams) (any, error) {
	x, found := c.hub.Host(p.ID)
	if !found {
		return nil, locales.Err(locales.MobileDeviceGone)
	}
	hostKey := strings.TrimSpace(p.HostKey)
	if hostKey == "" || sshlink.ParseHostKey(hostKey) == nil {
		return nil, locales.Err(locales.SshInvalidAcceptHostKey)
	}
	if x.HostKey == hostKey {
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

func (c *Core) checkDevice(id string) (Probed, error) {
	var (
		x     sshlink.Host
		found bool
	)
	c.Do(func() {
		x, found = c.hub.Host(id)
	})
	if !found {
		return Probed{}, locales.Err(locales.MobileDeviceGone)
	}
	f, err := c.probeVerified(x.Target, x.HostKey, x.Key)
	if err != nil {
		return probeError(err)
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
		return Probed{}, saveErr
	}
	return probedFromFound(f, "", matched, &dev), nil
}

func (c *Core) applyCheckRefresh(id string, f host.Found) (Device, string, error) {
	cur, still := c.hub.Host(id)
	if !still {
		return Device{}, "", locales.Err(locales.MobileDeviceGone)
	}
	updated, changed := refreshHostMetadata(cur, f)
	var saveErr error
	if changed {
		cur = updated
		saveErr = c.hub.UpdateHost(cur)
	}
	matched := cmp.Or(cur.Key, f.MatchedKey)
	if cur.Key == "" && f.MatchedKey != "" {
		if err := c.hub.SetHostMatchedKey(cur.ID, f.MatchedKey); err != nil && saveErr == nil {
			saveErr = err
		}
		if latest, ok := c.hub.Host(id); ok {
			cur = latest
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

func (c *Core) setCoreSettings(id string, patch sessionproto.CoreSettingsPatch, after func()) (sessionproto.CoreSettings, error) {
	var found bool
	c.Do(func() {
		_, found = c.hub.Host(id)
	})
	if !found {
		return sessionproto.CoreSettings{}, locales.Err(locales.MobileDeviceGone)
	}
	return c.writeCoreSettings(id, patch, after)
}

func (c *Core) writeCoreSettings(id string, patch sessionproto.CoreSettingsPatch, after func()) (sessionproto.CoreSettings, error) {
	r, err := c.remote(id)
	if err != nil {
		return sessionproto.CoreSettings{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
	defer cancel()
	var finishWrite hub.FinishCoreSettings
	c.Do(func() { finishWrite = r.Settings.BeginWrite() })
	snap, err := r.Core.SetSettings(ctx, patch)
	if err != nil {
		return sessionproto.CoreSettings{}, err
	}
	c.Do(func() {
		var valid bool
		snap, valid = finishWrite(snap)
		if !valid {
			err = locales.Err(locales.MobileDeviceGone)
			return
		}
		if after != nil {
			after()
		}
	})
	return snap, err
}

func (c *Core) prefs() Prefs {
	s := c.hub.Settings()
	var dark *bool
	if v, set := s.Dark(); set {
		dark = &v
	}
	return Prefs{
		Dark:                 dark,
		AutoLoadRemoteImages: s.AutoLoadRemoteImages(),
		BusySendMode:         string(s.BusySendMode()),
		WrapLines:            s.WrapLines(),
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
	if p.WrapLines != nil {
		if err := s.SetWrapLines(*p.WrapLines); err != nil {
			return err
		}
	}
	if p.BusySendMode != nil {
		parsed := settings.ParseBusySendMode(*p.BusySendMode)
		prev := s.BusySendMode()
		err := s.SetBusySendMode(parsed)
		if parsed != prev {
			c.busySendRev++
		}
		if err != nil {
			return err
		}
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
