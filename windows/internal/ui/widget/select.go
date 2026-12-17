package widget

import (
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/egoist/mygo/ui"
)

// SelectMenu 是行尾的单选下拉菜单（Dropdown + MenuButton + Choice）：labels 为各选项显示文案，
// selected 为当前选中索引（超出范围时显示空串，不强行冒充第一项），选中变化时回调 pick。
func SelectMenu(key, name string, labels []string, selected int, disabled bool, pick func(int)) ui.Element {
	return SelectMenuWithValue(key, name, selectedLabel(labels, selected), labels, selected, disabled, pick)
}

func selectedLabel(labels []string, selected int) string {
	if selected >= 0 && selected < len(labels) {
		return labels[selected]
	}
	return ""
}

// SelectRow 在设置行末尾放单选下拉菜单，按钮沿用行标题作读屏名。key 标识按钮，row.Key 单独标识行。
func (l *List) SelectRow(key string, row Row, labels []string, selected int, disabled bool, pick func(int)) {
	l.SelectRowWithValue(key, row, selectedLabel(labels, selected), labels, selected, disabled, pick)
}

// SelectRowWithValue 允许触发器显示选项之外的值，例如尚未读取时的占位符。
func (l *List) SelectRowWithValue(key string, row Row, current string, labels []string, selected int, disabled bool, pick func(int)) {
	name := row.Title
	effectiveDisabled := row.Disabled || disabled
	dimDisabled := !row.Disabled
	row.End = func() {
		selectMenuWithValue(key, name, current, labels, selected, effectiveDisabled, dimDisabled, pick)
	}
	l.Row(row)
}

// SelectMenuWithValue 同 SelectMenu，允许调用方显式指定触发器显示文字（例如未知枚举原样保留）。
func SelectMenuWithValue(key, name, current string, labels []string, selected int, disabled bool, pick func(int)) ui.Element {
	return selectMenuWithValue(key, name, current, labels, selected, disabled, true, pick)
}

func selectMenuWithValue(key, name, current string, labels []string, selected int, disabled, dimDisabled bool, pick func(int)) ui.Element {
	return MenuButton(func(t ui.Element) {
		t.Key(key).Disabled(disabled).DimDisabled(dimDisabled)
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
