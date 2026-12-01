package uitest

import (
	"bytes"
	"encoding/json"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// ToolLooks 给测试里手写的协议消息 js 补上核心随工具调用下发的样子（docs/core.md「工具调用的样子」），同核心的算法：
// 工具步骤（kind 为 tool）按 name、input，工具确认（kind 为 permission）按 tool_name、input，用源语言算。
// 已带 icon 的照原样。手写的条目照核心推来的 JSON 写，只是不逐个抄这几项。
func ToolLooks(js string) string {
	dec := json.NewDecoder(bytes.NewReader([]byte(js)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		panic("uitest.ToolLooks: " + err.Error())
	}
	addLooks(v)
	out, err := json.Marshal(v)
	if err != nil {
		panic("uitest.ToolLooks: " + err.Error())
	}
	return string(out)
}

func addLooks(v any) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			addLooks(e)
		}
	case map[string]any:
		for _, e := range x {
			addLooks(e)
		}
		if _, has := x["icon"]; has {
			return
		}
		input := inputOf(x["input"])
		switch x["kind"] {
		case "tool":
			name, _ := x["name"].(string)
			mergeLook(x, transcript.PresentToolMap(name, input, "").Look)
		case string(prompt.KindPermission):
			name, _ := x["tool_name"].(string)
			mergeLook(x, transcript.PresentToolMap(name, input, "").Look)
		}
	}
}

// inputOf 是参数对象照核心那样解码（数是 float64）；不是对象时为 nil。
func inputOf(v any) map[string]any {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var input map[string]any
	_ = json.Unmarshal(data, &input)
	return input
}

func mergeLook(into map[string]any, look transcript.Look) {
	data, err := json.Marshal(look)
	if err != nil {
		panic(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		panic(err)
	}
	for k, v := range fields {
		into[k] = v
	}
}
