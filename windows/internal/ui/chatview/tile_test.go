package chatview

import (
	"bytes"
	"slices"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTileShowsThumbnail(t *testing.T) {
	full, small := testPNG(t, 300, 200), testPNG(t, 30, 20)
	type edgeReq struct{ max, min int }
	var mu sync.Mutex
	var asked []edgeReq
	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, edgeReq{maxEdge, minEdge})
		if maxEdge > 0 || minEdge > 0 {
			return small, nil
		}
		return full, nil
	}
	loads := func() []edgeReq {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(asked)
	}
	files := newFakeFiles(t)
	ch.Files = files
	w := &viewing{}
	ch.OpenImages = func(list []items.Image, index int) { w.v = NewViewer(ch, list, index) }
	list := []items.Image{{Kind: items.Session, File: "/brain/s/transcript.jsonl", Ref: "agy-artifact:a.png/1"}}
	tt := tester.NewWith(t, func() {
		c := ui.Current()
		c.SetTheme(widget.Theme(c.Theme().Dark))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			ch.Tile(list, 0, 200, 150, "", nil)
		})
		w.mountViewer()
	}, 900, 700, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	settleImages(ch, tt)
	if got := loads(); !slices.Equal(got, []edgeReq{{TileMaxEdge, TileMinEdge}}) {
		t.Fatalf("格子取图：%v，应只取一次缩略图", got)
	}

	tt.RightClickAt(firstImage(t, tt).Center())
	if got := tt.Menu(); !slices.Equal(got, []string{"复制图片", "另存为…", "用默认应用打开"}) {
		t.Fatalf("只载入了缩略图时的菜单：%q", got)
	}
	if err := tt.ChooseMenuItem("另存为…"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return len(files.saves()) == 1 })
	if saved := files.saves(); !bytes.Equal(saved[0].data, full) {
		t.Fatalf("另存为存下的：%d 字节，应是原图 %d 字节", len(saved[0].data), len(full))
	}

	tt.ClickAt(firstImage(t, tt).Center())
	finish(tt)
	if w.v == nil {
		t.Fatal("点格子没打开看大图")
	}
	waitFor(t, tt, func() bool { return slices.Contains(loads(), edgeReq{}) })
}
