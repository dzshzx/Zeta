package mobile

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

// 对话状态里的协同工作板成员带按界面语言写好的状态文字，状态码照旧带着，认不出的状态原样。
func TestChatSwarmStatusText(t *testing.T) {
	if chatSwarm(nil, "en") != nil {
		t.Fatal("没有协同工作板时应为 nil")
	}
	s := &coreapi.SwarmState{Members: []coreapi.SwarmMember{{Name: "w1", Status: "working"}, {Name: "w2", Status: "killed"}, {Name: "w3", Status: "odd"}}}
	zh := chatSwarm(s, "zh-Hans").Members
	if zh[0].Status != "working" || zh[0].StatusText != "工作中" || zh[1].StatusText != "已终止" || zh[2].StatusText != "odd" {
		t.Fatalf("中文成员状态文字不对：%+v", zh)
	}
	en := chatSwarm(s, "en").Members
	if en[0].StatusText != "Working" || en[1].Status != "killed" || en[1].StatusText == "killed" {
		t.Fatalf("英文成员状态文字不对：%+v", en)
	}
	if got := chatSwarm(&coreapi.SwarmState{}, "en").Members; got == nil {
		t.Fatal("没有成员时 members 应为空数组")
	}
}
