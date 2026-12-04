import Foundation

extension Step {
    /// 按文件名或路径的扩展名选对应的 SF Symbols 名字（与核心 helper/transcript/fileicon.go 保持一致）。
    static func fileSymbol(for file: String) -> String {
        if file.isEmpty || file.hasSuffix("/") { return "doc.text" }
        let name = (file as NSString).lastPathComponent.lowercased()
        if codeFileNames.contains(name) { return codeSymbol }
        let ext = (name as NSString).pathExtension
        guard !ext.isEmpty else { return "doc.text" }
        return fileSymbolByExt[ext] ?? "doc.text"
    }

    private static let codeSymbol = "chevron.left.forwardslash.chevron.right"

    private static let codeFileNames: Set<String> = [
        "makefile", "dockerfile", "containerfile", "justfile",
        "jenkinsfile", "gemfile", "podfile", "procfile"
    ]

    private static let fileSymbolByExt: [String: String] = {
        var map: [String: String] = ["pdf": "doc.richtext"]
        let groups: [(String, [String])] = [
            ("photo", ["png", "jpg", "jpeg", "webp", "gif", "bmp", "heic", "avif", "svg", "ico"]),
            ("film", ["mp4", "mov", "mkv", "webm", "avi", "flv", "m4v", "3gp", "wmv", "mpg", "mpeg"]),
            ("music.note", ["mp3", "wav", "flac", "aac", "ogg", "m4a", "opus", "wma", "amr", "aiff", "mid", "midi"]),
            ("doc.zipper", [
                "zip", "tar", "gz", "tgz", "bz2", "xz", "7z", "rar", "zst",
                "apk", "ipa", "msi", "dmg", "deb", "rpm", "cab", "iso"
            ]),
            ("rectangle.on.rectangle", ["pptx", "ppt", "key", "odp"]),
            ("tablecells", ["xlsx", "xls", "csv", "tsv", "ods", "numbers"]),
            (codeSymbol, [
                "go", "kt", "kts", "java", "swift", "py", "js", "mjs", "cjs", "ts", "tsx", "jsx",
                "c", "cc", "cpp", "cxx", "h", "hh", "hpp", "rs", "rb", "php", "sh", "bash", "zsh", "fish",
                "ps1", "bat", "cmd", "sql", "html", "htm", "css", "scss", "sass", "less", "vue", "svelte",
                "dart", "lua", "r", "m", "mm", "zig", "proto", "gradle", "cmake", "json", "jsonc", "jsonl",
                "yaml", "yml", "toml", "xml", "ini", "conf", "cfg", "env", "properties", "plist", "nix",
                "tf", "hcl", "graphql", "gql", "ipynb", "mod", "sum", "lock"
            ])
        ]
        for (symbol, exts) in groups {
            for ext in exts { map[ext] = symbol }
        }
        return map
    }()
}
