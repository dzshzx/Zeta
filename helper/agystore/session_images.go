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
// StepMediaImagePrefix 是 agy 将 MCP 工具返回图片 offload 到 .system_generated/steps/<步号>/<文件名> 时的位置前缀。
// UserUploadedImagePrefix 是用户通过终端原生或客户端发送、由 agy 存到 .user_uploaded/<文件名> 时的位置前缀。
const (
	MediaImagePrefix        = "agy-media:"
	TempMediaImagePrefix    = "agy-tempmedia:"
	StepMediaImagePrefix    = "agy-stepmedia:"
	UserUploadedImagePrefix = "agy-upload:"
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
	} else if mf, mfi, matched, merr := sessionMediaFileByRef(agyDir, id, ref); matched {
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

func userUploadedDir(agyDir, id string) string {
	return filepath.Join(agyDir, "brain", id, ".user_uploaded")
}

func stepMediaFile(agyDir, id, spec string) (string, os.FileInfo, error) {
	if agyDir == "" {
		return "", nil, errors.New("bad agy image ref")
	}
	step, name, ok := strings.Cut(spec, "/")
	if !ok || !isASCIIPositiveDigits(step) {
		return "", nil, errors.New("bad agy image ref")
	}
	return sessionFileIn(filepath.Join(agyDir, "brain", id, ".system_generated", "steps", step), id, name)
}

func isASCIIPositiveDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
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
	if spec, ok := strings.CutPrefix(ref, StepMediaImagePrefix); ok {
		file, fi, err = stepMediaFile(agyDir, id, spec)
		return file, fi, true, err
	}
	return "", nil, false, nil
}

func sessionMediaFileByRef(agyDir, id, ref string) (file string, fi os.FileInfo, matched bool, err error) {
	if file, fi, matched, err = mediaFileByRef(agyDir, id, ref); matched {
		return file, fi, true, err
	}
	if name, ok := strings.CutPrefix(ref, UserUploadedImagePrefix); ok {
		if agyDir == "" {
			return "", nil, true, errors.New("bad agy image ref")
		}
		file, fi, err = sessionFileIn(userUploadedDir(agyDir, id), id, name)
		return file, fi, true, err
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

// userUploadedImageRefs 提取 USER_INPUT 的 media 字段里指向 .user_uploaded/ 的图片位置。
// 与工具媒体（mediaImageRefs）严格隔离，避免工具结果误认用户图，也不被 MediaFiles 扫入工具流。
func userUploadedImageRefs(media []rawMedia) []string {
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
		if strings.HasSuffix(dir, "/.user_uploaded/") && safeMediaName(name) {
			refs = append(refs, UserUploadedImagePrefix+name)
		}
	}
	return refs
}

func stepMediaRefFromPath(p string) (string, bool) {
	const marker = "/.system_generated/steps/"
	idx := strings.LastIndex(p, marker)
	if idx < 0 {
		return "", false
	}
	rest := p[idx+len(marker):]
	step, name, ok := strings.Cut(rest, "/")
	if !ok || !isASCIIPositiveDigits(step) || !safeMediaName(name) {
		return "", false
	}
	return StepMediaImagePrefix + step + "/" + name, true
}

// ExtractOffloadedStepImages 从工具输出文本里提取 agy offload 到 .system_generated/steps/<步号>/<文件> 的图片。
// 仅当目标文件在本会话目录内实际存在且为受支持图片时才返回 ref 并移除对应占位行；
// 文件尚未创建或为空时保留原文并通过 hasUnready=true 提示调用方复查；
// 已落盘的非图片（如文本/JSON）、超限或非常规文件视为终态（hasUnready=false），保留占位行但不触发重复扫描。
func ExtractOffloadedStepImages(agyDir, id, output string) (cleanText string, refs []string, hasUnready bool) {
	const prefix = "[Resource offloaded to "
	if !strings.Contains(output, prefix) {
		return output, nil, false
	}
	lines := strings.Split(output, "\n")
	kept := make([]string, 0, len(lines))
	seen := map[string]bool{}
	stripped := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(trimmed, prefix)
		if !ok || !strings.HasSuffix(rest, "]") {
			kept = append(kept, line)
			continue
		}
		rawURI := strings.TrimSpace(strings.TrimSuffix(rest, "]"))
		p, ok := localMediaPath(rawURI)
		if !ok {
			kept = append(kept, line)
			continue
		}
		ref, ok := stepMediaRefFromPath(p)
		if !ok {
			kept = append(kept, line)
			continue
		}
		isImg, unready := inspectStepMediaImage(agyDir, id, ref)
		if !isImg {
			if unready {
				hasUnready = true
			}
			kept = append(kept, line)
			continue
		}
		stripped = true
		if !seen[ref] {
			seen[ref] = true
			refs = append(refs, ref)
		}
	}
	if !stripped {
		return output, nil, hasUnready
	}
	for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}
	return strings.Join(kept, "\n"), refs, hasUnready
}

// resolveGenericToolMedia 合并 GENERIC 步骤的 media 字段与正文中的 offload 截图占位行。
// 当 media 字段已提供图片时仍清理正文里的重复占位行，但不把同一张图挂两份。
func resolveGenericToolMedia(agyDir, id string, media []rawMedia, output string) (cleanText string, refs []string) {
	refs = mediaImageRefs(media)
	cleanText, offloaded, _ := ExtractOffloadedStepImages(agyDir, id, output)
	if len(offloaded) == 0 {
		return cleanText, refs
	}
	if len(refs) == 0 {
		return cleanText, offloaded
	}
	if len(offloaded) > len(refs) {
		refs = append(refs, offloaded[len(refs):]...)
	}
	return cleanText, refs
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
		mediaRefs := mediaImageRefs(st.Media)
		for _, ref := range mediaRefs {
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
		if includeAll {
			_, offloaded, hasUnready := ExtractOffloadedStepImages(agyDir, sessionID, st.genericOutput())
			if hasUnready {
				complete = false
			}
			if len(images) == 0 {
				for _, ref := range offloaded {
					images = append(images, ToolImage{Ref: ref})
				}
			} else if len(offloaded) > len(images) {
				for _, ref := range offloaded[len(images):] {
					images = append(images, ToolImage{Ref: ref})
				}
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

func inspectStepMediaImage(agyDir, id, ref string) (isImage, unready bool) {
	if agyDir == "" || !IsSessionID(id) {
		return false, false
	}
	spec, ok := strings.CutPrefix(ref, StepMediaImagePrefix)
	if !ok {
		return false, false
	}
	step, name, ok := strings.Cut(spec, "/")
	if !ok || !isASCIIPositiveDigits(step) || !safeMediaName(name) {
		return false, false
	}
	p := filepath.Join(agyDir, "brain", id, ".system_generated", "steps", step, name)
	fi, err := os.Lstat(p)
	if err != nil {
		return false, os.IsNotExist(err)
	}
	if !fi.Mode().IsRegular() {
		return false, false
	}
	if fi.Size() == 0 {
		return false, true
	}
	if fi.Size() > maxSessionImageBytes {
		return false, false
	}
	f, err := os.Open(p)
	if err != nil {
		return false, os.IsNotExist(err)
	}
	defer f.Close()
	head := make([]byte, imageHeadBytes)
	n, _ := io.ReadFull(f, head)
	if n == 0 {
		return false, true
	}
	return sessionproto.ImageOrSVGMime(head[:n]) != "", false
}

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
	return sessionproto.ImageOrSVGMime(head[:n]) != ""
}
