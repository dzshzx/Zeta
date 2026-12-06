package main

import (
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/host"
)

// serve 给 core.client 补上自己的 SSH_CONNECTION，客户端自己写的换掉；不经 SSH 时去掉。
func TestServeAddsTheSSHSource(t *testing.T) {
	got := string(withSSHSource([]byte(`{"id":1,"method":"core.client","device":"d","ssh":"伪造"}`), "100.64.0.4 1 100.64.0.2 22"))
	if got != `{"device":"d","id":1,"method":"core.client","ssh":"100.64.0.4 1 100.64.0.2 22"}` {
		t.Fatalf("got %s", got)
	}
	if got := string(withSSHSource([]byte(`{"id":1,"method":"core.client","ssh":"伪造"}`), "")); got != `{"id":1,"method":"core.client"}` {
		t.Fatalf("got %s", got)
	}
}

// 另一个包写入托管目录的 client 设备记录能通过 occupancy 查询被本包读到。
func TestKeepHostClientRoundTrip(t *testing.T) {
	e := testEnv(t)
	dev, _, _ := hosted(t, e, "zeta-dev", handoffID, turnDone...)
	other := newEnvAt(e.Home, "zeta-dev")
	client := host.Device{Name: "work-pc"}
	if _, err := other.HostManager().UpdateMeta(filepath.Base(dev), host.MetaPatch{Client: &client}); err != nil {
		t.Fatal(err)
	}
	if got := e.Occupancy(handoffID); got.App != "zeta-dev" || got.Device != "work-pc" || got.Local {
		t.Fatalf("seen from zeta: %+v", got)
	}
}
