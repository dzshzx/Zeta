package codexstore

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/dzshzx/Zeta/helper/codexitem"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ThreadEvent 同时识别普通 rollout 和按条目分页的记录，进度文字不代表回答结束。
func ThreadEvent(line []byte) sessionproto.ThreadEvent {
	var rl rolloutLine
	if !fsutil.HasAny(line, `"user_message"`, `"UserMessage"`, `"userMessage"`, `"FunctionCallOutput"`, `"functionCallOutput"`, `"task_complete"`, `"user"`) || json.Unmarshal(line, &rl) != nil {
		return sessionproto.ThreadEvent{}
	}
	at := parseTimestampMillis(rl.Timestamp)
	var text string
	var image bool
	switch rl.Type {
	case "response_item":
		var ri responseItemPayload
		if json.Unmarshal(rl.Payload, &ri) != nil || ri.Type != "message" || ri.Role != "user" {
			return sessionproto.ThreadEvent{}
		}
		text = extractContentText(ri.Content)
		image = codexitem.CountImages(ri.Content) > 0
	case "event_msg":
		var ev struct {
			codexTreeEventPayload
			Images      []json.RawMessage `json:"images"`
			LocalImages []string          `json:"local_images"`
		}
		if json.Unmarshal(rl.Payload, &ev) != nil {
			return sessionproto.ThreadEvent{}
		}
		switch ev.Type {
		case "task_complete":
			if ev.Error.text() == "" && strings.TrimSpace(ev.LastAgentMessage) != "" {
				return sessionproto.ThreadEvent{At: at}
			}
		case "user_message":
			text = ev.Message
			image = len(ev.Images)+len(ev.LocalImages) > 0
		case "item_completed":
			if it, _, ok := parseItemEvent(rl.Payload); ok {
				switch {
				case it.Type == "userMessage" && len(it.Replies) == 0:
					text, image = it.Text, it.HasUserImage
				case it.Type == "functionCallOutput":
					text = it.DeliveredPromptText()
				}
			}
		}
	}
	if isInternalUserContext(text) || len(codexitem.ParseQuestionReply(text)) > 0 {
		return sessionproto.ThreadEvent{}
	}
	return sessionproto.UserEvent(at, text, image)
}

// OpenCompressedThread 以流的方式读取压缩的历史会话，调用者负责关闭。
func OpenCompressedThread(path string) (io.ReadCloser, error) {
	r, err := openRollout(path)
	if err != nil {
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{r.r, r}, nil
}
