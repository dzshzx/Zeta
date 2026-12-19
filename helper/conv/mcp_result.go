package conv

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// stream-json 只给任务摘要。后台 MCP 的结果随下一轮写入记录，通知和轮次结束时都检查。
func (c *Conversation) refreshMCP() {
	if c.harness != sessionproto.HarnessClaude || !c.r.PendingMCP() {
		return
	}
	c.mcpRetries = 5
	c.mcpPoll.stopPoll()
	if c.mcpPoll.reading {
		c.mcpReadAgain = true
		return
	}
	c.readMCP()
}

func (c *Conversation) readMCP() {
	r, session, store := c.r, c.session, c.deps.Store
	var (
		file    string
		notices []string
	)
	c.mcpPoll.startAsync(c.do, c.bg.Add, c.bg.Done, func() {
		file = store.sessionFile(session)
		notices = mcpNotices(file)
	}, func(_ uint64) {
		if c.r == r && c.session == session {
			for _, text := range notices {
				if r.ApplyMCPNoticeFor(text, file) {
					c.changed()
				}
			}
		}
		if c.mcpReadAgain {
			c.mcpReadAgain = false
			c.refreshMCP()
			return
		}
		// 完成通知可能先于会话记录到达。仅在仍有未结任务时退避重读。
		if c.r == r && c.session == session && r.PendingMCP() && c.mcpRetries > 0 {
			delay := (200 * time.Millisecond) << (5 - c.mcpRetries)
			c.mcpRetries--
			c.mcpPoll.syncPoll(c.do, func() (time.Duration, bool) { return delay, true }, func() {
				if c.r == r && c.session == session && r.PendingMCP() {
					c.readMCP()
				}
			})
		}
	})
}

func mcpNotices(file string) []string {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	const window = 4 << 20
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil
	}
	b, err := io.ReadAll(io.NewSectionReader(f, max(0, st.Size()-window), window))
	if err != nil {
		return nil
	}
	var out []string
	for line := range bytes.Lines(b) {
		if !bytes.Contains(line, []byte("task_notification")) {
			continue
		}
		var row struct {
			Type    string `json:"type"`
			Origin  string `json:"turnOrigin"`
			Side    bool   `json:"isSidechain"`
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &row) == nil && row.Type == "user" && !row.Side && row.Origin == "task_notification" {
			out = append(out, row.Message.Content)
		}
	}
	return out
}

var savedMCP = regexp.MustCompile(`\[The complete [0-9]+-character output was saved to ([^\n]+/tool-results/(mcp-task-result-[0-9]+-[a-zA-Z0-9_-]+\.txt)); read or search it for the portion truncated above\.\]$`)

// 只读当前会话的普通文件。通知里的路径来自工具文本，不能据此打开任意主机文件。
func mcpFullResult(sessionFile, path, name string) string {
	if !strings.HasSuffix(sessionFile, ".jsonl") {
		return ""
	}
	dir := strings.TrimSuffix(sessionFile, ".jsonl")
	if path != filepath.Join(dir, "tool-results", name) {
		return ""
	}
	root, err := os.OpenRoot(filepath.Dir(sessionFile))
	if err != nil {
		return ""
	}
	defer root.Close()
	relative := filepath.Base(dir)
	for _, part := range []string{relative, filepath.Join(relative, "tool-results")} {
		if st, err := root.Lstat(part); err != nil || !st.IsDir() {
			return ""
		}
	}
	f, err := root.OpenFile(filepath.Join(relative, "tool-results", name), os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	const limit = 4 << 20
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit || !utf8.Valid(data) {
		return ""
	}
	return string(data)
}
