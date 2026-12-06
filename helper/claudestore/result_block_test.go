package claudestore

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// 服务端工具结果里个别字段类型不对时，只空掉那个字段，整块和其余字段照常保留。
func TestServerToolResultToleratesBadField(t *testing.T) {
	blocks := assistantBlocks([]any{
		fsutil.Obj{
			"type":        "web_search_tool_result",
			"tool_use_id": "srv_1",
			"is_error":    "yes",
			"content": []any{
				fsutil.Obj{"type": "web_search_result", "title": 7.0, "url": "https://a.example"},
				fsutil.Obj{"type": "web_search_result", "title": "B", "url": "https://b.example"},
			},
		},
	})
	if len(blocks) != 1 {
		t.Fatalf("块数 %d，想要 1：%+v", len(blocks), blocks)
	}
	b := blocks[0]
	if b.Type != "web_search_tool_result" || b.ToolUseID != "srv_1" {
		t.Fatalf("块头不对：%+v", b)
	}
	got := b.Content.Blocks
	if len(got) != 2 || got[0].URL != "https://a.example" || got[0].Title != "" || got[1].Title != "B" {
		t.Fatalf("内层结果：%+v", got)
	}
}

// 服务端工具结果的 content 是单个对象（如出错）时，当作一个块。
func TestServerToolResultObjectContent(t *testing.T) {
	blocks := assistantBlocks([]any{
		fsutil.Obj{
			"type":        "web_search_tool_result",
			"tool_use_id": "srv_2",
			"content":     fsutil.Obj{"type": "web_search_tool_result_error", "error_code": "unavailable"},
		},
	})
	if len(blocks) != 1 || len(blocks[0].Content.Blocks) != 1 || blocks[0].Content.Blocks[0].ErrorCode != "unavailable" {
		t.Fatalf("块：%+v", blocks)
	}
}

// tool_result 的 content 是单个对象时，当作一个块显示。
func TestToolResultObjectContent(t *testing.T) {
	c := resultContent(fsutil.Obj{"type": "text", "text": "hello"}, "3.0")
	if len(c.Blocks) != 1 || c.Blocks[0].Type != "text" || c.Blocks[0].Text != "hello" {
		t.Fatalf("内容：%+v", c)
	}
	img := resultContent(fsutil.Obj{"type": "image", "source": fsutil.Obj{"type": "base64"}}, "3.1")
	if len(img.Blocks) != 1 || img.Blocks[0].Ref != "3.1.0" {
		t.Fatalf("图片：%+v", img)
	}
}

// tool_result 的 content 是单个图片对象时，按位置能取回这张图。
func TestReadImageFromObjectToolResult(t *testing.T) {
	line := []byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":{"type":"image","source":{"type":"base64","media_type":"image/png","data":"QQ=="}}}]}}`)
	m, err := imageBlock(line, []int{0, 0, 0})
	if err != nil || m["type"] != "image" {
		t.Fatalf("取图：%v %v", m, err)
	}
}
