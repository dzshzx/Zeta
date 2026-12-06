package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/redact"
)

func diagFilesCall(e *env) (sysops.DiagFilesReply, error) {
	v, err := (sessions.OneShotHandler{Env: e}).Request(nil, core.Request{Method: "diag.files", Raw: json.RawMessage(`{}`)})
	if err != nil {
		return sysops.DiagFilesReply{}, err
	}
	return v.(sysops.DiagFilesReply), nil
}

func diagTailCall(e *env, p sessions.OneShotParams) (sysops.DiagTailReply, error) {
	raw, _ := json.Marshal(p)
	v, err := (sessions.OneShotHandler{Env: e}).Request(nil, core.Request{Method: "diag.tail", Raw: raw})
	if err != nil {
		return sysops.DiagTailReply{}, err
	}
	return v.(sysops.DiagTailReply), nil
}

// diagHome 在临时家目录里摆好三类日志：两个托管目录的 err.log（一个带标题），stderr/ 下 25 份结束的（只该列 20 份，外加一个
// 不是 .log 的），~/.claude/debug 下 2 个调试日志和一个 latest 符号链接。
func diagHome(t *testing.T) *env {
	t.Helper()
	e := newEnvAt(t.TempDir(), "zeta-dev")
	base := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	write := func(path, text string, at time.Time) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write(e.Hosts+"/a1/err.log", "older running", base)
	write(e.Hosts+"/a1/meta.json", `{"pid":1,"harness":"claude","title":"修\t好\n登录"}`, base)
	write(e.Hosts+"/b2/err.log", "newer running", base.Add(time.Minute))
	for i := range 25 {
		write(e.DiagCache()+"/stderr/"+strings.Repeat("x", i+1)+".log", "finished", base.Add(time.Duration(i)*time.Second))
	}
	write(e.DiagCache()+"/stderr/notes.txt", "not a log", base)
	write(e.Claude+"/debug/one.txt", "debug one", base)
	write(e.Claude+"/debug/two.txt", "debug two", base.Add(time.Hour))
	if err := os.Symlink(e.Claude+"/debug/two.txt", e.Claude+"/debug/latest"); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestDiagFilesListsThreeKindsNewestFirst(t *testing.T) {
	e := diagHome(t)
	v, err := diagFilesCall(e)
	if err != nil {
		t.Fatal(err)
	}
	files := v.Files
	count := map[string]int{}
	for _, f := range files {
		count[f.Kind]++
	}
	if count[sysops.DiagRunning] != 2 || count[sysops.DiagFinished] != sysops.DiagFinishedLimit || count[sysops.DiagDebug] != 2 {
		t.Fatalf("各类的份数不对：%v", count)
	}
	if files[0].Path != e.Hosts+"/b2/err.log" || files[1].Title != "修 好 登录" || files[0].Title != "" {
		t.Errorf("在跑的：%+v %+v", files[0], files[1])
	}
	// 结束的留最新的 20 份：最旧的 5 份（名字最短的）不列
	fin := files[2]
	if fin.Kind != sysops.DiagFinished || fin.Path != e.DiagCache()+"/stderr/"+strings.Repeat("x", 25)+".log" || fin.Size != int64(len("finished")) {
		t.Errorf("结束的第一份：%+v", fin)
	}
	last := files[len(files)-1]
	if last.Kind != sysops.DiagDebug || last.Path != e.Claude+"/debug/one.txt" {
		t.Errorf("最后一份应是旧的调试日志（latest 链接不列）：%+v", last)
	}
	if files[len(files)-2].Modified-last.Modified != time.Hour.Milliseconds() {
		t.Errorf("修改时间是毫秒：%+v", files[len(files)-2:])
	}
}

func TestDiagFilesOnAnEmptyHome(t *testing.T) {
	v, err := diagFilesCall(newEnvAt(t.TempDir(), "zeta"))
	if err != nil || len(v.Files) != 0 {
		t.Fatalf("空家目录：%v %v", v, err)
	}
}

func TestDiagReadableOnlyThoseThreePlaces(t *testing.T) {
	e := newEnvAt("/home/u", "zeta")
	for _, p := range []string{
		"/home/u/.claude/debug/x.txt",
		"/home/u/.cache/zeta/stderr/x.log",
		"/home/u/.cache/zeta/hosts/abc/err.log",
	} {
		if !sysops.DiagReadable(e.Hosts, e.DiagCache(), e.DebugLogSources(), p) {
			t.Errorf("%s 应能读", p)
		}
	}
	for _, p := range []string{
		"",
		"relative/x.log",
		"/home/u/.claude/debug/",
		"/home/u/.claude/debug/sub/x.txt",
		"/home/u/.claude/debug/../settings.json",
		"/home/u/.claude/debug/./x.txt",
		"/home/u/.claude//debug/x.txt",
		"/home/u/.cache/zeta-dev/stderr/x.log", // 别的包的
		"/home/u/.cache/zeta/hosts/abc/out.jsonl",
		"/home/u/.cache/zeta/hosts/err.log",
		"/home/u/.cache/zeta/hosts/a/b/err.log",
		"/home/u/.claude/.credentials.json",
		"/etc/passwd",
	} {
		if sysops.DiagReadable(e.Hosts, e.DiagCache(), e.DebugLogSources(), p) {
			t.Errorf("%s 不该能读", p)
		}
	}
}

func TestDiagTailCutsAtTheEndAndRedacts(t *testing.T) {
	e := newEnvAt(t.TempDir(), "zeta")
	path := e.DiagCache() + "/stderr/big.log"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	tail := "Authorization: Bearer fake-token-1\nend"
	head := strings.Repeat("a", 10) + "\xff"
	body := head + strings.Repeat("汉", sysops.DiagTailBytes/3) + tail
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := diagTailCall(e, sessions.OneShotParams{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Truncated || r.Size != int64(len(body)) || len(r.Text) > sysops.DiagTailBytes || !strings.HasSuffix(r.Text, tail) {
		t.Fatalf("截断不对：truncated=%v size=%d len=%d", r.Truncated, r.Size, len(r.Text))
	}
	if strings.ContainsRune(r.Text, utf8.RuneError) || !strings.HasPrefix(r.Text, "汉") {
		t.Errorf("开头应丢掉切开的半个字和前面的内容：%q", r.Text[:12])
	}
	r, _ = diagTailCall(e, sessions.OneShotParams{Path: path, Redact: true})
	if txt := r.Text; strings.Contains(txt, "fake-token-1") || !strings.Contains(txt, redact.Mask) {
		t.Errorf("要求打码时没打：%q", txt[len(txt)-60:])
	}
}

func TestDiagTailSmallFileAndBadBytes(t *testing.T) {
	e := newEnvAt(t.TempDir(), "zeta")
	path := e.Claude + "/debug/x.txt"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("ok\xffok"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := diagTailCall(e, sessions.OneShotParams{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if r.Truncated || r.Text != "ok\uFFFDok" || r.Size != 5 {
		t.Errorf("小文件：%+v", r)
	}
}

func TestDiagTailRefusesOtherPathsAndLinks(t *testing.T) {
	e := newEnvAt(t.TempDir(), "zeta")
	if _, err := diagTailCall(e, sessions.OneShotParams{Path: e.Claude + "/settings.json"}); !errors.Is(err, sessions.ErrBadRequest) {
		t.Errorf("别处的文件应拒绝：%v", err)
	}
	secret := e.Home + "/secret"
	link := e.Claude + "/debug/latest"
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	if _, err := diagTailCall(e, sessions.OneShotParams{Path: link}); err == nil {
		t.Error("符号链接不该跟过去读")
	}
	if _, err := diagTailCall(e, sessions.OneShotParams{Path: e.Claude + "/debug/none.txt"}); err == nil {
		t.Error("没有的文件应出错")
	}
}

// 调试日志带着它属于哪种工具：诊断包按它分组，客户端不按路径猜。
func TestDiagDebugLogsCarryTheirHarness(t *testing.T) {
	e := diagHome(t)
	if err := os.MkdirAll(e.Agy+"/log", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.Agy+"/log/run.log", []byte("agy"), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := diagFilesCall(e)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range v.Files {
		if f.Kind == sysops.DiagDebug {
			got[f.Path] = f.Harness
		} else if f.Harness != "" {
			t.Errorf("不是调试日志却带了工具：%+v", f)
		}
	}
	if got[e.Claude+"/debug/one.txt"] != "claude" || got[e.Agy+"/log/run.log"] != "agy" {
		t.Fatalf("调试日志的工具：%v", got)
	}
}
