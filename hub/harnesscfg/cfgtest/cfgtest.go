// Package cfgtest 是测试用的 coreapi.Caller：在本机的临时 HOME 里起一个真的 zeta-helper serve（从仓根的 helper/
// 源码编，先读取 go.mod/go.sum 并经 client/testinput 读取 helper/ 与 tools/fake-agy/ 源码树让 go test 缓存感知变更），经它的标准输入输出收发 config.* 请求。
// PATH 最前面放假 agy 程序（tools/fake-agy），不碰本机真的 agy。只给测试用。
package cfgtest

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshtest"
	"github.com/dzshzx/Zeta/client/testinput"
)

var (
	buildOnce sync.Once
	buildDir  string
	helperBin string
	binDir    string
	buildErr  error
	inMain    bool
)

// Main 跑完 m 的测试后删掉编出来的 zeta-helper，返回 m.Run 的退出码。用本包的测试包都在 TestMain 里调它
// （os.Exit(cfgtest.Main(m))）：程序是整个测试进程共用的一份，约 20 MB，只有测试进程结束时才知道没人用了。
func Main(m *testing.M) int {
	inMain = true
	code := m.Run()
	if buildDir != "" {
		_ = os.RemoveAll(buildDir)
	}
	return code
}

func helper() (string, error) {
	if !inMain {
		return "", errors.New("用 cfgtest 的测试包要有 TestMain，在里面调 os.Exit(cfgtest.Main(m))：不然编出来的 zeta-helper 没人删")
	}
	buildOnce.Do(func() {
		src, err := helperSource()
		if err != nil {
			buildErr = err
			return
		}
		repoRoot := filepath.Dir(src)
		for _, p := range []string{
			filepath.Join(repoRoot, "go.mod"),
			filepath.Join(repoRoot, "go.sum"),
		} {
			if _, err := os.ReadFile(p); err != nil {
				buildErr = err
				return
			}
		}
		for _, tree := range []string{
			src,
			filepath.Join(repoRoot, "tools", "fake-agy"),
		} {
			if err := testinput.Tree(tree); err != nil {
				buildErr = err
				return
			}
		}
		dir, err := os.MkdirTemp("", "cfgtest-")
		if err != nil {
			buildErr = err
			return
		}
		buildDir = dir
		helperBin, binDir = filepath.Join(dir, "zeta-helper"), filepath.Join(dir, "bin")
		out, err := exec.Command("go", "build", "-C", src, "-o", helperBin, ".").CombinedOutput()
		if err != nil {
			buildErr = fmt.Errorf("编不出 zeta-helper：%v\n%s", err, out)
			return
		}
		agyName := "agy"
		if runtime.GOOS == "windows" {
			agyName += ".exe"
		}
		out, err = exec.Command("go", "build", "-C", repoRoot, "-o", filepath.Join(binDir, agyName), "./tools/fake-agy").CombinedOutput()
		if err != nil {
			buildErr = fmt.Errorf("编不出冒充 agy 的程序：%v\n%s", err, out)
		}
	})
	return helperBin, buildErr
}

func helperSource() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		_, errMod := os.Stat(filepath.Join(dir, "go.mod"))
		stHelper, errHelper := os.Stat(filepath.Join(dir, "helper"))
		if errMod == nil && errHelper == nil && stHelper.IsDir() {
			return filepath.Join(dir, "helper"), nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("往上找不到仓根的 helper/ 目录")
		}
		dir = parent
	}
}

// Serve 是一个跑在临时 HOME 里的 zeta-helper serve。
type Serve struct {
	Home string

	mu      sync.Mutex
	in      io.WriteCloser
	next    int
	waiting map[int]chan reply
	calls   []string
}

type reply struct {
	OK     bool            `json:"ok"`
	Error  string          `json:"error"`
	Result json.RawMessage `json:"result"`
}

// Start 起一个 serve；测试结束时关掉。缺 go、编不出 helper 时测试失败。
func Start(t testing.TB) *Serve {
	t.Helper()
	if testing.Short() {
		t.Skip("harnesscfg serve e2e tests run only in full gate")
	}
	bin, err := helper()
	if err != nil {
		t.Fatal(err)
	}
	s := &Serve{Home: sshtest.ShortHome(t), waiting: map[int]chan reply{}}
	installed := filepath.Join(s.Home, ".cache/zeta-dev/bin/zeta-helper")
	if err := os.MkdirAll(filepath.Dir(installed), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(bin, installed); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(installed, "serve")
	cmd.Env = []string{"ZETA_NAME=zeta-dev", "HOME=" + s.Home, "PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"), "LANG=C.UTF-8"}
	cmd.Dir = s.Home
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s.in = in
	lines := bufio.NewScanner(out)
	lines.Buffer(make([]byte, 64<<10), 64<<20)
	readDone := make(chan struct{})
	t.Cleanup(func() {
		_ = in.Close()
		<-readDone
		_ = cmd.Wait()
	})
	if !lines.Scan() {
		close(readDone)
		t.Fatal("serve 没打招呼")
	}
	go func() {
		defer close(readDone)
		s.read(lines)
	}()
	if _, err := s.Call(t.Context(), "core.client", map[string]any{"protocol": hostlink.Protocol}); err != nil {
		t.Fatal(err)
	}
	s.calls = nil
	return s
}

func (s *Serve) read(lines *bufio.Scanner) {
	for lines.Scan() {
		var m struct {
			Type string `json:"type"`
			ID   int    `json:"id"`
			reply
		}
		if json.Unmarshal(lines.Bytes(), &m) != nil || m.Type != "zeta_reply" {
			continue
		}
		s.mu.Lock()
		ch := s.waiting[m.ID]
		delete(s.waiting, m.ID)
		s.mu.Unlock()
		if ch != nil {
			ch <- m.reply
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, ch := range s.waiting {
		close(ch)
		delete(s.waiting, id)
	}
}

func (s *Serve) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	req := maps.Clone(params)
	if req == nil {
		req = map[string]any{}
	}
	ch := make(chan reply, 1)
	s.mu.Lock()
	s.next++
	id := s.next
	s.waiting[id] = ch
	s.calls = append(s.calls, method)
	s.mu.Unlock()
	maps.Copy(req, map[string]any{"id": id, "method": method})
	line, _ := json.Marshal(req)
	s.mu.Lock()
	_, err := s.in.Write(append(line, '\n'))
	s.mu.Unlock()
	if err != nil {
		return nil, errors.New("serve 已经退出")
	}
	select {
	case r, ok := <-ch:
		if !ok {
			return nil, errors.New("serve 已经退出")
		}
		if !r.OK {
			return nil, errors.New(r.Error)
		}
		return r.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Calls 是到现在发过的方法，按顺序。
func (s *Serve) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

// Write 在临时 HOME 下写一个文件（path 相对 HOME）。
func (s *Serve) Write(t testing.TB, path, content string) {
	t.Helper()
	full := filepath.Join(s.Home, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Read 读临时 HOME 下的一个文件；不在时为空。
func (s *Serve) Read(path string) string {
	b, _ := os.ReadFile(filepath.Join(s.Home, path))
	return string(b)
}
