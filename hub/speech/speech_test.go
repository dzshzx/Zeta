package speech

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/thesyncim/gopus"
	"github.com/thesyncim/gopus/container/ogg"
	"golang.org/x/net/websocket"
)

const testKey = "sk-test-0123456789"

func tone(d time.Duration, peak float64) []byte {
	n := int(d.Seconds() * SampleRate)
	out := make([]byte, 0, n*2)
	for i := range n {
		v := int16(peak * 32767 * math.Sin(2*math.Pi*440*float64(i)/SampleRate))
		out = binary.LittleEndian.AppendUint16(out, uint16(v))
	}
	return out
}

// taskServer 是回环上的百炼：核对鉴权和 run-task，收满一秒出一句中间结果，finish-task 后交出整句。
func taskServer(t *testing.T, script func(ws *websocket.Conn, run map[string]any)) Config {
	t.Helper()
	srv := httptest.NewServer(websocket.Server{
		Handshake: func(_ *websocket.Config, r *http.Request) error {
			if r.Header.Get("Authorization") != "Bearer "+testKey {
				return websocket.ErrBadStatus
			}
			return nil
		},
		Handler: func(ws *websocket.Conn) {
			var run map[string]any
			if websocket.JSON.Receive(ws, &run) == nil {
				script(ws, run)
			}
		},
	})
	t.Cleanup(srv.Close)
	return Config{Provider: ProviderDashScope, URL: "ws" + strings.TrimPrefix(srv.URL, "http"), Key: testKey, AllowPlain: true}
}

func event(ws *websocket.Conn, name, text string, end bool) {
	_ = websocket.JSON.Send(ws, map[string]any{
		"header":  map[string]any{"event": name},
		"payload": map[string]any{"output": map[string]any{"sentence": map[string]any{"text": text, "sentence_end": end}}},
	})
}

// readUntilFinish 收声音，到 finish-task 为止，返回收了多少字节、最大的一帧。
func readUntilFinish(ws *websocket.Conn) (total, largest int) {
	for {
		var raw []byte
		if websocket.Message.Receive(ws, &raw) != nil {
			return total, largest
		}
		if bytes.HasPrefix(raw, []byte("{")) && bytes.Contains(raw, []byte("finish-task")) {
			return total, largest
		}
		total += len(raw)
		largest = max(largest, len(raw))
	}
}

func TestDashScopeStreamsAndJoinsSentences(t *testing.T) {
	audio := tone(2*time.Second, 0.3)
	got := make(chan [2]int, 1)
	var run map[string]any
	cfg := taskServer(t, func(ws *websocket.Conn, r map[string]any) {
		run = r
		event(ws, "task-started", "", false)
		event(ws, "result-generated", "打开", false)
		event(ws, "result-generated", "打开 Zeta", true)
		event(ws, "result-generated", "settings", false)
		total, largest := readUntilFinish(ws)
		got <- [2]int{total, largest}
		event(ws, "result-generated", "settings page.", true)
		event(ws, "task-finished", "", false)
	})
	cfg.Vocabulary = "vocab-1"
	s, err := Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	half := len(audio) / 2
	if st, err := s.Push(audio[:half]); err != nil || st.Level <= silenceLevel || st.Stop != "" {
		t.Fatalf("Push = %+v, %v", st, err)
	}
	waitText(t, s, "打开 Zeta settings")
	if _, err := s.Push(audio[half:]); err != nil {
		t.Fatal(err)
	}
	text, err := s.Finish(t.Context())
	if err != nil || text != "打开 Zeta settings page." {
		t.Fatalf("Finish = %q, %v", text, err)
	}
	if n := <-got; n[0] != len(audio) || n[1] != frameBytes {
		t.Fatalf("server got %d bytes, largest frame %d", n[0], n[1])
	}
	if s.Seconds() != 2 {
		t.Fatalf("Seconds = %v", s.Seconds())
	}
	payload := run["payload"].(map[string]any)
	params := payload["parameters"].(map[string]any)
	if payload["model"] != DefaultDashScopeModel || params["vocabulary_id"] != "vocab-1" || params["sample_rate"] != float64(SampleRate) {
		t.Fatalf("run-task payload = %v", payload)
	}
}

func waitText(t *testing.T, s *Session, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st, err := s.Push(nil)
		if err != nil {
			t.Fatal(err)
		}
		if st.Text == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("text never became %q", want)
}

func TestDashScopeProblems(t *testing.T) {
	failing := func(code, message string) func(*websocket.Conn, map[string]any) {
		return func(ws *websocket.Conn, _ map[string]any) {
			_ = websocket.JSON.Send(ws, map[string]any{"header": map[string]any{
				"event": "task-failed", "error_code": code, "error_message": message,
			}})
		}
	}
	for _, tc := range []struct {
		name, key, want string
		script          func(*websocket.Conn, map[string]any)
	}{
		{name: "握手被拒", key: "sk-wrong", want: "拒绝了连接"},
		{name: "密钥无效", want: "不接受这个 API Key", script: failing("InvalidApiKey", "bad")},
		{name: "限流", want: "限流", script: failing("Throttling.RateQuota", "slow down")},
		{name: "别的错误不带出密钥", want: "bad model …", script: failing("ModelNotFound", "bad model "+testKey)},
		{name: "中途断开", want: "连不上", script: func(ws *websocket.Conn, _ map[string]any) {
			event(ws, "task-started", "", false)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := taskServer(t, tc.script)
			if tc.key != "" {
				cfg.Key = tc.key
			}
			s, err := Start(cfg)
			if err != nil {
				t.Fatal(err)
			}
			text, err := s.Finish(t.Context())
			if text != "" || err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), cfg.Key) {
				t.Fatalf("Finish = %q, %v", text, err)
			}
		})
	}
}

// 说到一半断了：已经识别出的文字照样交出去。
func TestKeepsTextWhenTheConnectionBreaks(t *testing.T) {
	cfg := taskServer(t, func(ws *websocket.Conn, _ map[string]any) {
		event(ws, "task-started", "", false)
		event(ws, "result-generated", "先说这些", false)
	})
	s, err := Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	<-s.done
	if text, err := s.Finish(t.Context()); err != nil || text != "先说这些" {
		t.Fatalf("Finish = %q, %v", text, err)
	}
}

func TestCloseDropsTheConnection(t *testing.T) {
	gone := make(chan struct{})
	cfg := taskServer(t, func(ws *websocket.Conn, _ map[string]any) {
		event(ws, "task-started", "", false)
		readUntilFinish(ws)
		close(gone)
	})
	s, err := Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		t.Fatal("session still running after Close")
	}
	if _, err := s.Push(tone(100*time.Millisecond, 0.3)); err == nil {
		t.Fatal("Push after Close succeeded")
	}
}

func silentSession(limit int) *Session {
	s := &Session{cancel: func() {}, done: make(chan struct{}), wake: make(chan struct{}, 1), limit: limit}
	s.idle = time.AfterFunc(time.Hour, func() {})
	return s
}

func TestStopsOnSilenceAndLimit(t *testing.T) {
	s := silentSession(audioBytes(MaxDuration))
	quiet := tone(time.Second, 0)
	for i := 1; i <= int(MaxSilence.Seconds()); i++ {
		st, err := s.Push(quiet)
		if want := i == int(MaxSilence.Seconds()); err != nil || (st.Stop == StopSilence) != want {
			t.Fatalf("second %d: %+v, %v", i, st, err)
		}
	}
	if st, _ := s.Push(tone(time.Second, 0.3)); st.Stop != "" {
		t.Fatalf("有人声后还要停：%+v", st)
	}
	s.sentence("小声说的", false)
	if s.quiet != 0 {
		t.Fatal("听出了字还算静音")
	}

	s = silentSession(audioBytes(MaxDuration))
	s.endQuiet = bytesPerSecond
	for i, step := range []struct {
		pcm  []byte
		want string
	}{{quiet, ""}, {quiet, ""}, {tone(time.Second, 0.3), ""}, {tone(time.Second/2, 0), ""}, {tone(time.Second/2, 0), StopEnd}} {
		if st, err := s.Push(step.pcm); err != nil || st.Stop != step.want {
			t.Fatalf("step %d: %+v, %v", i, st, err)
		}
	}

	s = silentSession(2 * bytesPerSecond)
	if st, _ := s.Push(tone(3*time.Second, 0.3)); st.Stop != StopLimit || s.Seconds() != 2 {
		t.Fatalf("over the limit: %+v, %v 秒", st, s.Seconds())
	}
}

func TestOpenAIUploadsOneFile(t *testing.T) {
	audio := tone(time.Second, 0.3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		wav, _ := io.ReadAll(file)
		if r.URL.Path != "/v1/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer "+testKey ||
			r.FormValue("model") != "whisper-large-v3" || r.FormValue("prompt") != "Zeta、Compose" ||
			!bytes.Equal(wav[44:], audio) || string(wav[:4]) != "RIFF" {
			t.Errorf("request %s %v", r.URL.Path, r.Form)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"text": " 打开设置 "})
	}))
	defer srv.Close()
	s, err := Start(Config{Provider: ProviderOpenAI, URL: srv.URL + "/v1/", Key: testKey, Model: "whisper-large-v3", Prompt: "Zeta、Compose", AllowPlain: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Push(audio); err != nil {
		t.Fatal(err)
	}
	if text, err := s.Finish(t.Context()); err != nil || text != "打开设置" {
		t.Fatalf("Finish = %q, %v", text, err)
	}
}

// 跳转不跟：录音和密钥不能交给没核对过的地址。
func TestOpenAIRefusesRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed the redirect") }))
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer srv.Close()
	s, err := Start(Config{Provider: ProviderOpenAI, URL: srv.URL, AllowPlain: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Push(tone(time.Second, 0.3)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Finish(t.Context()); err == nil {
		t.Fatal("redirect accepted")
	}
}

func TestFinishGivesUpWithTheCaller(t *testing.T) {
	cfg := taskServer(t, func(ws *websocket.Conn, _ map[string]any) {
		event(ws, "task-started", "", false)
		readUntilFinish(ws)
		var raw []byte
		_ = websocket.Message.Receive(ws, &raw)
	})
	s, err := Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := s.Finish(ctx); err == nil || !strings.Contains(err.Error(), "没有回应") {
		t.Fatalf("Finish = %v", err)
	}
}

func TestCheck(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  Config
		want string
	}{
		{"默认地址", Config{Provider: ProviderDashScope, Key: "k"}, ""},
		{"没有密钥", Config{Provider: ProviderDashScope}, "还没填"},
		{"密钥里有空格", Config{Provider: ProviderDashScope, Key: "a b"}, "空格"},
		{"未知服务", Config{Provider: "x"}, "不认识"},
		{"公网明文", Config{Provider: ProviderDashScope, Key: "k", URL: "ws://example.com/x", AllowPlain: true}, "公网地址必须加密"},
		{"私网明文没允许", Config{Provider: ProviderOpenAI, URL: "http://192.168.1.2:8000/v1"}, "先在设置里允许"},
		{"私网明文已允许", Config{Provider: ProviderOpenAI, URL: "http://192.168.1.2:8000/v1", AllowPlain: true}, ""},
		{"看着像私网的域名", Config{Provider: ProviderOpenAI, URL: "http://192.168.1.2.example.com/v1", AllowPlain: true}, "公网地址必须加密"},
		{"地址带密码", Config{Provider: ProviderOpenAI, URL: "https://u:p@example.com/v1"}, "地址不对"},
		{"协议不对", Config{Provider: ProviderDashScope, Key: "k", URL: "https://example.com"}, "地址不对"},
		{"没填地址", Config{Provider: ProviderOpenAI}, "地址不对"},
		{"DeepSeek 默认地址", Config{Provider: ProviderDeepSeek, Key: "k"}, ""},
		{"DeepSeek 没有密钥", Config{Provider: ProviderDeepSeek}, "还没填"},
		{"DeepSeek 公网明文", Config{Provider: ProviderDeepSeek, Key: "k", URL: "http://example.com/v1/tools/asr", AllowPlain: true}, "公网地址必须加密"},
		{"DeepSeek 私网明文已允许", Config{Provider: ProviderDeepSeek, Key: "k", URL: "http://127.0.0.1:8080/v1/tools/asr", AllowPlain: true}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := Check(tc.cfg)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("Check = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestJoinSpoken(t *testing.T) {
	for _, tc := range [][3]string{
		{"打开", "设置", "打开设置"}, {"open", "settings", "open settings"}, {"Done.", "Next", "Done. Next"},
		{"用 Go", "写", "用 Go写"}, {"", "a", "a"},
	} {
		if got := joinSpoken(tc[0], tc[1]); got != tc[2] {
			t.Errorf("joinSpoken(%q, %q) = %q", tc[0], tc[1], got)
		}
	}
}

func TestEncodeOggOpusRoundTrip(t *testing.T) {
	// 1.05 秒（非 20 ms 整数倍），验证尾部补齐与 RFC 7845 裁剪。
	pcm := tone(1050*time.Millisecond, 0.3)
	oggBytes, err := encodeOggOpus(pcm)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(oggBytes, []byte("OggS")) {
		t.Fatalf("missing OggS magic: %x", oggBytes[:min(len(oggBytes), 8)])
	}
	if len(oggBytes) >= len(pcm)/4 {
		t.Fatalf("expected strong compression: ogg=%d bytes, pcm=%d bytes", len(oggBytes), len(pcm))
	}
	r, err := ogg.NewReader(bytes.NewReader(oggBytes))
	if err != nil {
		t.Fatal(err)
	}
	if r.SampleRate() != SampleRate || r.Channels() != 1 || r.PreSkip() == 0 {
		t.Fatalf("header = sampleRate:%d ch:%d preSkip:%d", r.SampleRate(), r.Channels(), r.PreSkip())
	}
	dec, err := gopus.NewDecoder(gopus.DecoderConfig{SampleRate: SampleRate, Channels: 1})
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]int16, opusFrameSamples*6)
	var peak int16
	var packets int
	var lastGranule uint64
	for {
		pkt, granule, err := r.ReadPacket()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		n, err := dec.DecodeInt16(pkt, buf)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range buf[:n] {
			if v < 0 {
				v = -v
			}
			if v > peak {
				peak = v
			}
		}
		packets++
		lastGranule = granule
	}
	if packets == 0 || peak < 1000 {
		t.Fatalf("decoded packets=%d peak=%d", packets, peak)
	}
	wantGranule := uint64(len(pcm)/2*(opusGranuleRate/SampleRate)) + uint64(r.PreSkip())
	if lastGranule != wantGranule {
		t.Fatalf("final granule = %d, want %d", lastGranule, wantGranule)
	}
}

func TestDeepSeekURL(t *testing.T) {
	for _, tc := range [][2]string{
		{DefaultDeepSeekURL, DefaultDeepSeekURL},
		{"https://api.deepseek.com", DefaultDeepSeekURL},
		{"https://api.deepseek.com/", DefaultDeepSeekURL},
		{"https://api.deepseek.com/v1", DefaultDeepSeekURL},
		{"https://api.deepseek.com/v1/", DefaultDeepSeekURL},
		{"https://api.deepseek.com/v1/tools/asr/", DefaultDeepSeekURL},
		{"https://proxy.example.com/custom/asr/", "https://proxy.example.com/custom/asr"},
	} {
		if got := deepseekURL(tc[0]); got != tc[1] {
			t.Errorf("deepseekURL(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}

func TestDeepSeekUploadsOggOpus(t *testing.T) {
	audio := tone(time.Second, 0.3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			t.Error(err)
			return
		}
		if r.URL.Path != "/v1/tools/asr" || r.Header.Get("Authorization") != "Bearer "+testKey {
			t.Errorf("request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if len(r.MultipartForm.Value) != 0 {
			t.Errorf("unexpected extra form fields: %v", r.MultipartForm.Value)
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		oggData, _ := io.ReadAll(file)
		if hdr.Filename != "speech.ogg" || !bytes.HasPrefix(oggData, []byte("OggS")) {
			t.Errorf("filename=%q prefix=%q", hdr.Filename, oggData[:min(len(oggData), 4)])
		}
		if _, err := ogg.NewReader(bytes.NewReader(oggData)); err != nil {
			t.Errorf("invalid ogg opus: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "req-1", "text": " 打开深求 ", "duration_ms": 1000})
	}))
	defer srv.Close()
	s, err := Start(Config{Provider: ProviderDeepSeek, URL: srv.URL, Key: testKey, AllowPlain: true})
	if err != nil {
		t.Fatal(err)
	}
	if s.limit != audioBytes(DeepSeekMaxDuration) {
		t.Fatalf("limit = %d, want %d", s.limit, audioBytes(DeepSeekMaxDuration))
	}
	if _, err := s.Push(audio); err != nil {
		t.Fatal(err)
	}
	if text, err := s.Finish(t.Context()); err != nil || text != "打开深求" {
		t.Fatalf("Finish = %q, %v", text, err)
	}
}

func TestDeepSeekErrorsAndNoRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed the redirect") }))
	defer other.Close()
	redirectSrv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer redirectSrv.Close()
	s, err := Start(Config{Provider: ProviderDeepSeek, URL: redirectSrv.URL, Key: testKey, AllowPlain: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Push(tone(time.Second, 0.3)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Finish(t.Context()); err == nil {
		t.Fatal("redirect accepted")
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": "bad audio " + testKey})
	}))
	defer errSrv.Close()
	s2, err := Start(Config{Provider: ProviderDeepSeek, URL: errSrv.URL, Key: testKey, AllowPlain: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s2.Push(tone(time.Second, 0.3)); err != nil {
		t.Fatal(err)
	}
	text, err := s2.Finish(t.Context())
	if text != "" || err == nil || !strings.Contains(err.Error(), "bad audio …") || strings.Contains(err.Error(), testKey) {
		t.Fatalf("Finish = %q, %v", text, err)
	}
}
