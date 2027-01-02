package sshlink

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshtest"
	"golang.org/x/crypto/ssh"
)

func TestParseKeyPassphraseAndFormats(t *testing.T) {
	_, lockedEd := sshtest.NewKeyPEM(t, "pass123")
	if _, _, err := ParseKey(lockedEd, ""); !errors.Is(err, ErrPassphraseMissing) {
		t.Fatalf("missing passphrase err = %v, want ErrPassphraseMissing", err)
	}
	if _, _, err := ParseKey(lockedEd, "wrong"); err == nil || errors.Is(err, ErrPassphraseMissing) {
		t.Fatalf("wrong passphrase err = %v", err)
	}
	signer, plainPEM, err := ParseKey(lockedEd, "pass123")
	if err != nil {
		t.Fatalf("ParseKey ed25519: %v", err)
	}
	again, _, err := ParseKey(plainPEM, "")
	if err != nil || ssh.FingerprintSHA256(again.PublicKey()) != ssh.FingerprintSHA256(signer.PublicKey()) {
		t.Fatalf("re-parse plain PEM failed: %v", err)
	}

	rsaSigner, lockedRSA := sshtest.NewRSAKey(t, "rsa-pass")
	parsedRSA, _, err := ParseKey(lockedRSA, "rsa-pass")
	if err != nil {
		t.Fatalf("ParseKey rsa: %v", err)
	}
	if ssh.FingerprintSHA256(parsedRSA.PublicKey()) != ssh.FingerprintSHA256(rsaSigner.PublicKey()) {
		t.Fatalf("rsa fingerprint mismatch")
	}
	if _, ok := parsedRSA.(ssh.MultiAlgorithmSigner); !ok {
		t.Fatalf("parsed RSA signer does not implement ssh.MultiAlgorithmSigner")
	}
}

type multiKeyAuth struct {
	signers []ssh.Signer
	ids     []string
}

func (a multiKeyAuth) Resolve(target, key string) (Route, error) {
	t, ok := ParseTarget(target)
	if !ok {
		return Route{}, Problem("bad target")
	}
	if key != "" {
		for i, id := range a.ids {
			if id == key {
				return Route{Target: t, Signers: []ssh.Signer{a.signers[i]}, SignerIDs: []string{id}, Keys: id}, nil
			}
		}
		return Route{}, Problem("imported key invalid")
	}
	return Route{Target: t, Signers: a.signers, SignerIDs: a.ids, Keys: "multi-keys"}, nil
}

func (a multiKeyAuth) Rejected(Route) error { return Problem("key rejected") }

// 包装签名器必须保留 MultiAlgorithmSigner，确保 RSA 密钥在只接受 rsa-sha2-* 的 OpenSSH 8.8+ 上不会退化为 ssh-rsa（SHA-1）。
func TestMultiKeysWithRSASHA2OnlyServer(t *testing.T) {
	wrong1 := sshtest.NewKey(t)
	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaPEM := sshtest.MarshalPEM(t, rsaPriv, "top-secret")
	rsaSigner, _, err := ParseKey(rsaPEM, "top-secret")
	if err != nil {
		t.Fatal(err)
	}
	wrong2 := sshtest.NewKey(t)

	server := sshtest.StartWithOptions(t, t.TempDir(), sshtest.Options{
		PublicKeyAuthAlgorithms: []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoED25519},
	}, rsaSigner.PublicKey())

	auth := multiKeyAuth{
		signers: []ssh.Signer{wrong1, rsaSigner, wrong2},
		ids:     []string{"k-wrong1", "k-rsa-sha2", KeyZeta},
	}
	links := NewLinks(auth, time.Minute)
	target := "zeta@127.0.0.1:" + strconv.Itoa(server.Port)

	hostKey := EncodeHostKey(server.HostKey.PublicKey())
	seen, matched, res, err := links.ProbePinnedKey(t.Context(), target, "", hostKey, "echo rsa-ok", 10*time.Second)
	if err != nil || res.Stdout != "rsa-ok\n" {
		t.Fatalf("ProbePinnedKey rsa-sha2: err=%v res=%+v", err, res)
	}
	if matched != "k-rsa-sha2" {
		t.Fatalf("matched = %q, want k-rsa-sha2", matched)
	}

	if _, _, _, err := links.ProbePinnedKey(t.Context(), target, "k-wrong1", seen, "echo no", 10*time.Second); err == nil {
		t.Fatal("expected rejection when selecting wrong key")
	}

	var mu sync.Mutex
	var gotHost, gotKey string
	matchedCh := make(chan struct{}, 1)
	links.SetOnKeyMatched(func(hostID, keyID string) {
		mu.Lock()
		gotHost, gotKey = hostID, keyID
		mu.Unlock()
		select {
		case matchedCh <- struct{}{}:
		default:
		}
	})
	h := Host{ID: "r-rsa", Target: target, Home: server.Home, DefaultCwd: server.Home, HostKey: seen}
	p, err := links.StartContext(t.Context(), h, "echo first")
	if err != nil {
		t.Fatalf("Start auto: %v", err)
	}
	if got := p.Capture(nil, 10*time.Second); got.Code != 0 || got.Stdout != "first\n" {
		t.Fatalf("first capture: %+v", got)
	}
	select {
	case <-matchedCh:
	case <-time.After(5 * time.Second):
		t.Fatal("onKeyMatched not called")
	}
	mu.Lock()
	if gotHost != "r-rsa" || gotKey != "k-rsa-sha2" {
		t.Fatalf("onKeyMatched(%q, %q), want (r-rsa, k-rsa-sha2)", gotHost, gotKey)
	}
	mu.Unlock()

	dialedBefore := server.Dialed()
	h.Key = "k-rsa-sha2"
	p2, err := links.StartContext(t.Context(), h, "echo second")
	if err != nil {
		t.Fatalf("Start with matched key: %v", err)
	}
	if got := p2.Capture(nil, 10*time.Second); got.Code != 0 || got.Stdout != "second\n" {
		t.Fatalf("second capture: %+v", got)
	}
	if server.Dialed() != dialedBefore {
		t.Fatalf("reused connection should not redial: before=%d after=%d", dialedBefore, server.Dialed())
	}
}

func TestAutoMatchedLinkReusedByInFlightAutoCallers(t *testing.T) {
	k1 := sshtest.NewKey(t)
	k2 := sshtest.NewKey(t)
	server := sshtest.Start(t, t.TempDir(), k1.PublicKey(), k2.PublicKey())
	auth := multiKeyAuth{
		signers: []ssh.Signer{k1, k2},
		ids:     []string{"k-1", "k-2"},
	}
	links := NewLinks(auth, time.Minute)
	target := "zeta@127.0.0.1:" + strconv.Itoa(server.Port)
	seen, _, _, err := links.ProbePinnedKey(t.Context(), target, "", EncodeHostKey(server.HostKey.PublicKey()), "echo probe", 10*time.Second)
	if err != nil {
		t.Fatalf("ProbePinnedKey: %v", err)
	}

	hAuto := Host{ID: "r-auto", Target: target, Home: server.Home, DefaultCwd: server.Home, HostKey: seen}
	p1, err := links.StartContext(t.Context(), hAuto, "echo first")
	if err != nil {
		t.Fatalf("Start auto: %v", err)
	}
	if got := p1.Capture(nil, 10*time.Second); got.Code != 0 || got.Stdout != "first\n" {
		t.Fatalf("first capture: %+v", got)
	}
	dialedAfterAuto := server.Dialed()

	hMatched := hAuto
	hMatched.Key = "k-1"
	pLong, err := links.StartContext(t.Context(), hMatched, "cat")
	if err != nil {
		t.Fatalf("Start matched: %v", err)
	}
	defer pLong.Close()

	p2, err := links.StartContext(t.Context(), hAuto, "echo still-shared")
	if err != nil {
		t.Fatalf("Start in-flight auto: %v", err)
	}
	if got := p2.Capture(nil, 10*time.Second); got.Code != 0 || got.Stdout != "still-shared\n" {
		t.Fatalf("in-flight auto capture: %+v", got)
	}
	if got := pLong.Capture([]byte("alive\n"), 10*time.Second); got.Code != 0 || got.Stdout != "alive\n" {
		t.Fatalf("concurrent channel on shared link was killed: %+v", got)
	}
	if server.Dialed() != dialedAfterAuto {
		t.Fatalf("unexpected redial: before=%d after=%d", dialedAfterAuto, server.Dialed())
	}

	hOther := hAuto
	hOther.Key = "k-2"
	p3, err := links.StartContext(t.Context(), hOther, "echo k2")
	if err != nil {
		t.Fatalf("Start explicit k-2: %v", err)
	}
	if got := p3.Capture(nil, 10*time.Second); got.Code != 0 || got.Stdout != "k2\n" {
		t.Fatalf("k-2 capture: %+v", got)
	}
	if server.Dialed() != dialedAfterAuto+1 {
		t.Fatalf("explicit key switch should redial once: before=%d after=%d", dialedAfterAuto, server.Dialed())
	}

	links.DropKey("k-2")
	dialedBeforeAuto := server.Dialed()
	p4, err := links.StartContext(t.Context(), hAuto, "echo after-drop")
	if err != nil {
		t.Fatalf("Start auto after DropKey: %v", err)
	}
	if got := p4.Capture(nil, 10*time.Second); got.Code != 0 || got.Stdout != "after-drop\n" {
		t.Fatalf("after-drop capture: %+v", got)
	}
	if server.Dialed() != dialedBeforeAuto+1 {
		t.Fatalf("auto after DropKey should redial: before=%d after=%d", dialedBeforeAuto, server.Dialed())
	}
}

func TestCandidatesExceedMaxAuthTries(t *testing.T) {
	for _, maxTries := range []int{2, 3, 6} {
		t.Run("maxAuthTries="+strconv.Itoa(maxTries), func(t *testing.T) {
			var signers []ssh.Signer
			var ids []string
			for i := 0; i < 7; i++ {
				signers = append(signers, sshtest.NewKey(t))
				ids = append(ids, "k-"+strconv.Itoa(i))
			}
			server := sshtest.StartWithOptions(t, t.TempDir(), sshtest.Options{
				MaxAuthTries: maxTries,
			}, signers[5].PublicKey())

			links := NewLinks(multiKeyAuth{signers: signers, ids: ids}, time.Minute)
			target := "zeta@127.0.0.1:" + strconv.Itoa(server.Port)
			_, matched, res, err := links.ProbePinnedKey(t.Context(), target, "", EncodeHostKey(server.HostKey.PublicKey()), "echo batch-ok", 15*time.Second)
			if err != nil || res.Stdout != "batch-ok\n" {
				t.Fatalf("ProbePinnedKey with maxAuthTries=%d failed: err=%v res=%+v", maxTries, err, res)
			}
			if matched != "k-5" {
				t.Fatalf("matched = %q, want k-5", matched)
			}
		})
	}
}

func TestWrapSignerPreservesInterfaceTypes(t *testing.T) {
	rsaSigner, _ := sshtest.NewRSAKey(t, "")
	wrappedRSA := wrapSigner(rsaSigner, nil)
	if _, ok := wrappedRSA.(ssh.MultiAlgorithmSigner); !ok {
		t.Fatal("wrapped RSA signer lost ssh.MultiAlgorithmSigner")
	}
	if !strings.Contains(strings.Join(wrappedRSA.(ssh.MultiAlgorithmSigner).Algorithms(), ","), ssh.KeyAlgoRSASHA256) {
		t.Fatalf("wrapped RSA algorithms missing rsa-sha2-256: %v", wrappedRSA.(ssh.MultiAlgorithmSigner).Algorithms())
	}
}
