package sshlink

import "sync/atomic"

// Code 标识 sshlink 产生的面向用户的连接、配置、设备名或密钥错误种类。
// 面向用户的文案由上层文字表通过 SetFormatter 按当前界面语言格式化；未注册时回退内置英文。
type Code string

const (
	CodeBadConfigTarget       Code = "sshConfigHint"
	CodeBadDirectTarget       Code = "sshDirectHint"
	CodeProxyUnsupported      Code = "sshProxyUnsupported"
	CodeKeysUnreadable        Code = "sshKeysUnreadable"
	CodeKeyNotFound           Code = "sshKeyNotFound"
	CodeNoKeyForTarget        Code = "sshNoKeyForTarget"
	CodeKeyRejected           Code = "sshKeyRejected"
	CodeGivenKeyRejected      Code = "sshGivenKeyRejected"
	CodeConfigTimeout         Code = "sshConfigTimeout"
	CodeConfigInvalid         Code = "sshConfigInvalid"
	CodeSSHClientNotFound     Code = "sshClientNotFound"
	CodeConfigMissingHostName Code = "sshConfigMissingHostName"
	CodeConfigMissingUser     Code = "sshConfigMissingUser"
	CodeHostKeyUnknown        Code = "sshHostKeyUnknown"
	CodeHostKeyMismatch       Code = "sshHostKeyMismatch"
	CodeHostKeyChanged        Code = "sshHostKeyChanged"
	CodeInvalidAcceptHostKey  Code = "sshInvalidAcceptHostKey"
	CodeNoDirectKeys          Code = "sshNoDirectKeys"
	CodeCandidateKeysRejected Code = "sshCandidateKeysRejected"
	CodeViaDebianOnly         Code = "sshViaDebianOnly"
	CodeMissingHostKey        Code = "sshMissingHostKey"
	CodeCorruptHostKey        Code = "sshCorruptHostKey"
	CodeDisconnected          Code = "sshDisconnected"
	CodePassphraseRequired    Code = "sshPassphraseRequired"
	CodeHostNotFound          Code = "sshHostNotFound"
	CodeUnreachable           Code = "sshUnreachable"
	CodeTimeout               Code = "sshTimeout"
	CodeRefused               Code = "sshRefused"
	CodeNoCommonAlgorithm     Code = "sshNoCommonAlgorithm"
	CodeConnectionReset       Code = "sshConnectionReset"
	CodeDeviceNameTooLong     Code = "sshDeviceNameTooLong"
	CodeDeviceNameTaken       Code = "sshDeviceNameTaken"
)

// Error 是带有结构化错误码和参数的 SSH 错误；Error() 每次调用按当前界面语言出字。
type Error struct {
	Code   Code
	Arg    string
	Detail string
}

func (e *Error) Error() string { return format(e.Code, e.Arg, e.Detail) }

// Formatter 把 Code 与参数格式化为当前界面语言的文案；返回空串时回退内置英文。
type Formatter func(code Code, arg, detail string) string

var currentFormatter atomic.Pointer[Formatter]

// SetFormatter 注册面向用户的错误与提示格式化函数（通常由 hub/locales 在初始化时登记）。传 nil 恢复默认英文。
func SetFormatter(fn Formatter) {
	if fn == nil {
		currentFormatter.Store(nil)
		return
	}
	currentFormatter.Store(&fn)
}

func format(code Code, arg, detail string) string {
	if p := currentFormatter.Load(); p != nil && *p != nil {
		if s := (*p)(code, arg, detail); s != "" {
			return s
		}
	}
	if fn, ok := defaultFormats[code]; ok {
		return fn(arg, detail)
	}
	return string(code)
}

var defaultFormats = map[Code]func(arg, detail string) string{
	CodeBadConfigTarget:  func(_, _ string) string { return "Enter a host from your SSH config, or user@host[:port]." },
	CodeBadDirectTarget:  func(_, _ string) string { return "Use user@host, or user@host:port if the port isn't 22" },
	CodeProxyUnsupported: func(a, _ string) string { return "Jump hosts and proxy commands aren't supported (" + a + ")" },
	CodeKeysUnreadable: func(a, _ string) string {
		return "Couldn't read SSH key " + a + " (passphrase-protected keys aren't supported)"
	},
	CodeKeyNotFound:           func(a, _ string) string { return "SSH key " + a + " not found" },
	CodeNoKeyForTarget:        func(a, _ string) string { return "No SSH key found for " + a + "; choose one" },
	CodeKeyRejected:           func(a, _ string) string { return "The server rejected SSH key " + a },
	CodeGivenKeyRejected:      func(_, _ string) string { return "The server rejected the key" },
	CodeConfigTimeout:         func(_, _ string) string { return "Timed out reading SSH config" },
	CodeConfigInvalid:         func(_, d string) string { return "Invalid SSH config: " + d },
	CodeSSHClientNotFound:     func(a, d string) string { return "OpenSSH client (" + a + ") not found: " + d },
	CodeConfigMissingHostName: func(a, _ string) string { return "SSH config for " + a + " is missing HostName" },
	CodeConfigMissingUser:     func(a, _ string) string { return "SSH config for " + a + " is missing User" },
	CodeHostKeyUnknown:        func(_, _ string) string { return "No host key fingerprint found for this host in known_hosts" },
	CodeHostKeyMismatch:       func(_, _ string) string { return "Host key fingerprint doesn't match known_hosts" },
	CodeHostKeyChanged: func(_, _ string) string {
		return "The host key fingerprint doesn't match the saved one (the device may have been reinstalled, or this may be a different machine)"
	},
	CodeInvalidAcceptHostKey:  func(_, _ string) string { return "The trusted host key fingerprint isn't valid" },
	CodeNoDirectKeys:          func(_, _ string) string { return "No SSH private key available for direct connection" },
	CodeCandidateKeysRejected: func(_, _ string) string { return "The server rejected the candidate private keys" },
	CodeViaDebianOnly: func(a, _ string) string {
		return "“" + a + "” connects through the phone's Debian and can't be reached from desktop"
	},
	CodeMissingHostKey:     func(a, _ string) string { return "“" + a + "” has no saved host key fingerprint" },
	CodeCorruptHostKey:     func(_, _ string) string { return "The saved host key fingerprint is invalid" },
	CodeDisconnected:       func(_, _ string) string { return "Connection closed" },
	CodePassphraseRequired: func(_, _ string) string { return "This private key is protected by a passphrase; enter it" },
	CodeHostNotFound:       func(_, _ string) string { return "Can't find this device (couldn't resolve the address)" },
	CodeUnreachable:        func(_, _ string) string { return "Network unreachable" },
	CodeTimeout:            func(_, _ string) string { return "Connection timed out" },
	CodeRefused:            func(_, _ string) string { return "Connection refused (no SSH service on that port)" },
	CodeNoCommonAlgorithm: func(_, d string) string {
		return "Couldn't negotiate a common encryption algorithm with the server: " + d
	},
	CodeConnectionReset:   func(_, _ string) string { return "The remote host closed the connection" },
	CodeDeviceNameTooLong: func(_, _ string) string { return "Name is too long" },
	CodeDeviceNameTaken:   func(a, _ string) string { return "A device named “" + a + "” already exists" },
}

// ConfigHint 是带 SSH 配置别名的地址写法提示（按当前界面语言出字）。
func ConfigHint() string { return format(CodeBadConfigTarget, "", "") }

// DirectHint 是直连地址的写法提示（按当前界面语言出字）。
func DirectHint() string { return format(CodeBadDirectTarget, "", "") }
