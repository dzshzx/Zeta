package lastline

import (
	"strings"
	"testing"
)

func TestFindAcrossChunks(t *testing.T) {
	want := `{"want":1}`
	big := `{"x":"` + strings.Repeat("x", chunk+100) + `"}`
	pad := `{"y":"` + strings.Repeat("y", chunk-len(want)/2-10) + `"}`
	for name, lines := range map[string][]string{
		"跨块":   {big, want, pad},
		"后面大行": {want, big, big},
	} {
		data := strings.Join(lines, "\n") + "\n"
		found, err := Find(strings.NewReader(data), 0, int64(len(data)), func(line []byte) bool { return string(line) == want })
		if err != nil || !found {
			t.Errorf("%s：%v %v", name, found, err)
		}
	}
	data := want + "\n" + `{"other":1}` + "\n"
	match := func(line []byte) bool { return string(line) == want }
	if found, _ := Find(strings.NewReader(data), int64(len(want)+1), int64(len(data)), match); found {
		t.Error("lo 之前的行不该算")
	}
}

func TestLineStart(t *testing.T) {
	data := "a\nbb\nccc\n"
	for n, want := range map[int]int64{1: 0, 2: 2, 3: 5, 4: 9, 9: 9} {
		if got, err := LineStart(strings.NewReader(data), n); err != nil || got != want {
			t.Errorf("第 %d 行：%d %v，要 %d", n, got, err, want)
		}
	}
}
