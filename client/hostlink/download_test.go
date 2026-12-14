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

func (localShTransport) Start(command string) (*sshlink.Process, error) {
	return localShTransport{}.StartPlain(command)
}

func (localShTransport) StartPlain(command string) (*sshlink.Process, error) {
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

func (localShTransport) Run(string, []byte, time.Duration, bool) (sshlink.Result, error) {
	return sshlink.Result{}, nil
}
func (localShTransport) LinkProblem(sshlink.Result) string { return "" }
func (localShTransport) DisplayName() string               { return "local-sh" }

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
