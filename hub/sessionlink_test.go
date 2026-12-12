package hub

import (
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// 会话链接带上设备报过的主机名；设备没报过、设备已删、会话还没有会话号时照规则省掉。
func TestRowLink(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	a, err := h.AddHost("a", "", d.Found("a"))
	if err != nil {
		t.Fatal(err)
	}
	s := hostlink.Session{Backend: a.ID, ID: "s1", Cwd: "/w", Title: "t", Harness: "agy"}

	a.Hostname = ""
	if err := h.UpdateHost(a); err != nil {
		t.Fatal(err)
	}
	if got, want := h.RowLink(s), "Antigravity conversation s1 | cwd: /w | title: t"; got != want {
		t.Fatalf("没报主机名：%q，要的是 %q", got, want)
	}
	a.Hostname = "box"
	if err := h.UpdateHost(a); err != nil {
		t.Fatal(err)
	}
	if got, want := h.RowLink(s), "Antigravity conversation s1 | cwd: /w | host: box | title: t"; got != want {
		t.Fatalf("报过主机名：%q，要的是 %q", got, want)
	}
	gone := s
	gone.Backend = "r-gone"
	if got, want := h.RowLink(gone), "Antigravity conversation s1 | cwd: /w | title: t"; got != want {
		t.Fatalf("设备已删：%q，要的是 %q", got, want)
	}
	s.ID = ""
	if got := h.RowLink(s); got != "" {
		t.Fatalf("没有会话号：%q，要的是空", got)
	}
	if got := h.ChatLink(nil); got != "" {
		t.Fatalf("没有对话：%q，要的是空", got)
	}
}
