package hub

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// 回答里写的图：主机上的路径经核心的 images.file 取，网址从这台电脑下载；下载要 2xx，太大的不要。
func TestMarkdownImageLoader(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Handle("images.file", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if c.Str("path") == "~/out/a.png" {
			return hubtest.PNG([]byte("png!"))
		}
		return nil, errors.New("不是图片文件或读不到")
	})
	load := f.hub.MarkdownImageLoader(f.id, nil, "")
	if data, err := load("~/out/a.png"); err != nil || string(data) != "png!" {
		t.Fatalf("主机上的图：%q、%v", data, err)
	}
	if _, err := load("/没有.png"); err == nil {
		t.Error("没有的图也取到了")
	}
	big := strings.Repeat("x", maxDownload+1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a.png":
			if r.Header.Get("Accept") != "image/*" {
				t.Errorf("Accept：%q", r.Header.Get("Accept"))
			}
			w.Write([]byte("net!"))
		case "/big.png":
			w.Write([]byte(big))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	if data, err := load(srv.URL + "/a.png"); err != nil || string(data) != "net!" {
		t.Fatalf("网络图：%q、%v", data, err)
	}
	for _, p := range []string{"/big.png", "/gone.png"} {
		if _, err := load(srv.URL + p); err == nil {
			t.Errorf("%s 也取到了", p)
		}
	}
	if calls := f.devices.TakeCalls("sessions."); len(calls) != 0 {
		t.Errorf("取图算进了会话请求：%q", calls)
	}
}

// 主机文件被删或移走时，MarkdownImageLoader 自动回退到主对话或对应子代理中最近一次 ReadFrom 同路径的工具图。
func TestMarkdownImageFallbackToReadFrom(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Handle("images.file", func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		return nil, errors.New("文件已删除")
	})
	f.devices.Handle("sessions.image", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if c.Str("file") == "/s.jsonl" && c.Str("ref") == "2.0" {
			return hubtest.PNG([]byte("from-session"))
		}
		return nil, errors.New("no image")
	})
	f.devices.Handle("conv.image", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if c.Str("image") == "live-k" {
			return hubtest.PNG([]byte("from-inline-key"))
		}
		return nil, errors.New("no key")
	})

	convID := f.hub.NewChatOn(f.id)
	ch := f.hub.Conv(convID)
	l := f.devices.Chat(f.id)
	convName := ch.Conv.Name()

	// 主对话里两次 Read 同路径，取最新一次（inline key）与另一次 session 图。
	inlineB64 := base64.StdEncoding.EncodeToString([]byte("from-inline-data"))
	l.Push(`{"type":"conv.items","conv":"` + convName + `","full":true,"items":[` +
		`{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"t1","name":"Read","status":"ok","images":[{"kind":"session","file":"/s.jsonl","ref":"2.0","read_from":"/tmp/gone.png"}]}]},` +
		`{"kind":"work","id":"w2","steps":[{"kind":"tool","id":"t2","name":"Read","status":"ok","images":[{"kind":"inline","key":"live-k","read_from":"/tmp/live.png"},{"kind":"inline","data":"` + inlineB64 + `","read_from":"/tmp/data.png"}]}]}` +
		`]}`)

	loadMain := f.hub.MarkdownImageLoader(f.id, ch.Conv, "")
	if data, err := loadMain("/tmp/gone.png"); err != nil || string(data) != "from-session" {
		t.Fatalf("主对话 session 回退失败：%q %v", data, err)
	}
	if data, err := loadMain("/tmp/live.png"); err != nil || string(data) != "from-inline-key" {
		t.Fatalf("主对话 inline key 回退失败：%q %v", data, err)
	}
	if data, err := loadMain("/tmp/data.png"); err != nil || string(data) != "from-inline-data" {
		t.Fatalf("主对话 inline data 回退失败：%q %v", data, err)
	}
	if _, err := loadMain("/tmp/never-read.png"); err == nil {
		t.Fatal("未读取过的缺失文件不应回退成功")
	}

	// 子代理回退：订阅子代理并推送含 ReadFrom 的条目。
	_ = ch.Conv.Watch(t.Context(), chat.SubagentTarget("sub-1"), true)
	subB64 := base64.StdEncoding.EncodeToString([]byte("from-subagent"))
	l.Push(`{"type":"conv.subagent","conv":"` + convName + `","tool_use_id":"sub-1","full":true,"items":[` +
		`{"kind":"work","id":"sw1","steps":[{"kind":"tool","id":"st1","name":"Read","status":"ok","images":[{"kind":"inline","data":"` + subB64 + `","read_from":"/tmp/sub.png"}]}]}` +
		`]}`)

	loadSub := f.hub.MarkdownImageLoader(f.id, ch.Conv, "sub-1")
	if data, err := loadSub("/tmp/sub.png"); err != nil || string(data) != "from-subagent" {
		t.Fatalf("子代理回退失败：%q %v", data, err)
	}
	if _, err := loadSub("/tmp/gone.png"); err == nil {
		t.Fatal("子代理回退不应误读主对话的 ReadFrom")
	}
}
