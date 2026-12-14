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
	tree, info := tt.Access(), tt.AccessAll()
	inMenu := make([]bool, len(tree.Nodes))
	var items []ui.AccessInfo
	for i, node := range tree.Nodes {
		inMenu[i] = node.Role == ui.RoleMenu || node.Parent >= 0 && inMenu[node.Parent]
		if inMenu[i] {
			switch node.Role {
			case ui.RoleMenuItem, ui.RoleMenuItemRadio, ui.RoleMenuItemCheckBox, ui.RoleSeparator:
				items = append(items, info[i])
			}
		}
	}
	return items
}
