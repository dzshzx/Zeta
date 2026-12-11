//go:build !windows

package hostlink

import (
	"os"
	"strings"
)

// systemZoneName 是 /etc/localtime 指向的 IANA 时区名；不是指向 zoneinfo 的符号链接时为空。
func systemZoneName() string {
	link, err := os.Readlink("/etc/localtime")
	if err != nil {
		return ""
	}
	_, name, _ := strings.Cut(link, "zoneinfo/")
	return name
}
