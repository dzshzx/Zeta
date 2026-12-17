package androidbridge

import (
	"errors"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/locales"
)

type parseKeyReply struct {
	Type            string `json:"type"`
	ID              int64  `json:"id"`
	PEM             string `json:"pem,omitempty"`
	PublicKey       string `json:"public_key,omitempty"`
	Fingerprint     string `json:"fingerprint,omitempty"`
	Algorithm       string `json:"algorithm,omitempty"`
	NeedsPassphrase bool   `json:"needs_passphrase,omitempty"`
	Problem         string `json:"problem,omitempty"`
}

func (s *server) handleParseKey(r request) {
	text := r.KeyText
	if text == "" && len(r.Data) > 0 {
		text = string(r.Data)
	}
	signer, pemText, err := sshlink.ParseKey(text, r.Passphrase)
	reply := parseKeyReply{Type: "reply", ID: r.ID}
	switch {
	case errors.Is(err, sshlink.ErrPassphraseMissing):
		reply.NeedsPassphrase = true
		reply.Problem = sshlink.Describe(err)
	case err != nil:
		reply.Problem = locales.SshKeyUnreadable()
	default:
		reply.PEM = pemText
		reply.PublicKey, reply.Fingerprint, reply.Algorithm = sshlink.PublicKeyInfo(signer.PublicKey())
	}
	_ = s.send(reply)
}
