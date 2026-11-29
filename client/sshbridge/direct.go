package sshbridge

import (
	"context"
	"errors"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

type candidateSpec struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	PEM        string `json:"pem"`
	Passphrase string `json:"passphrase,omitempty"`
}

type parseSSHConfigReply struct {
	Type            string   `json:"type"`
	ID              int64    `json:"id"`
	Target          string   `json:"target,omitempty"`
	Host            string   `json:"host,omitempty"`
	User            string   `json:"user,omitempty"`
	Port            int      `json:"port,omitempty"`
	HostKeyAlias    string   `json:"host_key_alias,omitempty"`
	LookupKey       string   `json:"lookup_key,omitempty"`
	ProxyJump       string   `json:"proxy_jump,omitempty"`
	ProxyCommand    string   `json:"proxy_command,omitempty"`
	IdentityFiles   []string `json:"identity_files,omitempty"`
	KnownHostsFiles []string `json:"known_hosts_files,omitempty"`
	TrustedHostKeys []string `json:"trusted_host_keys,omitempty"`
	Problem         string   `json:"problem,omitempty"`
}

type probeCandidatesReply struct {
	Type                string `json:"type"`
	ID                  int64  `json:"id"`
	HostKey             string `json:"host_key,omitempty"`
	TrustStatus         string `json:"trust_status,omitempty"`
	MatchedID           string `json:"matched_id,omitempty"`
	MatchedName         string `json:"matched_name,omitempty"`
	MatchedExternal     bool   `json:"matched_external,omitempty"`
	MatchedPEM          string `json:"matched_pem,omitempty"`
	MatchedPublicKey    string `json:"matched_public_key,omitempty"`
	MatchedFingerprint  string `json:"matched_fingerprint,omitempty"`
	MatchedAlgorithm    string `json:"matched_algorithm,omitempty"`
	NeedsPassphraseID   string `json:"needs_passphrase_id,omitempty"`
	NeedsPassphraseName string `json:"needs_passphrase_name,omitempty"`
	Problem             string `json:"problem,omitempty"`
	Code                int    `json:"code"`
	Stdout              string `json:"stdout"`
	Stderr              string `json:"stderr"`
	TimedOut            bool   `json:"timed_out,omitempty"`
}

// parseSSHConfig 解析 ssh -G 与 ssh-keygen -F 输出（共用 client/sshlink 纯函数，兼容散列 known_hosts）。
func (s *server) parseSSHConfig(r request) {
	reply := parseSSHConfigReply{Type: "reply", ID: r.ID}
	if r.KnownHostsOutput != "" {
		reply.TrustedHostKeys = sshlink.ParseKnownHostsBase64(r.KnownHostsOutput)
	}
	if r.SSHGOutput != "" {
		cfg, err := sshlink.ParseResolvedConfig(r.Target, r.SSHGOutput, r.Home, r.LocalUser)
		if err != nil {
			reply.Problem = sshlink.Describe(err)
			_ = s.send(reply)
			return
		}
		reply.Target = cfg.Target.String()
		reply.Host = cfg.Target.Host
		reply.User = cfg.Target.User
		reply.Port = cfg.Target.Port
		reply.HostKeyAlias = cfg.HostKeyAlias
		reply.LookupKey = cfg.KnownHostsLookupKey()
		reply.ProxyJump = cfg.ProxyJump
		reply.ProxyCommand = cfg.ProxyCommand
		reply.IdentityFiles = cfg.IdentityFiles
		reply.KnownHostsFiles = cfg.KnownHostsFiles
	}
	_ = s.send(reply)
}

// probeCandidates 用内存候选私钥（加可选的已有密钥库与 Zeta 自己的密钥）做直连探测，并严格对照 known_hosts 核对主机公钥。
func (s *server) probeCandidates(r request) {
	timeout := time.Duration(r.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	var candidates []sshlink.MemoryCandidate
	for _, c := range r.Candidates {
		candidates = append(candidates, sshlink.MemoryCandidate{
			ID:         c.ID,
			Name:       c.Name,
			PEM:        c.PEM,
			Passphrase: c.Passphrase,
			External:   true,
		})
	}
	if r.IncludeStore {
		if list, err := s.call(context.Background(), callMsg{Method: callListKeys}); err == nil {
			for _, id := range list.keys {
				if id == "" || id == sshlink.KeyZeta {
					continue
				}
				if signer, err := s.importedSigner(id); err == nil {
					candidates = append(candidates, sshlink.MemoryCandidate{
						ID: id, Name: id, Signer: signer, External: false,
					})
				}
			}
		}
		if own, err := s.signer(); err == nil {
			candidates = append(candidates, sshlink.MemoryCandidate{
				ID: sshlink.KeyZeta, Name: "Zeta", Signer: own, External: false,
			})
		}
	}
	res, err := s.links.ProbeWithCandidates(sshlink.CandidateProbeOptions{
		Target:          r.Target,
		Command:         remoteCommand(r.Command, r.Name, r.TZ, true),
		Timeout:         timeout,
		TrustedHostKeys: r.TrustedHostKeys,
		AcceptHostKey:   r.AcceptHostKey,
		Candidates:      candidates,
	})
	reply := probeCandidatesReply{
		Type:                "reply",
		ID:                  r.ID,
		HostKey:             res.HostKey,
		TrustStatus:         res.TrustStatus,
		MatchedID:           res.MatchedID,
		MatchedName:         res.MatchedName,
		MatchedExternal:     res.MatchedExternal,
		MatchedPEM:          res.MatchedPEM,
		MatchedPublicKey:    res.MatchedPublicKey,
		MatchedFingerprint:  res.MatchedFingerprint,
		MatchedAlgorithm:    res.MatchedAlgorithm,
		NeedsPassphraseID:   res.NeedsPassphraseID,
		NeedsPassphraseName: res.NeedsPassphraseName,
	}
	switch {
	case errors.Is(err, sshlink.ErrPassphraseMissing):
		reply.Problem = "私钥受密码保护，请输入密码"
	case err != nil:
		reply.Problem = sshlink.Describe(err)
	default:
		reply.Code = res.Result.Code
		reply.Stdout = res.Result.Stdout
		reply.Stderr = res.Result.Stderr
		reply.TimedOut = res.Result.TimedOut
	}
	_ = s.send(reply)
}
