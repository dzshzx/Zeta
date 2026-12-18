package sessionproto

// ArchiveEntry 是压缩包目录树（files.archive_ls）中的一项。
type ArchiveEntry struct {
	Path           string `json:"path"`
	Dir            bool   `json:"dir,omitempty"`
	Size           int64  `json:"size"`
	CompressedSize int64  `json:"compressed_size,omitempty"`
	Mtime          int64  `json:"mtime,omitempty"`
	Kind           string `json:"kind,omitempty"`
	Mime           string `json:"mime,omitempty"`
}

// ArchiveListing 是 files.archive_ls 的结果：描述压缩包格式与包内条目清单。
type ArchiveListing struct {
	Path      string         `json:"path"`
	Format    string         `json:"format"` // "zip" | "tar.gz" | "tar"
	Total     int            `json:"total"`
	Truncated bool           `json:"truncated,omitempty"`
	Entries   []ArchiveEntry `json:"entries"`
}
