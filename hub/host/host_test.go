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
		DefaultCwd: server.Home, HostKey: sshlink.EncodeHostKey(server.HostKey.PublicKey())}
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

func (b *box) fakeCodex(t *testing.T) {
	b.file(t, ".local/bin/codex", "#!/bin/sh\necho 'codex-cli 0.42.0'\n", 0o755)
}

func (b *box) fakeAgy(t *testing.T) {
	b.file(t, ".local/bin/agy", "#!/bin/sh\necho 'agy version 0.2.0'\n", 0o755)
}

func TestProbeReportsTheDevice(t *testing.T) {
	b := newBox(t)
	b.fakeAgy(t)
	b.file(t, ".profile", "echo 'Welcome!'\n", 0o644)
	info, err := b.links.FetchHostKey(t.Context(), b.host.Target)
	if err != nil {
		t.Fatal(err)
	}
	if info.HostKey != b.host.HostKey || info.Fingerprint == "" {
		t.Fatalf("FetchHostKey = %+v, want HostKey %q", info, b.host.HostKey)
	}
	f, err := ProbeVerifiedWithTZ(t.Context(), b.links, b.host.Target, info.HostKey, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if f.Home != b.server.Home || f.Agy != "0.2.0" || !hostlink.HelperRuns(f.System) || f.Hostname == "" || f.HostKey != b.host.HostKey {
		t.Errorf("found %+v", f)
	}
	if !strings.HasPrefix(f.Summary(), "Antigravity 0.2.0 · Linux ") {
		t.Errorf("summary %q", f.Summary())
	}
	if _, err := ProbeVerifiedWithTZ(t.Context(), b.links, b.host.Target, "", "", ""); err == nil {
		t.Errorf("empty expected host key should fail")
	}
	wrongKey, goodKey := sshtest.NewKey(t), sshtest.NewKey(t)
	authServer := sshtest.Start(t, t.TempDir(), goodKey.PublicKey())
	authLinks := sshlink.NewLinks(stubMultiAuth{ids: []string{"k-wrong", "k-good"}, signers: []ssh.Signer{wrongKey, goodKey}}, time.Minute)
	authBox := &box{server: authServer}
	authBox.fakeAgy(t)
	authTarget := "zeta@127.0.0.1:" + strconv.Itoa(authServer.Port)
	authInfo, err := authLinks.FetchHostKey(t.Context(), authTarget)
	if err != nil {
		t.Fatalf("FetchHostKey(%s): %v", authTarget, err)
	}
	mf, err := ProbeVerifiedWithTZ(t.Context(), authLinks, authTarget, authInfo.HostKey, "", "")
	if err != nil || mf.MatchedKey != "k-good" {
		t.Fatalf("auto ProbeVerified MatchedKey = %q, err = %v", mf.MatchedKey, err)
	}
	other := newBox(t)
	_, err = ProbeVerifiedWithTZ(t.Context(), b.links, b.host.Target, other.host.HostKey, "", "")
	var changed *sshlink.HostKeyChangedError
	if !errors.As(err, &changed) || changed.Seen != b.host.HostKey {
		t.Errorf("changed: %v", err)
	}
}

func TestProbeExplainsAMissingCLI(t *testing.T) {
	b := newBox(t)
	info, err := b.links.FetchHostKey(t.Context(), b.host.Target)
	if err != nil {
		t.Fatal(err)
	}
	_, err = ProbeVerifiedWithTZ(t.Context(), b.links, b.host.Target, info.HostKey, "", "")
	if err == nil {
		t.Errorf("missing CLI should fail")
	}
}

func TestProbeSupportsAntigravityAndCodex(t *testing.T) {
	b := newBox(t)
	b.fakeCodex(t)
	info, err := b.links.FetchHostKey(t.Context(), b.host.Target)
	if err != nil {
		t.Fatal(err)
	}
	f, err := ProbeVerifiedWithTZ(t.Context(), b.links, b.host.Target, info.HostKey, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if f.Agy != "" || f.Codex != "0.42.0" || f.DefaultHarness() != sessionproto.HarnessCodex {
		t.Fatalf("codex only: %+v", f)
	}
	if !strings.HasPrefix(f.Summary(), "Codex 0.42.0 · Linux ") {
		t.Errorf("summary %q", f.Summary())
	}
	b.fakeAgy(t)
	f, err = ProbeVerifiedWithTZ(t.Context(), b.links, b.host.Target, info.HostKey, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if f.Agy != "0.2.0" || f.Codex != "0.42.0" || f.DefaultHarness() != sessionproto.HarnessAgy {
		t.Fatalf("both: %+v", f)
	}
	if !strings.HasPrefix(f.Summary(), "Antigravity 0.2.0 · Codex 0.42.0 · Linux ") {
		t.Errorf("summary %q", f.Summary())
	}
}

func TestParseProbe(t *testing.T) {
	ok := sshlink.Result{Stdout: "banner\nzeta_home /home/z\nzeta_agy agy version 0.2.0\nzeta_system Linux aarch64\nzeta_hostname \n"}
	if f, err := parseProbe(ok); err != nil || f.Agy != "0.2.0" || f.Hostname != "" || f.System != "Linux aarch64" {
		t.Errorf("ok: %+v %v", f, err)
	}
	for r, want := range map[*sshlink.Result]string{
		{TimedOut: true}: "连接超时",
		{Code: sshlink.ConnectionFailed, Stderr: "x\nbroken pipe\n"}:                                    "broken pipe",
		{Stdout: "zeta_home /h\nzeta_agy 0.2\nzeta_system Darwin arm64\n"}:                              "当前设备为 Darwin arm64",
		{Stdout: "zeta_home /h\nzeta_agy 0.2\nzeta_system Linux riscv64\n"}:                             "当前设备为 Linux riscv64",
		{Stdout: "zeta_home /h\nzeta_agy \nzeta_system Linux x86_64\n"}:                                 "未找到",
		{Stdout: "zeta_home \nzeta_agy 0.2\nzeta_system Linux x86_64\n", Stderr: "bash: no such thing"}: "bash: no such thing",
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
	line := []byte(`{"full":true,"upsert":[{"id":"a","file":"/f"},{"id":"b","file":"/g","harness":" AGY "},{"id":"c","file":"/h","harness":"codex"},{"id":"d","file":"/i","harness":"other"}]}`)
	u, err := parseNormalizedSessions(line, "r-1")
	if err != nil || len(u.Upsert) != 2 {
		t.Fatalf("%+v %v", u, err)
	}
	want := []string{sessionproto.HarnessAgy, sessionproto.HarnessCodex}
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

func TestProgramBuildFollowsAppVersion(t *testing.T) {
	t.Parallel()
	if got := programBuild(appversion.Version{Code: 0, Name: ""}); got != 0 {
		t.Fatalf("dev version build = %d, want 0", got)
	}
	if got := programBuild(appversion.Version{Code: -5, Name: "bad"}); got != 0 {
		t.Fatalf("negative version build = %d, want 0", got)
	}
	if got := programBuild(appversion.Version{Code: 1234, Name: "0.7.6"}); got != 1234 {
		t.Fatalf("release version build = %d, want 1234", got)
	}
}
