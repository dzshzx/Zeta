package agystore

import (
	"bufio"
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

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	maxArtifactBytes     = 512 * 1024
	maxArtifactHTMLBytes = 4 * 1024 * 1024
)

// ArtifactImagePrefix 是图片产物在 sessions.image 里的位置前缀，后面跟产物文件名，再跟「/」和这份文件的版本（artifactVersion）。
// 界面按位置缓存取到的图，产物被重写后版本变了、位置跟着变，界面才会重新取；取图时只看文件名，版本可以不带。
const ArtifactImagePrefix = "agy-artifact:"

// 产物协议视图类型与 helper/sessionproto 共用。
type (
	ArtifactInfo     = sessionproto.ArtifactInfo
	ArtifactImageRef = sessionproto.ArtifactImageRef
	ArtifactContent  = sessionproto.ArtifactContent
)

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

type artifactHead struct {
	size    int64
	modTime time.Time
	kind    string
	preview string
}

const maxArtifactHeads = 1024

func (r *ArtifactReader) head(path, name string, info os.FileInfo) artifactHead {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := path + "\x00" + name
	if h, ok := r.heads[key]; ok && h.size == info.Size() && h.modTime.Equal(info.ModTime()) {
		return h
	}
	head := readHead(path)
	h := artifactHead{size: info.Size(), modTime: info.ModTime(), kind: artifactKind(name, head)}
	switch h.kind {
	case sessionproto.ArtifactMarkdown, sessionproto.ArtifactText, sessionproto.ArtifactCSV:
		h.preview = artifactPreview(head)
	case sessionproto.ArtifactHTML:
		h.preview = sessionproto.ExtractHTMLTitle(head)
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
			Path:       target,
			Kind:       head.kind,
			Summary:    strings.TrimSpace(meta.Summary),
			UserFacing: meta.UserFacing,
			UpdatedAt:  strings.TrimSpace(meta.UpdatedAt),
			Size:       info.Size(),
			Preview:    head.preview,
		}
		if item.Kind == sessionproto.ArtifactImage || item.Kind == sessionproto.ArtifactSVG {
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

// ReadArtifact 读取单份文字或 HTML 产物，拒绝路径穿越与指向 brain/<sessionID> 之外的符号链接，
// Markdown/纯文本/CSV 最多读取 512 KiB，HTML 最多读取 4 MiB（截在完整的字上）。
// 图片、SVG、PDF、音视频、压缩包和认不出的二进制只给种类和大小，不带正文：图片/SVG 按 ArtifactInfo.Image 另取，其余按 Path 流式下载。
func ReadArtifact(agyDir, sessionID, name string) (ArtifactContent, error) {
	return ReadArtifactWithContext(agyDir, sessionID, name, "", "")
}

// ReadArtifactWithContext 同 ReadArtifact，并为 Markdown 产物结合产物目录、对话 cwd 与 home 改写本地文件链接、
// 嵌入式本地图片（光栅与 SVG）及交互小网页标记，同时在 ImageVersions 中填入本地图片的磁盘版本串。
func ReadArtifactWithContext(agyDir, sessionID, name, cwd, home string) (ArtifactContent, error) {
	target, info, err := artifactFile(agyDir, sessionID, name)
	if err != nil {
		return ArtifactContent{}, err
	}
	f, err := os.Open(target)
	if err != nil {
		return ArtifactContent{}, err
	}
	defer f.Close()
	reader := bufio.NewReaderSize(f, artifactHeadBytes)
	head, err := reader.Peek(artifactHeadBytes)
	if err != nil && err != io.EOF {
		return ArtifactContent{}, err
	}
	kind := artifactKind(name, fsutil.TrimPartialRune(head))
	meta := readArtifactMeta(target + ".metadata.json")
	out := ArtifactContent{Name: name, Path: target, Kind: kind, Summary: strings.TrimSpace(meta.Summary), Size: info.Size()}
	var limit int64
	switch kind {
	case sessionproto.ArtifactMarkdown, sessionproto.ArtifactText, sessionproto.ArtifactCSV:
		limit = maxArtifactBytes
	case sessionproto.ArtifactHTML:
		limit = maxArtifactHTMLBytes
	default:
		return out, nil
	}
	buf, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return ArtifactContent{}, err
	}
	truncated := int64(len(buf)) > limit
	if truncated {
		buf = fsutil.TrimPartialRune(buf[:limit])
	}
	out.Content, out.Truncated = strings.ToValidUTF8(string(buf), "\uFFFD"), truncated
	if kind == sessionproto.ArtifactMarkdown {
		artifactDir := filepath.Dir(target)
		stat := func(p string) (bool, string) {
			st := fsutil.StatFile(p)
			if !st.Exists || !st.Regular {
				return false, ""
			}
			return true, sessionproto.FormatFileVersion(st.MtimeNs, st.Size)
		}
		out.Content, out.ImageVersions = sessionproto.RewriteArtifactMarkdown(out.Content, artifactDir, cwd, home, stat)
	}
	return out, nil
}

func artifactVersion(info os.FileInfo) string {
	return strconv.FormatInt(info.ModTime().UnixNano(), 36) + "-" + strconv.FormatInt(info.Size(), 36)
}

func artifactFile(agyDir, sessionID, name string) (string, os.FileInfo, error) {
	if !isVisibleArtifactName(name) || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		return "", nil, errors.New("产物文件名不合法")
	}
	root, ok := resolveBrainDir(agyDir, sessionID)
	if !ok {
		return "", nil, errors.New("找不到对话产物目录")
	}
	return resolveArtifactFile(root, name)
}

const artifactHeadBytes = 4096

const (
	artifactPreviewLines = 14
	artifactPreviewBytes = 700
)

func artifactPreview(head []byte) string {
	text := strings.TrimLeft(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n")
	var b strings.Builder
	lines := 0
	for line := range strings.Lines(text) {
		if lines == artifactPreviewLines || b.Len()+len(line) > artifactPreviewBytes {
			if lines == 0 {
				b.Write(fsutil.TrimPartialRune([]byte(line)[:artifactPreviewBytes]))
			}
			break
		}
		b.WriteString(line)
		lines++
	}
	return strings.TrimRight(b.String(), "\n ")
}

func readHead(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	buf := make([]byte, artifactHeadBytes)
	n, _ := io.ReadFull(f, buf)
	return fsutil.TrimPartialRune(buf[:n])
}

func artifactKind(name string, head []byte) string {
	kind, _ := sessionproto.ClassifyFile(name, head)
	return kind
}

func artifactGroup(a ArtifactInfo) string {
	switch {
	case (a.Kind == sessionproto.ArtifactImage || a.Kind == sessionproto.ArtifactSVG) && a.Image != nil:
		return sessionproto.ArtifactGroupImage
	case a.Kind == sessionproto.ArtifactMarkdown || a.Kind == sessionproto.ArtifactText ||
		a.Kind == sessionproto.ArtifactCSV || a.Kind == sessionproto.ArtifactHTML || a.Kind == sessionproto.ArtifactPDF:
		return sessionproto.ArtifactGroupDocument
	}
	return sessionproto.ArtifactGroupOther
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
