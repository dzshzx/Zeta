package hub

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/hubtest"
)

// 回答里写的图：主机上的路径经核心的 images.file 取，网址从这台电脑下载；下载要 2xx，太大的不要。
func TestLinkedImages(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Handle("images.file", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if c.Str("path") == "~/out/a.png" {
			return hubtest.PNG([]byte("png!"))
		}
		return nil, errors.New("不是图片文件或读不到")
	})
	load := f.hub.LinkedImageLoader(f.id)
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
