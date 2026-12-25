package sessions

import (
	"encoding/json"
	"errors"
	"log"
	"sync"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// SettingsHandler 挂载 system.settings、system.set_settings 与 system.settings_watch，
// 统一管理主机级核心设置并向所有订阅客户端实时广播变更。
type SettingsHandler struct {
	store     *sysops.SettingsStore
	onChanged []func(sessionproto.CoreSettings)

	// sendMu 串行化 Update+onChanged+broadcast 与订阅初始 Read+Send，避免并发修改/首推在客户端侧乱序覆写；
	// clients 的增删另由 mu 保护，确保客户端断开（Gone）不会因慢发送而阻塞。
	sendMu  sync.Mutex
	mu      sync.Mutex
	clients map[*core.Client]struct{}
}

func NewSettingsHandler(store *sysops.SettingsStore, onChanged ...func(sessionproto.CoreSettings)) *SettingsHandler {
	var cbs []func(sessionproto.CoreSettings)
	for _, fn := range onChanged {
		if fn != nil {
			cbs = append(cbs, fn)
		}
	}
	return &SettingsHandler{
		store:     store,
		onChanged: cbs,
		clients:   map[*core.Client]struct{}{},
	}
}

func (h *SettingsHandler) Request(c *core.Client, r core.Request) (any, error) {
	switch r.Method {
	case "system.settings":
		return h.store.Read()
	case "system.set_settings":
		var patch sessionproto.CoreSettingsPatch
		if err := json.Unmarshal(r.Raw, &patch); err != nil {
			return nil, errors.New("bad params: " + err.Error())
		}
		h.sendMu.Lock()
		snap, changed, err := h.store.Update(patch)
		if err == nil && changed {
			for _, fn := range h.onChanged {
				fn(snap)
			}
			h.broadcast(snap)
		}
		h.sendMu.Unlock()
		if err != nil {
			return nil, err
		}
		return snap, nil
	case "system.settings_watch":
		var p struct {
			Watch *bool `json:"watch"`
		}
		if len(r.Raw) > 0 {
			if err := json.Unmarshal(r.Raw, &p); err != nil {
				return nil, errors.New("bad params: " + err.Error())
			}
		}
		on := p.Watch == nil || *p.Watch
		if !on {
			h.remove(c)
			return map[string]any{}, nil
		}
		h.sendMu.Lock()
		defer h.sendMu.Unlock()
		h.add(c)
		snap, err := h.store.Read()
		if err != nil {
			// 保留订阅，后续写入成功时再发送真实快照。
			log.Printf("读取主机设置初始快照失败：%v", err)
			return map[string]any{}, nil
		}
		_ = c.Send(sessionproto.CoreSettingsPush{Type: "system.settings", Settings: snap})
		return map[string]any{}, nil
	default:
		return nil, errors.New("unknown method: " + r.Method)
	}
}

func (h *SettingsHandler) Gone(c *core.Client) { h.remove(c) }
func (h *SettingsHandler) Idle() bool          { return true }

func (h *SettingsHandler) add(c *core.Client) {
	if c == nil {
		return
	}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
}

func (h *SettingsHandler) remove(c *core.Client) {
	if c == nil {
		return
	}
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
}

func (h *SettingsHandler) broadcast(snap sessionproto.CoreSettings) {
	h.mu.Lock()
	targets := make([]*core.Client, 0, len(h.clients))
	for c := range h.clients {
		targets = append(targets, c)
	}
	h.mu.Unlock()
	if len(targets) == 0 {
		return
	}
	_ = core.SendAll(targets, sessionproto.CoreSettingsPush{Type: "system.settings", Settings: snap})
}
