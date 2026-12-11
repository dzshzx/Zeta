package sessionproto

import "testing"

func TestPeerEnvelopeRoundTrip(t *testing.T) {
	want := PeerMeta{
		MsgID:   "msg-001",
		Name:    `前端 "审查" <1>`,
		Session: "11111111-2222-3333-4444-555555555555",
		Harness: HarnessCodex,
		IsZeta:  true,
	}
	wire := FormatPeerEnvelope(want, "第一行\n第二行")
	got, body, ok := ParsePeerEnvelope(wire)
	if !ok {
		t.Fatalf("应解析出 Zeta 对等信封，wire=%q", wire)
	}
	if got != want {
		t.Fatalf("元数据不符：got=%+v want=%+v", got, want)
	}
	if body != "第一行\n第二行" {
		t.Fatalf("正文不符：got=%q", body)
	}
}

func TestParseClaudePeerEnvelope(t *testing.T) {
	wire := `<cross-session-message from="uds:/run/user/1000/cc-socks/42.sock" from-session="aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee" from-name="home-repo-e8" from-mode="prompting">` + "\n已修完\n</cross-session-message>"
	got, body, ok := ParsePeerEnvelope(wire)
	if !ok {
		t.Fatalf("应解析出 Claude 对等信封")
	}
	if got.Name != "home-repo-e8" || got.Session != "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee" || got.Harness != HarnessClaude || got.IsZeta {
		t.Fatalf("元数据不符：got=%+v", got)
	}
	if body != "已修完" {
		t.Fatalf("正文不符：got=%q", body)
	}
	if from := ParseClaudePeerFrom(wire); from != "uds:/run/user/1000/cc-socks/42.sock" {
		t.Fatalf("from 不符：got=%q", from)
	}
}

func TestParsePeerEnvelopeIgnoresPlainText(t *testing.T) {
	if _, _, ok := ParsePeerEnvelope("普通用户消息"); ok {
		t.Fatal("普通消息不应被识别为对等信封")
	}
}
