package wintoast

import (
	"fmt"
	"strings"
)

// Identity 定义单个 Zeta 变体（正式版 Zeta 与测试版 Zeta Dev）在 Windows 通知与 COM 激活中的隔离身份。
// 正式版与测试版必须各自拥有独立的 AUMID、CLSID 与开始菜单快捷方式名，防止并存时互相覆盖或错派回调。
type Identity struct {
	AppName      string
	AUMID        string
	CLSID        string
	CLSIDBytes   GUID
	ShortcutName string
	Group        string
}

const (
	releaseAUMID = "com.dzshzx.zeta.desktop"
	releaseCLSID = "{6E4F8A21-3C7B-4D9E-8F12-5A9B0C3D7E41}"

	devAUMID = "com.dzshzx.zeta.desktop.dev"
	devCLSID = "{9B2D4E73-8F1A-4C65-A3E8-7D4C1B2A5F92}"

	defaultGroup = "zeta"
)

var (
	// ReleaseIdentity 是正式版 Zeta 的通知身份（对齐 windows/mygo.json 与 windows/installer/Zeta.wxs）。
	ReleaseIdentity = Identity{
		AppName:      "Zeta",
		AUMID:        releaseAUMID,
		CLSID:        releaseCLSID,
		CLSIDBytes:   MustParseGUID(releaseCLSID),
		ShortcutName: "Zeta.lnk",
		Group:        defaultGroup,
	}
	// DevIdentity 是测试版 Zeta Dev 的通知身份，与正式版完全隔离。
	DevIdentity = Identity{
		AppName:      "Zeta Dev",
		AUMID:        devAUMID,
		CLSID:        devCLSID,
		CLSIDBytes:   MustParseGUID(devCLSID),
		ShortcutName: "Zeta Dev.lnk",
		Group:        defaultGroup,
	}
)

// IdentityFor 按是否正式版返回对应的通知与 COM 激活身份。
func IdentityFor(release bool) Identity {
	if release {
		return ReleaseIdentity
	}
	return DevIdentity
}

// HasEmbeddingArg 判断启动参数列表是否包含 Windows COM LocalServer32 传入的 -Embedding（或 /Embedding）。
func HasEmbeddingArg(args []string) bool {
	for _, arg := range args {
		trimmed := strings.TrimSpace(arg)
		if strings.EqualFold(trimmed, "-Embedding") || strings.EqualFold(trimmed, "/Embedding") {
			return true
		}
	}
	return false
}

// LocalServerCommand 构造写入 HKCU\Software\Classes\CLSID\{clsid}\LocalServer32 的启动命令行。
func LocalServerCommand(exePath string) (string, error) {
	cleaned := strings.TrimSpace(exePath)
	if cleaned == "" {
		return "", fmt.Errorf("wintoast: empty executable path")
	}
	if strings.ContainsAny(cleaned, "\"\r\n\x00") {
		return "", fmt.Errorf("wintoast: invalid executable path %q", exePath)
	}
	return fmt.Sprintf(`"%s" -Embedding`, cleaned), nil
}
