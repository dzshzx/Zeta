package sshlink

import (
	"bytes"
	"context"
	"errors"
	"net"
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

func untrustedHostKeyError(status string) *Error {
	if status == TrustUnknown {
		return &Error{Code: CodeHostKeyUnknown}
	}
	return &Error{Code: CodeHostKeyMismatch}
}

// ProbeWithCandidates 使用仅驻留内存的候选私钥做一次直连探测，并严格对照 TrustedHostKeys / AcceptHostKey 核对主机公钥：
// 既不自动信任无记录或指纹不匹配的主机，也不在成功前保存任何私钥。
func (l *Links) ProbeWithCandidates(opts CandidateProbeOptions) (CandidateProbeResult, error) {
	target, ok := ParseTarget(opts.Target)
	if !ok {
		return CandidateProbeResult{}, &Error{Code: CodeBadDirectTarget}
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = ProbeTimeout
	}
	trusted := parseTrustedHostKeys(opts.TrustedHostKeys)
	var acceptBlob []byte
	if opts.AcceptHostKey != "" {
		k := ParseHostKey(opts.AcceptHostKey)
		if k == nil {
			return CandidateProbeResult{}, &Error{Code: CodeInvalidAcceptHostKey}
		}
		acceptBlob = k.Marshal()
	}

	resolved, firstLocked := prepareCandidates(opts.Candidates)
	if len(resolved) == 0 && firstLocked == nil {
		return CandidateProbeResult{}, &Error{Code: CodeNoDirectKeys}
	}
	signers := make([]ssh.Signer, len(resolved))
	for i, c := range resolved {
		signers[i] = c.signer
	}

	out := CandidateProbeResult{TrustStatus: TrustOK}
	// 只有带口令的候选时 signers 为空，仍握手一次，先完成主机指纹核对，再提示需要口令
	client, hit, err := dialSigners(context.Background(), l.dial, dialPlan{
		target:  target,
		signers: signers,
		algos:   hostKeyAlgorithmsMulti(acceptBlob, trusted),
		hostKey: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			out.HostKey = EncodeHostKey(key)
			if status := trustOf(key.Marshal(), trusted, acceptBlob); status != TrustOK {
				return untrustedHostKeyError(status)
			}
			return nil
		},
	})
	var sshErr *Error
	switch {
	case errors.As(err, &sshErr) && sshErr.Code == CodeHostKeyUnknown:
		out.TrustStatus = TrustUnknown
		return out, sshErr
	case errors.As(err, &sshErr) && sshErr.Code == CodeHostKeyMismatch:
		out.TrustStatus = TrustMismatch
		return out, sshErr
	case errors.Is(err, errAuthRejected) && firstLocked != nil:
		out.NeedsPassphraseID = firstLocked.ID
		out.NeedsPassphraseName = firstLocked.Name
		return out, ErrPassphraseMissing
	case errors.Is(err, errAuthRejected):
		return out, &Error{Code: CodeCandidateKeysRejected}
	case err != nil:
		return out, err
	}
	defer client.Close()

	if hit >= 0 {
		matched := resolved[hit]
		out.MatchedID = matched.id
		out.MatchedName = matched.name
		out.MatchedExternal = matched.external
		out.MatchedPEM = matched.plainPEM
		out.MatchedPublicKey, out.MatchedFingerprint, out.MatchedAlgorithm = PublicKeyInfo(matched.signer.PublicKey())
	}
	out.Result, err = runOnce(client, opts.Command, timeout)
	return out, err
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

// trustOf 核对主机公钥 blob：给了 acceptBlob 时只认它，否则须在 trusted 里。
func trustOf(blob []byte, trusted [][]byte, acceptBlob []byte) string {
	if acceptBlob != nil {
		if bytes.Equal(blob, acceptBlob) {
			return TrustOK
		}
		return TrustMismatch
	}
	if len(trusted) == 0 {
		return TrustUnknown
	}
	for _, okBlob := range trusted {
		if bytes.Equal(blob, okBlob) {
			return TrustOK
		}
	}
	return TrustMismatch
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
