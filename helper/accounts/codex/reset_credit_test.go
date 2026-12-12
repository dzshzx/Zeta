package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestResetCreditSnapshot(t *testing.T) {
	home := t.TempDir()
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"account_id":"account-a"}}`)
	q := NewQuotaStore(home)
	stamp := q.LoginStamp()
	save := func(summary string) string {
		t.Helper()
		raw, _, _, err := FormatUsageAndMetaFromRaw(stamp, nil, json.RawMessage(`{
			"rateLimits":{"primary":{"usedPercent":100},"credits":{"hasCredits":true,"balance":42}},
			"rateLimitResetCredits":`+summary+`}`))
		if err != nil {
			t.Fatal(err)
		}
		s, fresh, err := q.Usage(raw, time.Now())
		if err != nil || !fresh || s.Extra == nil {
			t.Fatalf("保存额度：%+v %v", s, err)
		}
		got := toCoreAPISnapshot(t, s)
		if summary == "null" {
			if got.ResetCredits != nil {
				t.Fatal("未返回卡数却显示了余额")
			}
		} else if got.ResetCredits == nil || (*got.ResetCredits > 0) != (got.ResetKey != "") {
			t.Fatalf("重置卡：%+v", got)
		}
		return got.ResetKey
	}
	if save("null") != "" || save(`{"availableCount":0}`) != "" {
		t.Fatal("无卡时仍可使用")
	}
	key := save(`{"availableCount":2,"credits":[]}`)
	if key == "" {
		t.Fatal("卡数应取 availableCount，不取明细条数")
	}
	fail := func() (string, error) { t.Fatal("不该消费"); return "", nil }
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"account_id":"account-b"}}`)
	if _, err := q.WithResetCredit(key, fail); err == nil {
		t.Fatal("换号后确认仍生效")
	}
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"account_id":"account-a"}}`)
	if _, _, err := q.Event([]byte(`{"status":"rejected"}`), time.Now()); err != nil {
		t.Fatal(err)
	}
	s, err := q.Get()
	if err != nil || s == nil || !s.Blocked || s.ResetKey != key || *s.ResetCredits != 2 {
		t.Fatalf("推送后丢失读数：%+v %v", s, err)
	}
	if out, err := q.WithResetCredit(key, func() (string, error) { return "reset", nil }); err != nil || out != "reset" {
		t.Fatal(out, err)
	}
	s, err = q.Get()
	if err != nil || s == nil || s.Blocked {
		t.Fatalf("重置后仍受限：%+v %v", s, err)
	}
	if _, err := q.WithResetCredit(key, fail); err == nil {
		t.Fatal("重复确认")
	}
}

func TestResetCreditAppServer(t *testing.T) {
	const init = `{"id":1,"result":{}}
{"id":2,"result":{"account":{"type":"chatgpt"}}}
{"id":3,"result":{"accountId":"test-account","rateLimitResetCredits":{"availableCount":2}}}
`
	for _, outcome := range []string{"reset", "nothingToReset", "noCredit", "alreadyRedeemed"} {
		var buf bytes.Buffer
		got, err := runResetCredit(context.Background(), &buf, strings.NewReader(init+`{"id":4,"result":{"outcome":"`+outcome+`"}}`), "attempt", "test-account")
		if err != nil || got != outcome || strings.Count(buf.String(), "account/rateLimitResetCredit/consume") != 1 || !strings.Contains(buf.String(), `"idempotencyKey":"attempt"`) {
			t.Fatal(got, err, buf.String())
		}
	}
	for _, input := range []string{
		strings.Replace(init, "chatgpt", "apiKey", 1),
		strings.Replace(init, "test-account", "other-account", 1),
		strings.Replace(init, "availableCount", "unknown", 1),
	} {
		var buf bytes.Buffer
		if _, err := runResetCredit(context.Background(), &buf, strings.NewReader(input), "attempt", "test-account"); err == nil || strings.Contains(buf.String(), "consume") {
			t.Fatal("账号或卡数不符时仍提交了消费")
		}
	}
	var buf bytes.Buffer
	none := strings.Replace(init, `"availableCount":2`, `"availableCount":0`, 1)
	if got, err := runResetCredit(context.Background(), &buf, strings.NewReader(none), "attempt", "test-account"); err != nil || got != "noCredit" || strings.Contains(buf.String(), "consume") {
		t.Fatal("零张卡时仍发送了消费请求")
	}
	// Codex 0.177.3 的账号资料缺少工作区时，额度查询仍能给出账号标识和可用卡数。
	noWorkspace := strings.Replace(init, `"result":{"account":{"type":"chatgpt"}}`, `"error":{"code":-32603,"message":"missing workspace"}`, 1)
	got, err := runResetCredit(context.Background(), &buf, strings.NewReader(noWorkspace+`{"id":4,"result":{"outcome":"reset"}}`), "attempt", "test-account")
	if err != nil || got != "reset" {
		t.Fatal(got, err)
	}
}
