package mobile

import (
	"encoding/json"

	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/egoist/mygo/i18n"
)

// toolDetailParams 是 tool.detail 的参数：工具步骤的 name、input，或工具确认的 tool_name、input，原样交回来。
type toolDetailParams struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// 工具调用展开后的详情（整份参数、Write 的整个文件、命令行……）不随推送下发，界面展开时按步骤或确认请求里已有的名字和参数来取，
// 不自己认工具名。只算不碰中枢，在调用方线程上跑。
func init() {
	blocking("tool.detail", func(_ *Core, p toolDetailParams) (any, error) {
		return TextReply{Text: transcript.PresentTool(p.Name, p.Input, i18n.Locale()).Detail}, nil
	})
}
