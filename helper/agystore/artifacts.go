package agystore

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const maxArtifactBytes = 512 * 1024

// 产物的种类：界面按它决定怎么预览。
const (
	ArtifactImage    = "image"    // 图片：用 Image 指的位置经 sessions.image 取，不读成文字
	ArtifactMarkdown = "markdown" // Markdown 文字
	ArtifactText     = "text"     // 别的文字
	ArtifactBinary   = "binary"   // 认不出的二进制，不能预览
)

// 产物的分组：界面按它把产物分成几块画，组内保持清单的顺序。由种类定，见 artifactGroup。
const (
	ArtifactGroupImage    = "image"    // 带着取图位置的图片
	ArtifactGroupDocument = "document" // 能读成文字的：Markdown 和别的文字
	ArtifactGroupOther    = "other"    // 其余：认不出的文件
)

// ArtifactImagePrefix 是图片产物在 sessions.image 里的位置前缀，后面跟产物文件名，再跟「/」和这份文件的版本（artifactVersion）。
// 界面按位置缓存取到的图，产物被重写后版本变了、位置跟着变，界面才会重新取；取图时只看文件名，版本可以不带。
const ArtifactImagePrefix = "agy-artifact:"

// ArtifactInfo 是会话 brain/<sessionID> 目录下的一份产物摘要。
type ArtifactInfo struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Group      string `json:"group"` // ArtifactGroup* 之一
	Summary    string `json:"summary,omitempty"`
	UserFacing bool   `json:"userFacing,omitempty"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
	Size       int64  `json:"size"`
	// Image 是图片产物的位置（Kind 为 image 时才有），写法同聊天条目里会话记录的图。
	Image *ArtifactImageRef `json:"image,omitempty"`
	// Preview 是文字产物开头的一小段（Kind 为 markdown、text 时才有），界面在清单里直接露出来，不用先把整份读一遍。
	Preview string `json:"preview,omitempty"`
}

// ArtifactImageRef 指向一张图片产物：File 是会话记录，Ref 是 ArtifactImagePrefix 加文件名和版本，两项原样交给 sessions.image。
type ArtifactImageRef struct {
	Kind string `json:"kind"` // 固定为 session
	File string `json:"file"`
	Ref  string `json:"ref"`
}

// ArtifactContent 是读取单份产物后的正文与元信息。Content 只在 Kind 是 markdown、text 时有。
type ArtifactContent struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Summary   string `json:"summary,omitempty"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated,omitempty"`
	Size      int64  `json:"size"`
}

type artifactMeta struct {
	Summary    string `json:"summary"`
	UpdatedAt  string `json:"updatedAt"`
	UserFacing bool   `json:"userFacing"`
}

// ArtifactReader 列会话的产物，并记着每份产物上次读开头认出的种类和预览。对话的状态每次刷新都要列一遍
// （流式回答时每 100 ms 一次）：文件的大小和修改时刻没变就不再打开它。零值可用，并发安全。
type ArtifactReader struct {
	mu    sync.Mutex
	heads map[string]artifactHead // 产物的真实路径加文件名（种类要看扩展名，两个名字可以链到同一个文件）-> 上次读到的
}

// artifactHead 是一份产物在大小为 size、修改时刻为 modTime 时认出的种类和预览。
type artifactHead struct {
	size    int64
	modTime time.Time
	kind    string
	preview string
}

// maxArtifactHeads：记到这么多份就整个清掉重记，核心长时间不退出时不让它一直涨。
const maxArtifactHeads = 1024

// head 是产物 name（真实路径 path）的种类和预览：文件没变时用记着的，变了才读它的开头。
func (r *ArtifactReader) head(path, name string, info os.FileInfo) artifactHead {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := path + "\x00" + name
	if h, ok := r.heads[key]; ok && h.size == info.Size() && h.modTime.Equal(info.ModTime()) {
		return h
	}
	head := readHead(path)
	h := artifactHead{size: info.Size(), modTime: info.ModTime(), kind: artifactKind(name, head)}
	if h.kind == ArtifactMarkdown || h.kind == ArtifactText {
		h.preview = artifactPreview(head)
	}
	if r.heads == nil || len(r.heads) >= maxArtifactHeads {
		r.heads = map[string]artifactHead{}
	}
	r.heads[key] = h
	return h
}

// List 列出 <agyDir>/brain/<sessionID> 下的可见产物（排除 .system_generated、.zeta_*、*.metadata.json）。
func (r *ArtifactReader) List(agyDir, sessionID string) []ArtifactInfo {
	root, ok := resolveBrainDir(agyDir, sessionID)
	if !ok {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []ArtifactInfo
	for _, de := range entries {
		name := de.Name()
		if !isVisibleArtifactName(name) || de.IsDir() {
			continue
		}
		target, info, err := resolveArtifactFile(root, name)
		if err != nil {
			continue
		}
		head := r.head(target, name, info)
		meta := readArtifactMeta(target + ".metadata.json")
		item := ArtifactInfo{
			Name:       name,
			Kind:       head.kind,
			Summary:    strings.TrimSpace(meta.Summary),
			UserFacing: meta.UserFacing,
			UpdatedAt:  strings.TrimSpace(meta.UpdatedAt),
			Size:       info.Size(),
			Preview:    head.preview,
		}
		if item.Kind == ArtifactImage {
			item.Image = &ArtifactImageRef{Kind: "session", File: TranscriptPath(agyDir, sessionID), Ref: ArtifactImagePrefix + name + "/" + artifactVersion(info)}
		}
		item.Group = artifactGroup(item)
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UserFacing != out[j].UserFacing {
			return out[i].UserFacing
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ReadArtifact 读取单份文字产物，拒绝路径穿越与指向 brain/<sessionID> 之外的符号链接，最多读取 512 KiB（截在完整的字上）。
// 图片和认不出的二进制只给种类和大小，不带正文：图片按 ArtifactInfo.Image 另取。种类和清单一样只看文件开头 artifactHeadBytes 字节，
// 清单里是文字的这里一定给正文；开头之后不是合法 UTF-8 的字节换成 U+FFFD。
func ReadArtifact(agyDir, sessionID, name string) (ArtifactContent, error) {
	target, info, err := artifactFile(agyDir, sessionID, name)
	if err != nil {
		return ArtifactContent{}, err
	}
	f, err := os.Open(target)
	if err != nil {
		return ArtifactContent{}, err
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, maxArtifactBytes+1))
	if err != nil {
		return ArtifactContent{}, err
	}
	meta := readArtifactMeta(target + ".metadata.json")
	out := ArtifactContent{Name: name, Summary: strings.TrimSpace(meta.Summary), Size: info.Size()}
	truncated := len(buf) > maxArtifactBytes
	if truncated {
		buf = trimPartialRune(buf[:maxArtifactBytes])
	}
	head := trimPartialRune(buf[:min(len(buf), artifactHeadBytes)])
	if out.Kind = artifactKind(name, head); out.Kind == ArtifactMarkdown || out.Kind == ArtifactText {
		out.Content, out.Truncated = strings.ToValidUTF8(string(buf), "\uFFFD"), truncated
	}
	return out, nil
}

// artifactVersion 是产物文件现在这一份的版本：修改时刻和大小，文件被重写就变。
func artifactVersion(info os.FileInfo) string {
	return strconv.FormatInt(info.ModTime().UnixNano(), 36) + "-" + strconv.FormatInt(info.Size(), 36)
}

// artifactFile 是产物 name 的真实路径：名字合法、在 brain/<sessionID> 里、是普通文件。
func artifactFile(agyDir, sessionID, name string) (string, os.FileInfo, error) {
	if !isVisibleArtifactName(name) || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		return "", nil, errors.New("产物文件名不合法")
	}
	root, ok := resolveBrainDir(agyDir, sessionID)
	if !ok {
		return "", nil, errors.New("找不到会话产物目录")
	}
	return resolveArtifactFile(root, name)
}

// artifactHeadBytes：认种类时看文件开头这么多字节。
const artifactHeadBytes = 4096

// 清单里带的开头一段最多这么多行、这么多字节。
const (
	artifactPreviewLines = 14
	artifactPreviewBytes = 700
)

// artifactPreview 从文字产物的开头 head 里取一小段给清单：去掉开头的空行，最多 artifactPreviewLines 行、
// artifactPreviewBytes 字节，截在整行上；第一行就超长时截在完整的字上。
func artifactPreview(head []byte) string {
	text := strings.TrimLeft(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n")
	var b strings.Builder
	lines := 0
	for line := range strings.Lines(text) {
		if lines == artifactPreviewLines || b.Len()+len(line) > artifactPreviewBytes {
			if lines == 0 {
				b.Write(trimPartialRune([]byte(line)[:artifactPreviewBytes]))
			}
			break
		}
		b.WriteString(line)
		lines++
	}
	return strings.TrimRight(b.String(), "\n ")
}

// readHead 读文件开头 artifactHeadBytes 字节，读不出时为空。
func readHead(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	buf := make([]byte, artifactHeadBytes)
	n, _ := io.ReadFull(f, buf)
	return trimPartialRune(buf[:n])
}

// artifactKind 按内容认产物的种类：先按文件头认图片，再看是不是合法的 UTF-8 文字（带 NUL 的不算），文字里 .md 的算 Markdown。
// head 是文件开头的一段（已截在完整的字上）。
func artifactKind(name string, head []byte) string {
	switch {
	case sessionproto.ImageMime(head) != "":
		return ArtifactImage
	case !utf8.Valid(head) || strings.IndexByte(string(head), 0) >= 0:
		return ArtifactBinary
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown":
		return ArtifactMarkdown
	}
	return ArtifactText
}

// artifactGroup 是产物在界面上归哪一组：带着取图位置的图片、能读成文字的、其余。
func artifactGroup(a ArtifactInfo) string {
	switch {
	case a.Kind == ArtifactImage && a.Image != nil:
		return ArtifactGroupImage
	case a.Kind == ArtifactMarkdown || a.Kind == ArtifactText:
		return ArtifactGroupDocument
	}
	return ArtifactGroupOther
}

// trimPartialRune 去掉 buf 末尾被截断的半个字（最多 3 字节）；末尾本来就是坏字节的不动，留给 utf8.Valid 判成二进制。
func trimPartialRune(buf []byte) []byte {
	for cut := 1; cut <= utf8.UTFMax-1 && cut <= len(buf); cut++ {
		tail := buf[len(buf)-cut:]
		if utf8.RuneStart(tail[0]) {
			if !utf8.FullRune(tail) {
				return buf[:len(buf)-cut]
			}
			return buf
		}
	}
	return buf
}

func isVisibleArtifactName(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".metadata.json") {
		return false
	}
	return name != ".system_generated"
}

func resolveBrainDir(agyDir, sessionID string) (string, bool) {
	sessionID = strings.TrimSpace(sessionID)
	if agyDir == "" || sessionID == "" || filepath.Base(sessionID) != sessionID || strings.ContainsAny(sessionID, `/\`) {
		return "", false
	}
	dir := filepath.Join(agyDir, "brain", sessionID)
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	st, err := os.Stat(real)
	if err != nil || !st.IsDir() {
		return "", false
	}
	return real, true
}

func resolveArtifactFile(realRoot, name string) (string, os.FileInfo, error) {
	cand := filepath.Join(realRoot, name)
	real, err := filepath.EvalSymlinks(cand)
	if err != nil {
		return "", nil, err
	}
	rel, err := filepath.Rel(realRoot, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", nil, errors.New("拒绝访问目录外的符号链接")
	}
	st, err := os.Stat(real)
	if err != nil || !st.Mode().IsRegular() {
		return "", nil, errors.New("产物不是普通文件")
	}
	return real, st, nil
}

func readArtifactMeta(path string) artifactMeta {
	data, err := os.ReadFile(path)
	if err != nil {
		return artifactMeta{}
	}
	var m artifactMeta
	_ = json.Unmarshal(data, &m)
	return m
}
