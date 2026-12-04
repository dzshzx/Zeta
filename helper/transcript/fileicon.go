package transcript

import (
	"path"
	"strings"
)

// FileIcon 按文件名或路径的扩展名返回对应的图标类别；目录路径（以 / 或 \ 结尾）或未分类的返回 IconFile。
func FileIcon(file string) ToolIcon {
	if file == "" || strings.HasSuffix(file, "/") || strings.HasSuffix(file, `\`) {
		return IconFile
	}
	name := strings.ToLower(file[strings.LastIndexAny(file, `/\`)+1:])
	if icon, ok := fileIconByName[name]; ok {
		return icon
	}
	if icon, ok := fileIconByExt[path.Ext(name)]; ok {
		return icon
	}
	return IconFile
}

var fileIconByName = map[string]ToolIcon{
	"makefile":      IconCode,
	"dockerfile":    IconCode,
	"containerfile": IconCode,
	"justfile":      IconCode,
	"jenkinsfile":   IconCode,
	"gemfile":       IconCode,
	"podfile":       IconCode,
	"procfile":      IconCode,
}

var fileIconByExt = map[string]ToolIcon{
	// 图片
	".png":  IconImage,
	".jpg":  IconImage,
	".jpeg": IconImage,
	".webp": IconImage,
	".gif":  IconImage,
	".bmp":  IconImage,
	".heic": IconImage,
	".avif": IconImage,
	".svg":  IconImage,
	".ico":  IconImage,
	// 视频
	".mp4":  IconVideo,
	".mov":  IconVideo,
	".mkv":  IconVideo,
	".webm": IconVideo,
	".avi":  IconVideo,
	".flv":  IconVideo,
	".m4v":  IconVideo,
	".3gp":  IconVideo,
	".wmv":  IconVideo,
	".mpg":  IconVideo,
	".mpeg": IconVideo,
	// 音频
	".mp3":  IconAudio,
	".wav":  IconAudio,
	".flac": IconAudio,
	".aac":  IconAudio,
	".ogg":  IconAudio,
	".m4a":  IconAudio,
	".opus": IconAudio,
	".wma":  IconAudio,
	".amr":  IconAudio,
	".aiff": IconAudio,
	".mid":  IconAudio,
	".midi": IconAudio,
	// PDF
	".pdf": IconPdf,
	// 压缩包与安装包
	".zip": IconArchive,
	".tar": IconArchive,
	".gz":  IconArchive,
	".tgz": IconArchive,
	".bz2": IconArchive,
	".xz":  IconArchive,
	".7z":  IconArchive,
	".rar": IconArchive,
	".zst": IconArchive,
	".apk": IconArchive,
	".ipa": IconArchive,
	".msi": IconArchive,
	".dmg": IconArchive,
	".deb": IconArchive,
	".rpm": IconArchive,
	".cab": IconArchive,
	".iso": IconArchive,
	// 演示文稿
	".pptx": IconSlide,
	".ppt":  IconSlide,
	".key":  IconSlide,
	".odp":  IconSlide,
	// 表格
	".xlsx":    IconSheet,
	".xls":     IconSheet,
	".csv":     IconSheet,
	".tsv":     IconSheet,
	".ods":     IconSheet,
	".numbers": IconSheet,
	// 代码与配置
	".go":         IconCode,
	".kt":         IconCode,
	".kts":        IconCode,
	".java":       IconCode,
	".swift":      IconCode,
	".py":         IconCode,
	".js":         IconCode,
	".mjs":        IconCode,
	".cjs":        IconCode,
	".ts":         IconCode,
	".tsx":        IconCode,
	".jsx":        IconCode,
	".c":          IconCode,
	".cc":         IconCode,
	".cpp":        IconCode,
	".cxx":        IconCode,
	".h":          IconCode,
	".hh":         IconCode,
	".hpp":        IconCode,
	".rs":         IconCode,
	".rb":         IconCode,
	".php":        IconCode,
	".sh":         IconCode,
	".bash":       IconCode,
	".zsh":        IconCode,
	".fish":       IconCode,
	".ps1":        IconCode,
	".bat":        IconCode,
	".cmd":        IconCode,
	".sql":        IconCode,
	".html":       IconCode,
	".htm":        IconCode,
	".css":        IconCode,
	".scss":       IconCode,
	".sass":       IconCode,
	".less":       IconCode,
	".vue":        IconCode,
	".svelte":     IconCode,
	".dart":       IconCode,
	".lua":        IconCode,
	".r":          IconCode,
	".m":          IconCode,
	".mm":         IconCode,
	".zig":        IconCode,
	".proto":      IconCode,
	".gradle":     IconCode,
	".cmake":      IconCode,
	".json":       IconCode,
	".jsonc":      IconCode,
	".jsonl":      IconCode,
	".yaml":       IconCode,
	".yml":        IconCode,
	".toml":       IconCode,
	".xml":        IconCode,
	".ini":        IconCode,
	".conf":       IconCode,
	".cfg":        IconCode,
	".env":        IconCode,
	".properties": IconCode,
	".plist":      IconCode,
	".nix":        IconCode,
	".tf":         IconCode,
	".hcl":        IconCode,
	".graphql":    IconCode,
	".gql":        IconCode,
	".ipynb":      IconCode,
	".mod":        IconCode,
	".sum":        IconCode,
	".lock":       IconCode,
}
