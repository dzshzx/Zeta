package host

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/appversion"
	"golang.org/x/crypto/ssh"
)

type stubMultiAuth struct {
	ids     []string
	signers []ssh.Signer
}

func (a stubMultiAuth) Resolve(target, key string) (sshlink.Route, error) {
	t, _ := sshlink.ParseTarget(target)
	if key != "" {
		for i, id := range a.ids {
			if id == key {
				return sshlink.Route{Target: t, Signers: []ssh.Signer{a.signers[i]}, SignerIDs: []string{id}, Keys: id}, nil
			}
		}
	}
	return sshlink.Route{Target: t, Signers: a.signers, SignerIDs: a.ids, Keys: "auto"}, nil
}

func (stubMultiAuth) Rejected(sshlink.Route) error { return sshlink.Problem("rejected") }

type box struct {
	server *sshtest.Server
	links  *sshlink.Links
	host   sshlink.Host
	shell  hostlink.Shell
}

func newBox(t *testing.T) *box {
	t.Helper()
	if testing.Short() {
		t.Skip("host SSH e2e tests run only in full gate")
	}
	key := sshtest.NewKey(t)
	server := sshtest.Start(t, t.TempDir(), key.PublicKey())
	h := sshlink.Host{ID: "r-test", Target: "zeta@127.0.0.1:" + strconv.Itoa(server.Port), Home: server.Home,
		DefaultCwd: server.Home, Via: sshlink.ViaDirect, HostKey: sshlink.EncodeHostKey(server.HostKey.PublicKey())}
	links := sshlink.NewLinks(sshlink.KeyAuth{Signer: key}, time.Minute)
	return &box{server: server, links: links, host: h, shell: hostlink.NewDirectShell(links, h, LinuxName, "")}
}

func (b *box) file(t *testing.T, rel, text string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(b.server.Home, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func (b *box) fakeClaude(t *testing.T) {
	b.file(t, ".local/bin/claude", "#!/bin/sh\necho '2.1.330 (Claude Code)'\n", 0o755)
}

func (b *box) fakeAgy(t *testing.T) {
	b.file(t, ".local/bin/agy", "#!/bin/sh\necho 'agy version 0.2.0'\n", 0o755)
}

func TestProbeReportsTheDevice(t *testing.T) {
	b := newBox(t)
	b.fakeClaude(t)
	b.file(t, ".profile", "echo 'Welcome!'\n", 0o644)
	f, err := ProbeWithTZ(b.links, b.host.Target, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if f.Home != b.server.Home || f.Claude != "2.1.330" || !hostlink.HelperRuns(f.System) || f.Hostname == "" || f.HostKey != b.host.HostKey {
		t.Errorf("found %+v", f)
	}
	if !strings.HasPrefix(f.Summary(), "Claude Code 2.1.330 · Linux ") {
		t.Errorf("summary %q", f.Summary())
	}
	if _, err := ProbeWithTZ(b.links, b.host.Target, b.host.HostKey, "", ""); err != nil {
		t.Errorf("expected key: %v", err)
	}
	wrongKey, goodKey := sshtest.NewKey(t), sshtest.NewKey(t)
	authServer := sshtest.Start(t, t.TempDir(), goodKey.PublicKey())
	authLinks := sshlink.NewLinks(stubMultiAuth{ids: []string{"k-wrong", "k-good"}, signers: []ssh.Signer{wrongKey, goodKey}}, time.Minute)
	authBox := &box{server: authServer}
	authBox.fakeClaude(t)
	authTarget := "zeta@127.0.0.1:" + strconv.Itoa(authServer.Port)
	mf, err := ProbeWithTZ(authLinks, authTarget, "", "", "")
	if err != nil || mf.MatchedKey != "k-good" {
		t.Fatalf("auto Probe MatchedKey = %q, err = %v", mf.MatchedKey, err)
	}
	other := newBox(t)
	_, err = ProbeWithTZ(b.links, b.host.Target, other.host.HostKey, "", "")
	var changed *sshlink.HostKeyChangedError
	if !errors.As(err, &changed) || changed.Seen != b.host.HostKey {
		t.Errorf("changed: %v", err)
	}
}

func TestProbeExplainsAMissingClaude(t *testing.T) {
	b := newBox(t)
	_, err := ProbeWithTZ(b.links, b.host.Target, "", "", "")
	if err == nil || !strings.Contains(err.Error(), "未找到 Claude Code") {
		t.Errorf("err %v", err)
	}
}

func TestProbeSupportsAntigravity(t *testing.T) {
	b := newBox(t)
	b.fakeAgy(t)
	f, err := ProbeWithTZ(b.links, b.host.Target, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if f.Claude != "" || f.Agy != "0.2.0" || f.DefaultHarness() != "agy" {
		t.Fatalf("agy only: %+v", f)
	}
	if !strings.HasPrefix(f.Summary(), "Antigravity 0.2.0 · Linux ") {
		t.Errorf("summary %q", f.Summary())
	}
	b.fakeClaude(t)
	f, err = ProbeWithTZ(b.links, b.host.Target, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if f.Claude != "2.1.330" || f.Agy != "0.2.0" || f.DefaultHarness() != "claude" {
		t.Fatalf("both: %+v", f)
	}
	if !strings.HasPrefix(f.Summary(), "Claude Code 2.1.330 · Antigravity 0.2.0 · Linux ") {
		t.Errorf("summary %q", f.Summary())
	}
}

func TestParseProbe(t *testing.T) {
	ok := sshlink.Result{Stdout: "banner\nzeta_home /home/z\nzeta_claude 2.1.0 (Claude Code)\nzeta_system Linux aarch64\nzeta_hostname \n"}
	if f, err := parseProbe(ok); err != nil || f.Claude != "2.1.0" || f.Hostname != "" || f.System != "Linux aarch64" {
		t.Errorf("ok: %+v %v", f, err)
	}
	for r, want := range map[*sshlink.Result]string{
		{TimedOut: true}: "连接超时",
		{Code: sshlink.ConnectionFailed, Stderr: "x\nbroken pipe\n"}:                                     "broken pipe",
		{Stdout: "zeta_home /h\nzeta_claude 2\nzeta_system Darwin arm64\n"}:                              "当前设备为 Darwin arm64",
		{Stdout: "zeta_home /h\nzeta_claude 2\nzeta_system Linux riscv64\n"}:                             "当前设备为 Linux riscv64",
		{Stdout: "zeta_home /h\nzeta_claude \nzeta_system Linux x86_64\n"}:                               "未找到 Claude Code",
		{Stdout: "zeta_home \nzeta_claude 2\nzeta_system Linux x86_64\n", Stderr: "bash: no such thing"}: "bash: no such thing",
	} {
		if _, err := parseProbe(*r); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", *r, err, want)
		}
	}
}

func TestProgramDownloadFollowsBuild(t *testing.T) {
	t.Parallel()
	if programDownload("zeta-helper", appversion.Version{Code: 7, Name: "0.7.6-dev.3+gabc1234"}) != nil {
		t.Error("测试版不该有下载地址")
	}
	if got := programDownload("zeta-helper", appversion.Version{Code: 7, Name: "0.7.6"})("amd64"); got != "https://github.com/dzshzx/Zeta/releases/download/v0.7.6/zeta-helper-linux-amd64.gz" {
		t.Errorf("下载地址 %s", got)
	}
}

func TestLinuxNameFollowsBuild(t *testing.T) {
	t.Parallel()
	if linuxName(true) != "zeta" || linuxName(false) != "zeta-dev" {
		t.Fatal(linuxName(true), linuxName(false))
	}
	if LinuxName != "zeta-dev" {
		t.Fatal("测试编出的不是正式版，应该是 zeta-dev：", LinuxName)
	}
}

func TestParseNormalizedSessions(t *testing.T) {
	t.Parallel()
	line := []byte(`{"full":true,"upsert":[{"id":"a","file":"/f"},{"id":"b","file":"/g","harness":" AGY "},{"id":"c","file":"/h","harness":"other"}]}`)
	u, err := parseNormalizedSessions(line, "r-1")
	if err != nil || len(u.Upsert) != 3 {
		t.Fatalf("%+v %v", u, err)
	}
	want := []string{sessionproto.HarnessClaude, sessionproto.HarnessAgy, sessionproto.HarnessClaude}
	for i, w := range want {
		if u.Upsert[i].Harness != w {
			t.Errorf("Upsert[%d].Harness = %q, want %q", i, u.Upsert[i].Harness, w)
		}
	}
}

func TestNewDevicesWithLinksReusesProvidedLinks(t *testing.T) {
	t.Parallel()
	links := sshlink.NewLinks(stubMultiAuth{}, time.Minute)
	helper := hostlink.NewProgram(hostlink.ZetaHelper, nil)
	d := NewDevicesWithLinks(links, helper)
	if d.Links != links {
		t.Fatalf("期望直接复用传入的 Links (%p)，实际 %p", links, d.Links)
	}
	if d.Helper != helper {
		t.Fatalf("期望直接复用传入的 Helper (%p)，实际 %p", helper, d.Helper)
	}
}
