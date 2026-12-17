package sshlink

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/sshtest"
	"golang.org/x/crypto/ssh"
)

func TestParseResolvedConfigTokensAndNoneValues(t *testing.T) {
	out := strings.Join([]string{
		"hostname 10.0.0.8",
		"user alice",
		"port 2222",
		"proxyjump none",
		"proxycommand NONE",
		"identityfile ~/.ssh/id_%n_%p_%r_%u_%h_%%",
		"identityfile %d/.ssh/id_ed25519",
	}, "\n")
	cfg, err := ParseResolvedConfig("prod-box", out, "/home/zeta", "zeta")
	if err != nil {
		t.Fatalf("ParseResolvedConfig: %v", err)
	}
	if cfg.Target.String() != "alice@10.0.0.8:2222" {
		t.Fatalf("target = %q", cfg.Target.String())
	}
	if cfg.HasProxy() {
		t.Fatalf("none values should be treated as unset: %+v", cfg)
	}
	wantIDs := []string{
		"/home/zeta/.ssh/id_prod-box_2222_alice_zeta_10.0.0.8_%",
		"/home/zeta/.ssh/id_ed25519",
	}
	if !reflect.DeepEqual(cfg.IdentityFiles, wantIDs) {
		t.Fatalf("IdentityFiles = %v, want %v", cfg.IdentityFiles, wantIDs)
	}

	withProxy := "hostname 10.0.0.9\nuser bob\nport 2200\nproxyjump bastion\n"
	cfg2, err := ParseResolvedConfig("jump-box", withProxy, "/home/zeta", "zeta")
	if err != nil {
		t.Fatalf("ParseResolvedConfig proxy: %v", err)
	}
	if !cfg2.HasProxy() || cfg2.ProxyJump != "bastion" {
		t.Fatalf("unexpected proxy cfg: %+v", cfg2)
	}
}

func TestConfigHostsFollowsIncludesSafely(t *testing.T) {
	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	confD := filepath.Join(sshDir, "config.d")
	if err := os.MkdirAll(confD, 0700); err != nil {
		t.Fatal(err)
	}
	mainCfg := "Include config.d/*.conf\nHost main-box *\n  HostName 10.0.0.1\n"
	subCfg := "Include ../config\nHost sub-a sub-b\n  HostName 10.0.0.2\n"
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(mainCfg), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(confD, "01-extra.conf"), []byte(subCfg), 0600); err != nil {
		t.Fatal(err)
	}
	o := &OpenSSH{Home: home, SSH: "ssh"}
	aliases, err := o.ConfigHosts()
	if err != nil {
		t.Fatalf("ConfigHosts: %v", err)
	}
	want := []string{"main-box", "sub-a", "sub-b"}
	if !reflect.DeepEqual(aliases, want) {
		t.Fatalf("ConfigHosts = %v, want %v", aliases, want)
	}
}

type fakeOpenSSHEnv struct {
	sshG  string
	files map[string][]byte
}

func (f fakeOpenSSHEnv) Run(_ string, _ ...string) (string, string, error) { return f.sshG, "", nil }
func (f fakeOpenSSHEnv) IsFile(p string) bool                              { _, ok := f.files[p]; return ok }
func (f fakeOpenSSHEnv) ReadFile(p string) ([]byte, error) {
	if b, ok := f.files[p]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}
func (f fakeOpenSSHEnv) Glob(string) ([]string, error) { return nil, nil }

func TestOpenSSHResolveUsesInjectableEnv(t *testing.T) {
	signer, pemText := sshtest.NewKeyPEM(t, "")
	env := fakeOpenSSHEnv{
		sshG: "hostname 192.168.1.9\nuser dev\nport 2202\nidentityfile ~/.ssh/missing\nidentityfile ~/.ssh/id_ok\n",
		files: map[string][]byte{
			"/home/dev/.ssh/id_ok": []byte(pemText),
		},
	}
	o := &OpenSSH{Home: "/home/dev", SSH: "fake-ssh", Env: env}
	route, err := o.Resolve("my-dev", "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if route.Target.String() != "dev@192.168.1.9:2202" || len(route.Signers) != 1 {
		t.Fatalf("route = %+v", route)
	}
	if ssh.FingerprintSHA256(route.Signers[0].PublicKey()) != ssh.FingerprintSHA256(signer.PublicKey()) {
		t.Fatal("wrong signer loaded from fake env")
	}
}
