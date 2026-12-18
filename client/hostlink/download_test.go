package hostlink

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

type localShTransport struct{}

func (localShTransport) StartPlain(_ context.Context, command string) (*sshlink.Process, error) {
	cmd := exec.Command("sh", "-c", command)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return sshlink.NewProcess(
		stdin,
		stdout,
		stderr,
		func() int {
			err := cmd.Wait()
			if err == nil {
				return 0
			}
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				return ee.ExitCode()
			}
			return 1
		},
		func() {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		},
	), nil
}

func (localShTransport) Run(context.Context, string, []byte, time.Duration, bool) (sshlink.Result, error) {
	return sshlink.Result{}, nil
}
func (localShTransport) DisplayName() string { return "local-sh" }

func TestShellDownloadAsset(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	sh := Shell{Transport: localShTransport{}, Name: "zeta-dev"}
	program := &Program{Name: ZetaHelper, Version: "test"}
	bin := filepath.Join(home, program.RelativePath(sh.Name))
	if err := os.MkdirAll(filepath.Dir(bin), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	const doc = "/dir/a b.html"
	const asset = "/dir/a 'b.css"
	var dst bytes.Buffer
	want := "file-asset\n" + doc + "\n" + asset + "\n"
	n, err := sh.DownloadAsset(t.Context(), program, doc, asset, &dst, 1024, nil)
	if err != nil || dst.String() != want || n != int64(len(want)) {
		t.Fatalf("资源命令参数不匹配：%q %v", dst.String(), err)
	}
	if _, err := sh.DownloadAsset(t.Context(), program, doc, asset, &dst, 2, nil); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("资源上限未生效：%v", err)
	}

	dst.Reset()
	const archive = "/dir/my bundle.zip"
	const entry = "src/main.go"
	wantArchive := "archive-entry\n" + archive + "\n" + entry + "\n1024\n"
	n, err = sh.DownloadArchiveEntry(t.Context(), program, archive, entry, &dst, 1024, nil)
	if err != nil || dst.String() != wantArchive || n != int64(len(wantArchive)) {
		t.Fatalf("压缩包条目命令参数不匹配：%q %v", dst.String(), err)
	}
}

func TestAssetDownloadErrors(t *testing.T) {
	s := Shell{Transport: localShTransport{}}
	for _, reason := range []string{"missing", "denied"} {
		err := s.downloadProblem(1, reason+"\n")
		if code, ok := ReplyCode(err); !ok || code != reason {
			t.Fatalf("资源错误 %q 丢了错误码 %v", reason, err)
		}
	}
	if _, ok := ReplyCode(s.downloadProblem(1, "读取中断")); ok {
		t.Fatal("传输错误不能归为文件错误")
	}
	if err := s.downloadProblem(1, "too_large\n"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("too_large 未映射为 ErrTooLarge：%v", err)
	}
}

func TestShellDownload(t *testing.T) {
	dir := t.TempDir()
	payload := bytes.Repeat([]byte("hello-zeta-pdf-html-svg-"), 4096)
	file := filepath.Join(dir, "report 1.pdf")
	if err := os.WriteFile(file, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	sh := Shell{Transport: localShTransport{}}

	var dst bytes.Buffer
	var lastProgress int64
	n, err := sh.Download(context.Background(), file, &dst, 0, func(got int64) { lastProgress = got })
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if n != int64(len(payload)) || lastProgress != n || !bytes.Equal(dst.Bytes(), payload) {
		t.Fatalf("Download mismatch: n=%d lastProgress=%d len=%d", n, lastProgress, dst.Len())
	}

	dst.Reset()
	if _, err := sh.Download(context.Background(), file, &dst, 1024, nil); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}

	dst.Reset()
	if _, err := sh.Download(context.Background(), filepath.Join(dir, "nope.pdf"), &dst, 0, nil); err == nil {
		t.Fatal("expected error for missing file")
	}

	if _, err := sh.Download(context.Background(), "../etc/passwd", &dst, 0, nil); err == nil {
		t.Fatal("expected error for relative path")
	}
}
