package desk

import (
	"strings"
	"testing"
)

// 交互 shell 里的恢复脚本要用裸命令名，用户给 CLI 配的 alias 才会生效。
func TestResumeScriptsUseBareCommandNames(t *testing.T) {
	for name, script := range map[string]string{"claude": resumeScript, "agy": agyScript} {
		if strings.Contains(script, "ZETA_") {
			t.Errorf("%s 恢复脚本含 ZETA_*_BIN 展开，alias 不会生效：%s", name, script)
		}
		if !strings.Contains(script, name+" --") {
			t.Errorf("%s 恢复脚本没有裸命令名：%s", name, script)
		}
	}
}
