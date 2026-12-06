package sessions

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
)

// Force 过的项不管和上次发的同不同都发，不在列表里的发 remove；只发一次。
func TestSessionWatchForcedItems(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	e.TmpDir = t.TempDir()
	const sessionA = "aaaaaaaa-0000-0000-0000-000000000001"
	writeLinesForTest(t, e.Root+"/-w/"+sessionA+".jsonl", `{"type":"user","cwd":"/w","message":{"content":"一"}}`)
	var sent []fsutil.Obj
	w := &SessionWatch{e: e, send: func(v any) error {
		sent = append(sent, v.(fsutil.Obj))
		return nil
	}}
	gone := "cccccccc-0000-0000-0000-000000000003"
	for _, step := range []func(){
		func() { _ = w.publish(true) },
		func() { _ = w.publish(false) }, // 没变：不发
		func() {
			w.Force([]string{sessionA, gone})
			_ = w.publish(false)
		},
		func() { _ = w.publish(false) }, // 发过了：不再发
	} {
		step()
	}
	if len(sent) != 2 {
		t.Fatalf("发了 %d 次：%v", len(sent), sent)
	}
	got := sent[1]
	upsert, _ := got["upsert"].([]fsutil.Obj)
	remove, _ := got["remove"].([]string)
	if len(upsert) != 1 || upsert[0]["id"] != sessionA || !slices.Equal(remove, []string{gone}) {
		t.Fatalf("Force 后发的：%v", got)
	}
}
