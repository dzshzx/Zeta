package hostlink

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

// fakeServe 是假的 serve：打招呼，good 答 ok 带 result，bad 答出错，stale 答出错带 code，said 答出错带 code 和 args，nameless 答出错不带原因，hang 不答直接退出（连接断了）。
const fakeServe = `echo '{"type":"zeta_hello","protocol":1,"build":7,"version":"0.7.2","hostname":"box"}'
while IFS= read -r l; do
  id=$(printf '%s' "$l" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  case "$l" in
    *'"method":"good"'*) echo "{\"type\":\"zeta_reply\",\"id\":$id,\"ok\":true,\"result\":{\"echo\":$(printf '%s' "$l" | sed -n 's/.*"n":\([0-9]*\).*/\1/p')}}" ;;
    *'"method":"empty"'*) echo "{\"type\":\"zeta_reply\",\"id\":$id,\"ok\":true}" ;;
    *'"method":"bad"'*) echo "{\"type\":\"zeta_reply\",\"id\":$id,\"ok\":false,\"error\":\"不认识的方法\"}" ;;
    *'"method":"stale"'*) echo "{\"type\":\"zeta_reply\",\"id\":$id,\"ok\":false,\"error\":\"会话记录变了\",\"code\":\"history_changed\"}" ;;
    *'"method":"said"'*) echo "{\"type\":\"zeta_reply\",\"id\":$id,\"ok\":false,\"error\":\"没找到 a\",\"code\":\"noSession\",\"args\":{\"id\":\"a\"}}" ;;
    *'"method":"nameless"'*) echo "{\"type\":\"zeta_reply\",\"id\":$id,\"ok\":false,\"code\":\"busy\"}" ;;
    *'"method":"hang"'*) exit 3 ;;
  esac
done`

func TestServeCallMatchesReplies(t *testing.T) {
	b := newBox(t)
	ev := newEvents()
	s := StartServe(ServeOptions{
		Open:    func(context.Context) (*sshlink.Process, error) { return b.shell.StartPlain(fakeServe) },
		Message: func(string, []byte) {},
		Problem: ev.problem,
		Backoff: func(int) time.Duration { return 10 * time.Millisecond },
	})
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// 刚起就发：等连上再发。
	got, err := s.Call(ctx, "good", map[string]any{"n": 7})
	if err != nil || string(got) != `{"echo":7}` {
		t.Fatalf("good: %s, %v", got, err)
	}
	if got, err := s.Call(ctx, "empty", nil); err != nil || got != nil {
		t.Fatalf("empty: %s, %v", got, err)
	}
	if _, err := s.Call(ctx, "bad", nil); err == nil || err.Error() != "不认识的方法" {
		t.Fatalf("bad: %v", err)
	}
	if _, err := s.Call(ctx, "hang", nil); !errors.Is(err, errDropped) {
		t.Fatalf("hang: %v", err)
	}
	// 断了以后重连上，照样能发。
	if got, err := s.Call(ctx, "good", map[string]any{"n": 8}); err != nil || string(got) != `{"echo":8}` {
		t.Fatalf("重连后 good: %s, %v", got, err)
	}
	if len(ev.problems) != 0 && strings.Contains(strings.Join(ev.problems, ""), "拒绝") {
		t.Errorf("Call 的出错应答不该报成连接的问题：%q", ev.problems)
	}

	_ = s.Close()
	if _, err := s.Call(ctx, "good", nil); err == nil || !strings.Contains(err.Error(), "已关闭") {
		t.Fatalf("Close 后：%v", err)
	}
}

// 出错的应答带 code 时，Call 的错误能取到它（ReplyError），原因照旧是 error 字段，没有时是默认的一句。
func TestServeCallKeepsTheReplyCode(t *testing.T) {
	b := newBox(t)
	s := StartServe(ServeOptions{
		Open:    func(context.Context) (*sshlink.Process, error) { return b.shell.StartPlain(fakeServe) },
		Message: func(string, []byte) {},
		Problem: func(string) {},
	})
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for method, want := range map[string][2]string{
		"stale":    {"会话记录变了", "history_changed"},
		"nameless": {"zeta-helper serve 拒绝了请求", "busy"},
		"said":     {"没找到 a", "noSession"},
		"bad":      {"不认识的方法", ""},
	} {
		_, err := s.Call(ctx, method, nil)
		var replyErr *ReplyError
		if !errors.As(err, &replyErr) || err.Error() != want[0] || replyErr.Code() != want[1] {
			t.Errorf("%s：%v（%T），要 %q、code %q", method, err, err, want[0], want[1])
		}
		if method == "stale" && replyErr != nil && replyErr.Args != nil {
			t.Errorf("stale 没带 args，却有 %v", replyErr.Args)
		}
		// 包了一层也认得
		if code, ok := ReplyCode(fmt.Errorf("包着：%w", err)); !ok || code != want[1] {
			t.Errorf("%s 的 ReplyCode：%q %v", method, code, ok)
		}
	}
}

func TestServeCallGivesUpWhenItNeverConnected(t *testing.T) {
	ev := newEvents()
	s := StartServe(ServeOptions{
		Open: func(context.Context) (*sshlink.Process, error) {
			return nil, errors.New("连不上 测试机：拒绝连接")
		},
		Message: func(string, []byte) {},
		Problem: ev.problem,
	})
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := s.Call(ctx, "good", nil); err == nil || err.Error() != "连不上 测试机：拒绝连接" {
		t.Fatalf("%v", err)
	}
}

// 每次连上都把招呼里的主机名交给 Hello，在报连上之前。
func TestServeHelloGivesTheHostname(t *testing.T) {
	b := newBox(t)
	hellos := make(chan string, 1)
	var greeted atomic.Bool
	s := StartServe(ServeOptions{
		Open:    func(context.Context) (*sshlink.Process, error) { return b.shell.StartPlain(fakeServe) },
		Hello:   func(h Hello) { greeted.Store(true); hellos <- h.Hostname },
		Message: func(string, []byte) {},
		Problem: func(why string) {
			if why == "" && !greeted.Load() {
				t.Error("报连上时还没交出招呼")
			}
		},
	})
	defer s.Close()
	if got := <-hellos; got != "box" {
		t.Errorf("主机名 %q", got)
	}
}

// 不是 serve 答的出错（连不上、超时）没有 code，ok 为假。
func TestReplyCodeOfOtherErrors(t *testing.T) {
	for _, err := range []error{nil, errors.New("连不上"), context.DeadlineExceeded} {
		if code, ok := ReplyCode(err); ok || code != "" {
			t.Errorf("%v：%q %v", err, code, ok)
		}
	}
}

// 每次连上先发 core.client 报设备名和界面语言，排在别的请求前面；应答 ok 时不报问题。换了语言 IntroduceAll 让它再报一次。
func TestServeReportsTheDeviceFirst(t *testing.T) {
	b := newBox(t)
	// first 是连上后收到的第一行，whoami 把它原样答回；intro 是最近一次 core.client，lastintro 答回它
	const fake = `echo '{"type":"zeta_hello","protocol":1,"build":7,"version":"0.7.2","hostname":"box"}'
first=
intro=
while IFS= read -r l; do
  id=$(printf '%s' "$l" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  [ -z "$first" ] && first=$l
  case "$l" in *'"method":"core.client"'*) intro=$l ;; esac
  case "$l" in
    *'"method":"whoami"'*) echo "{\"type\":\"zeta_reply\",\"id\":$id,\"ok\":true,\"result\":$first}" ;;
    *'"method":"lastintro"'*) echo "{\"type\":\"zeta_reply\",\"id\":$id,\"ok\":true,\"result\":$intro}" ;;
    *) echo "{\"type\":\"zeta_reply\",\"id\":$id,\"ok\":true}" ;;
  esac
done`
	ev := newEvents()
	var lang atomic.Value
	lang.Store("en")
	s := StartServe(ServeOptions{
		Open:          func(context.Context) (*sshlink.Process, error) { return b.shell.StartPlain(fake) },
		Subscriptions: []string{"sessions.watch"},
		Device:        "DESKTOP-7",
		Lang:          func() string { return lang.Load().(string) },
		Message:       func(string, []byte) {},
		Problem:       ev.problem,
	})
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	got, err := s.Call(ctx, "whoami", nil)
	if err != nil || !strings.Contains(string(got), `"method":"core.client"`) || !strings.Contains(string(got), `"device":"DESKTOP-7"`) ||
		!strings.Contains(string(got), `"lang":"en"`) {
		t.Fatalf("第一行：%s, %v", got, err)
	}
	lang.Store("zh-Hans")
	IntroduceAll() // 换语言时入口调它，开着的连接都再报一次
	if got, err := s.Call(ctx, "lastintro", nil); err != nil || !strings.Contains(string(got), `"lang":"zh-Hans"`) {
		t.Fatalf("换语言后再报：%s, %v", got, err)
	}
	ev.mu.Lock()
	defer ev.mu.Unlock()
	for _, p := range ev.problems {
		if p != "" {
			t.Errorf("报了问题：%q", p)
		}
	}
}

// 出错的应答带 args 时，ReplyError 留着它，客户端能按种类码和参数重新出字。
func TestServeCallKeepsTheReplyArgs(t *testing.T) {
	b := newBox(t)
	s := StartServe(ServeOptions{
		Open:    func(context.Context) (*sshlink.Process, error) { return b.shell.StartPlain(fakeServe) },
		Message: func(string, []byte) {},
		Problem: func(string) {},
	})
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := s.Call(ctx, "said", nil)
	var replyErr *ReplyError
	if !errors.As(err, &replyErr) || replyErr.Args["id"] != "a" {
		t.Fatalf("%v（%T）：args %v", err, err, replyErr)
	}
}

func waitForAttempt(t *testing.T, ch <-chan int, min int) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case a := <-ch:
			if a >= min {
				return
			}
		case <-deadline:
			t.Fatalf("did not reach backoff attempt >= %d", min)
		}
	}
}

func waitConnected(t *testing.T, ch <-chan struct{}, timeout time.Duration, msg string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(timeout):
		t.Fatal(msg)
	}
}

// KickAll 在 Serve 处于长退避等待时必须立刻打断退避、重置退避计数并重新连上。
func TestServeKickInterruptsBackoffAndResetsAttempt(t *testing.T) {
	b := newBox(t)
	var failNext atomic.Bool
	backoffAttempts := make(chan int, 16)
	connectedCh := make(chan struct{}, 16)

	s := StartServe(ServeOptions{
		Name: "test-kick",
		Open: func(context.Context) (*sshlink.Process, error) {
			if failNext.Load() {
				return nil, errors.New("network temporarily down")
			}
			return b.shell.StartPlain(fakeServe)
		},
		Message: func(string, []byte) {},
		Problem: func(why string) {
			if why == "" {
				connectedCh <- struct{}{}
			}
		},
		Backoff: func(attempt int) time.Duration {
			backoffAttempts <- attempt
			if attempt >= 2 {
				return 10 * time.Minute // 若未被 Kick 唤醒必超时
			}
			return 5 * time.Millisecond
		},
	})
	defer s.Close()

	// 1. 等待首次连上
	waitConnected(t, connectedCh, 10*time.Second, "initial connect timed out")

	// 2. 断网：令后续 Open 失败，进入 attempt=1（5ms）后立刻进入 attempt=2（10 分钟长退避）
	failNext.Store(true)
	b.server.DropAll()
	waitForAttempt(t, backoffAttempts, 2)

	// 3. 网络恢复：允许 Open 成功，调用 KickAll() 打断 10 分钟退避并瞬间连上
	failNext.Store(false)
	KickAll()
	waitConnected(t, connectedCh, 5*time.Second, "KickAll did not wake Serve from long backoff")

	// 4. 确认新连接能正常处理请求
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := s.Call(ctx, "good", map[string]any{"n": 42})
	if err != nil || string(got) != `{"echo":42}` {
		t.Fatalf("Call after KickAll: %s, %v", got, err)
	}
}
