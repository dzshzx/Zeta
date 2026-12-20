package harnesscfg

import "github.com/dzshzx/Zeta/helper/locales"

// ToolInfo 是权限页上列出的一个工具：规则里写的名字、一句说明、带参数的写法举例。
// 说明是 Zeta 自己写的，只回给发请求的客户端：PermissionsView 按 Store 的语言（Store.In）填 Label。
type ToolInfo struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Example string `json:"example"`

	said locales.Msg
}

func tool(name string, said locales.Msg, example string) ToolInfo {
	return ToolInfo{Name: name, Example: example, said: said}
}

func (t ToolInfo) in(lang string) ToolInfo {
	t.Label = t.said.In(lang)
	return t
}
