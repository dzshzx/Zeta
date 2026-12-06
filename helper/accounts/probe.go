package accounts

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

// 单起一个 Claude Code，只问它一次 get_usage 就收掉（quota.usage 没带应答时，见 docs/core.md「账号与额度」）：这台上没有
// 开着的对话进程可借时，额度靠它问。不发消息、不存会话、不起 MCP 服务器；额度是 Claude Code 用它自己的登录去取的，令牌不经过这里。
//
// 实测（Claude Code 2.1.332、2.1.333）：-p 的 stream-json 模式下先发 initialize 再发 get_usage，约 1 秒答出；这个进程也登记在
// ~/.claude/sessions 里（idle），所以带着 ZETA_HOST=<包>/quota，查在跑的进程时认得出是本包的、闲着的，不当成别处开着的
// Claude Code 挡住换号。拿到应答后关掉标准输入，它自己退出（约 0.7 秒）并清掉登记；不退才发信号。

const (
	// usageProbeTimeout：从起进程到答出额度最多等这么久。
	usageProbeTimeout = 20 * time.Second
	// usageProbeExit：关掉标准输入后最多等它这么久自己退出。
	usageProbeExit  = 3 * time.Second
	usageProbeInput = `{"type":"control_request","request_id":"init","request":{"subtype":"initialize"}}` + "\n" +
		`{"type":"control_request","request_id":"usage","request":{"subtype":"get_usage","skip_behaviors":true}}` + "\n"
)

var usageProbeArgs = []string{
	"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
	"--no-session-persistence", "--strict-mcp-config",
}

// QueryUsage 单起一个 Claude Code 问一次订阅额度，返回 get_usage 应答的 response 原文（交给 QuotaStore.Usage 读）。pkg 是
// 调用方的包名（zeta、zeta-dev…）。整个过程拿着 changing，不和换号、登录交叠：登录状态改到一半时起的进程答的是「没有订阅
// 登录」，换号也要等所有 Claude Code 进程退出。
func QueryUsage(ctx context.Context, home, pkg string) (json.RawMessage, error) {
	changing.Lock()
	defer changing.Unlock()
	ctx, cancel := context.WithTimeout(ctx, usageProbeTimeout)
	defer cancel()

	if home == "" {
		home = "/"
	}
	args := append([]string{"-lc", harnessdef.ShellPath + `exec ` + harnessdef.ClaudeBin + ` "$@"`, "zeta-claude"}, usageProbeArgs...)
	cmd := exec.Command("bash", args...)
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "HOME="+home, "ZETA_HOST="+pkg+"/quota")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	// 标准输入一直开着到拿到应答：关早了 -p 模式的 Claude Code 可能不等取额度的那次联网就退出
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, errNoUsageAnswer(err.Error())
	}
	if _, err := io.WriteString(stdin, usageProbeInput); err != nil {
		_ = stdin.Close()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		return nil, errNoUsageAnswer(err.Error())
	}
	type result struct {
		response json.RawMessage
		err      error
	}
	done := make(chan result, 1)
	go func() {
		response, err := readUsageAnswer(stdout)
		done <- result{response, err}
	}()
	var r result
	read := false // 读输出的那一头已经停了
	select {
	case r = <-done:
		read = true
	case <-ctx.Done():
		r.err = ctx.Err()
	}
	_ = stdin.Close()
	var gone chan struct{}
	if read {
		// 输出读到头就是它退出了
		gone = make(chan struct{})
		go func() {
			_, _ = io.Copy(io.Discard, stdout)
			close(gone)
		}()
		select {
		case <-gone:
			gone = nil
		case <-time.After(usageProbeExit):
		}
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if !read {
		<-done
	}
	if gone != nil {
		<-gone
	}
	_ = cmd.Wait()
	if errors.Is(r.err, io.EOF) {
		return nil, errNoUsageAnswer(lastLine(stderr.String()))
	}
	return r.response, r.err
}

// readUsageAnswer 读 Claude Code 的输出到 get_usage 的应答为止；没等到就结束时是 io.EOF，答的是出错时带着它的原话。
func readUsageAnswer(out io.Reader) (json.RawMessage, error) {
	br := bufio.NewReader(out)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 && bytes.Contains(line, []byte(`"control_response"`)) {
			var msg struct {
				Type     string `json:"type"`
				Response struct {
					Subtype   string          `json:"subtype"`
					RequestID string          `json:"request_id"`
					Error     string          `json:"error"`
					Response  json.RawMessage `json:"response"`
				} `json:"response"`
			}
			if json.Unmarshal(line, &msg) == nil && msg.Type == "control_response" && msg.Response.RequestID == "usage" {
				if msg.Response.Subtype != "success" {
					return nil, errNoUsageAnswer(msg.Response.Error)
				}
				return msg.Response.Response, nil
			}
		}
		if err != nil {
			return nil, io.EOF
		}
	}
}

func errNoUsageAnswer(detail string) error { return locales.Err("errNoQuotaAnswer", "detail", detail) }

// lastLine 是 text 最后一行不空的，去掉首尾空白。
func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
