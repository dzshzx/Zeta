package mobile

import (
	"cmp"
	"errors"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

// LocalEnvParams 是设置本机 Debian 环境的强类型 JSON 参数（供 local.set_env 与 androidbridge init 共用）。
type LocalEnvParams struct {
	Rootfs      string `json:"rootfs"`
	User        string `json:"user"`
	UID         int    `json:"uid"`
	GID         int    `json:"gid"`
	Home        string `json:"home"`
	DefaultCwd  string `json:"default_cwd,omitempty"`
	BusyBox     string `json:"busybox,omitempty"`
	LinuxName   string `json:"linux_name,omitempty"`
	AndroidUser int    `json:"android_user,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
}

// ToDebianConfig 转换为 client/hostlink.DebianConfig（两边字段逐一相同，只差 JSON 标签；hostlink 加了字段这里不跟着加就编译不过）。
func (p LocalEnvParams) ToDebianConfig() hostlink.DebianConfig {
	return hostlink.DebianConfig(p)
}

// LocalStatus 描述本机 Debian 环境的当前就绪状态。
type LocalStatus struct {
	Ready       bool   `json:"ready"`
	Unavailable string `json:"unavailable,omitempty"`
}

// ConfigHostsReply 是 local.config_hosts 的结果：本机 Debian ~/.ssh/config 里可选的主机别名列表。
type ConfigHostsReply struct {
	Hosts []string `json:"hosts"`
}

// DeviceUsable 描述一台设备的可用性状态与是否依赖本机 Debian。
type DeviceUsable struct {
	ID          string `json:"id"`
	Usable      bool   `json:"usable"`
	Unavailable string `json:"unavailable,omitempty"`
	NeedsDebian bool   `json:"needs_debian"`
}

type (
	sharedFoldersParams struct {
		Folders []hostlink.SharedFolder `json:"folders"`
	}
	timezoneParams struct {
		TimeZone string `json:"timezone"`
	}
	probeViaParams struct {
		Target   string `json:"target"`
		Via      string `json:"via"`
		Expected string `json:"expected,omitempty"`
		Key      string `json:"key,omitempty"`
	}
)

func init() {
	onLoop("local.set_env", func(c *Core, p LocalEnvParams) (any, error) {
		c.hub.SetLocal(p.ToDebianConfig())
		return c.localStatus(), nil
	})
	onLoop("local.clear_env", func(c *Core, _ none) (any, error) {
		c.hub.SetLocal(hostlink.DebianConfig{})
		return c.localStatus(), nil
	})
	onLoop("local.drop_conversations", func(c *Core, _ none) (any, error) {
		c.hub.DropDebianConversations()
		return ok, nil
	})
	onLoop("local.set_shared_folders", func(c *Core, p sharedFoldersParams) (any, error) {
		c.hub.SetLocalSharedFolders(p.Folders)
		return ok, nil
	})
	onLoop("local.set_timezone", func(c *Core, p timezoneParams) (any, error) {
		c.SetTimeZone(p.TimeZone)
		return ok, nil
	})
	reading("local.status", func(c *Core, _ none) (any, error) {
		return c.localStatus(), nil
	})
	reading("device.usable", func(c *Core, p idParams) (any, error) {
		return DeviceUsable{
			ID:          p.ID,
			Usable:      c.hub.Usable(p.ID),
			Unavailable: c.hub.Unavailable(p.ID),
			NeedsDebian: c.hub.NeedsDebian(p.ID),
		}, nil
	})
	blocking("local.config_hosts", func(c *Core, _ none) (any, error) {
		return c.localConfigHosts()
	})
	blocking("local.ensure_helper", func(c *Core, _ none) (any, error) {
		return c.localEnsureHelper()
	})
	blocking("probe.via", func(c *Core, p probeViaParams) (any, error) {
		return c.probeVia(p)
	})
	blocking("drop_all", func(c *Core, _ none) (any, error) {
		c.DropAll()
		return ok, nil
	})
}

func (c *Core) localStatus() LocalStatus {
	return LocalStatus{
		Ready:       c.hub.HasLocal(),
		Unavailable: c.hub.Unavailable(settings.Local),
	}
}

func (c *Core) localConfigHosts() (ConfigHostsReply, error) {
	var ready bool
	c.Do(func() { ready = c.hub.HasLocal() })
	if !ready {
		return ConfigHostsReply{}, locales.Err(locales.HubLocalNotReady)
	}
	hosts, err := c.hub.ConfigHosts(nil)
	if err != nil {
		return ConfigHostsReply{}, sshlink.Problem(sshlink.Describe(err))
	}
	if hosts == nil {
		hosts = []string{}
	}
	return ConfigHostsReply{Hosts: hosts}, nil
}

// HelperReply 是 local.ensure_helper 的结果：本机 Debian 里装好的 zeta-helper 相对家目录的路径。
type HelperReply struct {
	Path string `json:"path"`
}

// localEnsureHelper 确认本机 Debian 里装好了 zeta-helper（没装就装上，同会话列表、对话起 serve 时装的那一套）。
func (c *Core) localEnsureHelper() (HelperReply, error) {
	var ready bool
	c.Do(func() { ready = c.hub.HasLocal() })
	if !ready {
		return HelperReply{}, locales.Err(locales.HubLocalNotReady)
	}
	path, err := c.hub.EnsureLocalHelper()
	if err != nil {
		return HelperReply{}, err
	}
	return HelperReply{Path: path}, nil
}

func (c *Core) probeVia(p probeViaParams) (Probed, error) {
	target := strings.TrimSpace(p.Target)
	via := p.Via
	if via != sshlink.ViaDebian {
		via = sshlink.ViaDirect
	}
	f, err := c.hub.ProbeVia(target, via, p.Expected, p.Key)
	if err != nil {
		var changed *sshlink.HostKeyChangedError
		if errors.As(err, &changed) {
			return Probed{
				HostKey:        changed.Seen,
				Fingerprint:    sshlink.Fingerprint(changed.Seen),
				HostKeyChanged: true,
			}, nil
		}
		return Probed{}, err
	}
	matched := ""
	if via == sshlink.ViaDirect {
		matched = cmp.Or(strings.TrimSpace(p.Key), f.MatchedKey)
	}
	token := sshlink.NewID()
	c.mu.Lock()
	c.probes[token] = probed{target: target, via: via, key: matched, found: f}
	c.mu.Unlock()
	return Probed{
		Token:       token,
		Summary:     f.Summary(),
		Hostname:    f.Hostname,
		Fingerprint: sshlink.Fingerprint(f.HostKey),
		Home:        f.Home,
		Claude:      f.Claude,
		Agy:         f.Agy,
		System:      f.System,
		HostKey:     f.HostKey,
		MatchedKey:  matched,
	}, nil
}
