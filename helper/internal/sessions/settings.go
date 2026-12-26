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

// SettingsHandler 挂载 system.settings、system.set_settings、system.settings_watch、
// system.save_fastgui_endpoint 与 system.delete_fastgui_endpoint，
// 统一管理主机级核心设置并向所有订阅客户端实时广播变更。
type SettingsHandler struct {
	store *sysops.SettingsStore

	// sendMu 串行化 Update+broadcast 与订阅初始 Read+Send，避免并发修改/首推在客户端侧乱序覆写；
	// clients 的增删另由 mu 保护，确保客户端断开（Gone）不会因慢发送而阻塞。
	sendMu  sync.Mutex
	mu      sync.Mutex
	clients map[*core.Client]struct{}
}

func NewSettingsHandler(store *sysops.SettingsStore) *SettingsHandler {
	return &SettingsHandler{
		store:   store,
		clients: map[*core.Client]struct{}{},
	}
}

func (h *SettingsHandler) Request(c *core.Client, r core.Request) (any, error) {
	switch r.Method {
	case "system.settings":
		snap, keyErr, err := h.store.ReadSnapshot()
		if err != nil {
			return nil, err
		}
		if keyErr != nil {
			log.Printf("读取思维链翻译密钥状态失败，降级返回主机设置：%v", keyErr)
		}
		return snap, nil
	case "system.set_settings":
		var patch sessionproto.CoreSettingsPatch
		if err := json.Unmarshal(r.Raw, &patch); err != nil {
			return nil, errors.New("bad params: " + err.Error())
		}
		return h.applyAndBroadcast(func() (sessionproto.CoreSettings, bool, error) {
			return h.store.Update(patch)
		})
	case "system.save_fastgui_endpoint":
		var in sysops.FastGUIEndpointInput
		if err := json.Unmarshal(r.Raw, &in); err != nil {
			return nil, errors.New("bad params: " + err.Error())
		}
		return h.applyAndBroadcast(func() (sessionproto.CoreSettings, bool, error) {
			return h.store.SaveFastGUIEndpoint(in)
		})
	case "system.delete_fastgui_endpoint":
		var p struct {
			EndpointID string `json:"endpoint_id"`
		}
		if err := json.Unmarshal(r.Raw, &p); err != nil {
			return nil, errors.New("bad params: " + err.Error())
		}
		return h.applyAndBroadcast(func() (sessionproto.CoreSettings, bool, error) {
			return h.store.DeleteFastGUIEndpoint(p.EndpointID)
		})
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
		snap, keyErr, err := h.store.ReadSnapshot()
		if err != nil {
			// 保留订阅，后续写入成功时再发送真实快照。
			log.Printf("读取主机设置初始快照失败：%v", err)
			return map[string]any{}, nil
		}
		if keyErr != nil {
			log.Printf("读取思维链翻译密钥状态失败，降级推送主机设置：%v", keyErr)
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

func (h *SettingsHandler) applyAndBroadcast(apply func() (sessionproto.CoreSettings, bool, error)) (any, error) {
	h.sendMu.Lock()
	snap, changed, err := apply()
	if err == nil && changed {
		h.broadcast(snap)
	}
	h.sendMu.Unlock()
	if err != nil {
		return nil, err
	}
	return snap, nil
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
