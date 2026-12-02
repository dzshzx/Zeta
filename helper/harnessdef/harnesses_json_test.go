package harnessdef

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// harnesses.json 是编进来的描述（同 system.harnesses 的结果，叫法是源语言、带种类码），手机版构建时打进包里，
// 不起 zeta-hub 时也能同步读到。它要和 Info() 一字不差；改了描述后重新生成：
// UPDATE_GOLDEN=1 go test -run TestHarnessesJSON ./harnessdef（在 helper/ 下），提交前看 git diff。
func TestHarnessesJSON(t *testing.T) {
	out := sessionproto.HarnessesReply{}
	for _, h := range All {
		out.Harnesses = append(out.Harnesses, h.Info())
	}
	want, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile("harnesses.json", want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile("harnesses.json")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("harnesses.json 和 Info() 对不上（%v）。重新生成：在 helper/ 下 UPDATE_GOLDEN=1 go test -run TestHarnessesJSON ./harnessdef", err)
	}
}
