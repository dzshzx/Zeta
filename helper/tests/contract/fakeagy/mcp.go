package fakeagy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
)

// DefaultMCPCallTimeout 是剧本 mcpCall 步骤执行 tools/call 的默认超时（放宽以支撑长程 run_gui_task 端到端测试）。
const DefaultMCPCallTimeout = 10 * time.Minute

// DefaultMCPServerName 是 mcpCall 开启 emitToolCall 时未指定 ServerName 的默认 MCP 服务器名。
const DefaultMCPServerName = "zeta-phone-use"

const mcpInitTimeout = 15 * time.Second

// MCPConfigPath 返回隔离 HOME 下 Antigravity 用户级 MCP 配置文件路径（<home>/.gemini/config/mcp_config.json）。
func MCPConfigPath(home string) string {
	return filepath.Join(home, ".gemini", "config", "mcp_config.json")
}

type mcpConfigFile struct {
	MCPServers map[string]mcpServerEntry `json:"mcpServers"`
}

type mcpServerEntry struct {
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Type    string            `json:"type,omitempty"`
}

// RunMCPCommand 实现 `agy mcp add|list|remove` 子命令，严格以 0600 权限原子写回
// <home>/.gemini/config/mcp_config.json（覆盖 TestLiveAgyMCPMode 权限收紧断言）。
func RunMCPCommand(home string, args []string, stdout, stderr io.Writer) int {
	if strings.TrimSpace(home) == "" {
		home, _ = os.UserHomeDir()
	}
	if len(args) == 0 {
		_, _ = io.WriteString(stderr, "fakeagy mcp: missing subcommand (add|list|remove)\n")
		return 2
	}
	switch args[0] {
	case "add":
		if err := runMCPAdd(home, args[1:], stdout); err != nil {
			_, _ = fmt.Fprintf(stderr, "fakeagy mcp add: %v\n", err)
			return 1
		}
		return 0
	case "list":
		if err := runMCPList(home, stdout); err != nil {
			_, _ = fmt.Fprintf(stderr, "fakeagy mcp list: %v\n", err)
			return 1
		}
		return 0
	case "remove", "rm":
		if err := runMCPRemove(home, args[1:], stdout); err != nil {
			_, _ = fmt.Fprintf(stderr, "fakeagy mcp remove: %v\n", err)
			return 1
		}
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "fakeagy mcp: unknown subcommand %q\n", args[0])
		return 2
	}
}

func runMCPAdd(home string, args []string, stdout io.Writer) error {
	var (
		name      string
		transport string
		envMap    map[string]string
		cmdParts  []string
		afterDash bool
	)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if afterDash {
			cmdParts = append(cmdParts, a)
			continue
		}
		if a == "--" {
			afterDash = true
			continue
		}
		switch a {
		case "-t", "--transport", "--type":
			if i+1 < len(args) {
				i++
				transport = args[i]
			}
		case "-s", "--scope":
			if i+1 < len(args) {
				i++
			}
		case "-e", "--env":
			if i+1 < len(args) {
				i++
				if k, v, ok := strings.Cut(args[i], "="); ok && k != "" {
					if envMap == nil {
						envMap = map[string]string{}
					}
					envMap[k] = v
				}
			}
		default:
			if strings.HasPrefix(a, "-") {
				continue
			}
			if name == "" {
				name = a
			} else {
				cmdParts = append(cmdParts, a)
			}
		}
	}
	if strings.TrimSpace(name) == "" {
		return errors.New("missing server name")
	}
	if len(cmdParts) == 0 {
		return errors.New("missing server command or url")
	}

	cfg, err := readMCPConfig(home)
	if err != nil {
		return err
	}
	entry := mcpServerEntry{Type: transport, Env: envMap}
	if transport == "http" || transport == "sse" || strings.HasPrefix(cmdParts[0], "http://") || strings.HasPrefix(cmdParts[0], "https://") {
		entry.URL = cmdParts[0]
	} else {
		entry.Command = cmdParts[0]
		if len(cmdParts) > 1 {
			entry.Args = cmdParts[1:]
		}
	}
	cfg.MCPServers[name] = entry
	if err := writeMCPConfig(home, cfg); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Added MCP server %s\n", name)
	return nil
}

func runMCPList(home string, stdout io.Writer) error {
	cfg, err := readMCPConfig(home)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(cfg.MCPServers))
	for name := range cfg.MCPServers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		e := cfg.MCPServers[name]
		target := e.Command
		if len(e.Args) > 0 {
			target += " " + strings.Join(e.Args, " ")
		}
		if target == "" {
			target = e.URL
		}
		_, _ = fmt.Fprintf(stdout, "%s: %s\n", name, target)
	}
	return nil
}

func runMCPRemove(home string, args []string, stdout io.Writer) error {
	var name string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			name = a
			break
		}
	}
	if strings.TrimSpace(name) == "" {
		return errors.New("missing server name")
	}
	cfg, err := readMCPConfig(home)
	if err != nil {
		return err
	}
	delete(cfg.MCPServers, name)
	if err := writeMCPConfig(home, cfg); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Removed MCP server %s\n", name)
	return nil
}

func readMCPConfig(home string) (mcpConfigFile, error) {
	path := MCPConfigPath(home)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return mcpConfigFile{MCPServers: map[string]mcpServerEntry{}}, nil
		}
		return mcpConfigFile{}, err
	}
	var cfg mcpConfigFile
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return mcpConfigFile{}, err
	}
	if cfg.MCPServers == nil {
		cfg.MCPServers = map[string]mcpServerEntry{}
	}
	return cfg, nil
}

func writeMCPConfig(home string, cfg mcpConfigFile) error {
	path := MCPConfigPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicfile.Write(path, data, 0o600)
}

// stdioMCPClient 是纯 Go 的轻量 stdio MCP 客户端，供剧本里的 mcpCall 步骤直接调用本地 MCP 进程。
type mcpReadResp struct {
	raw json.RawMessage
	err error
}

type stdioMCPClient struct {
	stdin      io.WriteCloser
	stdoutR    *os.File
	writeMu    sync.Mutex
	mu         sync.Mutex
	nextID     int
	pending    map[int]chan mcpReadResp
	readErr    error
	readClosed bool
	readerDone chan struct{}
}

func newStdioMCPClient(stdin io.WriteCloser, stdoutR *os.File) *stdioMCPClient {
	c := &stdioMCPClient{
		stdin:      stdin,
		stdoutR:    stdoutR,
		pending:    map[int]chan mcpReadResp{},
		readerDone: make(chan struct{}),
	}
	go c.readLoop()
	return c
}

func (c *stdioMCPClient) readLoop() {
	defer close(c.readerDone)
	br := bufio.NewReaderSize(c.stdoutR, 64*1024)
	for {
		line, err := br.ReadBytes('\n')
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
			var msg struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(trimmed, &msg) == nil && msg.ID > 0 {
				c.mu.Lock()
				ch, ok := c.pending[msg.ID]
				if ok {
					delete(c.pending, msg.ID)
				}
				c.mu.Unlock()
				if ok {
					if msg.Error != nil {
						ch <- mcpReadResp{err: errors.New(msg.Error.Message)}
					} else {
						ch <- mcpReadResp{raw: msg.Result}
					}
				}
			}
		}
		if err != nil {
			c.mu.Lock()
			c.readErr = err
			c.readClosed = true
			for id, ch := range c.pending {
				delete(c.pending, id)
				ch <- mcpReadResp{err: err}
			}
			c.mu.Unlock()
			return
		}
	}
}

func (c *stdioMCPClient) closeAndWaitReader() {
	timer := time.NewTimer(200 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-c.readerDone:
	case <-timer.C:
		_ = c.stdoutR.Close()
		<-c.readerDone
	}
	_ = c.stdoutR.Close()
}

func normalizeMCPArguments(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return json.RawMessage(`{}`)
	}
	return trimmed
}

func mcpResultToToolUpdate(res json.RawMessage) (string, []ACPToolBlock) {
	status := "completed"
	var parsed struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			MimeType string `json:"mimeType"`
			Data     string `json:"data"`
		} `json:"content"`
	}
	var blocks []ACPToolBlock
	if json.Unmarshal(res, &parsed) == nil {
		if parsed.IsError {
			status = "failed"
		}
		for _, item := range parsed.Content {
			switch {
			case item.Type == "image" && item.Data != "":
				blocks = append(blocks, ACPToolBlock{
					Type: "content",
					Content: &ACPInnerBlock{
						Type:     "image",
						MimeType: item.MimeType,
						Data:     item.Data,
					},
				})
			case item.Text != "":
				blocks = append(blocks, ACPToolBlock{
					Type:    "content",
					Content: &ACPInnerBlock{Type: "text", Text: item.Text},
				})
			}
		}
	}
	if len(blocks) == 0 {
		if trimmed := bytes.TrimSpace(res); len(trimmed) > 0 {
			blocks = append(blocks, ACPToolBlock{
				Type:    "content",
				Content: &ACPInnerBlock{Type: "text", Text: string(trimmed)},
			})
		}
	}
	return status, blocks
}

func callStdioMCPTool(ctx context.Context, binPath, toolName string, arguments json.RawMessage, timeout time.Duration) (res json.RawMessage, err error) {
	if strings.TrimSpace(binPath) == "" {
		return nil, errors.New("mcp server binary not configured")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = DefaultMCPCallTimeout
	}
	arguments = normalizeMCPArguments(arguments)

	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	procCtx, cancelProc := context.WithCancel(context.Background())
	cmd := exec.CommandContext(procCtx, binPath)
	cmd.Stdout = stdoutW
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancelProc()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancelProc()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, err
	}
	_ = stdoutW.Close()

	c := newStdioMCPClient(stdin, stdoutR)
	defer func() {
		_ = stdin.Close()
		waitCh := make(chan error, 1)
		go func() { waitCh <- cmd.Wait() }()
		grace := 500 * time.Millisecond
		if ctx.Err() != nil || err != nil {
			grace = 200 * time.Millisecond
		}
		graceTimer := time.NewTimer(grace)
		select {
		case <-waitCh:
			graceTimer.Stop()
		case <-graceTimer.C:
			cancelProc()
			<-waitCh
		}
		cancelProc()
		c.closeAndWaitReader()
	}()

	initTimeout := min(timeout, mcpInitTimeout)
	if _, err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion": "2025-11-25",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "fakeagy", "version": DefaultVersion},
	}, initTimeout); err != nil {
		return nil, err
	}
	_ = c.notify("notifications/initialized", nil)
	return c.call(ctx, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": arguments,
	}, timeout)
}

func (c *stdioMCPClient) notify(method string, params any) error {
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		msg["params"] = params
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.stdin.Write(append(b, '\n'))
	return err
}

func (c *stdioMCPClient) call(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error) {
	ch := make(chan mcpReadResp, 1)
	c.mu.Lock()
	if c.readClosed {
		err := c.readErr
		c.mu.Unlock()
		if err == nil {
			err = io.EOF
		}
		return nil, err
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = ch
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
	b, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	c.writeMu.Lock()
	_, err = c.stdin.Write(append(b, '\n'))
	c.writeMu.Unlock()
	if err != nil {
		return nil, err
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		_ = c.notify("notifications/cancelled", map[string]any{"requestId": id})
		return nil, ctx.Err()
	case <-timer.C:
		_ = c.notify("notifications/cancelled", map[string]any{"requestId": id})
		return nil, errors.New("mcp call timed out")
	case r := <-ch:
		return r.raw, r.err
	}
}
