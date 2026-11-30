package locales

import "github.com/dzshzx/Zeta/client/sshlink"

func init() {
	sshlink.SetFormatter(formatSSH)
}

var sshFormatters = map[sshlink.Code]func(arg, detail string) string{
	sshlink.CodeBadConfigTarget:       func(_, _ string) string { return SshConfigHint() },
	sshlink.CodeBadDirectTarget:       func(_, _ string) string { return SshDirectHint() },
	sshlink.CodeProxyUnsupported:      func(a, _ string) string { return SshProxyUnsupported(a) },
	sshlink.CodeKeysUnreadable:        func(a, _ string) string { return SshKeysUnreadable(a) },
	sshlink.CodeKeyNotFound:           func(a, _ string) string { return SshKeyNotFound(a) },
	sshlink.CodeNoKeyForTarget:        func(a, _ string) string { return SshNoKeyForTarget(a) },
	sshlink.CodeKeyRejected:           func(a, _ string) string { return SshKeyRejected(a) },
	sshlink.CodeGivenKeyRejected:      func(_, _ string) string { return SshGivenKeyRejected() },
	sshlink.CodeConfigTimeout:         func(_, _ string) string { return SshConfigTimeout() },
	sshlink.CodeConfigInvalid:         func(_, d string) string { return SshConfigInvalid(d) },
	sshlink.CodeSSHClientNotFound:     func(a, d string) string { return SshClientNotFound(a, d) },
	sshlink.CodeConfigMissingHostName: func(a, _ string) string { return SshConfigMissingHostName(a) },
	sshlink.CodeConfigMissingUser:     func(a, _ string) string { return SshConfigMissingUser(a) },
	sshlink.CodeHostKeyUnknown:        func(_, _ string) string { return SshHostKeyUnknown() },
	sshlink.CodeHostKeyMismatch:       func(_, _ string) string { return SshHostKeyMismatch() },
	sshlink.CodeHostKeyChanged:        func(_, _ string) string { return SshHostKeyChanged() },
	sshlink.CodeInvalidAcceptHostKey:  func(_, _ string) string { return SshInvalidAcceptHostKey() },
	sshlink.CodeNoDirectKeys:          func(_, _ string) string { return SshNoDirectKeys() },
	sshlink.CodeCandidateKeysRejected: func(_, _ string) string { return SshCandidateKeysRejected() },
	sshlink.CodeViaDebianOnly:         func(a, _ string) string { return SshViaDebianOnly(a) },
	sshlink.CodeMissingHostKey:        func(a, _ string) string { return SshMissingHostKey(a) },
	sshlink.CodeCorruptHostKey:        func(_, _ string) string { return SshCorruptHostKey() },
	sshlink.CodeDisconnected:          func(_, _ string) string { return SshDisconnected() },
	sshlink.CodePassphraseRequired:    func(_, _ string) string { return SshPassphraseRequired() },
	sshlink.CodeHostNotFound:          func(_, _ string) string { return SshHostNotFound() },
	sshlink.CodeUnreachable:           func(_, _ string) string { return SshUnreachable() },
	sshlink.CodeTimeout:               func(_, _ string) string { return SshTimeout() },
	sshlink.CodeRefused:               func(_, _ string) string { return SshRefused() },
	sshlink.CodeNoCommonAlgorithm:     func(_, d string) string { return SshNoCommonAlgorithm(d) },
	sshlink.CodeConnectionReset:       func(_, _ string) string { return SshConnectionReset() },
	sshlink.CodeDeviceNameTooLong:     func(_, _ string) string { return SshDeviceNameTooLong() },
	sshlink.CodeDeviceNameTaken:       func(a, _ string) string { return SshDeviceNameTaken(a) },
}

func formatSSH(code sshlink.Code, arg, detail string) string {
	if fn, ok := sshFormatters[code]; ok {
		return fn(arg, detail)
	}
	return ""
}
