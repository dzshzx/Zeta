package uidlint

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanSourceMultilineAndComments(t *testing.T) {
	src := `
package com.dzshzx.zeta.ui.chat

// 注释里的 padding(12.dp) 和 13.sp 不应误报
/* 嵌套块注释 /* padding(16.dp) */ 14.sp */
const val doc = """
    padding(8.dp)
    Icon(modifier = Modifier.size(18.dp))
    15.sp
"""
const val msg = "padding(10.dp) 12.sp"

@Composable
fun Sample() {
    Box(
        Modifier
            .padding(
                horizontal = 16.dp,
                vertical = 0.dp,
            )
            .padding(top = inset + 2.dp)
    ) {
        Spacer(
            Modifier.height(
                10.dp
            )
        )
        Icon(
            imageVector = Icons.Check,
            contentDescription = null,
            modifier = Modifier
                .padding(4.dp)
                .size(18.dp),
        )
        Text(
            text = "hi",
            style = TextStyle(
                fontSize = 13.sp,
                letterSpacing = (-0.2).sp,
                lineHeight = 19.sp,
            ),
        )
    }
}
`
	hits := ScanSource("ui/chat", "app/src/main/kotlin/com/dzshzx/zeta/ui/chat/Sample.kt", src)

	want := map[Slot]int{
		SlotSpacing:  3, // 16.dp + 10.dp + 4.dp（0.dp 与 inset + 2.dp 豁免）
		SlotIconSize: 1, // 18.dp
		SlotRawSp:    2, // 13.sp + 19.sp（letterSpacing 豁免）
	}
	got := map[Slot]int{}
	for _, h := range hits {
		got[h.Slot]++
	}
	for slot, wantN := range want {
		if got[slot] != wantN {
			t.Errorf("slot %s: got %d, want %d; hits=%v", slot, got[slot], wantN, hits)
		}
	}
}

func TestBudgetRatchetDetectsRegression(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, BudgetRelPath), "ui/chat spacing=1 icon_size=0 raw_sp=0\n")
	writeFile(t, filepath.Join(dir, androidPrefix+"ui/chat/Demo.kt"), `
package com.dzshzx.zeta.ui.chat
@Composable fun Demo() {
    Box(Modifier.padding(12.dp).padding(8.dp)) {
        Icon(icon, null, Modifier.size(16.dp))
        Text("x", fontSize = 14.sp)
    }
}
`)

	vs, err := CheckRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 3 {
		t.Fatalf("expected 3 violations (spacing, icon_size, raw_sp), got %d: %v", len(vs), vs)
	}

	// 新包未登记预算且含硬编码时直接失败
	writeFile(t, filepath.Join(dir, androidPrefix+"ui/newpkg/Page.kt"), `
package com.dzshzx.zeta.ui.newpkg
@Composable fun Page() { Box(Modifier.padding(12.dp)) }
`)
	vs, err = CheckRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	foundNew := false
	for _, v := range vs {
		if v.Package == "ui/newpkg" {
			foundNew = true
		}
	}
	if !foundNew {
		t.Fatalf("expected unregistered package ui/newpkg to fail, got %v", vs)
	}
}

func TestMarkdownStyleExemptFromTokenScan(t *testing.T) {
	if _, ok := packageForRelPath(androidPrefix + "ui/markdown/MarkdownStyle.kt"); ok {
		t.Fatal("expected MarkdownStyle.kt to be exempt from uidlint token scan")
	}
	if pkg, ok := packageForRelPath(androidPrefix + "ui/markdown/MarkdownBlocks.kt"); !ok || pkg != "ui/markdown" {
		t.Fatalf("expected MarkdownBlocks.kt in ui/markdown, got pkg=%q ok=%v", pkg, ok)
	}
}

func TestRepoBudget(t *testing.T) {
	root := filepath.Clean("../..")
	vs, err := CheckRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 0 {
		for _, v := range vs {
			t.Error(v.String())
		}
	}
}
