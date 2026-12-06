import Foundation

// 远程主机目录选择器的 JSON（hub/mobile/dirs.go）与显示辅助。

/// 目录选择器返回的一个子文件夹（含指向目录的符号链接）。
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

/// dirpicker.open、dirpicker.go、dirpicker.confirm 的统一快照应答。
struct DirPickerSnapshot: Decodable, Sendable {
    let pickerID: String
    let stateSeq: UInt64
    let stale: Bool?
    let closed: Bool?
    let path: String
    let parent: String
    let input: String
    let status: String
    let loading: Bool
    let checking: Bool
    let entries: [DirEntry]
    let total: Int
    let truncated: Bool
    let problemKind: String?
    let problem: String?
    let unreachable: String?
    let shortcuts: [DirShortcut]
    let canConfirm: Bool
    let confirmOutcome: String?
    let confirmPath: String?
    let uncheckedReason: String?
    let off: Bool?

    enum CodingKeys: String, CodingKey {
        case stale, closed, path, parent, input, status, loading, checking
        case entries, total, truncated, problem, unreachable, shortcuts, off
        case pickerID = "picker_id"
        case stateSeq = "state_seq"
        case problemKind = "problem_kind"
        case canConfirm = "can_confirm"
        case confirmOutcome = "confirm_outcome"
        case confirmPath = "confirm_path"
        case uncheckedReason = "unchecked_reason"
    }

    var isStale: Bool { stale ?? false }
    var isClosed: Bool { closed ?? false }
    var problemText: String { problem ?? "" }
    var unreachableText: String { unreachable ?? "" }
}

/// 路径显示辅助（输入栏目录胶囊等使用）。
enum DirPath {
    /// 路径最后一段，用于输入栏上方目录胶囊显示；根目录显示 /。
    static func lastSegment(_ path: String) -> String {
        let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return String(localized: "目录") }
        let normalized = trimmed.hasPrefix("/") ? clean(trimmed) : trimmed
        if normalized == "/" { return "/" }
        return normalized.split(separator: "/").last.map(String.init) ?? "/"
    }

    private static func clean(_ path: String) -> String {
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
}
