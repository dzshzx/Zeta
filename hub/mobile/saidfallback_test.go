package mobile

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

// 中枢比核心旧时（核心被别的客户端换成了新版），核心推来的种类码中枢的文字表里没有：界面显示核心附带的源语言原文，
// 不显示种类码；认识的种类码照旧按界面语言出字。
func TestSaidKeepsCoreTextForUnknownCodes(t *testing.T) {
	raw := `[{"kind":"notice","id":"n1","text":"新核心的提示","code":"noticeFromNewerCore","args":{"n":1}},
		{"kind":"notice","id":"n2","text":"已停止","code":"noticeStopped"},
		{"kind":"work","id":"w1","steps":[
		{"kind":"tool","id":"t1","name":"Read","status":"failed","result":"新核心的结果","result_code":"stepFromNewerCore",
		 "title":"新核心的标题","title_code":"chatToolFromNewerCore","title_args":{"name":"a.go"}},
		{"kind":"tool","id":"t2","name":"Read","status":"failed","result":"已中断","result_code":"stepInterrupted",
		 "title":"读取 a.go","title_code":"chatToolRead","title_args":{"name":"a.go"}}]}]`
	list, err := items.Decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	out := said(list, "en")
	if out[0].Text != "新核心的提示" || out[1].Text != "Stopped" {
		t.Errorf("提示：%q %q", out[0].Text, out[1].Text)
	}
	newer, known := out[2].Steps[0], out[2].Steps[1]
	if newer.Result != "新核心的结果" || newer.Title != "新核心的标题" {
		t.Errorf("不认识的种类码：%q %q", newer.Result, newer.Title)
	}
	if known.Result != "Interrupted" || known.Title != "Read a.go" {
		t.Errorf("认识的种类码：%q %q", known.Result, known.Title)
	}
}

// 确认卡同上：通知那一句、子代理的兜底叫法、工具标题、「以后不再询问」的几条。
func TestPromptsSaidKeepsCoreTextForUnknownCodes(t *testing.T) {
	newer := prompt.Prompt{
		Notice: "新核心的通知", NoticeCode: "promptFromNewerCore",
		AgentLabel: "新核心的叫法", AgentLabelCode: "agentFromNewerCore",
		Look:            transcript.Look{Title: "新核心的标题", TitleCode: "chatToolFromNewerCore"},
		SuggestionLines: []string{"新核心的建议", "这个对话里每次都问"},
		SuggestionMsgs:  []locales.Msg{locales.M("suggestFromNewerCore"), locales.M("suggestMode", "mode", "default")},
	}
	known := prompt.Prompt{
		Notice: "计划", NoticeCode: "promptPlan",
		AgentLabel: "后台子代理", AgentLabelCode: "promptBackgroundSubagent",
		Look: transcript.Look{Title: "读取 a.go", TitleCode: "chatToolRead", TitleArgs: map[string]any{"name": "a.go"}},
	}
	out := promptsSaid([]prompt.Prompt{newer, known}, "en")
	got := out[0]
	if got.Notice != "新核心的通知" || got.AgentLabel != "新核心的叫法" || got.Title != "新核心的标题" {
		t.Errorf("不认识的种类码：%q %q %q", got.Notice, got.AgentLabel, got.Title)
	}
	if len(got.SuggestionLines) != 2 || got.SuggestionLines[0] != "新核心的建议" ||
		got.SuggestionLines[1] != "Ask for each action in this conversation" {
		t.Errorf("以后不再询问：%q", got.SuggestionLines)
	}
	got = out[1]
	if got.Notice != locales.M("promptPlan").In("en") || got.AgentLabel != "Background subagent" || got.Title != "Read a.go" {
		t.Errorf("认识的种类码：%q %q %q", got.Notice, got.AgentLabel, got.Title)
	}
}

// 就地出字只改调用方独占的那层切片：和对话共用的 Steps 有字要换时先克隆，没有要换的不克隆；said 不改传入的切片。
func TestSaidInPlaceLeavesSharedStepsAlone(t *testing.T) {
	raw := `[{"kind":"notice","id":"n1","text":"已停止","code":"noticeStopped"},
		{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"t1","name":"Read","status":"failed","result":"已中断","result_code":"stepInterrupted"}]},
		{"kind":"work","id":"w2","steps":[{"kind":"tool","id":"t2","name":"Read","status":"done","result":"原文"}]}]`
	shared, err := items.Decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	owned := slices.Clone(shared)
	saidInPlace(owned, "en")
	if owned[0].Text != "Stopped" || owned[1].Steps[0].Result != "Interrupted" {
		t.Fatalf("没出字：%q %q", owned[0].Text, owned[1].Steps[0].Result)
	}
	if shared[0].Text != "已停止" || shared[1].Steps[0].Result != "已中断" {
		t.Fatalf("改到了共用的条目：%q %q", shared[0].Text, shared[1].Steps[0].Result)
	}
	if &owned[2].Steps[0] != &shared[2].Steps[0] {
		t.Fatal("没有字要换的 Steps 不该克隆")
	}
	out := said(shared, "en")
	if out[0].Text != "Stopped" || shared[0].Text != "已停止" || shared[1].Steps[0].Result != "已中断" {
		t.Fatalf("said 改到了传入的切片：%q %q", shared[0].Text, shared[1].Steps[0].Result)
	}
}
