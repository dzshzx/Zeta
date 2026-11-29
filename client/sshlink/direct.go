package sshlink

import (
	"bytes"
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// TrustStatus 表示直连探测时对方主机公钥与 known_hosts 记录的核对结果。
const (
	TrustOK       = "ok"
	TrustUnknown  = "unknown"
	TrustMismatch = "mismatch"
)

// MemoryCandidate 是一把仅驻留内存的候选私钥（探测成功前不落盘进密钥库）。
type MemoryCandidate struct {
	ID         string
	Name       string
	PEM        string
	Passphrase string
	// Signer 非 nil 时直接用该签名器（例如已有密钥库或 Zeta 自己的密钥）；否则从 PEM 解析。
	Signer ssh.Signer
	// External 为真表示来自外部文件（如 Debian ~/.ssh），探测成功后需由调用方保存进密钥库。
	External bool
}

// CandidateProbeOptions 是内存多候选直连探测的输入。
type CandidateProbeOptions struct {
	Target          string
	Command         string
	Timeout         time.Duration
	TrustedHostKeys []string // known_hosts 解析出的全部可信主机公钥（base64）
	AcceptHostKey   string   // 用户明确确认信任的对方主机公钥（base64）；非空时只认这一把
	Candidates      []MemoryCandidate
}

// CandidateProbeResult 是内存多候选直连探测的输出。
type CandidateProbeResult struct {
	HostKey             string // 看到的对方主机公钥（base64）
	TrustStatus         string // TrustOK / TrustUnknown / TrustMismatch
	MatchedID           string // 认证通过的候选 ID
	MatchedName         string
	MatchedExternal     bool   // 通过的是否外部候选（成功后才落盘进密钥库）
	MatchedPEM          string // 外部候选去口令后的 OpenSSH PEM
	MatchedPublicKey    string // authorized_keys 行
	MatchedFingerprint  string // SHA256:...
	MatchedAlgorithm    string // 公钥算法类型
	NeedsPassphraseID   string // 若无口令候选均未通，需要口令的首个候选 ID
	NeedsPassphraseName string // 同上的候选名称
	Result              Result
}

type untrustedHostKeyError struct {
	seen   string
	status string
}

func (e *untrustedHostKeyError) Error() string {
	if e.status == TrustUnknown {
		return "known_hosts 中没有该主机的指纹记录"
	}
	return "主机指纹与 known_hosts 记录不匹配"
}

// ProbeWithCandidates 使用仅驻留内存的候选私钥做一次直连探测，并严格对照 TrustedHostKeys / AcceptHostKey 核对主机公钥：
// 既不自动信任无记录或指纹不匹配的主机，也不在成功前保存任何私钥。
func (l *Links) ProbeWithCandidates(opts CandidateProbeOptions) (CandidateProbeResult, error) {
	target, ok := ParseTarget(opts.Target)
	if !ok {
		return CandidateProbeResult{}, Problem("地址写成 用户@主机，端口不是 22 的写成 用户@主机:端口")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	trusted := parseTrustedHostKeys(opts.TrustedHostKeys)
	var acceptBlob []byte
	if opts.AcceptHostKey != "" {
		k := ParseHostKey(opts.AcceptHostKey)
		if k == nil {
			return CandidateProbeResult{}, Problem("确认信任的主机指纹格式有误")
		}
		acceptBlob = k.Marshal()
	}

	resolved, firstLocked := prepareCandidates(opts.Candidates)
	if len(resolved) == 0 && firstLocked == nil {
		return CandidateProbeResult{}, Problem("没有可用于直连的 SSH 私钥")
	}

	seen, matched, client, err := dialWithHostCheck(l.dial, target, resolved, trusted, acceptBlob)
	out := CandidateProbeResult{HostKey: seen, TrustStatus: TrustOK}
	var untrusted *untrustedHostKeyError
	if errors.As(err, &untrusted) {
		out.HostKey = untrusted.seen
		out.TrustStatus = untrusted.status
		return out, untrusted
	}
	if err != nil {
		if firstLocked != nil && isAuthRejectedOrEmpty(err, len(resolved)) {
			out.NeedsPassphraseID = firstLocked.ID
			out.NeedsPassphraseName = firstLocked.Name
			return out, ErrPassphraseMissing
		}
		return out, err
	}
	defer client.Close()

	if matched != nil {
		pub := matched.signer.PublicKey()
		out.MatchedID = matched.id
		out.MatchedName = matched.name
		out.MatchedExternal = matched.external
		out.MatchedPEM = matched.plainPEM
		out.MatchedPublicKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
		out.MatchedFingerprint = ssh.FingerprintSHA256(pub)
		out.MatchedAlgorithm = pub.Type()
	}

	session, err := client.NewSession()
	if err != nil {
		return out, Problem(Describe(err))
	}
	p, err := newProcess(session, Limited(opts.Command, timeout), func() {})
	if err != nil {
		return out, Problem(Describe(err))
	}
	out.Result = p.Capture(nil, timeout)
	return out, nil
}

type preparedCandidate struct {
	id       string
	name     string
	external bool
	signer   ssh.Signer
	plainPEM string
}

func prepareCandidates(list []MemoryCandidate) (ready []preparedCandidate, firstLocked *MemoryCandidate) {
	seenFP := map[string]bool{}
	for i := range list {
		c := list[i]
		if c.Signer != nil {
			fp := ssh.FingerprintSHA256(c.Signer.PublicKey())
			if !seenFP[fp] {
				seenFP[fp] = true
				ready = append(ready, preparedCandidate{
					id: c.ID, name: c.Name, external: c.External, signer: c.Signer,
				})
			}
			continue
		}
		signer, plainPEM, err := ParseKey(c.PEM, c.Passphrase)
		if errors.Is(err, ErrPassphraseMissing) {
			if firstLocked == nil {
				copyItem := c
				firstLocked = &copyItem
			}
			continue
		}
		if err != nil {
			continue
		}
		fp := ssh.FingerprintSHA256(signer.PublicKey())
		if !seenFP[fp] {
			seenFP[fp] = true
			ready = append(ready, preparedCandidate{
				id: c.ID, name: c.Name, external: c.External, signer: signer, plainPEM: plainPEM,
			})
		}
	}
	return ready, firstLocked
}

func parseTrustedHostKeys(list []string) [][]byte {
	var out [][]byte
	for _, b64 := range list {
		if k := ParseHostKey(b64); k != nil {
			out = append(out, k.Marshal())
		}
	}
	return out
}

func isAuthRejectedOrEmpty(err error, count int) bool {
	if count == 0 {
		return true
	}
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "拒绝") ||
		strings.Contains(msg, "unable to authenticate") ||
		strings.Contains(msg, "too many authentication failures")
}

func makeHostKeyCallback(trusted [][]byte, acceptBlob []byte, seen *string) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		blob := key.Marshal()
		*seen = EncodeHostKey(key)
		if acceptBlob != nil {
			if bytes.Equal(blob, acceptBlob) {
				return nil
			}
			return &untrustedHostKeyError{seen: *seen, status: TrustMismatch}
		}
		if len(trusted) == 0 {
			return &untrustedHostKeyError{seen: *seen, status: TrustUnknown}
		}
		for _, okBlob := range trusted {
			if bytes.Equal(blob, okBlob) {
				return nil
			}
		}
		return &untrustedHostKeyError{seen: *seen, status: TrustMismatch}
	}
}

func dialWithHostCheck(
	tcp DialFunc,
	target Target,
	candidates []preparedCandidate,
	trusted [][]byte,
	acceptBlob []byte,
) (seen string, matched *preparedCandidate, client *ssh.Client, err error) {
	hostCallback := makeHostKeyCallback(trusted, acceptBlob, &seen)
	algos := hostKeyAlgorithmsMulti(acceptBlob, trusted)
	// 若只有带口令候选（candidates 为空），仍先发一次握手以便优先完成主机指纹核对，再在认证阶段提示需要口令。
	if len(candidates) == 0 {
		c, dialErr := dialHostOnly(tcp, target, hostCallback, algos)
		if c != nil {
			_ = c.Close()
		}
		return seen, nil, nil, dialErr
	}
	return dialCandidateBatches(tcp, target, candidates, hostCallback, algos, &seen)
}

func dialCandidateBatches(
	tcp DialFunc,
	target Target,
	candidates []preparedCandidate,
	hostCallback ssh.HostKeyCallback,
	algos []string,
	seen *string,
) (string, *preparedCandidate, *ssh.Client, error) {
	batchSize := maxSignersPerDial
	for start := 0; start < len(candidates); {
		end := min(start+batchSize, len(candidates))
		c, hitIdx, outcome, dialErr := dialCandidateBatch(tcp, target, candidates[start:end], hostCallback, algos)
		if dialErr == nil {
			var matched *preparedCandidate
			if hitIdx >= 0 && start+hitIdx < len(candidates) {
				matched = &candidates[start+hitIdx]
			}
			return *seen, matched, c, nil
		}
		switch outcome {
		case authExhausted:
			start = end
			if start >= len(candidates) {
				return *seen, nil, nil, dialErr
			}
		case authCutShort:
			if batchSize > 1 {
				batchSize = max(batchSize/2, 1)
				continue
			}
			start = end
			if start >= len(candidates) {
				return *seen, nil, nil, dialErr
			}
		default:
			return *seen, nil, nil, dialErr
		}
	}
	return *seen, nil, nil, Problem("服务器拒绝了候选私钥")
}

func dialHostOnly(tcp DialFunc, target Target, cb ssh.HostKeyCallback, algos []string) (*ssh.Client, error) {
	cfg := &ssh.ClientConfig{
		User:              target.User,
		Auth:              nil,
		HostKeyCallback:   cb,
		HostKeyAlgorithms: algos,
		Timeout:           dialTimeout,
	}
	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	defer cancel()
	conn, err := tcp(ctx, target.Addr())
	if err != nil {
		return nil, Problem(Describe(err))
	}
	_ = conn.SetDeadline(time.Now().Add(dialTimeout))
	sc, chans, reqs, err := ssh.NewClientConn(conn, target.Addr(), cfg)
	if err != nil {
		_ = conn.Close()
		var untrusted *untrustedHostKeyError
		if errors.As(err, &untrusted) {
			return nil, untrusted
		}
		return nil, Problem("服务器拒绝了候选私钥")
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(sc, chans, reqs), nil
}

func dialCandidateBatch(
	tcp DialFunc,
	target Target,
	batch []preparedCandidate,
	cb ssh.HostKeyCallback,
	algos []string,
) (client *ssh.Client, hitIdx int, outcome authOutcome, err error) {
	hitIdx = -1
	rec := &matchedRecorder{}
	signers := make([]ssh.Signer, 0, len(batch))
	for i := range batch {
		idx := i
		signers = append(signers, wrapSigner(batch[i].signer, func() {
			hitIdx = idx
			rec.set(batch[idx].id)
		}))
	}
	var sawHostKey bool
	wrappedCB := func(h string, a net.Addr, k ssh.PublicKey) error {
		sawHostKey = true
		return cb(h, a, k)
	}
	cfg := &ssh.ClientConfig{
		User:              target.User,
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(signers...)},
		HostKeyCallback:   wrappedCB,
		HostKeyAlgorithms: algos,
		Timeout:           dialTimeout,
	}
	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	defer cancel()
	conn, err := tcp(ctx, target.Addr())
	if err != nil {
		return nil, -1, authFatal, Problem(Describe(err))
	}
	_ = conn.SetDeadline(time.Now().Add(dialTimeout))
	sc, chans, reqs, err := ssh.NewClientConn(conn, target.Addr(), cfg)
	if err != nil {
		_ = conn.Close()
		var untrusted *untrustedHostKeyError
		switch {
		case errors.As(err, &untrusted):
			return nil, -1, authFatal, untrusted
		case isAuthCutShort(err, sawHostKey):
			return nil, -1, authCutShort, Problem("服务器拒绝了候选私钥")
		case strings.Contains(err.Error(), "unable to authenticate"):
			return nil, -1, authExhausted, Problem("服务器拒绝了候选私钥")
		}
		return nil, -1, authFatal, Problem(Describe(err))
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(sc, chans, reqs), hitIdx, authFatal, nil
}

func hostKeyAlgorithmsMulti(acceptBlob []byte, trusted [][]byte) []string {
	if acceptBlob != nil {
		return hostKeyAlgorithms(acceptBlob)
	}
	if len(trusted) == 0 {
		return nil
	}
	var algos []string
	seen := map[string]bool{}
	for _, blob := range trusted {
		for _, a := range hostKeyAlgorithms(blob) {
			if !seen[a] {
				seen[a] = true
				algos = append(algos, a)
			}
		}
	}
	return algos
}
