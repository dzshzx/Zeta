package mobile

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 一场语音识别走完 open、push、finish；新开一场后旧的编号不能再用，取消过的也是。
func TestSpeechSessionOverTheBridge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"text": "打开设置"})
	}))
	defer srv.Close()
	c := &Core{}
	defer c.speech.close()
	call := func(method string, params map[string]any, into any) string {
		t.Helper()
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		var said string
		c.dispatchWith(method, raw, func(res any, err error) {
			if err != nil {
				said = err.Error()
				return
			}
			out, _ := json.Marshal(res)
			if into != nil {
				if err := json.Unmarshal(out, into); err != nil {
					t.Fatal(err)
				}
			}
		})
		return said
	}
	config := map[string]any{"provider": "openai", "url": srv.URL, "allow_plain": true}
	var first, second SpeechOpenReply
	if why := call("speech.open", config, &first); why != "" {
		t.Fatal(why)
	}
	if why := call("speech.open", config, &second); why != "" {
		t.Fatal(why)
	}
	pcm := base64.StdEncoding.EncodeToString(make([]byte, 16000))
	if why := call("speech.push", map[string]any{"id": first.ID, "pcm": pcm}, nil); !strings.Contains(why, "已经结束") {
		t.Fatalf("旧的一场还能用：%q", why)
	}
	if why := call("speech.push", map[string]any{"id": second.ID, "pcm": pcm}, nil); why != "" {
		t.Fatal(why)
	}
	var done SpeechFinishReply
	if why := call("speech.finish", map[string]any{"id": second.ID}, &done); why != "" || done.Text != "打开设置" || done.Seconds != 0.5 {
		t.Fatalf("finish = %+v %q", done, why)
	}
	if why := call("speech.open", config, &first); why != "" {
		t.Fatal(why)
	}
	call("speech.cancel", map[string]any{"id": first.ID}, nil)
	if why := call("speech.finish", map[string]any{"id": first.ID}, nil); !strings.Contains(why, "已经结束") {
		t.Fatalf("取消后还能收尾：%q", why)
	}
	if why := call("speech.check", map[string]any{"provider": "openai", "url": "http://example.com"}, nil); !strings.Contains(why, "加密") {
		t.Fatalf("check = %q", why)
	}
}
