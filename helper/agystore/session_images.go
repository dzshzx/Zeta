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

// MediaImagePrefix 是旧版 agy（<= 1.6.0）工具结果图在 sessions.image 里的位置前缀，后面跟会话 logs/media 目录下的文件名。
// TempMediaImagePrefix 是 agy 1.6.1+ 工具结果图的位置前缀，后面跟会话 .tempmediaStorage 目录下的文件名。
// agy 把工具读到的图（read_file 读图片、截图）存在这两个目录之一，会话记录的 media 字段指过去，ACP 实时流不带图片数据。
const (
	MediaImagePrefix     = "agy-media:"
	TempMediaImagePrefix = "agy-tempmedia:"
)

const maxSessionImageBytes = 30 * 1024 * 1024

// ReadSessionImage 按位置 ref 取 agy 会话 id 里的一张图（base64）。类型按内容认，不是图片的拒绝。
func ReadSessionImage(agyDir, id, ref string) (mediaType, data string, err error) {
	var file string
	switch {
	case strings.HasPrefix(ref, ArtifactImagePrefix):
		// 文件名后面的「/版本」只是让位置跟着文件变，取图不看它
		name, _, _ := strings.Cut(strings.TrimPrefix(ref, ArtifactImagePrefix), "/")
		file, _, err = artifactFile(agyDir, id, name)
	case strings.HasPrefix(ref, MediaImagePrefix), strings.HasPrefix(ref, TempMediaImagePrefix):
		file, err = mediaFileByRef(agyDir, id, ref)
	default:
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
	if mediaType = sessionproto.ImageOrSVGMime(raw); mediaType == "" {
		return "", "", errors.New("not an image")
	}
	return mediaType, base64.StdEncoding.EncodeToString(raw), nil
}

func withinImageLimit(file string) bool {
	fi, err := os.Stat(file)
	return err == nil && fi.Size() <= maxSessionImageBytes
}

func mediaDir(agyDir, id string) string {
	return filepath.Join(filepath.Dir(TranscriptPath(agyDir, id)), "media")
}

func tempMediaDir(agyDir, id string) string {
	return filepath.Join(agyDir, "brain", id, ".tempmediaStorage")
}

func mediaFileByRef(agyDir, id, ref string) (string, error) {
	if name, ok := strings.CutPrefix(ref, MediaImagePrefix); ok {
		return sessionFileIn(mediaDir(agyDir, id), id, name)
	}
	if name, ok := strings.CutPrefix(ref, TempMediaImagePrefix); ok {
		return sessionFileIn(tempMediaDir(agyDir, id), id, name)
	}
	return "", errors.New("bad agy image ref")
}

func mediaNameFromRef(ref string) string {
	if name, ok := strings.CutPrefix(ref, MediaImagePrefix); ok {
		return name
	}
	if name, ok := strings.CutPrefix(ref, TempMediaImagePrefix); ok {
		return name
	}
	return ref
}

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

func localMediaPath(uri string) (string, bool) {
	if strings.HasPrefix(uri, "/") {
		return uri, true
	}
	if len(uri) >= 3 && ((uri[0] >= 'a' && uri[0] <= 'z') || (uri[0] >= 'A' && uri[0] <= 'Z')) &&
		uri[1] == ':' && (uri[2] == '\\' || uri[2] == '/') {
		return strings.ReplaceAll(uri, `\`, "/"), true
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return "", false
	}
	return u.Path, true
}

// mediaImageRefs 是这一步结果里各张图的位置（前缀加文件名）。认 logs/media（agy <= 1.6.0，file:// URI）
// 与 .tempmediaStorage（agy 1.6.1+，裸本地路径或 file:// URI）下的图片；
// 取文件名而不整条照搬路径：会话目录被搬到别的主机或别的家目录下时照样取得到。
func mediaImageRefs(media []rawMedia) []string {
	var refs []string
	for _, m := range media {
		if !strings.HasPrefix(m.MimeType, "image/") {
			continue
		}
		p, ok := localMediaPath(m.URI)
		if !ok {
			continue
		}
		dir, name := path.Split(p)
		if !safeMediaName(name) {
			continue
		}
		switch {
		case strings.HasSuffix(dir, "/logs/media/"):
			refs = append(refs, MediaImagePrefix+name)
		case strings.HasSuffix(dir, "/.tempmediaStorage/"):
			refs = append(refs, TempMediaImagePrefix+name)
		}
	}
	return refs
}

// ToolImage 是工具结果里写入磁盘的一张图：Name 是它在对应媒体目录下的文件名，Ref 是取它的位置（前缀加 Name，
// 原样交给 sessions.image）。
type ToolImage struct {
	Name string
	Ref  string
}

// MediaFiles 是会话 id 的工具媒体目录（logs/media 与 .tempmediaStorage）下现有的文件位置（带对应前缀），目录不在时为空。
func MediaFiles(agyDir, id string) []string {
	if agyDir == "" || !IsSessionID(id) {
		return nil
	}
	var refs []string
	for _, src := range []struct {
		dir, prefix string
	}{
		{mediaDir(agyDir, id), MediaImagePrefix},
		{tempMediaDir(agyDir, id), TempMediaImagePrefix},
	} {
		entries, err := os.ReadDir(src.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				refs = append(refs, src.prefix+e.Name())
			}
		}
	}
	return refs
}

// MediaStep 是会话记录里带图的一步工具结果，连同发起它的那次调用。
type MediaStep struct {
	StepIndex    int
	Images       []ToolImage // 这一步的 media 字段指的图里，要找的那几张
	callID       string
	tool         rawTool
	home         string
	cwd          string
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
	if toolName == "" || !rawToolMatchesName(s.tool, toolName, s.home, s.cwd) {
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

// FindMediaSteps 在会话记录里找 media 字段指到 names（带前缀的位置，或 logs/media 下的裸文件名）里某个文件的各步工具结果，从旧到新。
// 它在桥的事件队列上调用，要找的是刚写入磁盘的图，那几步就在记录末尾：只读文件尾部窗口 toolOutputTailBytes（同 FindToolOutputAfter）；
// 找到的步骤里有调用的入参被截断时，再到 transcript_full.jsonl 的尾部窗口里补全。
// 图不整张读：每张只看文件头认是不是图片，界面画到时再按位置取。记录行还没写上的文件不在结果里。
func FindMediaSteps(agyDir, sessionID string, names []string) []MediaStep {
	if len(names) == 0 {
		return nil
	}
	return findMediaSteps(agyDir, sessionID, 0, nil, func(ref string) bool {
		if slices.Contains(names, ref) {
			return true
		}
		if name, ok := strings.CutPrefix(ref, MediaImagePrefix); ok {
			return slices.Contains(names, name)
		}
		return false
	})
}

// FindMediaStepsAfter 找 step_index >= minStep 且尚未在 claimed 里的带图工具结果步骤，从旧到新。
// includeAll 为真时，该范围内所有带图步骤都纳入（覆盖 agy 1.6.1+ .tempmediaStorage 按内容哈希复用同名文件的情况）；
// 否则只纳入 media 指向 refs（带前缀的位置）中某个文件的步骤。
func FindMediaStepsAfter(agyDir, sessionID string, refs []string, minStep int, claimed map[int]bool, includeAll bool) []MediaStep {
	if !includeAll && len(refs) == 0 {
		return nil
	}
	return findMediaSteps(agyDir, sessionID, minStep, claimed, func(ref string) bool {
		return includeAll || slices.Contains(refs, ref)
	})
}

func findMediaSteps(agyDir, sessionID string, minStep int, claimed map[int]bool, wantRef func(ref string) bool) []MediaStep {
	if agyDir == "" || !IsSessionID(sessionID) {
		return nil
	}
	path := TranscriptPath(agyDir, sessionID)
	steps, skippedPrefix, err := readStepsTail(path, toolOutputTailBytes)
	if err != nil {
		return nil
	}
	var found []pairedToolResult
	var out []MediaStep
	truncated := map[int]bool{}
	eachPairedToolResult(sessionID, steps, skippedPrefix, func(call queuedCall, plannerStep, st *rawStep) {
		if st.StepIndex < minStep || claimed[st.StepIndex] {
			return
		}
		var images []ToolImage
		for _, ref := range mediaImageRefs(st.Media) {
			if wantRef(ref) && mediaIsImageRef(agyDir, sessionID, ref) {
				images = append(images, ToolImage{Name: mediaNameFromRef(ref), Ref: ref})
			}
		}
		if len(images) == 0 {
			return
		}
		if toolCallsTruncated(plannerStep) {
			truncated[plannerStep.StepIndex] = true
		}
		found = append(found, pairedToolResult{call: call, plannerStep: plannerStep})
		out = append(out, MediaStep{StepIndex: st.StepIndex, Images: images, callID: call.id, tool: call.tool})
	})
	if len(found) == 0 {
		return nil
	}
	home, cwd := resolveSessionContext(agyDir, sessionID, steps)
	full := readFullStepsFor(path, truncated, toolOutputFullTailBytes)
	for i, c := range found {
		out[i].home, out[i].cwd = home, cwd
		out[i].args, out[i].argsComplete = resolvePairedToolArgs(c, func(st rawStep) rawStep {
			if fullStep, ok := full[st.StepIndex]; ok && c.call.idx < len(fullStep.ToolCalls) {
				return mergeFullStep(st, fullStep)
			}
			return st
		})
	}
	return out
}

// imageHeadBytes：认图片类型看文件开头这么多字节（http.DetectContentType 最多看这么多）。
const imageHeadBytes = 512

func mediaIsImageRef(agyDir, id, ref string) bool {
	file, err := mediaFileByRef(agyDir, id, ref)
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
