package chat

import (
	"strings"

	"github.com/dzshzx/Zeta/hub/chat/items"
)

func expandTilde(path, home string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok && home != "" {
		return strings.TrimRight(home, "/") + "/" + rest
	}
	return path
}

// FindReadImage 在条目列表中倒序查找最近一次读取文件 path 时工具结果里的图（ReadFrom 匹配 path）；
// 用于回答内引用的主机图片文件被删除或移动后的统一回退。
func FindReadImage(list []items.Item, path string) (items.Image, bool) {
	return findReadImage(list, path, "")
}

func findReadImage(list []items.Item, path, home string) (items.Image, bool) {
	if path == "" {
		return items.Image{}, false
	}
	target := expandTilde(path, home)
	for i := len(list) - 1; i >= 0; i-- {
		steps := list[i].Steps
		for j := len(steps) - 1; j >= 0; j-- {
			for _, im := range steps[j].Images {
				if im.ReadFrom != "" && expandTilde(im.ReadFrom, home) == target {
					return im, true
				}
			}
		}
	}
	return items.Image{}, false
}

// FindReadImage 在当前对话主列表（subagentID 为空）或指定已订阅子代理的条目列表中，
// 倒序查找最近一次读取 path 的工具结果图；若 path 或 ReadFrom 以 ~/ 开头且提供了 home，先展开后再匹配。
func (c *Conversation) FindReadImage(path, subagentID, home string) (items.Image, bool) {
	if c == nil || path == "" {
		return items.Image{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if subagentID != "" {
		sub, ok := watchedAs[Subagent](c, SubagentTarget(subagentID))
		if !ok || sub == nil {
			return items.Image{}, false
		}
		return findReadImage(sub.Items, path, home)
	}
	return findReadImage(c.items, path, home)
}
