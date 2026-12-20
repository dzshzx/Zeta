package cfgtest_test

import (
	"os"
	"testing"

	"github.com/dzshzx/Zeta/hub/harnesscfg/cfgtest"
)

func TestMain(m *testing.M) { os.Exit(cfgtest.Main(m)) }
