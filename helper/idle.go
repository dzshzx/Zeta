package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// 闲置超时（docs/core.md「主机」）：没有客户端接着、又闲着的托管进程，host-run 数满这么多分钟就结束它
// （helper/host/daemon.go 的 idleLoop 每分钟查一次，每次都经 host.ReadIdleLimit 重读，改了马上生效）。
// 每台主机一份，存在 ~/.config/<ZETA_NAME>/idle-minutes，几个客户端连同一台主机看到的是同一个值。0 是不自动结束。

const (
	defaultIdleMinutes = 10   // 没设时（同 helper/host 的 ReadIdleLimit，idle_test 核对两边一致）
	maxIdleMinutes     = 1440 // 一天
)

// idleMinutes 读这台主机设的值；没设、读不了或不是 0～maxIdleMinutes 的整数时是默认值（host-run 那边同样按默认算）。
func (e *env) idleMinutes() int {
	data, err := os.ReadFile(e.idle)
	if err != nil {
		return defaultIdleMinutes
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || n < 0 || n > maxIdleMinutes {
		return defaultIdleMinutes
	}
	return n
}

// systemIdleMethod 做 system.idle：读现在的值。
func systemIdleMethod(e *env, _ oneShotParams) (any, error) {
	return obj{"minutes": e.idleMinutes()}, nil
}

// systemSetIdleMethod 做 system.set_idle {minutes}：整份换掉，host-run 读到的是旧值或新值。
func systemSetIdleMethod(e *env, p oneShotParams) (any, error) {
	if p.Minutes == nil || *p.Minutes < 0 || *p.Minutes > maxIdleMinutes {
		return nil, locales.Err("errIdleMinutes", "max", strconv.Itoa(maxIdleMinutes))
	}
	if err := os.MkdirAll(filepath.Dir(e.idle), 0o777); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(e.idle, []byte(strconv.Itoa(*p.Minutes)+"\n")); err != nil {
		return nil, err
	}
	return obj{"minutes": *p.Minutes}, nil
}
