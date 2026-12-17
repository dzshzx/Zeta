// Package wintoast 提供 Windows 原生 WinRT Toast 通知（含快捷操作按钮与进程内 COM 回调），
// 在不支持 WinRT Toast 的环境或非 Windows 平台上优雅回退。
package wintoast

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// GUID 与 Windows COM/WinRT 的 16 字节 GUID / IID / CLSID 内存布局一致。
type GUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// ParseGUID 解析形如 "{XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX}" 或不带花括号的标准 GUID 字符串。
func ParseGUID(s string) (GUID, error) {
	raw := strings.TrimSpace(s)
	if strings.HasPrefix(raw, "{") && strings.HasSuffix(raw, "}") {
		raw = raw[1 : len(raw)-1]
	}
	parts := strings.Split(raw, "-")
	if len(parts) != 5 || len(parts[0]) != 8 || len(parts[1]) != 4 || len(parts[2]) != 4 || len(parts[3]) != 4 || len(parts[4]) != 12 {
		return GUID{}, fmt.Errorf("wintoast: invalid GUID %q", s)
	}
	hexStr := parts[0] + parts[1] + parts[2] + parts[3] + parts[4]
	b, err := hex.DecodeString(hexStr)
	if err != nil || len(b) != 16 {
		return GUID{}, fmt.Errorf("wintoast: invalid GUID %q", s)
	}
	var g GUID
	g.Data1 = uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	g.Data2 = uint16(b[4])<<8 | uint16(b[5])
	g.Data3 = uint16(b[6])<<8 | uint16(b[7])
	copy(g.Data4[:], b[8:16])
	return g, nil
}

// MustParseGUID 解析常量 GUID，格式错误时 panic（仅用于包内静态常量）。
func MustParseGUID(s string) GUID {
	g, err := ParseGUID(s)
	if err != nil {
		panic(err)
	}
	return g
}

// String 返回标准大写带花括号的 GUID 字符串。
func (g GUID) String() string {
	return fmt.Sprintf("{%08X-%04X-%04X-%02X%02X-%02X%02X%02X%02X%02X%02X}",
		g.Data1, g.Data2, g.Data3,
		g.Data4[0], g.Data4[1],
		g.Data4[2], g.Data4[3], g.Data4[4], g.Data4[5], g.Data4[6], g.Data4[7],
	)
}

// Equal 比较两个 GUID 是否完全相等。
func (g GUID) Equal(other GUID) bool {
	return g == other
}
