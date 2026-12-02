package cfgtest_test

import (
	"os"
	"testing"

	"github.com/dzshzx/Zeta/hub/claudecfg/cfgtest"
)

// 测试进程结束时删掉 cfgtest 编出来的 zeta-helper。
func TestMain(m *testing.M) { os.Exit(cfgtest.Main(m)) }
