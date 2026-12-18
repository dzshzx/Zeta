package mobile

import (
	"context"
	"sync"

	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/speech"
)

type (
	// SpeechOpenReply 是 speech.open 的应答，后面几个方法带着这个 ID。
	SpeechOpenReply struct {
		ID uint64 `json:"id"`
	}
	// SpeechFinishReply 是 speech.finish 的应答：最后的文字和这一场送了多少秒声音。
	SpeechFinishReply struct {
		Text    string  `json:"text"`
		Seconds float64 `json:"seconds"`
	}
)

// speechDesk 管着正在进行的那场语音识别，同时至多一场：新开的会关掉旧的。
type speechDesk struct {
	mu      sync.Mutex
	last    uint64
	session *speech.Session
}

func (d *speechDesk) open(cfg speech.Config) (uint64, error) {
	s, err := speech.Start(cfg)
	if err != nil {
		return 0, err
	}
	d.mu.Lock()
	old := d.session
	d.session = s
	d.last++
	id := d.last
	d.mu.Unlock()
	if old != nil {
		old.Close()
	}
	return id, nil
}

func (d *speechDesk) find(id uint64) (*speech.Session, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.session == nil || id != d.last {
		return nil, locales.Err(locales.SpeechClosed)
	}
	return d.session, nil
}

func (d *speechDesk) drop(id uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.session != nil && id == d.last {
		d.session.Close()
		d.session = nil
	}
}

func (d *speechDesk) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.session != nil {
		d.session.Close()
		d.session = nil
	}
}

type speechRef struct {
	ID uint64 `json:"id"`
}

type speechPushParams struct {
	ID uint64 `json:"id"`
	// PCM 是 16 kHz 单声道 16 位小端的声音，JSON 里是 base64。
	PCM []byte `json:"pcm"`
}

func init() {
	blocking("speech.check", func(_ *Core, p speech.Config) (any, error) {
		return ok, speech.Check(p)
	})
	blocking("speech.open", func(c *Core, p speech.Config) (any, error) {
		id, err := c.speech.open(p)
		return SpeechOpenReply{ID: id}, err
	})
	blocking("speech.push", func(c *Core, p speechPushParams) (any, error) {
		s, err := c.speech.find(p.ID)
		if err != nil {
			return nil, err
		}
		return s.Push(p.PCM)
	})
	blocking("speech.finish", func(c *Core, p speechRef) (any, error) {
		s, err := c.speech.find(p.ID)
		if err != nil {
			return nil, err
		}
		defer c.speech.drop(p.ID)
		text, err := s.Finish(context.Background())
		return SpeechFinishReply{Text: text, Seconds: s.Seconds()}, err
	})
	blocking("speech.cancel", func(c *Core, p speechRef) (any, error) {
		c.speech.drop(p.ID)
		return ok, nil
	})
}
