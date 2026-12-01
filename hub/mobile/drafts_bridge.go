package mobile

import (
	"context"
	"encoding/base64"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/settings"
)

// DraftsReply 是草稿簿快照：已按上限裁过的草稿清单与各会话的侧栏预览。
type DraftsReply struct {
	Drafts   []drafts.Draft    `json:"drafts"`
	Previews map[string]string `json:"previews"`
}

// DraftImageReply 是草稿图片的 base64 内容。
type DraftImageReply struct {
	Data string `json:"data"`
}

// ComposerUploadReply 是单文件上传结果：超限时 TooLarge 为真、Path 为空。
type ComposerUploadReply struct {
	Path     string `json:"path"`
	TooLarge bool   `json:"too_large,omitempty"`
}

// ComposerCheckPathsReply 是批量路径校验结果，顺序同请求。
type ComposerCheckPathsReply struct {
	Kinds []string `json:"kinds"`
}

type (
	draftImageParam struct {
		ID    string `json:"id"`
		Type  string `json:"type"`
		Bytes int64  `json:"bytes"`
		Data  string `json:"data,omitempty"`
	}
	draftSaveParams struct {
		Key       string            `json:"key"`
		Text      string            `json:"text"`
		Selection [2]int            `json:"selection"`
		Images    []draftImageParam `json:"images"`
		Files     []drafts.File     `json:"files"`
		At        int64             `json:"at"`
	}
	draftRekeyParams struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	draftForgetParams struct {
		Keys []string `json:"keys"`
	}
	draftImageReadParams struct {
		ID string `json:"id"`
	}
	promptsReplaceParams struct {
		List []settings.SavedPrompt `json:"list"`
	}
	composerUploadParams struct {
		Backend string `json:"backend"`
		Local   string `json:"local,omitempty"`
		Name    string `json:"name,omitempty"`
		Data    string `json:"data,omitempty"`
		Limit   int64  `json:"limit,omitempty"`
	}
	composerRemoveUploadParams struct {
		Backend string `json:"backend"`
		Path    string `json:"path"`
	}
	composerCheckPathsParams struct {
		Backend string   `json:"backend"`
		Paths   []string `json:"paths"`
	}
)

func init() {
	reading("drafts.list", func(c *Core, _ none) (any, error) {
		return c.comp().draftsReply(), nil
	})
	blocking("drafts.save", func(c *Core, p draftSaveParams) (any, error) {
		return c.saveDraftBlocking(p)
	})
	blocking("drafts.rekey", func(c *Core, p draftRekeyParams) (any, error) {
		return c.rekeyDraftBlocking(p)
	})
	blocking("drafts.forget", func(c *Core, p draftForgetParams) (any, error) {
		return c.forgetDraftsBlocking(p.Keys)
	})
	blocking("drafts.image", func(c *Core, p draftImageReadParams) (any, error) {
		var store *settings.Drafts
		c.Do(func() { store = c.comp().drafts().store })
		data, err := store.Image(p.ID)
		if err != nil {
			return nil, err
		}
		return DraftImageReply{Data: base64.StdEncoding.EncodeToString(data)}, nil
	})
	onLoop("prompts.replace", func(c *Core, p promptsReplaceParams) (any, error) {
		return c.setPrompts(p.List)
	})
	blocking("composer.upload", func(c *Core, p composerUploadParams) (any, error) {
		return c.uploadComposerFile(p)
	})
	blocking("composer.remove_upload", func(c *Core, p composerRemoveUploadParams) (any, error) {
		var remove func(string)
		c.Do(func() { remove = c.hub.UploadRemover(p.Backend) })
		remove(p.Path)
		return ok, nil
	})
	blocking("composer.check_paths", func(c *Core, p composerCheckPathsParams) (any, error) {
		return c.checkComposerPaths(p)
	})
}

func (m *composer) draftsReply() DraftsReply {
	b := m.drafts()
	kept := drafts.Fit(slices.Collect(maps.Values(b.records)))
	if kept == nil {
		kept = []drafts.Draft{}
	}
	previews := make(map[string]string, len(kept))
	for _, r := range kept {
		if r.Key != drafts.NewKey {
			if line := drafts.Preview(r); line != "" {
				previews[r.Key] = line
			}
		}
	}
	return DraftsReply{Drafts: kept, Previews: previews}
}

func (m *composer) forgetDraftKeys(keys []string) (wait func()) {
	if len(keys) == 0 {
		return nil
	}
	b := m.drafts()
	changed := false
	for _, key := range keys {
		if key == "" {
			continue
		}
		_, stored := b.records[key]
		changed = changed || stored
		b.forget(key)
	}
	if !changed {
		return nil
	}
	return m.save()
}

func (c *Core) saveDraftBlocking(p draftSaveParams) (DraftsReply, error) {
	if p.Key == "" {
		return DraftsReply{}, errors.New("draft key is empty")
	}
	record, extra, err := buildDraftSavePayload(p)
	if err != nil {
		return DraftsReply{}, err
	}
	return c.draftOp(func(m *composer) func() {
		b := m.drafts()
		current := p.Key == b.key
		if record.Empty() {
			b.forget(p.Key)
		} else {
			b.records[p.Key] = record
		}
		if current {
			// 界面交来的就是正跟着的对话的草稿现在的样子（清空了也是）：中枢手里的字跟上，记的地方和样子都当作没变，
			// 之后算状态时 track 不照中枢手里的旧字再写一条
			b.key = p.Key
			m.text = record.Text
			b.sig = m.signature()
		}
		return m.saveWithExtra(extra)
	}), nil
}

// draftOp 在核心 goroutine 上对输入栏的草稿簿做 change，等它定下的存盘（返回的 wait，可以是 nil）写完，答改完以后的草稿。
func (c *Core) draftOp(change func(m *composer) (wait func())) DraftsReply {
	var (
		wait  func()
		reply DraftsReply
	)
	c.Do(func() {
		m := c.comp()
		wait = change(m)
		reply = m.draftsReply()
	})
	if wait != nil {
		wait()
	}
	return reply
}

func buildDraftSavePayload(p draftSaveParams) (drafts.Draft, map[string][]byte, error) {
	imgs := make([]drafts.Image, 0, len(p.Images))
	extra := map[string][]byte{}
	for _, im := range p.Images {
		if im.ID == "" {
			continue
		}
		mediaType := im.Type
		if mediaType == "" {
			mediaType = "image/jpeg"
		}
		size := im.Bytes
		if im.Data != "" {
			raw, err := base64.StdEncoding.DecodeString(im.Data)
			if err != nil {
				return drafts.Draft{}, nil, err
			}
			extra[im.ID] = raw
			if size <= 0 {
				size = int64(len(raw))
			}
		}
		imgs = append(imgs, drafts.Image{ID: im.ID, Type: mediaType, Bytes: size})
	}
	at := p.At
	if at <= 0 {
		at = time.Now().UnixMilli()
	}
	files := p.Files
	if files == nil {
		files = []drafts.File{}
	}
	record := drafts.Draft{
		Key:       p.Key,
		Text:      p.Text,
		Selection: p.Selection,
		Images:    imgs,
		Files:     files,
		At:        at,
	}
	return record, extra, nil
}

func (c *Core) rekeyDraftBlocking(p draftRekeyParams) (DraftsReply, error) {
	return c.draftOp(func(m *composer) (wait func()) {
		b := m.drafts()
		if p.From == "" || p.To == "" || p.From == p.To {
			return nil
		}
		if rec, ok := b.records[p.From]; ok {
			delete(b.records, p.From)
			rec.Key = p.To
			b.records[p.To] = rec
			wait = m.save()
		}
		if snap, ok := b.live[p.From]; ok {
			b.live[p.To] = snap
			b.liveOn[p.To] = b.liveOn[p.From]
			delete(b.live, p.From)
			delete(b.liveOn, p.From)
		}
		if b.key == p.From {
			b.key = p.To
		}
		return wait
	}), nil
}

func (c *Core) forgetDraftsBlocking(keys []string) (DraftsReply, error) {
	return c.draftOp(func(m *composer) func() { return m.forgetDraftKeys(keys) }), nil
}

func (c *Core) uploadComposerFile(p composerUploadParams) (ComposerUploadReply, error) {
	u := host.Upload{Local: p.Local, Name: p.Name, Limit: p.Limit}
	if u.Limit <= 0 {
		u.Limit = attach.MaxBytes
	}
	if p.Data != "" {
		raw, err := base64.StdEncoding.DecodeString(p.Data)
		if err != nil {
			return ComposerUploadReply{}, err
		}
		u.Data = raw
		u.Local = ""
	}
	var upload func(context.Context, host.Upload, func(int64)) (string, error)
	c.Do(func() { upload = c.hub.Uploader(p.Backend) })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	path, err := upload(ctx, u, nil)
	if errors.Is(err, hostlink.ErrTooLarge) {
		return ComposerUploadReply{TooLarge: true}, nil
	}
	if err != nil {
		return ComposerUploadReply{}, err
	}
	return ComposerUploadReply{Path: path}, nil
}

func (c *Core) checkComposerPaths(p composerCheckPathsParams) (ComposerCheckPathsReply, error) {
	if len(p.Paths) == 0 {
		return ComposerCheckPathsReply{Kinds: []string{}}, nil
	}
	var check func(string) (hostlink.PathKind, error)
	c.Do(func() { check = c.hub.PathChecker(p.Backend) })
	kinds := make([]string, len(p.Paths))
	resolve := func(path string) string {
		kind, err := check(path)
		if err != nil {
			return "unknown"
		}
		return pathKindString(kind)
	}
	if len(p.Paths) == 1 {
		kinds[0] = resolve(p.Paths[0])
		return ComposerCheckPathsReply{Kinds: kinds}, nil
	}
	const maxCheckPathsConcurrency = 4
	sem := make(chan struct{}, min(maxCheckPathsConcurrency, len(p.Paths)))
	var wg sync.WaitGroup
	for i, path := range p.Paths {
		kinds[i] = "unknown"
		sem <- struct{}{}
		wg.Add(1)
		sshlink.Go("mobile.checkPaths", func() {
			defer func() {
				<-sem
				wg.Done()
			}()
			kinds[i] = resolve(path)
		})
	}
	wg.Wait()
	return ComposerCheckPathsReply{Kinds: kinds}, nil
}

func pathKindString(kind hostlink.PathKind) string {
	switch kind {
	case hostlink.PathFolder:
		return "folder"
	case hostlink.PathFile:
		return "file"
	case hostlink.PathMissing:
		return "missing"
	case hostlink.PathDenied:
		return "denied"
	default:
		return "unknown"
	}
}
