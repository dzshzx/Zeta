package conv

import "github.com/dzshzx/Zeta/helper/host"

// 哪台设备在用这个对话：最近一个发消息（或要起进程）的客户端是哪台（Deps.Coord.ClientDevice），
// 连同其他元信息一起经 Deps.Host.UpdateMeta 原子写入托管目录的 meta.json。

// Device 是一台设备：Local 为真是这台主机本机（客户端不经 SSH 连来，或从回环地址连来）；不是本机时 Name 是它的名字，
// 不知道时为空。都是零值是不知道。
type Device struct {
	Name  string `json:"name,omitempty"`
	Local bool   `json:"local,omitempty"`
}

// startedBy：客户端 client 发了消息或要起进程，起进程用它的设置，也记下它是哪台设备。没有设备名时记成不知道，
// 不留上一台的：说不准是哪台时宁可不说。
func (c *Conversation) startedBy(client int) {
	c.starter = client
	c.device = c.deps.Coord.deviceOf(client)
}

// syncHostMeta 把标题、设置和客户端的变化一起发给托管进程。
func (c *Conversation) syncHostMeta() {
	if c.proc == nil || c.deps.Host.UpdateMeta == nil {
		return
	}
	key := c.proc.link.Key()
	sameKey := c.syncedMeta.valid && c.syncedMeta.key == key

	var patch host.MetaPatch
	changed := false
	if !sameKey || c.syncedMeta.title != c.title {
		title := c.title
		patch.Title = &title
		changed = true
	}

	if c.modes.user != "" && (!sameKey || c.syncedMeta.userMode != c.modes.user) {
		m := c.modes.user
		patch.UserMode = &m
		changed = true
	}
	if !sameKey || c.syncedMeta.userEffort != c.effort {
		e := c.effort
		patch.UserEffort = &e
		changed = true
	}
	if on := c.ultracode.on; c.def().Caps().Ultracode && (!sameKey || c.syncedMeta.ultracode != on) {
		patch.Ultracode = &on
		changed = true
	}
	if c.def().Caps().AllowAll {
		if (!sameKey && c.allow.user) || (sameKey && c.syncedMeta.allowAll != c.allow.user) {
			on := c.allow.user
			patch.AllowAll = &on
			changed = true
		}
	}
	if !sameKey || c.syncedMeta.device != c.device {
		dev := host.Device{Name: c.device.Name, Local: c.device.Local}
		patch.Client = &dev
		changed = true
	}
	if !changed {
		return
	}
	if c.deps.Host.UpdateMeta(key, patch) == nil {
		c.syncedMeta.key = key
		c.syncedMeta.title = c.title
		c.syncedMeta.userMode = c.modes.user
		c.syncedMeta.userEffort = c.effort
		c.syncedMeta.ultracode = c.ultracode.on
		c.syncedMeta.allowAll = c.allow.user
		c.syncedMeta.device = c.device
		c.syncedMeta.valid = true
	}
}

func (c *Conversation) saveSessionEffort() {
	if c.session == "" || c.deps.Store.Efforts == nil {
		return
	}
	_ = c.deps.Store.Efforts.Set(c.session, c.effort)
}
