package fakeagy

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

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
	if err := atomicWriteFile(path, data, 0o600); err != nil {
		return err
	}
	// 显式收紧最终权限为 0600，防止原文件为 0644 时权限残留。
	return os.Chmod(path, 0o600)
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".fakeagy-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		if runtime.GOOS == "windows" {
			_ = os.Remove(path)
			if err2 := os.Rename(tmpPath, path); err2 == nil {
				cleanup = false
				return nil
			}
		}
		return err
	}
	cleanup = false
	return nil
}

// stdioMCPClient 是纯 Go 的轻量 stdio MCP 客户端，供剧本里的 mcpCall 步骤直接调用本地 MCP 进程。
type stdioMCPClient struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	mu     sync.Mutex
	nextID int
}

func callStdioMCPTool(ctx context.Context, binPath, toolName string, arguments json.RawMessage) (json.RawMessage, error) {
	if strings.TrimSpace(binPath) == "" {
		return nil, errors.New("mcp server binary not configured")
	}
	if len(arguments) == 0 {
		arguments = json.RawMessage(`{}`)
	}
	cmd := exec.CommandContext(ctx, binPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &stdioMCPClient{
		cmd:    cmd,
		stdin:  stdin,
		stdout: bufio.NewReaderSize(stdout, 64*1024),
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	}()

	if _, err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion": "2025-11-25",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "fakeagy", "version": DefaultVersion},
	}); err != nil {
		return nil, err
	}
	_ = c.notify("notifications/initialized", nil)
	return c.call(ctx, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": arguments,
	})
}

func (c *stdioMCPClient) notify(method string, params any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		msg["params"] = params
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = c.stdin.Write(append(b, '\n'))
	return err
}

func (c *stdioMCPClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
	b, err := json.Marshal(req)
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}
	if _, err := c.stdin.Write(append(b, '\n')); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	c.mu.Unlock()

	type readRes struct {
		raw json.RawMessage
		err error
	}
	resCh := make(chan readRes, 1)
	go func() {
		for {
			line, err := c.stdout.ReadBytes('\n')
			if err != nil {
				resCh <- readRes{err: err}
				return
			}
			var msg struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(line, &msg) != nil || msg.ID != id {
				continue
			}
			if msg.Error != nil {
				resCh <- readRes{err: errors.New(msg.Error.Message)}
				return
			}
			resCh <- readRes{raw: msg.Result}
			return
		}
	}()

	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, errors.New("mcp call timed out")
	case r := <-resCh:
		return r.raw, r.err
	}
}
