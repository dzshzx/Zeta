package harnesscfg

import (
	"context"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
)

func TestEveryHarnessHasASpec(t *testing.T) {
	seen := map[*harnessSpec]bool{}
	for _, h := range harnessdef.All {
		spec := specs[h]
		if spec == nil || spec.Harness != h || seen[spec] {
			t.Fatalf("%s 没有自己的配置", h.Name())
		}
		seen[spec] = true
		sub, err := New(t.TempDir()).ForHarness(h.Name())
		if err != nil {
			t.Fatalf("ForHarness(%s) err=%v", h.Name(), err)
		}
		if got := sub.Harness(); got != h {
			t.Errorf("ForHarness(%s) 是 %s 的", h.Name(), got.Name())
		}
	}
	for _, bad := range []string{"", "claude", "unknown"} {
		if _, err := New(t.TempDir()).ForHarness(bad); err == nil {
			t.Errorf("ForHarness(%q) 应报错", bad)
		}
	}
}

func TestMissingCapsRefuse(t *testing.T) {
	ctx := context.Background()
	for _, h := range harnessdef.All {
		s := mustHarness(New(t.TempDir()), h.Name())
		caps := h.Caps()
		if _, err := s.SetCompactWindow(ctx, 0); (err == nil) != caps.ContextWindow {
			t.Errorf("%s 设上下文窗口：%v", h.Name(), err)
		}
		if !caps.ToolPermission {
			if _, err := s.SetDefaultToolPermission(ctx, "always-proceed"); err == nil {
				t.Errorf("%s 不该能设默认工具放行", h.Name())
			}
		}
		if _, err := s.Permissions(); (err == nil) != caps.PermissionRules {
			t.Errorf("%s 读工具权限表：%v（cap=%v）", h.Name(), err, caps.PermissionRules)
		}
	}
}

func TestDescribedPathsMatchSpec(t *testing.T) {
	home := "/home/u"
	at := func(p string) string { return home + strings.TrimPrefix(p, "~") }
	for _, h := range harnessdef.All {
		spec, files := specs[h], h.Info().Files
		if (spec.permissions != nil) != h.Caps().PermissionRules {
			t.Errorf("%s 的权限适配器与 Caps.PermissionRules 对不上：adapter=%v cap=%v", h.Name(), spec.permissions != nil, h.Caps().PermissionRules)
		}
		if (spec.defaults.setWindow != nil) != h.Caps().ContextWindow {
			t.Errorf("%s 的上下文窗口设置与 Caps.ContextWindow 对不上：setter=%v cap=%v", h.Name(), spec.defaults.setWindow != nil, h.Caps().ContextWindow)
		}
		for what, pair := range map[string][2]string{
			"设置文件":        {spec.paths.settings(home), at(files.Settings)},
			"Subagent 目录": {spec.paths.agentsDir(home), at(files.Agents)},
			"Skill 目录":    {spec.paths.skillsDir(home), at(files.Skills)},
		} {
			if pair[0] != pair[1] {
				t.Errorf("%s 的%s：读写的是 %s，描述里是 %s", h.Name(), what, pair[0], pair[1])
			}
		}
		if !strings.HasPrefix(spec.paths.settings(home), at(files.ConfigDir)+"/") {
			t.Errorf("%s 的设置文件不在配置目录 %s 下", h.Name(), files.ConfigDir)
		}
	}
}
