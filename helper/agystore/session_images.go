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

type mediaSource struct {
	prefix    string
	uriSuffix string
	dir       func(agyDir, id string) string
}

var mediaSources = []mediaSource{
	{prefix: MediaImagePrefix, uriSuffix: "/logs/media/", dir: mediaDir},
	{prefix: TempMediaImagePrefix, uriSuffix: "/.tempmediaStorage/", dir: tempMediaDir},
}

// ReadSessionImage 按位置 ref 取 agy 会话 id 里的一张图（base64）。类型按内容认，不是图片的拒绝。
func ReadSessionImage(agyDir, id, ref string) (mediaType, data string, err error) {
	var (
		file string
		fi   os.FileInfo
	)
	if name, ok := strings.CutPrefix(ref, ArtifactImagePrefix); ok {
		// 文件名后面的「/版本」只是让位置跟着文件变，取图不看它
		name, _, _ = strings.Cut(name, "/")
		file, fi, err = artifactFile(agyDir, id, name)
	} else if mf, mfi, matched, merr := mediaFileByRef(agyDir, id, ref); matched {
		file, fi, err = mf, mfi, merr
	} else {
		return ReadSavedImage(agyDir, id, ref)
	}
	if err != nil {
		return "", "", err
	}
	if fi == nil || fi.Size() > maxSessionImageBytes {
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

func mediaDir(agyDir, id string) string {
	return filepath.Join(filepath.Dir(TranscriptPath(agyDir, id)), "media")
}

func tempMediaDir(agyDir, id string) string {
	return filepath.Join(agyDir, "brain", id, ".tempmediaStorage")
}

func mediaFileByRef(agyDir, id, ref string) (file string, fi os.FileInfo, matched bool, err error) {
	for _, src := range mediaSources {
		if name, ok := strings.CutPrefix(ref, src.prefix); ok {
			if agyDir == "" {
				return "", nil, true, errors.New("bad agy image ref")
			}
			file, fi, err = sessionFileIn(src.dir(agyDir, id), id, name)
			return file, fi, true, err
		}
	}
	return "", nil, false, nil
}

func sessionFileIn(dir, id, name string) (string, os.FileInfo, error) {
	if !IsSessionID(id) || !safeMediaName(name) {
		return "", nil, errors.New("bad agy image ref")
	}
	p := filepath.Join(dir, name)
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return "", nil, errors.New("agy image not found")
	}
	return p, fi, nil
}

func safeMediaName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

// rawMedia 是会话记录一行的 media 字段里的一项：工具结果带的一个媒体文件。
type rawMedia struct {
	MimeType string `json:"mime_type"`
	URI      string `json:"uri"`
}

func isWindowsDrivePath(p string) bool {
	return len(p) >= 3 &&
		((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) &&
		p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

func localMediaPath(uri string) (string, bool) {
	if strings.HasPrefix(uri, "/") {
		if strings.HasPrefix(uri, "//") {
			return "", false
		}
		return uri, true
	}
	if isWindowsDrivePath(uri) {
		return strings.ReplaceAll(uri, `\`, "/"), true
	}
	u, err := url.Parse(uri)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return "", false
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return "", false
	}
	p := u.Path
	if len(p) >= 4 && p[0] == '/' && isWindowsDrivePath(p[1:]) {
		p = "/" + strings.ReplaceAll(p[1:], `\`, "/")
	}
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") {
		return "", false
	}
	return p, true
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
		for _, src := range mediaSources {
			if strings.HasSuffix(dir, src.uriSuffix) {
				refs = append(refs, src.prefix+name)
				break
			}
		}
	}
	return refs
}

// ToolImage 是工具结果里写入磁盘的一张图：Ref 是取它的位置（前缀加文件名，原样交给 sessions.image）。
type ToolImage struct {
	Ref string
}

// MediaFiles 是会话 id 的工具媒体目录（logs/media 与 .tempmediaStorage）下现有的文件位置（带对应前缀），目录不在时为空。
func MediaFiles(agyDir, id string) []string {
	if agyDir == "" || !IsSessionID(id) {
		return nil
	}
	var refs []string
	for _, src := range mediaSources {
		entries, err := os.ReadDir(src.dir(agyDir, id))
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

// FindMediaStepsAfter 在会话记录尾部窗口找 step_index >= minStep 且尚未在 claimed 里的带图工具结果步骤，从旧到新。
// includeAll 为真时，该范围内所有带图步骤都纳入（覆盖 agy 1.6.1+ .tempmediaStorage 按内容哈希复用同名文件的情况）；
// 否则只纳入 media 指向 refs（带前缀的位置）中某个文件的步骤。
// complete 为假表示读记录失败或存在指向尚未就绪/非图文件的候选步骤，调用方不应把当前 transcript 状态缓存为已完成扫描。
// 找到的步骤里有调用的入参被截断时，再到 transcript_full.jsonl 的尾部窗口里补全。
// 图不整张读：每张只看文件头认是不是图片，界面画到时再按位置取。记录行还没写上的文件不在结果里。
func FindMediaStepsAfter(agyDir, sessionID string, refs []string, minStep int, claimed map[int]bool, includeAll bool) (out []MediaStep, complete bool) {
	if agyDir == "" || !IsSessionID(sessionID) || (!includeAll && len(refs) == 0) {
		return nil, true
	}
	transcriptPath := TranscriptPath(agyDir, sessionID)
	steps, skippedPrefix, err := readStepsTail(transcriptPath, toolOutputTailBytes)
	if err != nil {
		return nil, false
	}
	var found []pairedToolResult
	truncated := map[int]bool{}
	checked := map[string]bool{}
	complete = true
	eachPairedToolResult(sessionID, steps, skippedPrefix, func(call queuedCall, plannerStep, st *rawStep) {
		if st.StepIndex < minStep || claimed[st.StepIndex] {
			return
		}
		var images []ToolImage
		for _, ref := range mediaImageRefs(st.Media) {
			if !includeAll && !slices.Contains(refs, ref) {
				continue
			}
			ok, seen := checked[ref]
			if !seen {
				ok = mediaIsImageRef(agyDir, sessionID, ref)
				checked[ref] = ok
			}
			if ok {
				images = append(images, ToolImage{Ref: ref})
			} else {
				complete = false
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
		return nil, complete
	}
	home, cwd := resolveSessionContext(agyDir, sessionID, steps)
	full := readFullStepsFor(transcriptPath, truncated, toolOutputFullTailBytes)
	for i, c := range found {
		out[i].home, out[i].cwd = home, cwd
		out[i].args, out[i].argsComplete = resolvePairedToolArgs(c, func(st rawStep) rawStep {
			if fullStep, ok := full[st.StepIndex]; ok && c.call.idx < len(fullStep.ToolCalls) {
				return mergeFullStep(st, fullStep)
			}
			return st
		})
	}
	return out, complete
}

// imageHeadBytes：认图片类型看文件开头这么多字节（http.DetectContentType 最多看这么多）。
const imageHeadBytes = 512

func mediaIsImageRef(agyDir, id, ref string) bool {
	file, fi, matched, err := mediaFileByRef(agyDir, id, ref)
	if !matched || err != nil || fi == nil || fi.Size() > maxSessionImageBytes {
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
