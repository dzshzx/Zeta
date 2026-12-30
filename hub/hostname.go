package hub

import "github.com/dzshzx/Zeta/client/hostlink"

func (h *Hub) greeted(id string, hello hostlink.Hello) {
	h.setHostname(id, hello.Hostname)
	h.pins.greeted[id] = true
	h.migratePins(id)
	h.flushPendingReads(id)
}

func (h *Hub) setHostname(id, name string) {
	x, ok := h.Host(id)
	if name == "" || !ok || x.Hostname == name {
		return
	}
	x.Hostname = name
	logSave(h.UpdateHost(x))
}
