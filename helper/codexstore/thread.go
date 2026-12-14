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
	if !fsutil.HasAny(line, `"user_message"`, `"UserMessage"`, `"userMessage"`, `"task_complete"`, `"user"`) || json.Unmarshal(line, &rl) != nil {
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
			it, _, ok := parseItemEvent(rl.Payload)
			if ok && it.Type == "userMessage" && len(it.Replies) == 0 {
				text, image = it.Text, it.HasUserImage
			}
		}
	}
	if isInternalUserContext(text) || len(codexitem.ParseQuestionReply(text)) > 0 {
		return sessionproto.ThreadEvent{}
	}
	return sessionproto.UserEvent(at, text, image)
}

// CompressedThread 用解压流读取历史文件。归档或解压本身不会产生新事件。
func CompressedThread(path string) (int64, sessionproto.ThreadEvent, error) {
	r, err := openRollout(path)
	if err != nil {
		return 0, sessionproto.ThreadEvent{}, err
	}
	defer r.Close()
	var created int64
	var last sessionproto.ThreadEvent
	for {
		raw, err := r.nextLine()
		if err == io.EOF {
			return created, last, nil
		}
		if err != nil {
			return 0, last, err
		}
		if created == 0 {
			var rl rolloutLine
			if json.Unmarshal(raw, &rl) == nil {
				created = parseTimestampMillis(rl.Timestamp)
			}
		}
		if ev := ThreadEvent(raw); ev.At > 0 {
			last = ev
		}
	}
}
