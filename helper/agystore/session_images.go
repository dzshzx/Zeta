package agystore

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// MediaImagePrefix 是工具结果里的图在 sessions.image 里的位置前缀，后面跟会话 logs/media 目录下的文件名。
// agy 把工具读到的图（read_file 读图片、截图）存在那里，会话记录的 media 字段指过去，ACP 实时流不带图片数据。
const MediaImagePrefix = "agy-media:"

// maxSessionImageBytes：按位置取图时一张最多这么大。
const maxSessionImageBytes = 30 * 1024 * 1024

// IsImageRef 报告 ref 是不是 agy 会话里一张图的位置：用户随消息发的（agy:）、工具结果里的（MediaImagePrefix）、
// 图片产物（ArtifactImagePrefix）。
func IsImageRef(ref string) bool {
	return strings.HasPrefix(ref, "agy:") || strings.HasPrefix(ref, MediaImagePrefix) || strings.HasPrefix(ref, ArtifactImagePrefix)
}

// ReadSessionImage 按位置 ref 取 agy 会话 id 里的一张图（base64）。类型按内容认，不是图片的拒绝。
func ReadSessionImage(agyDir, id, ref string) (mediaType, data string, err error) {
	var file string
	if name, ok := strings.CutPrefix(ref, ArtifactImagePrefix); ok {
		// 文件名后面的「/版本」只是让位置跟着文件变，取图不看它
		name, _, _ = strings.Cut(name, "/")
		file, _, err = artifactFile(agyDir, id, name)
	} else if name, ok := strings.CutPrefix(ref, MediaImagePrefix); ok {
		file, err = sessionFileIn(mediaDir(agyDir, id), id, name)
	} else {
		return ReadSavedImage(agyDir, id, ref)
	}
	if err != nil {
		return "", "", err
	}
	if !withinImageLimit(file) {
		return "", "", errors.New("agy image not found")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return "", "", err
	}
	if mediaType = sessionproto.ImageMime(raw); mediaType == "" {
		return "", "", errors.New("not an image")
	}
	return mediaType, base64.StdEncoding.EncodeToString(raw), nil
}

// withinImageLimit：file 在，且不超过按位置取图的上限 maxSessionImageBytes。
func withinImageLimit(file string) bool {
	fi, err := os.Stat(file)
	return err == nil && fi.Size() <= maxSessionImageBytes
}

// mediaDir 是会话 id 存工具结果图片的目录。
func mediaDir(agyDir, id string) string {
	return filepath.Join(filepath.Dir(TranscriptPath(agyDir, id)), "media")
}

// sessionFileIn 是会话 id 的目录 dir 下名为 name 的普通文件（不跟符号链接）；name 只能是一个文件名，不能带路径。
func sessionFileIn(dir, id, name string) (string, error) {
	if !IsSessionID(id) || !safeMediaName(name) {
		return "", errors.New("bad agy image ref")
	}
	p := filepath.Join(dir, name)
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return "", errors.New("agy image not found")
	}
	return p, nil
}

func safeMediaName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

// rawMedia 是会话记录一行的 media 字段里的一项：工具结果带的一个媒体文件。
type rawMedia struct {
	MimeType string `json:"mime_type"`
	URI      string `json:"uri"`
}

// mediaImageRefs 是这一步结果里各张图的位置（MediaImagePrefix 加文件名）。只认 logs/media 目录下的图片；
// 取文件名而不整条照搬路径：会话目录被搬到别的主机或别的家目录下时照样取得到。
func mediaImageRefs(media []rawMedia) []string {
	var refs []string
	for _, m := range media {
		if !strings.HasPrefix(m.MimeType, "image/") {
			continue
		}
		u, err := url.Parse(m.URI)
		if err != nil || u.Scheme != "file" {
			continue
		}
		dir, name := path.Split(u.Path)
		if !strings.HasSuffix(dir, "/logs/media/") || !safeMediaName(name) {
			continue
		}
		refs = append(refs, MediaImagePrefix+name)
	}
	return refs
}

// ToolImage 是工具结果里落盘的一张图：Name 是它在 logs/media 下的文件名，Ref 是取它的位置（MediaImagePrefix 加 Name，
// 原样交给 sessions.image）。
type ToolImage struct {
	Name string
	Ref  string
}

// MediaFiles 是会话 id 的 logs/media 目录下现有的文件名，目录不在时为空。
func MediaFiles(agyDir, id string) []string {
	if agyDir == "" || !IsSessionID(id) {
		return nil
	}
	entries, err := os.ReadDir(mediaDir(agyDir, id))
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names
}

// MediaStep 是会话记录里带图的一步工具结果，连同发起它的那次调用。
type MediaStep struct {
	Images       []ToolImage // 这一步的 media 字段指的图里，要找的那几张
	callID       string
	tool         rawTool
	args         map[string]any // 那次调用的入参；记录里被截断的已照 transcript_full.jsonl 补全
	argsComplete bool           // 为假：入参被截断，完整的那份里也读不到，没法比
}

// CallMatch 是一步带图的结果和一次调用对得上到什么程度，数值越大越有把握。
type CallMatch int

const (
	NoMatch      CallMatch = iota // 不是这次调用的
	NameOnly                      // 工具名对得上，入参没法比：没给入参，或记录里那次调用的入参不全
	NameAndInput                  // 工具名和入参都对得上
	SameCallID                    // 调用号对得上
)

// Match 报告这一步和工具 toolName 的那次调用（调用号 callID、入参 rawInput）对得上到什么程度。
func (s MediaStep) Match(toolName, callID string, rawInput json.RawMessage) CallMatch {
	if callID != "" && s.callID == callID {
		return SameCallID
	}
	if toolName == "" || !rawToolMatchesName(s.tool, toolName) {
		return NoMatch
	}
	want := marshalJSONFieldValues(rawInput)
	if len(want) == 0 || !s.argsComplete {
		return NameOnly
	}
	if toolInputMatchesMarshaled(want, s.args) {
		return NameAndInput
	}
	return NoMatch
}

// FindMediaSteps 在会话记录里找 media 字段指到 names（logs/media 下的文件名）里某个文件的各步工具结果，从旧到新。
// 它在桥的事件队列上调用，要找的是刚落盘的图，那几步就在记录末尾：只读文件尾部窗口 toolOutputTailBytes（同 FindToolOutput）；
// 找到的步骤里有调用的入参被截断时，再到 transcript_full.jsonl 的尾部窗口里补全。
// 图不整张读：每张只看文件头认是不是图片，界面画到时再按位置取。记录行还没写上的文件不在结果里。
func FindMediaSteps(agyDir, sessionID string, names []string) []MediaStep {
	if agyDir == "" || !IsSessionID(sessionID) || len(names) == 0 {
		return nil
	}
	path := TranscriptPath(agyDir, sessionID)
	steps, head, err := readStepsTail(path, toolOutputTailBytes)
	if err != nil {
		return nil
	}
	var found []pairedToolResult
	var out []MediaStep
	truncated := map[int]bool{}
	eachPairedToolResult(sessionID, steps, head, func(call queuedCall, plannerStep, st *rawStep) {
		var images []ToolImage
		for _, ref := range mediaImageRefs(st.Media) {
			if name := strings.TrimPrefix(ref, MediaImagePrefix); slices.Contains(names, name) && mediaIsImage(agyDir, sessionID, name) {
				images = append(images, ToolImage{Name: name, Ref: ref})
			}
		}
		if len(images) == 0 {
			return
		}
		if toolCallsTruncated(plannerStep) {
			truncated[plannerStep.StepIndex] = true
		}
		found = append(found, pairedToolResult{call: call, plannerStep: plannerStep})
		out = append(out, MediaStep{Images: images, callID: call.id, tool: call.tool})
	})
	full := readFullStepsFor(path, truncated, toolOutputFullTailBytes)
	for i, c := range found {
		out[i].argsComplete = true
		out[i].args = resolvePairedToolArgs(c, func(st rawStep) rawStep {
			fullStep, ok := full[st.StepIndex]
			if !ok || c.call.idx >= len(fullStep.ToolCalls) {
				out[i].argsComplete = false
				return st
			}
			return mergeFullStep(st, fullStep)
		})
	}
	return out
}

// imageHeadBytes：认图片类型看文件开头这么多字节（http.DetectContentType 最多看这么多）。
const imageHeadBytes = 512

// mediaIsImage 报告会话 id 的 logs/media 下的 name 是不是按位置取得到的图：普通文件、不超过上限、文件头认得出是图片。
func mediaIsImage(agyDir, id, name string) bool {
	file, err := sessionFileIn(mediaDir(agyDir, id), id, name)
	if err != nil || !withinImageLimit(file) {
		return false
	}
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, imageHeadBytes)
	n, _ := io.ReadFull(f, head)
	return sessionproto.ImageMime(head[:n]) != ""
}
