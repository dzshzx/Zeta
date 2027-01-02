package hostlink

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/client/sshlink"
)

// DownloadCommand 构造在主机上流式输出普通文件 path 的 shell 命令。
// 支持绝对路径以及 ~/ 开头路径；先校验是可读普通文件，再 exec cat 输出原始字节流。
func DownloadCommand(path string) string {
	expr := shellFileExpr(path)
	return "p=" + expr + `; if [ ! -f "$p" ]; then printf 'not_file\n' >&2; exit 2; fi; if [ ! -r "$p" ]; then printf 'denied\n' >&2; exit 3; fi; exec cat -- "$p"`
}

func shellFileExpr(path string) string {
	if path == "~" {
		return `"$HOME"`
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return `"$HOME/"` + sshlink.Quote(rest)
	}
	return sshlink.Quote(path)
}

// Download 把主机上的普通文件 path 流式读入 dst，返回实际写入的字节数。
// limit > 0 且内容超过 limit 时中止传输并返回 ErrTooLarge；ctx 取消时立即关闭通道并返回 ctx.Err()。
func (s Shell) Download(ctx context.Context, path string, dst io.Writer, limit int64, progress func(int64)) (int64, error) {
	if path == "" || (!strings.HasPrefix(path, "/") && path != "~" && !strings.HasPrefix(path, "~/")) {
		return 0, errors.New("文件路径不合法")
	}
	return s.downloadCommand(ctx, DownloadCommand(path), dst, limit, progress)
}

// DownloadAsset 通过主机上的 helper 读取 HTML 资源，目录约束与打开文件在同一进程内完成。
func (s Shell) DownloadAsset(ctx context.Context, helper *Program, document, path string, dst io.Writer, limit int64, progress func(int64)) (int64, error) {
	if helper == nil || document == "" || limit <= 0 {
		return 0, errors.New("缺少资源读取参数")
	}
	return s.downloadCommand(ctx, helper.Command(s.Name, "file-asset", document, path), dst, limit, progress)
}

// DownloadArchiveEntry 通过主机上的 helper 流式解压压缩包内的单个常规文件条目，并由双端共同限制解压字节上限。
func (s Shell) DownloadArchiveEntry(ctx context.Context, helper *Program, archive, entry string, dst io.Writer, limit int64, progress func(int64)) (int64, error) {
	if helper == nil || archive == "" || entry == "" {
		return 0, errors.New("缺少压缩包条目读取参数")
	}
	args := []string{archive, entry}
	if limit > 0 {
		args = append(args, strconv.FormatInt(limit, 10))
	}
	return s.downloadCommand(ctx, helper.Command(s.Name, "archive-entry", args...), dst, limit, progress)
}

func (s Shell) downloadCommand(ctx context.Context, cmd string, dst io.Writer, limit int64, progress func(int64)) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	p, err := s.StartPlain(ctx, cmd)
	if err != nil {
		return 0, err
	}
	_ = p.Stdin.Close()
	stop := context.AfterFunc(ctx, func() { p.Close() })

	var stderr bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(&stderr, p.Stderr)
	}()

	written, over, werr := copyDownload(dst, p.Stdout, limit, progress)
	if over || werr != nil {
		p.Close()
	}
	code := p.Wait()
	wg.Wait()
	stop()

	switch {
	case ctx.Err() != nil:
		return written, ctx.Err()
	case over:
		return written, ErrTooLarge
	case werr != nil:
		return written, werr
	case code != 0:
		return written, s.downloadProblem(code, stderr.String())
	default:
		return written, nil
	}
}

func copyDownload(dst io.Writer, src io.Reader, limit int64, progress func(int64)) (written int64, over bool, err error) {
	buf := make([]byte, 32*1024)
	for {
		n, rerr := src.Read(buf)
		if n > 0 {
			if limit > 0 && written+int64(n) > limit {
				return written, true, nil
			}
			nw, werr := dst.Write(buf[:n])
			written += int64(nw)
			if progress != nil {
				progress(written)
			}
			if werr != nil {
				return written, false, werr
			}
			if nw != n {
				return written, false, io.ErrShortWrite
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				return written, false, nil
			}
			return written, false, rerr
		}
	}
}

func (s Shell) downloadProblem(code int, stderr string) error {
	if problem := s.LinkProblem(sshlink.Result{Code: code, Stderr: stderr}); problem != "" {
		return errors.New(problem)
	}
	switch reason := strings.TrimSpace(stderr); reason {
	case "missing":
		return &ReplyError{code: reason, Message: "文件不存在"}
	case "not_file":
		return errors.New("文件不存在或不是普通文件")
	case "denied":
		return &ReplyError{code: reason, Message: "没有读取该文件的权限"}
	case "too_large":
		return ErrTooLarge
	}
	if why := lastLine(stderr); why != "" {
		return errors.New("读取文件失败：" + why)
	}
	return errors.New("读取文件失败")
}
