package main

import (
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/host"
)

func TestServeAddsTheSSHSource(t *testing.T) {
	got := string(withSSHSource([]byte(`{"id":1,"method":"core.client","device":"d","ssh":"伪造"}`), "192.0.2.4 1 192.0.2.2 22"))
	if got != `{"device":"d","id":1,"method":"core.client","ssh":"192.0.2.4 1 192.0.2.2 22"}` {
		t.Fatalf("got %s", got)
	}
	if got := string(withSSHSource([]byte(`{"id":1,"method":"core.client","ssh":"伪造"}`), "")); got != `{"id":1,"method":"core.client"}` {
		t.Fatalf("got %s", got)
	}
}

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
