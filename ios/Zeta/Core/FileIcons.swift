import Foundation

extension Step {
    /// 按文件名或路径的扩展名选对应的 SF Symbols 名字（与核心 helper/transcript/fileicon.go 保持一致）。
    static func fileSymbol(for file: String) -> String {
        let kind = fileIconKind(for: file)
        return symbols[kind] ?? "doc.text"
    }

    private static func fileIconKind(for file: String) -> String {
        if file.isEmpty || file.hasSuffix("/") || file.hasSuffix("\\") { return "file" }
        let base: Substring
        if let sep = file.lastIndex(where: { $0 == "/" || $0 == "\\" }) {
            base = file[file.index(after: sep)...]
        } else {
            base = file[...]
        }
        if let dot = base.lastIndex(of: ".") {
            let ext = base[base.index(after: dot)...].lowercased()
            if let kind = fileKindByExt[ext] { return kind }
        }
        return codeFileNames.contains(base.lowercased()) ? "code" : "file"
    }

    private static let codeFileNames: Set<String> = [
        "makefile", "dockerfile", "containerfile", "justfile",
        "jenkinsfile", "gemfile", "podfile", "procfile"
    ]

    private static let fileKindByExt: [String: String] = {
        var map: [String: String] = ["pdf": "pdf"]
        let groups: [(String, [String])] = [
            ("image", ["png", "jpg", "jpeg", "webp", "gif", "bmp", "heic", "avif", "svg", "ico"]),
            ("video", ["mp4", "mov", "mkv", "webm", "avi", "flv", "m4v", "3gp", "wmv", "mpg", "mpeg"]),
            ("audio", ["mp3", "wav", "flac", "aac", "ogg", "m4a", "opus", "wma", "amr", "aiff", "mid", "midi"]),
            ("archive", [
                "zip", "tar", "gz", "tgz", "bz2", "xz", "7z", "rar", "zst",
                "apk", "ipa", "msi", "dmg", "deb", "rpm", "cab", "iso"
            ]),
            ("slide", ["pptx", "ppt", "key", "odp"]),
            ("sheet", ["xlsx", "xls", "csv", "tsv", "ods", "numbers"]),
            ("code", [
                "go", "kt", "kts", "java", "swift", "py", "js", "mjs", "cjs", "ts", "tsx", "jsx",
                "c", "cc", "cpp", "cxx", "h", "hh", "hpp", "rs", "rb", "php", "sh", "bash", "zsh", "fish",
                "ps1", "bat", "cmd", "sql", "html", "htm", "css", "scss", "sass", "less", "vue", "svelte",
                "dart", "lua", "r", "m", "mm", "zig", "proto", "gradle", "cmake", "json", "jsonc", "jsonl",
                "yaml", "yml", "toml", "xml", "ini", "conf", "cfg", "env", "properties", "plist", "nix",
                "tf", "hcl", "graphql", "gql", "ipynb", "mod", "sum", "lock"
            ])
        ]
        for (kind, exts) in groups {
            for ext in exts { map[ext] = kind }
        }
        return map
    }()
}
