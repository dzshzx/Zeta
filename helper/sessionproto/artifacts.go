package sessionproto

// 产物的种类（ArtifactInfo.Kind、ArtifactContent.Kind、FileStat.Kind），界面按它决定怎么预览；不认识的种类按 ArtifactBinary 处理。
const (
	ArtifactImage    = "image"    // 光栅图片：按 ArtifactInfo.Image 经 sessions.image 取
	ArtifactSVG      = "svg"      // SVG 矢量图
	ArtifactMarkdown = "markdown" // Markdown 文字
	ArtifactText     = "text"     // 别的纯文本
	ArtifactHTML     = "html"     // HTML 网页文档
	ArtifactPDF      = "pdf"      // PDF 文档
	ArtifactAudio    = "audio"    // 音频文件
	ArtifactVideo    = "video"    // 视频文件
	ArtifactCSV      = "csv"      // CSV / TSV 表格文件
	ArtifactArchive  = "archive"  // 压缩包（zip / tar.gz / tgz / tar）
	ArtifactBinary   = "binary"   // 认不出的二进制或其他需下载打开的格式
)

// 产物的分组（ArtifactInfo.Group），界面按它把产物分成几块画，组内保持清单的顺序；不认识的分组按 ArtifactGroupOther 处理。
const (
	ArtifactGroupImage    = "image"    // 带着取图位置（Image）的图片（含 SVG）
	ArtifactGroupDocument = "document" // 可直接阅读或预览的文档：Markdown、纯文本、HTML、PDF
	ArtifactGroupOther    = "other"    // 其余：点击确认下载到本地的文件
)

// ArtifactInfo 是会话的一份产物摘要（conv.artifacts、conv.state.artifacts）。
type ArtifactInfo struct {
	Name       string `json:"name"`
	Path       string `json:"path,omitempty"`
	Kind       string `json:"kind"`
	Group      string `json:"group"` // ArtifactGroup* 之一，核心按种类定
	Summary    string `json:"summary,omitempty"`
	UserFacing bool   `json:"userFacing,omitempty"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
	Size       int64  `json:"size"`
	// Image 是图片产物的位置（Kind 为 image 时才有），写法同聊天条目里会话记录的图。
	Image *ArtifactImageRef `json:"image,omitempty"`
	// Preview 是文字产物开头的一小段（Kind 为 markdown、text 时才有），界面在清单里直接露出来，不用先把整份读一遍。
	Preview string `json:"preview,omitempty"`
}

// ArtifactImageRef 指向一张图片产物，写法同聊天条目里会话记录的图：File、Ref 原样交给 sessions.image。
type ArtifactImageRef struct {
	Kind string `json:"kind"` // 固定为 session
	File string `json:"file"`
	Ref  string `json:"ref"`
}

// ArtifactContent 是单份产物的正文内容（conv.artifact_read）。Content 只在 Kind 是 markdown、text、csv、html 时有。
type ArtifactContent struct {
	Name          string            `json:"name"`
	Path          string            `json:"path,omitempty"`
	Kind          string            `json:"kind"`
	Summary       string            `json:"summary,omitempty"`
	Content       string            `json:"content"`
	Truncated     bool              `json:"truncated,omitempty"`
	Size          int64             `json:"size"`
	ImageVersions map[string]string `json:"image_versions,omitempty"`
}
