package chat

import (
	"cmp"
	"strings"

	"github.com/dzshzx/Zeta/hub/chat/items"
)

// TurnChange 是最近一轮工具对一个文件的修改。分次记录保留各自的行号和上下文，
// 行数是工具实际增删的合计，并不声称这些行在工作目录中仍然存在。
type TurnChange struct {
	Path           string
	Added, Deleted int
	Edits          []TurnEdit
}

// TurnEdit 关联原步骤，延迟下发的差异仍按该步骤和版本取回。
type TurnEdit struct {
	ID, Version string
	Diff        *items.Diff
}

func changedPath(s *items.Step) string {
	if s.Diff == nil || s.Status != items.ToolSuccess {
		return ""
	}
	file := cmp.Or(s.Diff.Path, s.Path)
	if strings.TrimSpace(file) == "" {
		return ""
	}
	return file
}

// HasLastTurnChanges 只判定是否展示入口。界面每次刷新都可能查询，不分配完整清单。
func HasLastTurnChanges(list []items.Item) bool {
	for i := len(list) - 1; i >= 0 && list[i].Kind != items.User; i-- {
		for j := range list[i].Steps {
			if changedPath(&list[i].Steps[j]) != "" {
				return true
			}
		}
	}
	return false
}

// LastTurnChanges 按第一次修改的先后归组。未完成的工具和失败的调用不算已写入。
func LastTurnChanges(list []items.Item) []TurnChange {
	start := len(list)
	for start > 0 && list[start-1].Kind != items.User {
		start--
	}
	var changes []TurnChange
	indices := make(map[string]int)
	for _, it := range list[start:] {
		for j := range it.Steps {
			step := &it.Steps[j]
			path := changedPath(step)
			if path == "" {
				continue
			}
			d := step.Diff
			i, ok := indices[path]
			if !ok {
				i = len(changes)
				indices[path] = i
				changes = append(changes, TurnChange{Path: path})
			}
			f := &changes[i]
			f.Edits = append(f.Edits, TurnEdit{ID: step.ID, Version: step.DetailVer, Diff: d})
			if len(d.Hunks) == 0 {
				f.Added += d.Added
				f.Deleted += d.Removed
				continue
			}
			for _, h := range d.Hunks {
				for _, line := range h.Lines {
					switch line.Kind {
					case items.Added:
						f.Added++
					case items.Removed:
						f.Deleted++
					}
				}
			}
		}
	}
	return changes
}
