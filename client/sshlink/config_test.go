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

func TestParseResolvedConfigTokensAndNoneValues(t *testing.T) {
	out := strings.Join([]string{
		"hostname 10.0.0.8",
		"user alice",
		"port 2222",
		"hostkeyalias none",
		"proxyjump none",
		"proxycommand NONE",
		"identityfile ~/.ssh/id_%n_%p_%r_%u_%h_%%",
		"identityfile %d/.ssh/id_ed25519",
		"userknownhostsfile ~/.ssh/known_hosts ~/.ssh/known_hosts2 none",
		"userknownhostsfile /etc/ssh/custom_known_hosts",
	}, "\n")
	cfg, err := ParseResolvedConfig("prod-box", out, "/home/zeta", "zeta")
	if err != nil {
		t.Fatalf("ParseResolvedConfig: %v", err)
	}
	if cfg.Target.String() != "alice@10.0.0.8:2222" {
		t.Fatalf("target = %q", cfg.Target.String())
	}
	if cfg.HasProxy() || cfg.HostKeyAlias != "" {
		t.Fatalf("none values should be treated as unset: %+v", cfg)
	}
	if got := cfg.KnownHostsLookupKey(); got != "[10.0.0.8]:2222" {
		t.Fatalf("lookup = %q, want [10.0.0.8]:2222", got)
	}
	wantIDs := []string{
		"/home/zeta/.ssh/id_prod-box_2222_alice_zeta_10.0.0.8_%",
		"/home/zeta/.ssh/id_ed25519",
	}
	if !reflect.DeepEqual(cfg.IdentityFiles, wantIDs) {
		t.Fatalf("IdentityFiles = %v, want %v", cfg.IdentityFiles, wantIDs)
	}
	wantKH := []string{
		"/home/zeta/.ssh/known_hosts",
		"/home/zeta/.ssh/known_hosts2",
		"/etc/ssh/custom_known_hosts",
	}
	if !reflect.DeepEqual(cfg.KnownHostsFiles, wantKH) {
		t.Fatalf("KnownHostsFiles = %v, want %v", cfg.KnownHostsFiles, wantKH)
	}

	// HostKeyAlias 非 none 时优先用作 lookup；ProxyJump/ProxyCommand 非 none 时 HasProxy 为真
	withProxy := "hostname 10.0.0.9\nuser bob\nport 2200\nhostkeyalias alias-key\nproxyjump bastion\n"
	cfg2, err := ParseResolvedConfig("jump-box", withProxy, "/home/zeta", "zeta")
	if err != nil {
		t.Fatalf("ParseResolvedConfig proxy: %v", err)
	}
	if !cfg2.HasProxy() || cfg2.ProxyJump != "bastion" || cfg2.KnownHostsLookupKey() != "alias-key" {
		t.Fatalf("unexpected proxy/alias cfg: %+v", cfg2)
	}
}

func TestParseKnownHostsHashedAndRevoked(t *testing.T) {
	pub1 := sshtest.NewKey(t).PublicKey()
	pub2 := sshtest.NewKey(t).PublicKey()
	revoked := sshtest.NewKey(t).PublicKey()

	dir := t.TempDir()
	kh := filepath.Join(dir, "known_hosts")
	line1 := "[127.0.0.1]:2222 " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub1))) + "\n"
	line2 := "example.com " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub2))) + "\n"
	lineRev := "@revoked [127.0.0.1]:2222 " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(revoked))) + "\n"
	if err := os.WriteFile(kh, []byte(line1+line2+lineRev), 0600); err != nil {
		t.Fatal(err)
	}
	// 用真实 ssh-keygen -H 散列化并 -F 查出（模拟 HashKnownHosts yes）
	if out, err := exec.Command("ssh-keygen", "-H", "-f", kh).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen -H: %v: %s", err, out)
	}
	found, err := exec.Command("ssh-keygen", "-F", "[127.0.0.1]:2222", "-f", kh).CombinedOutput()
	if err != nil {
		t.Fatalf("ssh-keygen -F: %v: %s", err, found)
	}
	if !strings.Contains(string(found), "|1|") {
		t.Fatalf("expected hashed known_hosts output, got:\n%s", found)
	}
	got := ParseKnownHostsBase64(string(found))
	want := []string{EncodeHostKey(pub1)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseKnownHostsBase64 = %v, want %v", got, want)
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
	// 故意含反向循环 Include，验证不死循环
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
			"/home/debian/.ssh/id_ok": []byte(pemText),
		},
	}
	o := &OpenSSH{Home: "/home/debian", SSH: "fake-ssh", Env: env}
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

func TestProbeWithCandidatesTrustAndPassphrase(t *testing.T) {
	wrongSigner, wrongPEM := sshtest.NewKeyPEM(t, "")
	_ = wrongSigner
	goodSigner, lockedPEM := sshtest.NewKeyPEM(t, "unlock-me")
	server := sshtest.Start(t, t.TempDir(), goodSigner.PublicKey())
	target := "zeta@127.0.0.1:" + strconv.Itoa(server.Port)
	links := NewLinks(KeyAuth{Signer: wrongSigner}, time.Minute)
	serverHostKey := EncodeHostKey(server.HostKey.PublicKey())

	// 1. 无 known_hosts 记录 -> TrustUnknown（不自动信任）
	rUnknown, err := links.ProbeWithCandidates(CandidateProbeOptions{
		Target:  target,
		Command: "echo hi",
		Candidates: []MemoryCandidate{
			{ID: "/home/u/.ssh/id_wrong", Name: "id_wrong", PEM: wrongPEM, External: true},
		},
	})
	if err == nil || rUnknown.TrustStatus != TrustUnknown || rUnknown.HostKey != serverHostKey {
		t.Fatalf("expected TrustUnknown, got res=%+v err=%v", rUnknown, err)
	}

	// 2. known_hosts 指纹对不上 -> TrustMismatch（不自动信任）
	otherHostKey := EncodeHostKey(sshtest.NewKey(t).PublicKey())
	rMismatch, err := links.ProbeWithCandidates(CandidateProbeOptions{
		Target:          target,
		Command:         "echo hi",
		TrustedHostKeys: []string{otherHostKey},
		Candidates: []MemoryCandidate{
			{ID: "/home/u/.ssh/id_wrong", Name: "id_wrong", PEM: wrongPEM, External: true},
		},
	})
	if err == nil || rMismatch.TrustStatus != TrustMismatch || rMismatch.HostKey != serverHostKey {
		t.Fatalf("expected TrustMismatch, got res=%+v err=%v", rMismatch, err)
	}

	// 3. known_hosts 命中，但候选里有效的私钥带口令 -> 提示 NeedsPassphrase
	rLocked, err := links.ProbeWithCandidates(CandidateProbeOptions{
		Target:          target,
		Command:         "echo hi",
		TrustedHostKeys: []string{serverHostKey},
		Candidates: []MemoryCandidate{
			{ID: "/home/u/.ssh/id_wrong", Name: "id_wrong", PEM: wrongPEM, External: true},
			{ID: "/home/u/.ssh/id_locked", Name: "id_locked", PEM: lockedPEM, External: true},
		},
	})
	if !errors.Is(err, ErrPassphraseMissing) || rLocked.NeedsPassphraseID != "/home/u/.ssh/id_locked" {
		t.Fatalf("expected ErrPassphraseMissing for id_locked, got res=%+v err=%v", rLocked, err)
	}

	// 4. 补上口令后探测成功，返回通过的那把候选的去口令 PEM 与元数据
	rOk, err := links.ProbeWithCandidates(CandidateProbeOptions{
		Target:          target,
		Command:         "echo migrated",
		TrustedHostKeys: []string{serverHostKey},
		Candidates: []MemoryCandidate{
			{ID: "/home/u/.ssh/id_wrong", Name: "id_wrong", PEM: wrongPEM, External: true},
			{ID: "/home/u/.ssh/id_locked", Name: "id_locked", PEM: lockedPEM, Passphrase: "unlock-me", External: true},
		},
	})
	if err != nil || rOk.Result.Stdout != "migrated\n" {
		t.Fatalf("ProbeWithCandidates ok failed: res=%+v err=%v", rOk, err)
	}
	if !rOk.MatchedExternal || rOk.MatchedID != "/home/u/.ssh/id_locked" || rOk.MatchedPEM == "" {
		t.Fatalf("unexpected matched candidate info: %+v", rOk)
	}
	if _, _, err := ParseKey(rOk.MatchedPEM, ""); err != nil {
		t.Fatalf("MatchedPEM should be unencrypted: %v", err)
	}
}
