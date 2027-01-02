package sshlink

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshtest"
	"golang.org/x/crypto/ssh"
)

// sshConfigFixture 是照这台电脑 ~/.ssh 直连的一套：临时家目录里 ssh-keygen 生成的两把私钥（k 被服务器认，stranger 不认），
// 一份用到 Include、%d、~ 的配置，交给真的 ssh -G 读。要本机有 OpenSSH 客户端（ssh、ssh-keygen），没有就失败。
type sshConfigFixture struct {
	home   string
	auth   *OpenSSH
	server *sshtest.Server
}

func newSSHConfigFixture(t *testing.T) *sshConfigFixture {
	t.Helper()
	for _, tool := range []string{"ssh", "ssh-keygen"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("要本机的 OpenSSH 客户端：找不到 %s", tool)
		}
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	keygen(t, filepath.Join(dir, "k"))
	keygen(t, filepath.Join(dir, "stranger"))
	if err := os.WriteFile(filepath.Join(dir, "known_hosts"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	server := sshtest.Start(t, t.TempDir(), publicKey(t, filepath.Join(dir, "k.pub")))
	port := strconv.Itoa(server.Port)
	write(t, filepath.Join(dir, "extra"), "Host box\n  IdentityFile %d/.ssh/k\n  IdentitiesOnly yes\n")
	config := filepath.Join(dir, "config")
	write(t, config, strings.Join([]string{
		"Include " + filepath.Join(dir, "extra"),
		"Host box", "  HostName 127.0.0.1", "  Port " + port, "  User zeta",
		"Host 127.0.0.1", "  IdentityFile ~/.ssh/k",
		"Host other", "  HostName 127.0.0.1", "  Port " + port, "  User zeta", "  IdentityFile ~/.ssh/stranger",
		"Host nokey", "  HostName 127.0.0.1", "  IdentityFile ~/.ssh/missing",
		"Host jump", "  HostName 10.0.0.1", "  ProxyJump box", "  IdentityFile ~/.ssh/k",
		"Host *", "  ServerAliveInterval 30",
	}, "\n")+"\n")
	return &sshConfigFixture{home: home, auth: &OpenSSH{Home: home, SSH: "ssh", Config: config}, server: server}
}

func keygen(t *testing.T, path string) {
	t.Helper()
	out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "test", "-f", path).CombinedOutput()
	if err != nil {
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
}

func publicKey(t *testing.T, path string) ssh.PublicKey {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey(data)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAliasAndAddressLogInWithTheConfiguredKey(t *testing.T) {
	f := newSSHConfigFixture(t)
	route, err := f.auth.Resolve("box", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := route.Target.String(); got != "zeta@127.0.0.1:"+strconv.Itoa(f.server.Port) || route.Keys != "k" {
		t.Errorf("route %s, keys %q", got, route.Keys)
	}
	links := NewLinks(f.auth, time.Minute)
	hostKey := EncodeHostKey(f.server.HostKey.PublicKey())
	seen, _, r, err := links.ProbePinnedKey(t.Context(), "box", "", hostKey, "echo ok", 10*time.Second)
	if err != nil || r.Stdout != "ok\n" || seen == "" {
		t.Fatalf("alias: %v %+v", err, r)
	}
	_, _, r, err = links.ProbePinnedKey(t.Context(), "zeta@127.0.0.1:"+strconv.Itoa(f.server.Port), "", seen, "echo ok", 10*time.Second)
	if err != nil || r.Stdout != "ok\n" {
		t.Fatalf("address: %v %+v", err, r)
	}
}

func TestKeyTheHostDoesNotTrustIsExplained(t *testing.T) {
	f := newSSHConfigFixture(t)
	_, _, _, err := NewLinks(f.auth, time.Minute).ProbePinnedKey(t.Context(), "other", "", EncodeHostKey(f.server.HostKey.PublicKey()), "echo ok", 10*time.Second)
	var sshErr *Error
	if !errors.As(err, &sshErr) || sshErr.Code != CodeKeyRejected || sshErr.Arg != "stranger" {
		t.Errorf("err %v", err)
	}
}

func TestChosenKeyReplacesTheConfiguredOne(t *testing.T) {
	f := newSSHConfigFixture(t)
	if got := f.auth.Keys(); !reflect.DeepEqual(got, []string{"~/.ssh/k", "~/.ssh/stranger"}) {
		t.Errorf("keys %v", got)
	}
	if KeyName("~/.ssh/k") != "k" || KeyName(`C:\Users\z\.ssh\k`) != "k" {
		t.Error("key names")
	}
	links := NewLinks(f.auth, time.Minute)
	hostKey := EncodeHostKey(f.server.HostKey.PublicKey())
	if _, _, r, err := links.ProbePinnedKey(t.Context(), "other", "~/.ssh/k", hostKey, "echo ok", 10*time.Second); err != nil || r.Stdout != "ok\n" {
		t.Errorf("chosen k: %v %+v", err, r)
	}
	var sshErr *Error
	if _, _, _, err := links.ProbePinnedKey(t.Context(), "box", "~/.ssh/stranger", hostKey, "echo ok", 10*time.Second); !errors.As(err, &sshErr) || sshErr.Code != CodeKeyRejected || sshErr.Arg != "stranger" {
		t.Errorf("chosen stranger: %v", err)
	}
	sshErr = nil
	if _, err := f.auth.Resolve("box", "~/.ssh/gone"); !errors.As(err, &sshErr) || sshErr.Code != CodeKeyNotFound || sshErr.Arg != "gone" {
		t.Errorf("gone: %v", err)
	}
}

func TestMissingKeysAndJumpsAreRefusedBeforeConnecting(t *testing.T) {
	f := newSSHConfigFixture(t)
	for target, want := range map[string]Code{
		"nokey":    CodeNoKeyForTarget,
		"jump":     CodeProxyUnsupported,
		"bad name": CodeBadConfigTarget,
	} {
		_, err := f.auth.Resolve(target, "")
		var sshErr *Error
		if !errors.As(err, &sshErr) || sshErr.Code != want {
			t.Errorf("%s: %v, want code %s", target, err, want)
		}
	}
	if f.server.Dialed() != 0 {
		t.Errorf("dialed %d times", f.server.Dialed())
	}
}

func TestPassphraseKeysAreNotSupported(t *testing.T) {
	f := newSSHConfigFixture(t)
	path := filepath.Join(f.home, ".ssh", "locked")
	out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "not-empty", "-C", "test", "-f", path).CombinedOutput()
	if err != nil {
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
	_, err = f.auth.Resolve("box", "~/.ssh/locked")
	var sshErr *Error
	if !errors.As(err, &sshErr) || sshErr.Code != CodeKeysUnreadable || sshErr.Arg != "locked" {
		t.Errorf("err %v", err)
	}
}

func TestConfigHostsSkipWildcards(t *testing.T) {
	f := newSSHConfigFixture(t)
	hosts, err := f.auth.ConfigHosts()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"box", "127.0.0.1", "other", "nokey", "jump"}; !reflect.DeepEqual(hosts, want) {
		t.Errorf("hosts %v", hosts)
	}
	none := &OpenSSH{Home: t.TempDir(), SSH: "ssh"}
	if hosts, err := none.ConfigHosts(); err != nil || len(hosts) != 0 {
		t.Errorf("no config: %v %v", hosts, err)
	}
}

func TestParseOptionsKeepsEveryIdentityFileInOrder(t *testing.T) {
	options := ParseOptions("user Alex Ting\nhostname h\nidentityfile ~/.ssh/a\nIdentityFile ~/.ssh/b\n\n")
	if !reflect.DeepEqual(options["user"], []string{"Alex Ting"}) || !reflect.DeepEqual(options["identityfile"], []string{"~/.ssh/a", "~/.ssh/b"}) {
		t.Errorf("options %v", options)
	}
}

func TestMissingSSHClientIsExplained(t *testing.T) {
	a := &OpenSSH{Home: t.TempDir(), SSH: filepath.Join(t.TempDir(), "no-ssh")}
	_, err := a.Resolve("box", "")
	var sshErr *Error
	if !errors.As(err, &sshErr) || sshErr.Code != CodeSSHClientNotFound || sshErr.Arg != a.SSH {
		t.Errorf("err %v", err)
	}
}
