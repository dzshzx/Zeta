package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/sshlink"
)

func TestHostLegacySettingsRoundtrip(t *testing.T) {
	dir := t.TempDir()
	zeroKey := "AAAAC3NzaC1lZDI1NTE5AAAAI" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	hostsJSON, err := marshal([]map[string]any{
		{
			"id":             "r-codex",
			"name":           "Codex 机器",
			"target":         "u@127.0.0.1:2222",
			"home":           "/home/u",
			"via":            "direct",
			"hostKey":        zeroKey,
			"defaultHarness": "codex",
			"autoTitle":      false,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	vb, err := marshal(string(hostsJSON))
	if err != nil {
		t.Fatal(err)
	}
	doc := map[string]entry{
		keyHosts: {T: typeString, V: vb},
	}
	raw, err := marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, settingsFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := Load(dir)
	if err != nil {
		t.Fatalf("Load 失败：%v", err)
	}
	legacy := s.LegacyHostSettings("r-codex", "", "/home/u")
	if legacy.DefaultHarness == nil || *legacy.DefaultHarness != "codex" {
		t.Fatalf("DefaultHarness = %v, want codex", legacy.DefaultHarness)
	}
	if legacy.AutoTitle == nil || *legacy.AutoTitle != false {
		t.Fatalf("AutoTitle = %v, want false", legacy.AutoTitle)
	}

	// DecodeHosts -> EncodeHosts 不得静默抹掉尚未上迁的 DefaultHarness 与 AutoTitle。
	hosts := s.Hosts()
	if len(hosts) != 1 || hosts[0].DefaultHarness != "codex" || hosts[0].AutoTitle == nil || *hosts[0].AutoTitle != false {
		t.Fatalf("Hosts() 未保留迁移字段：%+v", hosts)
	}
	reencoded := sshlink.DecodeHosts(sshlink.EncodeHosts(hosts))
	if len(reencoded) != 1 || reencoded[0].DefaultHarness != "codex" || reencoded[0].AutoTitle == nil || *reencoded[0].AutoTitle != false {
		t.Fatalf("DecodeHosts(EncodeHosts(hosts)) 丢失迁移字段：%+v", reencoded)
	}
	if err := s.SetHosts(reencoded); err != nil {
		t.Fatal(err)
	}
	afterSave := s.LegacyHostSettings("r-codex", "", "/home/u")
	if afterSave.DefaultHarness == nil || *afterSave.DefaultHarness != "codex" || afterSave.AutoTitle == nil || *afterSave.AutoTitle != false {
		t.Fatalf("SetHosts 后丢失待上迁字段：%+v", afterSave)
	}

	// ClearLegacyHostSettings 后应清理干净。
	if err := s.ClearLegacyHostSettings("r-codex"); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	cleared := reloaded.LegacyHostSettings("r-codex", "", "/home/u")
	if !cleared.Empty() || cleared.HasRawEntries {
		t.Fatalf("ClearLegacyHostSettings 后仍残留旧字段：%+v", cleared)
	}
	if h := reloaded.Hosts(); len(h) != 1 || h[0].DefaultHarness != "" || h[0].AutoTitle != nil {
		t.Fatalf("ClearLegacyHostSettings 后 Hosts() 仍含旧字段：%+v", h)
	}
	var docAfter map[string]entry
	afterBytes, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(afterBytes, &docAfter); err != nil {
		t.Fatal(err)
	}
	var rawHosts string
	if err := json.Unmarshal(docAfter[keyHosts].V, &rawHosts); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rawHosts, `"defaultHarness"`) || strings.Contains(rawHosts, `"autoTitle"`) {
		t.Fatalf("ClearLegacyHostSettings 后原始 remoteHosts 仍残留旧字段：%s", rawHosts)
	}
}
