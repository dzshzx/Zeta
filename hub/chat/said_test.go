package chat

import "testing"

func TestTurnAndStatusKeepCoreTextForUnknownCodes(t *testing.T) {
	if got := (Turn{Text: "新的结局", Code: "turnFromNewerCore"}).Said("en"); got != "新的结局" {
		t.Errorf("结局：%q", got)
	}
	if got := (Turn{Text: "已完成", Code: "turnDone"}).Said("en"); got != "Done" {
		t.Errorf("认识的结局：%q", got)
	}
	if got := (State{Status: "新的状态", StatusCode: "statusFromNewerCore"}).StatusIn("en"); got != "新的状态" {
		t.Errorf("状态：%q", got)
	}
	if got := (State{Status: "正在压缩", StatusCode: "statusCompacting"}).StatusIn("en"); got != "Compacting context" {
		t.Errorf("认识的状态：%q", got)
	}
}
