package widget

import (
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/egoist/mygo/ui"
)

// SelectMenu 是行尾的单选下拉菜单（Dropdown + MenuButton + Choice）：labels 为各选项显示文案，
// selected 为当前选中索引（超出范围时显示空串，不强行冒充第一项），选中变化时回调 pick。
func SelectMenu(key, name string, labels []string, selected int, disabled bool, pick func(int)) ui.Element {
	cur := ""
	if selected >= 0 && selected < len(labels) {
		cur = labels[selected]
	}
	return SelectMenuWithValue(key, name, cur, labels, selected, disabled, pick)
}

// SelectMenuWithValue 同 SelectMenu，允许调用方显式指定触发器显示文字（例如未知枚举原样保留）。
func SelectMenuWithValue(key, name, current string, labels []string, selected int, disabled bool, pick func(int)) ui.Element {
	return MenuButton(func(t ui.Element) {
		t.Key(key).Disabled(disabled)
		Dropdown(t, current)
		if name != "" {
			t.Label(name)
		}
	}, func(m *Menu) {
		for i, l := range labels {
			item := m.Choice(l, i == selected)
			if i != selected {
				item.OnClick(viewstate.Action(func() { pick(i) }))
			}
		}
	})
}
