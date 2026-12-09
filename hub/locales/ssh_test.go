package locales

import (
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"unicode"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/egoist/mygo/i18n"
)

func hasHan(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) })
}

func TestSSHLinkErrorsFollowLocale(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	allCodes := []sshlink.Code{
		sshlink.CodeBadConfigTarget,
		sshlink.CodeBadDirectTarget,
		sshlink.CodeProxyUnsupported,
		sshlink.CodeKeysUnreadable,
		sshlink.CodeKeyNotFound,
		sshlink.CodeNoKeyForTarget,
		sshlink.CodeKeyRejected,
		sshlink.CodeGivenKeyRejected,
		sshlink.CodeConfigTimeout,
		sshlink.CodeConfigInvalid,
		sshlink.CodeSSHClientNotFound,
		sshlink.CodeConfigMissingHostName,
		sshlink.CodeConfigMissingUser,
		sshlink.CodeHostKeyUnknown,
		sshlink.CodeHostKeyMismatch,
		sshlink.CodeHostKeyChanged,
		sshlink.CodeInvalidAcceptHostKey,
		sshlink.CodeNoDirectKeys,
		sshlink.CodeCandidateKeysRejected,
		sshlink.CodeViaDebianOnly,
		sshlink.CodeMissingHostKey,
		sshlink.CodeCorruptHostKey,
		sshlink.CodeDisconnected,
		sshlink.CodePassphraseRequired,
		sshlink.CodeHostNotFound,
		sshlink.CodeUnreachable,
		sshlink.CodeTimeout,
		sshlink.CodeRefused,
		sshlink.CodeNoCommonAlgorithm,
		sshlink.CodeConnectionReset,
		sshlink.CodeDeviceNameTooLong,
		sshlink.CodeDeviceNameTaken,
	}

	if len(allCodes) != len(sshFormatters) {
		t.Fatalf("allCodes has %d items, sshFormatters has %d", len(allCodes), len(sshFormatters))
	}

	for _, code := range allCodes {
		err := &sshlink.Error{Code: code, Arg: "devbox", Detail: "bad option"}
		i18n.SetLocaleFunc(func() string { return "zh-Hans" })
		zh := ErrorText(err)
		i18n.SetLocaleFunc(func() string { return "en" })
		en := ErrorText(err)
		if zh == "" || en == "" {
			t.Errorf("%s: empty text zh=%q en=%q", code, zh, en)
		}
		if !hasHan(zh) {
			t.Errorf("%s: zh should contain Chinese: %q", code, zh)
		}
		if hasHan(en) {
			t.Errorf("%s: en should not contain Chinese: %q", code, en)
		}
		if zh == en {
			t.Errorf("%s: zh and en are identical: %q", code, zh)
		}
	}
}

func TestSSHLinkHelpersAndDescribeFollowLocale(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	cases := []struct {
		name string
		got  func() string
		zh   string
		en   string
	}{
		{"ConfigHint", sshlink.ConfigHint, "输入 SSH 配置中的主机名，或 用户@主机[:端口]。", "Enter a host from your SSH config, or user@host[:port]."},
		{"NameTooLong", func() string { return sshlink.NameProblem(strings.Repeat("a", 41), nil) }, "名称过长", "Name is too long"},
		{"NameTaken", func() string { return sshlink.NameProblem("lab", []string{"lab"}) }, "已存在名为「lab」的设备", "A device named “lab” already exists"},
		{"HostKeyChanged", func() string { return sshlink.Describe(&sshlink.HostKeyChangedError{Seen: "abc"}) }, "主机指纹与添加设备时记录的不一致（设备重装过，或连接到了其他机器）", "The host key fingerprint doesn't match the saved one (the device may have been reinstalled, or this may be a different machine)"},
		{"Passphrase", func() string { return sshlink.Describe(sshlink.ErrPassphraseMissing) }, "私钥受密码保护，请输入密码", "This private key is protected by a passphrase; enter it"},
		{"DNS", func() string { return sshlink.Describe(&net.DNSError{Name: "x"}) }, "无法找到该设备（地址解析失败）", "Can't find this device (couldn't resolve the address)"},
		{"Unreachable", func() string { return sshlink.Describe(syscall.ENETUNREACH) }, "网络不通", "Network unreachable"},
		{"Timeout", func() string { return sshlink.Describe(os.ErrDeadlineExceeded) }, "连接超时", "Connection timed out"},
		{"Refused", func() string { return sshlink.Describe(syscall.ECONNREFUSED) }, "连接被拒绝（该端口未运行 SSH 服务）", "Connection refused (no SSH service on that port)"},
		{"NoCommonAlgo", func() string { return sshlink.Describe(errors.New("ssh: no common algorithm for key exchange")) }, "无法与服务器协商加密算法：ssh: no common algorithm for key exchange", "Couldn't negotiate a common encryption algorithm with the server: ssh: no common algorithm for key exchange"},
		{"EOF", func() string { return sshlink.Describe(io.EOF) }, "对方断开了连接", "The remote host closed the connection"},
	}

	for _, tc := range cases {
		i18n.SetLocaleFunc(func() string { return "zh-Hans" })
		if got := tc.got(); got != tc.zh {
			t.Errorf("%s zh = %q, want %q", tc.name, got, tc.zh)
		}
		i18n.SetLocaleFunc(func() string { return "en" })
		if got := tc.got(); got != tc.en {
			t.Errorf("%s en = %q, want %q", tc.name, got, tc.en)
		}
	}

	// 已本地化的 Err 传进 sshlink.Describe 时，即使英文文案里含 timeout/refused 关键词也不能被覆盖。
	i18n.SetLocaleFunc(func() string { return "en" })
	localized := Err(HostSshRefused)
	if got := sshlink.Describe(localized); got != HostSshRefused() {
		t.Errorf("Describe(localized) = %q, want %q", got, HostSshRefused())
	}
}
