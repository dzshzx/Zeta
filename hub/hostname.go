package hub

import (
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/settings"
)

func (h *Hub) greeted(id string, hello hostlink.Hello) {
	h.setHostname(id, hello.Hostname)
	h.pins.greeted[id] = true
	h.migratePins(id)
}

func (h *Hub) setHostname(id, name string) {
	if id == settings.Local {
		return
	}
	x, ok := h.Host(id)
	if name == "" || !ok || x.Hostname == name {
		return
	}
	x.Hostname = name
	logSave(h.UpdateHost(x))
}
