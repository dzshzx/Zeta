package agybridge

import (
	"bufio"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
)

// agy 1.5.21 改文件时 ACP diff 块里的 oldText、newText 是整份文件（testdata/agy-1.5.21-file-edits.jsonl 是真实 agy acp
// 发来的三条 tool_call_update：edit_file 改 30 行文件的第 20 行、write_file 新建文件、write_file 整份重写已有文件），
// 所以 buildToolPatch 算出的行号就是文件里的行号，可以当 structuredPatch 下发。
func TestToolPatchFromRealDiffBlocks(t *testing.T) {
	f, err := os.Open("testdata/agy-1.5.21-file-edits.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want := map[string]struct {
		kind  string
		hunks []bridgekit.PatchHunk
	}{
		"/tmp/agyprobe-ws/f.txt": {"update", []bridgekit.PatchHunk{{OldStart: 17, OldLines: 7, NewStart: 17, NewLines: 7,
			Lines: []string{" l17", " l18", " l19", "-l20", "+L20", " l21", " l22", " l23"}}}},
		"/tmp/agyprobe-ws/g.txt": {"create", []bridgekit.PatchHunk{{OldStart: 1, OldLines: 0, NewStart: 1, NewLines: 2,
			Lines: []string{"+one", "+two"}}}},
		"/tmp/agyprobe-ws/h.txt": {"update", []bridgekit.PatchHunk{{OldStart: 1, OldLines: 3, NewStart: 1, NewLines: 3,
			Lines: []string{" a1", "-a2", "+B2", " a3"}}}},
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	seen := 0
	for sc.Scan() {
		var u acpToolUpdate
		if err := json.Unmarshal(sc.Bytes(), &u); err != nil {
			t.Fatal(err)
		}
		for _, blk := range u.Content {
			if blk.Type != "diff" {
				continue
			}
			w, ok := want[blk.Path]
			if !ok {
				t.Fatalf("用例里多了 %s", blk.Path)
			}
			seen++
			p := buildToolPatch(blk.OldText, blk.NewText)
			if p["type"] != w.kind || !reflect.DeepEqual(p["structuredPatch"], w.hunks) {
				t.Errorf("%s(%s)：type=%v structuredPatch=%+v，想要 %s %+v", u.Name, blk.Path, p["type"], p["structuredPatch"], w.kind, w.hunks)
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if seen != len(want) {
		t.Fatalf("diff 块 %d 个，想要 %d 个", seen, len(want))
	}
}

func TestBuildToolPatchSkipsOverMaxLines(t *testing.T) {
	bigOld := strings.Repeat("line\n", 1001)
	bigNew := strings.Repeat("changed\n", 1001)
	if got := buildToolPatch(bigOld, bigNew); got != nil {
		t.Fatalf("新旧合计超过 %d 行应返回 nil，实际：%v", maxDiffLines, got)
	}
}
