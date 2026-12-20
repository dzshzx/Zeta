//go:build unix

package hub

import (
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/core"
)

func TestHostlinkProtocolMatchesCore(t *testing.T) {
	if hostlink.Protocol != core.Protocol {
		t.Fatalf("hostlink.Protocol=%d != core.Protocol=%d", hostlink.Protocol, core.Protocol)
	}
	if hostlink.CodeProtocolMismatch != core.CodeProtocolMismatch {
		t.Fatalf("hostlink.CodeProtocolMismatch=%q != core.CodeProtocolMismatch=%q", hostlink.CodeProtocolMismatch, core.CodeProtocolMismatch)
	}
}
