package conv

import (
	"slices"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// answerImageStamp 记录一条已定稿回答最近一次拆解 Markdown 图片时的正文与工作目录，避免流式后重复解析或重复 Stat。
type answerImageStamp struct {
	text string
	cwd  string
}

// applyHistoryAnswerImages 对从会话记录归约出的已定稿回答直接拆解 Markdown 图片并套用读历史时采集好的文件版本；
// 返回已完成处理的条目印记表，供主对话跳过重复 Stat。
func applyHistoryAnswerImages(items []*transcript.Item, cwd, home string, fileVersions map[string]string) map[*transcript.Item]answerImageStamp {
	stamps := make(map[*transcript.Item]answerImageStamp)
	for _, it := range items {
		if it.Kind != transcript.KindAnswer || it.Streaming {
			continue
		}
		parsed := sessionproto.SplitMarkdownImages(it.Text, cwd, home)
		if parsed == nil {
			stamps[it] = answerImageStamp{text: it.Text, cwd: cwd}
			continue
		}
		parsed.ApplyVersions(fileVersions)
		if fileVersions != nil || len(parsed.FilePaths()) == 0 {
			it.SetAnswerImages(parsed)
			stamps[it] = answerImageStamp{text: it.Text, cwd: cwd}
		}
	}
	return stamps
}

// statFileVersions 批量采集给定主机图片路径的文件版本（跳过未获取到版本的路径）。
func statFileVersions(paths []string, statFn func(string) string) map[string]string {
	versions := make(map[string]string, len(paths))
	for _, p := range paths {
		if v := statFn(p); v != "" {
			versions[p] = v
		}
	}
	return versions
}

// syncAnswerImages 在主对话推出条目之前检查新定稿（Streaming == false）的回答条目：
// - 流式输出中的回答一律跳过，不在逐字输出期间反复解析或 Stat；
// - 纯文本解析在内存中完成；若含主机本地图片且配置了 FileVersion，异步 Stat 后经 c.do 回写条目，绝不阻塞 conv.loop。
func (c *Conversation) syncAnswerImages() {
	c.pruneAnswerImageStamps()
	for _, it := range c.r.Items {
		c.syncAnswerItem(it)
	}
}

func (c *Conversation) pruneAnswerImageStamps() {
	if c.answerImages == nil {
		c.answerImages = map[*transcript.Item]answerImageStamp{}
		return
	}
	if len(c.answerImages) <= len(c.r.Items)*2+16 {
		return
	}
	kept := make(map[*transcript.Item]answerImageStamp, len(c.r.Items))
	for _, it := range c.r.Items {
		if st, ok := c.answerImages[it]; ok {
			kept[it] = st
		}
	}
	c.answerImages = kept
}

func (c *Conversation) syncAnswerItem(it *transcript.Item) {
	if it.Kind != transcript.KindAnswer || it.Streaming {
		return
	}
	if st, ok := c.answerImages[it]; ok && st.text == it.Text && st.cwd == c.cwd {
		return
	}
	c.answerImages[it] = answerImageStamp{text: it.Text, cwd: c.cwd}
	parsed := sessionproto.SplitMarkdownImages(it.Text, c.cwd, c.deps.Store.Home)
	if parsed == nil {
		it.SetAnswerImages(nil)
		return
	}
	paths := parsed.FilePaths()
	if len(paths) == 0 || c.deps.Store.FileVersion == nil {
		it.SetAnswerImages(parsed)
		return
	}
	c.statAnswerImagesAsync(it, parsed, paths, it.Text, c.cwd)
}

func (c *Conversation) statAnswerImagesAsync(it *transcript.Item, parsed *sessionproto.MarkdownImages, paths []string, origText, origCwd string) {
	statFn := c.deps.Store.FileVersion
	c.bg.Add(1)
	go func() {
		defer c.bg.Done()
		parsed.ApplyVersions(statFileVersions(paths, statFn))
		c.do(func() {
			if it.Streaming || it.Text != origText || c.cwd != origCwd || !slices.Contains(c.r.Items, it) {
				return
			}
			if it.SetAnswerImages(parsed) {
				c.changed()
			}
		})
	}()
}
