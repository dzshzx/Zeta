package chatpage

import "testing"

func TestUsageResetCreditIsReadOnly(t *testing.T) {
	f := newChatFixture(t)
	f.answers["quota.get"] = `{"snapshot":{"subscription":"codex","plan":"ChatGPT Pro 200","updatedAt":"2099-01-01T00:00:00Z","resetCredits":2,"resetKey":"first","windows":[{"kind":"session","label":"5 小时","used":1,"severity":"critical"},{"kind":"weekly_all","label":"每周 · 全部模型","used":0.73}]}}`
	f.newChat(t)
	f.push(`"harness":"codex","usage":{"context_tokens":42000,"context_window":100000,"fraction":0.42,"level":"normal","total":{}}`)
	f.click(t, "上下文用量：42%")
	f.see(t, "重置卡 · 剩余 2 张")
	f.notSee(t, "使用", "使用 1 张重置卡？")
	if len(f.sent("quota.consumeResetCredit")) != 0 {
		t.Fatal("聊天用量弹窗提交了重置请求")
	}
}
