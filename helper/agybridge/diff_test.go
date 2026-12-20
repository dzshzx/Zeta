package agybridge

import (
	"bufio"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestToolDiffFromRealDiffBlocks(t *testing.T) {
	f, err := os.Open("testdata/agy-1.5.21-file-edits.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want := map[string]struct {
		isCreate bool
		hunks    []bridgeproto.PatchHunk
	}{
		"/tmp/agyprobe-ws/f.txt": {false, []bridgeproto.PatchHunk{{OldStart: 17, OldLines: 7, NewStart: 17, NewLines: 7,
			Lines: []string{" l17", " l18", " l19", "-l20", "+L20", " l21", " l22", " l23"}}}},
		"/tmp/agyprobe-ws/g.txt": {true, []bridgeproto.PatchHunk{{OldStart: 1, OldLines: 0, NewStart: 1, NewLines: 2,
			Lines: []string{"+one", "+two"}}}},
		"/tmp/agyprobe-ws/h.txt": {false, []bridgeproto.PatchHunk{{OldStart: 1, OldLines: 3, NewStart: 1, NewLines: 3,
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
			td := buildToolDiff(blk.Path, blk.OldText, blk.NewText)
			isCreate := td.OldText == nil || *td.OldText == ""
			if isCreate != w.isCreate || !reflect.DeepEqual(td.Hunks, w.hunks) {
				t.Errorf("%s(%s)：create=%v hunks=%+v，想要 create=%v %+v", u.Name, blk.Path, isCreate, td.Hunks, w.isCreate, w.hunks)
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

func TestBuildToolDiffSkipsOverMaxLines(t *testing.T) {
	bigOld := strings.Repeat("line\n", 1001)
	bigNew := strings.Repeat("changed\n", 1001)
	td := buildToolDiff("/tmp/big.txt", &bigOld, bigNew)
	if len(td.Hunks) != 0 {
		t.Fatalf("新旧合计超过 %d 行应省略 Hunks，实际：%v", maxDiffLines, td.Hunks)
	}
	if td.Path != "/tmp/big.txt" || td.OldText == nil || td.NewText != bigNew {
		t.Fatalf("省略 Hunks 时仍应保留 Path/OldText/NewText: %+v", td)
	}
}
