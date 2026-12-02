package agyacct

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/locales"
)

// fakeLogin 把 `agy acp --login` 换成一段 bash：$1 是在用令牌的路径，$2 是记进程号的文件。脚本只用内建命令，
// 结束 bash 就结束了整个假登录。
func fakeLogin(t *testing.T, home, script string) (pidFile string) {
	t.Helper()
	orig := LoginCommandFunc
	t.Cleanup(func() { LoginCommandFunc = orig })
	pidFile = filepath.Join(t.TempDir(), "pid")
	LoginCommandFunc = func(string) *exec.Cmd {
		return exec.Command("bash", "-c", `echo $$ > "$2"; `+script, "--", oauthTokenPath(home), pidFile)
	}
	return pidFile
}

const printURL = `printf "Visit https://accounts.google.com/o/oauth2/v2/auth?client_id=test\nPaste code > "; `

// shorten 把登录的一项时限临时调成 d。
func shorten(t *testing.T, v *time.Duration, d time.Duration) {
	t.Helper()
	old := *v
	*v = d
	t.Cleanup(func() { *v = old })
}

// loggedInAsAgy 摆好一个在用的账号 agy（令牌 alpha）。
func loggedInAsAgy(t *testing.T) (string, *Host) {
	t.Helper()
	home, h := setupIsolatedAgyEnv(t)
	writeFakeToken(t, home, "opaque-oauth-token-alpha")
	if name, err := h.Save(context.Background()); err != nil || name != "agy" {
		t.Fatalf("Save = %q, %v", name, err)
	}
	return home, h
}

// onRelay 摆好一个在用的中转 r1（之前用的是账号 agy）。
func onRelay(t *testing.T) (string, *Host) {
	t.Helper()
	home, h := loggedInAsAgy(t)
	ctx := context.Background()
	if err := h.SaveRelay(ctx, accounts.RelayInput{Name: "r1", BaseURL: "https://relay.example.com", Key: "k1", Model: "gemini-2.5-pro", Create: true}); err != nil {
		t.Fatal(err)
	}
	if err := h.Switch(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	return home, h
}

// wantAccountRestored：登录没成以后，在用的又是账号 agy、令牌是原来那份，没有挂着的登录。
func wantAccountRestored(t *testing.T, home string, h *Host) {
	t.Helper()
	st, err := h.List(context.Background())
	if err != nil || st.Current == nil || st.Current.Name != "agy" {
		t.Fatalf("没恢复原来的账号：%+v (%v)", st.Current, err)
	}
	if tok, err := os.ReadFile(oauthTokenPath(home)); err != nil || string(tok) != "opaque-oauth-token-alpha" {
		t.Fatalf("令牌 %q (%v)", tok, err)
	}
	if ds := loadDiskState(home); ds.PendingLogin != "" {
		t.Fatalf("还挂着登录：%+v", ds)
	}
}

// wantRelayRestored：登录没成以后，在用的又是中转 r1，settings.json 里重新指向它。
func wantRelayRestored(t *testing.T, home string) {
	t.Helper()
	if got := CurrentRelay(home); got != "r1" {
		t.Fatalf("没恢复原来的中转：%q", got)
	}
	settings, err := os.ReadFile(agySettingsPath(home))
	if err != nil || !strings.Contains(string(settings), `"modelProvider": "gemini"`) || !strings.Contains(string(settings), `"gemini-2.5-pro"`) {
		t.Fatalf("settings.json：%s (%v)", settings, err)
	}
	if ds := loadDiskState(home); ds.PendingLogin != "" {
		t.Fatalf("还挂着登录：%+v", ds)
	}
}

// waitGone 等记在 pidFile 里的假登录进程退出（僵尸也算退出）。
func waitGone(t *testing.T, pidFile string) {
	t.Helper()
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, state, ok := agystore.ReadProcStat(pid); !ok || state == 'Z' {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("登录进程 %d 还在", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var coded interface{ Code() string }
	if !errors.As(err, &coded) || coded.Code() != code {
		t.Fatalf("出错 %v，want 种类 %s", err, code)
	}
}

// 拿到登录链接以后取消：结束登录进程，切回登录前在用的中转，之后再交授权码说登录已结束。
func TestLoginCancelRestoresPreviousRelay(t *testing.T) {
	home, h := onRelay(t)
	pidFile := fakeLogin(t, home, printURL+`IFS= read -r line`)
	var flow LoginFlow
	if _, err := flow.Start(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	if CurrentRelay(home) != "" || !flow.Active() {
		t.Fatal("登录中应先撤下中转")
	}
	flow.Cancel()
	waitGone(t, pidFile)
	wantRelayRestored(t, home)
	if _, err := flow.Submit(context.Background(), h, "4/0Code"); err == nil {
		t.Fatal("取消以后还收授权码")
	} else {
		wantCode(t, err, CodeNoLogin)
	}
}

// 交了授权码 agy 报错退出：报它的原话，切回登录前在用的账号。
func TestLoginAgyExitsWithErrorRestoresAccount(t *testing.T) {
	home, h := loggedInAsAgy(t)
	fakeLogin(t, home, printURL+`IFS= read -r line; echo "token exchange failed: boom" >&2; exit 1`)
	var flow LoginFlow
	if _, err := flow.Start(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	_, err := flow.Submit(context.Background(), h, "4/0Code")
	if err == nil || err.Error() != "token exchange failed: boom" {
		t.Fatalf("Submit 出错 %v", err)
	}
	wantAccountRestored(t, home, h)
	if flow.Active() {
		t.Fatal("agy 退出了还算登录中")
	}
}

// agy 说授权码不对但还在等：报登录没完成，不切回原来的账号，接着交对的授权码能登上。
func TestLoginComplaintKeepsWaitingForAnotherCode(t *testing.T) {
	home, h := loggedInAsAgy(t)
	shorten(t, &complaintSettle, 50*time.Millisecond)
	fakeLogin(t, home, printURL+`while IFS= read -r line; do
  if [ "$line" = good ]; then printf "tok-%s" "$line" > "$1"; exit 0; fi
  echo "Invalid code, try again" >&2
done`)
	var flow LoginFlow
	started, err := flow.Start(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	_, err = flow.Submit(context.Background(), h, "bad")
	wantCode(t, err, CodeLoginIncomplete)
	if !flow.Active() || loadDiskState(home).PendingLogin != started["name"] {
		t.Fatalf("登录没完成时不该收掉：active=%v state=%+v", flow.Active(), loadDiskState(home))
	}
	if _, err := os.Stat(oauthTokenPath(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("登录没完成时不该放回原来的令牌：%v", err)
	}
	res, err := flow.Submit(context.Background(), h, "good")
	if err != nil || res["name"] != "agy-b" {
		t.Fatalf("第二次交授权码：%+v %v", res, err)
	}
	st, err := h.List(context.Background())
	if err != nil || st.Current == nil || st.Current.Name != "agy-b" {
		t.Fatalf("登上的：%+v (%v)", st.Current, err)
	}
}

// agy 迟迟不给登录链接：结束它、报超时，切回原来的账号。
func TestLoginURLTimeoutRestoresAccount(t *testing.T) {
	home, h := loggedInAsAgy(t)
	shorten(t, &loginURLWait, 100*time.Millisecond)
	pidFile := fakeLogin(t, home, `IFS= read -r line`)
	var flow LoginFlow
	_, err := flow.Start(context.Background(), h)
	var said *locales.Error
	if !errors.As(err, &said) || said.Key != "errLoginURLTimeout" {
		t.Fatalf("Start 出错 %v", err)
	}
	waitGone(t, pidFile)
	wantAccountRestored(t, home, h)
}

// agy 没给链接就退出：报它错误输出的原话，切回原来的账号。
func TestLoginExitsBeforeURLRestoresAccount(t *testing.T) {
	home, h := loggedInAsAgy(t)
	fakeLogin(t, home, `echo "network unreachable" >&2; exit 1`)
	var flow LoginFlow
	if _, err := flow.Start(context.Background(), h); err == nil || err.Error() != "network unreachable" {
		t.Fatalf("Start 出错 %v", err)
	}
	wantAccountRestored(t, home, h)
}
