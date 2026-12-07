package claudeswitch

import (
	"fmt"
	"io"

	"github.com/dzshzx/Zeta/helper/claudeswitch/account"
)

// printSettings 是 claude-switch settings：按本进程的环境（account.Environ）把这次起 claude 该带的 --settings 文件
// 打一行，不该带时什么都不打。给终端里包着 claude 的 shell 函数调，所以只读几个小文件，不读 /proc、不拿锁，总是退出 0。
func (s *Switcher) printSettings(w io.Writer) int {
	if path := account.Environ().Settings(s.Home); path != "" {
		fmt.Fprintln(w, path)
	}
	return 0
}
