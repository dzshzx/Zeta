package uitest

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// MenuItems 按显示顺序读当前系统菜单或窗口内弹出菜单的选项，分隔线记作 "-"。
func MenuItems(tt *ui.Tester) []string {
	if tt.SystemMenu() != nil {
		return tt.Menu()
	}
	var labels []string
	for _, item := range popoverItems(tt) {
		if item.Role == ui.RoleSeparator {
			labels = append(labels, "-")
		} else {
			labels = append(labels, item.Name)
		}
	}
	return labels
}

// ChooseMenuItem 通过系统菜单或窗口内菜单选择指定名称的可用选项。
func ChooseMenuItem(tt *ui.Tester, name string) error {
	if tt.SystemMenu() != nil {
		return tt.ChooseMenuItem(name)
	}
	for _, item := range popoverItems(tt) {
		if item.Role == ui.RoleSeparator || item.Name != name {
			continue
		}
		if item.Disabled {
			return fmt.Errorf("菜单项 %q 已禁用", name)
		}
		if item.Bounds.W <= 0 || item.Bounds.H <= 0 {
			return fmt.Errorf("菜单项 %q 在窗口外", name)
		}
		tt.ClickAt(item.Bounds.Center())
		return nil
	}
	return fmt.Errorf("当前菜单里没有 %q", name)
}

// CloseMenu 关闭显示中的系统菜单或窗口内弹出菜单。
func CloseMenu(tt *ui.Tester) {
	if tt.SystemMenu() != nil {
		tt.CloseMenu()
	} else if _, open := tt.AccessByRole(ui.RoleMenu, ""); open {
		tt.Key(0, ui.KeyEscape)
	}
}

func popoverItems(tt *ui.Tester) []ui.AccessInfo {
	info := tt.AccessAll()
	byParent := make(map[uint64]uint64, len(info))
	isMenu := make(map[uint64]bool)
	for _, item := range info {
		byParent[item.ID] = item.ParentID
		if item.Role == ui.RoleMenu {
			isMenu[item.ID] = true
		}
	}
	inMenu := func(id uint64) bool {
		for id != 0 {
			if isMenu[id] {
				return true
			}
			parent, ok := byParent[id]
			if !ok || parent == id {
				return false
			}
			id = parent
		}
		return false
	}
	var items []ui.AccessInfo
	for _, item := range info {
		if inMenu(item.ID) {
			switch item.Role {
			case ui.RoleMenuItem, ui.RoleMenuItemRadio, ui.RoleMenuItemCheckBox, ui.RoleSeparator:
				items = append(items, item)
			}
		}
	}
	return items
}
