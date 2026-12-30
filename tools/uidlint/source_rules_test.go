package uidlint

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func setupSourceRulesRepo(t *testing.T, script []byte) string {
	t.Helper()
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "scripts", "source-rules.sh")
	if err := os.MkdirAll(filepath.Dir(scriptPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scriptPath, script, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, out)
	}
	return dir
}

func runSourceRules(t *testing.T, dir string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", "scripts/source-rules.sh")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestSourceRulesBlocksImportAliasesAndFqnCard(t *testing.T) {
	// 显式读取 scripts/source-rules.sh，确保该脚本变更时 Go 测试缓存自动失效。
	script, err := os.ReadFile(filepath.Join("..", "..", "scripts", "source-rules.sh"))
	if err != nil {
		t.Fatalf("read scripts/source-rules.sh: %v", err)
	}

	// 正例：干净代码、仅注释提及禁用名、以及 CardDefaults 均须通过。
	cleanDir := setupSourceRulesRepo(t, script)
	writeFile(t, filepath.Join(cleanDir, androidPrefix+"ui/chat/Clean.kt"), `
package com.dzshzx.zeta.ui.chat

import top.yukonga.miuix.kmp.basic.CardDefaults

// 注释提及 DisableSelection / Card / squircleSurface / squircleClip / fadeHorizontalEdge / saveLayer
fun clean() = CardDefaults.defaultColors()
`)
	if out, err := runSourceRules(t, cleanDir); err != nil {
		t.Fatalf("expected clean repo to pass, got err=%v\n%s", err, out)
	}

	cases := []struct {
		name    string
		relPath string
		content string
		wantMsg string
	}{
		{
			name:    "disable_selection_import_alias",
			relPath: androidPrefix + "ui/chat/BadDisableSelection.kt",
			content: "package com.dzshzx.zeta.ui.chat\nimport androidx.compose.foundation.text.selection.DisableSelection as DS\nfun f() {}\n",
			wantMsg: "DisableSelection",
		},
		{
			name:    "miuix_card_import_alias",
			relPath: androidPrefix + "ui/chat/BadCardAlias.kt",
			content: "package com.dzshzx.zeta.ui.chat\nimport top.yukonga.miuix.kmp.basic.Card as C\nfun f() {}\n",
			wantMsg: "Miuix Card",
		},
		{
			name:    "miuix_card_fqn_call",
			relPath: androidPrefix + "ui/chat/BadCardFqn.kt",
			content: "package com.dzshzx.zeta.ui.chat\nfun f() { top.yukonga.miuix.kmp.basic.Card {} }\n",
			wantMsg: "Miuix Card",
		},
		{
			name:    "squircle_surface_import_alias",
			relPath: androidPrefix + "ui/chat/BadSquircleSurface.kt",
			content: "package com.dzshzx.zeta.ui.chat\nimport com.dzshzx.zeta.ui.components.squircleSurface as S\nfun f() {}\n",
			wantMsg: "squircleSurface / squircleClip",
		},
		{
			name:    "squircle_clip_import_alias",
			relPath: androidPrefix + "ui/chat/BadSquircleClip.kt",
			content: "package com.dzshzx.zeta.ui.chat\nimport com.dzshzx.zeta.ui.components.squircleClip as C\nfun f() {}\n",
			wantMsg: "squircleSurface / squircleClip",
		},
		{
			name:    "fade_horizontal_edge_import_alias",
			relPath: androidPrefix + "ui/chat/BadFadeEdge.kt",
			content: "package com.dzshzx.zeta.ui.chat\nimport com.dzshzx.zeta.ui.components.fadeHorizontalEdge as F\nfun f() {}\n",
			wantMsg: "fadeHorizontalEdge",
		},
		{
			name:    "savelayer_import_alias_in_markdown",
			relPath: androidPrefix + "ui/markdown/BadSaveLayer.kt",
			content: "package com.dzshzx.zeta.ui.markdown\nimport androidx.compose.ui.graphics.Canvas.saveLayer as SL\nfun f() {}\n",
			wantMsg: "saveLayer / saveLayerAlpha",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := setupSourceRulesRepo(t, script)
			writeFile(t, filepath.Join(dir, tc.relPath), tc.content)
			out, err := runSourceRules(t, dir)
			if err == nil {
				t.Fatalf("expected source-rules.sh to fail for %s, got exit 0\n%s", tc.name, out)
			}
			if !strings.Contains(out, "gate:") || !strings.Contains(out, tc.wantMsg) {
				t.Fatalf("expected gate message containing %q, got:\n%s", tc.wantMsg, out)
			}
		})
	}
}
