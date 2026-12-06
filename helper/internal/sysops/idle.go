package sysops

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
)

const (
	DefaultIdleMinutes = 10
	MaxIdleMinutes     = 1440
)

// ReadIdleMinutes 读这台主机设的闲置超时分钟数；没设或非法时返回 DefaultIdleMinutes。
func ReadIdleMinutes(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return DefaultIdleMinutes
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || n < 0 || n > MaxIdleMinutes {
		return DefaultIdleMinutes
	}
	return n
}

// WriteIdleMinutes 原子写入闲置超时分钟数（0 表示不自动结束）。
func WriteIdleMinutes(path string, minutes *int) error {
	if minutes == nil || *minutes < 0 || *minutes > MaxIdleMinutes {
		return locales.Err("errIdleMinutes", "max", strconv.Itoa(MaxIdleMinutes))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, []byte(strconv.Itoa(*minutes)+"\n"))
}
