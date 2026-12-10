package acctlog

import "strconv"

// FirstSlot 返回工具前缀 prefix 对应的首个归档账号槽位名（"<prefix>-a"）。
func FirstSlot(prefix string) string {
	if prefix == "" {
		return ""
	}
	return prefix + "-a"
}

// LegacyArchivedSlot 返回已停用历史裸名账号的归档名（"<prefix>-legacy"），不占用 -a..-z/-27 槽位序列。
func LegacyArchivedSlot(prefix string) string {
	if prefix == "" {
		return ""
	}
	return prefix + "-legacy"
}

// NextFreeSlot 按工具前缀 prefix 从 <prefix>-a 起顺延（-a..-z, -27, -28...），返回第一个不在 taken 中的账号名。
func NextFreeSlot(prefix string, taken map[string]bool) string {
	for i := 0; ; i++ {
		var name string
		if i < 26 {
			name = prefix + "-" + string(rune('a'+i))
		} else {
			name = prefix + "-" + strconv.Itoa(i+1)
		}
		if !taken[name] {
			return name
		}
	}
}

// IsBarePrefix 报告 name 是否为工具 tool 的历史裸名（与工具前缀同名）。
func IsBarePrefix(tool, name string) bool {
	return tool != "" && name == tool
}
