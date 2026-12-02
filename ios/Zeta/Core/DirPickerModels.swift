import Foundation

// 远程主机目录选择器的 JSON（hub/mobile/dirs.go）与 POSIX 路径规整工具。

/// device.listdir 返回的一个子文件夹（含指向目录的符号链接）。
struct DirEntry: Decodable, Sendable, Identifiable, Hashable {
    let name: String
    /// 符号链接指向的目标路径；普通文件夹省略。
    let target: String?

    var id: String { name }
    var isHidden: Bool { name.hasPrefix(".") }
    var linkTarget: String { target ?? "" }
}

/// 路径栏下方的快捷入口（默认/家/根 + 最近会话目录最多 6 个）。
struct DirShortcut: Decodable, Sendable, Identifiable, Hashable {
    let kind: String
    let path: String
    /// 最近会话目录的显示名（尾段或重名两段）；固定三项省略，按 kind 取本地文案。
    let label: String?

    var id: String { kind + ":" + path }
    var isRecent: Bool { kind == "recent" }

    var title: String {
        switch kind {
        case "default": String(localized: "默认目录")
        case "home": String(localized: "家目录")
        case "root": String(localized: "根目录")
        default: label.nonEmpty ?? DirPath.lastSegment(path)
        }
    }
}

/// 方法 device.listdir 的结果。
struct DirListReply: Decodable, Sendable {
    let path: String
    let parent: String
    let entries: [DirEntry]
    let total: Int
    let truncated: Bool
    let problemKind: String?
    let problem: String?
    let unreachable: String?
    let off: Bool?
    let shortcuts: [DirShortcut]

    enum CodingKeys: String, CodingKey {
        case path, parent, entries, total, truncated, problem, unreachable, off, shortcuts
        case problemKind = "problem_kind"
    }

    var problemText: String { problem ?? "" }
    var unreachableText: String { unreachable ?? "" }
    var isOff: Bool { off ?? false }
}

/// 方法 device.dirshortcuts 的结果：不连设备立即返回的快捷入口与家/默认目录。
struct DirShortcutsReply: Decodable, Sendable {
    let defaultCwd: String
    let home: String
    let shortcuts: [DirShortcut]

    enum CodingKeys: String, CodingKey {
        case home, shortcuts
        case defaultCwd = "default_cwd"
    }
}

/// 远程 Linux 路径规整（同 hub/dirpicker）：~ 与 ~/ 展开为 home，清理多余斜杠与 ./..。
enum DirPath {
    static func normalize(_ raw: String, home: String) -> String? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        let expanded: String
        if trimmed == "~" {
            guard home.hasPrefix("/") else { return nil }
            expanded = home
        } else if trimmed.hasPrefix("~/") {
            guard home.hasPrefix("/") else { return nil }
            let base = clean(home)
            expanded = (base == "/" ? "" : base) + String(trimmed.dropFirst())
        } else if trimmed.hasPrefix("/") {
            expanded = trimmed
        } else {
            return nil
        }
        return clean(expanded)
    }

    static func clean(_ path: String) -> String {
        var parts: [Substring] = []
        for segment in path.split(separator: "/") {
            if segment == "." {
                continue
            } else if segment == ".." {
                if !parts.isEmpty { parts.removeLast() }
            } else {
                parts.append(segment)
            }
        }
        return "/" + parts.joined(separator: "/")
    }

    static func parent(of path: String) -> String {
        let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.hasPrefix("/") else { return "" }
        let normalized = clean(trimmed)
        if normalized == "/" { return "" }
        let parts = normalized.split(separator: "/").dropLast()
        return "/" + parts.joined(separator: "/")
    }

    static func child(of parent: String, name: String) -> String {
        let base = parent.hasPrefix("/") ? parent : "/"
        return clean(base + "/" + name)
    }

    /// 路径最后一段，用于输入栏上方目录胶囊显示；根目录显示 /。
    static func lastSegment(_ path: String) -> String {
        let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return String(localized: "目录") }
        let normalized = trimmed.hasPrefix("/") ? clean(trimmed) : trimmed
        if normalized == "/" { return "/" }
        return normalized.split(separator: "/").last.map(String.init) ?? "/"
    }
}
