package chatview

import (
	"slices"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 消息操作在列表里的落脚处（同手机版 MessageActions.kt、ChatItems.kt）：做什么由调用方给（UserMenu、Actions），
// 这里只管画在哪、编辑时藏起哪些。

func (ch *Chat) shownRows() int {
	if ch.Editing == "" {
		return len(ch.items)
	}
	if i := slices.IndexFunc(ch.items, func(it items.Item) bool { return it.ID == ch.Editing }); i >= 0 {
		return i + 1
	}
	return len(ch.items)
}

func (ch *Chat) editingEdge(it items.Item) s.Color {
	if ch.Editing != "" && it.ID == ch.Editing {
		return widget.Of().Primary
	}
	return s.Color{}
}

func (ch *Chat) roundAt(row int) (user items.Item, later int, ok bool) {
	if ch.Actions == nil {
		return items.Item{}, 0, false
	}
	k, ok := ch.rounds[ch.items[row].ID]
	if !ok {
		return items.Item{}, 0, false
	}
	return ch.items[ch.users[k]], len(ch.users) - 1 - k, true
}

func (ch *Chat) laterThan(row int) int {
	k, _ := slices.BinarySearch(ch.users, row)
	return len(ch.users) - 1 - k
}

func (ch *Chat) actions(row int) {
	if user, later, ok := ch.roundAt(row); ok {
		ch.Actions(user, later)
	}
}

// actionRow 是不以回答结尾的一轮（停在工作过程或出错提示上）的操作排：单占一行，和回答下面的对齐，上方留 top、下面留 actionGap。
// 有消息操作的列表里，不挂操作的工作过程、提示下面也留 actionGap，不为它建一行空的操作排。
func (ch *Chat) actionRow(row int, top float32) {
	if ch.Actions == nil {
		return
	}
	user, later, ok := ch.roundAt(row)
	if !ok {
		ui.Box().Style(s.Height(actionGap))
		return
	}
	ui.Row().Style(s.Align(s.Center), s.Margin(top, 0, actionGap, -8)).Children(func() { ch.Actions(user, later) })
}

const actionGap = 4

// ActionButton 是回答下面那排的一个操作键，和复制键一个样子：标准中号平圆钮、次要色图标。
func ActionButton(icon *ui.SVG, label string, enabled bool) ui.Element {
	return widget.FlatButton(icon, label, widget.FlatMD, widget.FlatIconMD).Disabled(!enabled)
}

// opensImage 让 e（聊天里 list 的第 index 张图）点了交给 OpenImages 打开看大图，从这张看起，左右能翻到同一组的别的图；
// 右键是这张图的菜单（imageMenu，结果弹 toast）。露在列表可视区里时记下它上一帧在窗口里的位置（看大图从这里放大出来、缩回这里），
// 看大图正从它放大、缩回时不画它。返回 e。
func (ch *Chat) opensImage(e ui.Element, list []items.Image, index int) ui.Element {
	return ch.opensShown(e, list, index, list[index], "")
}

// opensShown 同 opensImage，只是 e 里画的是 shown（list 第 index 张图的缩略图，见 items.Image.Thumbnail）：原图还没载入过、
// 缩略图载入了时右键菜单照样有，选了的先取原图再做（startFetched）；copyPath 不为空时同时加悬停路径提示，并在右键菜单末尾附带「复制路径」。
func (ch *Chat) opensShown(e ui.Element, list []items.Image, index int, shown items.Image, copyPath string) ui.Element {
	im := list[index]
	key := ch.scopedImageKey(im)
	layoutKey := im.CacheKey()
	ch.thumbnails[layoutKey] = e
	ui.OnCleanup(func() {
		if ch.thumbnails[layoutKey] == e {
			delete(ch.thumbnails, layoutKey)
		}
	})
	e.Style(s.Opacity(func() float32 {
		if ch.hidden.Get() == layoutKey {
			return 0
		}
		return 1
	}))
	if copyPath != "" {
		e.Tooltip(copyPath)
	}
	e.ContextMenu(func(m *ui.Menu) {
		mime := ch.exportable(key)
		fetchFirst := mime == "" && shown.CacheKey() != layoutKey && ch.exportableImage(shown) != ""
		hasImageMenu := mime != "" || fetchFirst || ch.revealable(key) != ""

		if hasImageMenu {
			ch.imageMenu(m, key, mime != "" || fetchFirst, true, false, false, func(act imageAction) {
				if mime != "" {
					ch.start(im, key, mime, act)
				} else {
					ch.startFetched(im, key, act)
				}
			})
		}
		if copyPath != "" {
			if hasImageMenu {
				m.Separator()
			}
			CopyFilePathItem(m, copyPath)
		}
	})
	open := ch.OpenImages
	if open == nil {
		return e
	}
	return e.Style(s.Cursor(s.CursorPointer)).OnClick(viewstate.Action(func() {
		ch.thumbnails[layoutKey] = e
		open(slices.Clone(list), index)
	}))
}

// imageBounds 在用户打开或收起看图器时读取当前布局，列表已经卷走的图按不在屏内处理。
func (ch *Chat) imageBounds(key string) ui.Rect {
	b := ch.thumbnails[key].Bounds()
	if b.W > 0 && b.H > 0 && overlaps(b, ch.viewportBounds()) {
		return b
	}
	return ui.Rect{}
}

// overlaps：两个框有重叠的地方。图露没露在可视区里拿上一帧的框自己算，不用 mygo 的 InView、InViewMargin：
// 它们给元素登记可见性监视，图每次进出可视区都要多画一帧，这里只在开合时用一下位置，不值得。
func overlaps(a, b ui.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}
