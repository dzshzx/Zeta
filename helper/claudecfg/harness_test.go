package claudecfg

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// harnessdef 认得的每种工具在这里都有自己的一份配置。
func TestEveryHarnessHasASpec(t *testing.T) {
	seen := map[*harnessSpec]bool{}
	for _, h := range harnessdef.All {
		spec := specs[h]
		if spec == nil || spec.Harness != h || seen[spec] {
			t.Fatalf("%s 没有自己的配置", h.Name())
		}
		seen[spec] = true
		if got := New(t.TempDir()).ForHarness(h.Name()).Harness(); got != h {
			t.Errorf("ForHarness(%s) 是 %s 的", h.Name(), got.Name())
		}
	}
}

// 工具没有的能力（harnessdef.Caps），对应的设置方法出错、不写文件。
func TestMissingCapsRefuse(t *testing.T) {
	for _, h := range harnessdef.All {
		s := New(t.TempDir()).ForHarness(h.Name())
		caps := h.Caps()
		if _, err := s.SetCompactWindow(0); (err == nil) != caps.ContextWindow {
			t.Errorf("%s 设上下文窗口：%v", h.Name(), err)
		}
		if err := s.SetAutoMemory(true); (err == nil) != caps.AutoMemory {
			t.Errorf("%s 设自动记忆：%v", h.Name(), err)
		}
		if !caps.ToolPermission {
			if _, err := s.SetDefaultToolPermission("always-proceed"); err == nil {
				t.Errorf("%s 不该能设默认工具放行", h.Name())
			}
		}
	}
}
