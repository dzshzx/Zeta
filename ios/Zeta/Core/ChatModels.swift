import Foundation

// 聊天页的条目和等你回应的请求（hub/chat/items、helper/prompt、helper/sessionproto 的 JSON）。

struct Item: Decodable, Sendable, Identifiable {
    enum Kind: String, Decodable, Sendable {
        case user, answer, notice, work, thought
        case unknown

        init(from decoder: any Decoder) throws {
            self = Kind(rawValue: try decoder.singleValueContainer().decode(String.self)) ?? .unknown
        }
    }

    let kind: Kind
    let id: String
    let text: String
    let images: [ChatImage]?
    let files: [String]?
    let peer: String?
    let streaming: Bool?
    let error: Bool?
    let steps: [Step]?
    /// 这一轮能改写、重新生成、删除、还原代码（rewindable），能分支（forkable）；操作挂在哪一项下面（roundLast）。
    let rewindable: Bool?
    let forkable: Bool?
    let roundLast: String?

    enum CodingKeys: String, CodingKey {
        case kind, id, text, images, files, peer, streaming, error, steps, rewindable, forkable
        case roundLast = "round_last"
    }

    /// 能拿来查找的字：正文，工作组里是各步的思考、工具名、标题和结果。
    var searchable: String {
        guard let steps else { return text }
        return steps.map {
            [$0.text, $0.name, $0.title ?? "", $0.result].joined(separator: "\n")
        }.joined(separator: "\n")
    }
}

/// 聊天里的一张图（items.Image）：怎么取由 kind 定，image 方法照它取。
struct ChatImage: Decodable, Sendable, Hashable {
    let kind: String
    let key: String?
    let data: String?
    let file: String?
    let ref: String?
    let url: String?
    let original: String?
    /// 会话记录里的图只要缩略图时最长边最多多少像素（同 items.Image.MaxEdge，核心推来的条目里没有）；nil 是原图。
    var maxEdge: Int?

    init(linked url: String) {
        kind = "linked"
        self.url = url
        key = nil
        data = nil
        file = nil
        ref = nil
        original = nil
    }

    /// 同一张图只取一次（同 items.Image.CacheKey）。
    var cacheKey: String {
        switch kind {
        case "inline": "inline:" + (key ?? "")
        case "linked": "linked:" + (url ?? "")
        default: "session:" + (file ?? "") + "#" + (ref ?? "") + (maxEdge.map { "@\($0)" } ?? "")
        }
    }

    /// 网络上的图：取它会把 IP 交给对方，等用户点一下（或设置里开了自动加载）。
    var remote: Bool {
        kind == "linked" && (url?.hasPrefix("https://") == true || url?.hasPrefix("http://") == true)
    }

    var params: [String: any Sendable] {
        [
            "kind": kind, "key": key ?? "", "file": file ?? "", "ref": ref ?? "", "max_edge": maxEdge ?? 0,
            "url": url ?? ""
        ]
    }

    /// 这张会话记录里的图最长边不超过 edge 像素的缩略图（别的种类原样）：和原图分开取、分开缓存。
    func thumbnail(maxEdge edge: Int) -> ChatImage {
        guard kind == "session" else { return self }
        var small = self
        small.maxEdge = edge
        return small
    }
}

struct Step: Decodable, Sendable, Identifiable {
    let kind: String
    let id: String
    let text: String
    let running: Bool
    let seconds: Int?
    let name: String
    let input: JSONValue?
    let status: String
    let result: String
    let images: [ChatImage]?
    let patch: Patch?
    let clipped: Bool?
    /// 这一步起了子代理（发起子代理的工具，或在子代理里跑的技能），点了进子代理页。核心定的。
    let subagent: Bool?
    /// 工具调用的样子，核心按工具名和参数算好、中枢按界面语言出好字的（docs/core.md「工具调用的样子」）：
    /// 图标类别和一行标题。展开后的详情另经 tool.detail 取（ToolDetailBlock）。
    let icon: String?
    let title: String?

    var isThinking: Bool { kind == "thinking" }
    var isRunning: Bool { isThinking ? running : status == "running" }
    var failed: Bool { status == "failed" }

    /// 工具调用的一行标题；核心没给时是工具名。
    var label: String { title.flatMap { $0.isEmpty ? nil : $0 } ?? name }

    /// 图标类别对应的 SF Symbols 名字，认不出的当 wrench。
    var symbol: String { icon.flatMap { Self.symbols[$0] } ?? "wrench.and.screwdriver" }

    private static let symbols: [String: String] = [
        "terminal": "terminal",
        "file": "doc.text",
        "edit": "pencil",
        "search": "magnifyingglass",
        "globe": "globe",
        "agent": "person.2",
        "checklist": "checklist",
        "question": "questionmark.bubble",
        "sparkle": "sparkles",
        "timer": "timer",
        "puzzle": "puzzlepiece.extension",
        "phone": "iphone",
        "tap": "hand.tap",
        "swipe": "hand.draw",
        "link": "link"
    ]

    /// 优先用核心返回的 patch；历史记录里未带 patch 时按编辑/写入工具参数合成对比。
    var effectivePatch: Patch? {
        if let patch, !patch.hunks.isEmpty { return patch }
        guard !failed else { return nil }
        return Patch.synthesize(name: name, input: input)
    }
}

/// 改文件工具给出的改动（items.Patch）。
struct Patch: Decodable, Sendable {
    let created: Bool?
    let hunks: [Hunk]

    struct Hunk: Decodable, Sendable {
        let lines: [Line]
    }

    struct Line: Decodable, Sendable {
        let kind: String
        let text: String
        let old: Int
        let new: Int
    }

    var added: Int { hunks.reduce(0) { $0 + $1.lines.filter { $0.kind == "added" }.count } }
    var removed: Int { hunks.reduce(0) { $0 + $1.lines.filter { $0.kind == "removed" }.count } }

    static func synthesize(name: String, input: JSONValue?) -> Patch? {
        guard let input else { return nil }
        switch name {
        case "edit_file", "replace_file_content", "Edit":
            let oldText = input["Target"]?.string
                ?? input["TargetContent"]?.string
                ?? input["old_string"]?.string
            let newText = input["Replacement"]?.string
                ?? input["ReplacementContent"]?.string
                ?? input["new_string"]?.string
            guard let oldText, let newText else { return nil }
            return Patch(created: false, hunks: [makeHunk(oldText: oldText, newText: newText)])
        case "multi_replace_file_content":
            return synthesizeMulti(
                items: input["ReplacementChunks"]?.array,
                oldKey: "TargetContent",
                newKey: "ReplacementContent"
            )
        case "MultiEdit":
            return synthesizeMulti(items: input["edits"]?.array, oldKey: "old_string", newKey: "new_string")
        case "write_file", "write_to_file", "Write":
            let content = input["Content"]?.string
                ?? input["CodeContent"]?.string
                ?? input["content"]?.string
            guard let content else { return nil }
            let added = content.split(separator: "\n", omittingEmptySubsequences: false).prefix(200).enumerated()
                .map { Line(kind: "added", text: String($0.element), old: 0, new: $0.offset + 1) }
            return Patch(created: true, hunks: [Hunk(lines: added)])
        default:
            return nil
        }
    }

    private static func synthesizeMulti(items: [JSONValue]?, oldKey: String, newKey: String) -> Patch? {
        guard let items else { return nil }
        let hunks = items.compactMap { item -> Hunk? in
            guard let oldText = item[oldKey]?.string,
                  let newText = item[newKey]?.string else { return nil }
            return makeHunk(oldText: oldText, newText: newText)
        }
        return hunks.isEmpty ? nil : Patch(created: false, hunks: hunks)
    }

    private static func makeHunk(oldText: String, newText: String) -> Hunk {
        let removed = oldText.split(separator: "\n", omittingEmptySubsequences: false).enumerated()
            .map { Line(kind: "removed", text: String($0.element), old: $0.offset + 1, new: 0) }
        let added = newText.split(separator: "\n", omittingEmptySubsequences: false).enumerated()
            .map { Line(kind: "added", text: String($0.element), old: 0, new: $0.offset + 1) }
        return Hunk(lines: removed + added)
    }
}

struct Prompt: Decodable, Sendable, Identifiable {
    let kind: String
    let requestID: String
    let toolName: String?
    let input: JSONValue?
    let questions: [Question]?
    let suggestions: [JSONValue]?
    let suggestionLines: [String]?
    let reason: String?
    let agentLabel: String?
    let isPlan: Bool?
    let server: String?
    let message: String?
    let url: String?
    let fields: [Field]?
    /// 要批准的这次工具调用的一行标题（同 Step.title，核心算、中枢按界面语言出字）。
    let title: String?

    var id: String { requestID }
    /// 工具确认里说的是哪个工具：核心给的标题，没有时是工具名。
    var toolLabel: String { title.flatMap { $0.isEmpty ? nil : $0 } ?? toolName ?? "" }
    var isPermission: Bool { kind == "permission" }
    /// 普通的工具确认（不是提问、计划审批、MCP 表单）：通知上能直接允许、拒绝。
    var isToolConfirmation: Bool { isPermission && (questions ?? []).isEmpty && isPlan != true }

    enum CodingKeys: String, CodingKey {
        case kind, input, questions, suggestions, reason, server, message, url, fields, title
        case requestID = "request_id"
        case toolName = "tool_name"
        case suggestionLines = "suggestion_lines"
        case agentLabel = "agent_label"
        case isPlan = "is_plan"
    }
}

struct Question: Decodable, Sendable, Hashable {
    let question: String
    let header: String
    let options: [Option]
    let multiSelect: Bool?
    let takesNotes: Bool?

    struct Option: Decodable, Sendable, Hashable {
        let label: String
        let description: String
        let preview: String?
    }

    enum CodingKeys: String, CodingKey {
        case question, header, options
        case multiSelect = "multi_select"
        case takesNotes = "takes_notes"
    }
}

/// MCP 表单的一项（prompt.Field）。
struct Field: Decodable, Sendable, Hashable {
    let key: String
    let title: String
    let description: String?
    let required: Bool?
    let kind: String
    let choices: [Choice]?
    let `default`: [String]?
    let format: String?

    struct Choice: Decodable, Sendable, Hashable {
        let value: String
        let label: String
    }
}

/// 会话被别处占着时那个进程的样子（sessionproto.Occupancy）。
struct Occupancy: Decodable, Sendable, Hashable {
    let status: String?
    let waitingFor: String?
    let handsOver: Bool
    let app: String?
    let device: String?
    let local: Bool?

    enum CodingKeys: String, CodingKey {
        case status, app, device, local
        case waitingFor = "waiting_for"
        case handsOver = "hands_over"
    }
}

/// codechanges 的结果：还原代码会动到的文件。
struct CodeChanges: Decodable, Sendable {
    let files: [String]
    let insertions: Int
    let deletions: Int
}

/// image 的结果。
struct Picture: Decodable, Sendable {
    let data: String
}

/// elicit 的结果：表单不对的各项。
struct Elicited: Decodable, Sendable {
    let problems: [String: String]?
}

extension AppModel {
    /// 把自己发过的一条消息收藏为常用指令（同桌面版的 saveMessage）：经输入栏的 prompts.add，同样的内容不再存，
    /// 答的是 toast 里写的一句。常用指令的管理在输入栏那边。
    func saveAsPrompt(_ text: String) async -> String {
        do {
            _ = try editPrompts("prompts.add", ["text": text, "dedupe": true])
            return String(localized: "已收藏为常用指令")
        } catch {
            return error.localizedDescription
        }
    }
}
