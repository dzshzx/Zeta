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
    var text: String
    let images: [ChatImage]?
    let files: [String]?
    let peer: String?
    let streaming: Bool?
    let error: Bool?
    var steps: [Step]?
    /// 这一轮能改写、重新生成、删除、还原代码（rewindable），能分支（forkable）；操作挂在哪一项下面（roundLast）。
    let rewindable: Bool?
    let forkable: Bool?
    let roundLast: String?
    /// 回答定稿后核心拆解好的 Markdown 图片（展示正文与按空行分组的图片列表）；无图时为 nil。
    let answerImages: AnswerImages?
    /// 回答或思考定稿后经核心改写 conversation:// 链接得到的展示正文；无改写时为 nil。
    let renderedText: String?
    /// 回答或思考定稿后识别出的 conversation:// 会话引用及存在性标记。
    let conversationLinks: [ConversationLink]?

    enum CodingKeys: String, CodingKey {
        case kind, id, text, images, files, peer, streaming, error, steps, rewindable, forkable
        case roundLast = "round_last"
        case answerImages = "answer_images"
        case renderedText = "rendered_text"
        case conversationLinks = "conversation_links"
    }

    /// 回答或思考在界面上排版的正文：优先使用核心改写链接后的正文，其次使用拆出的 Markdown 图片去图后正文，否则返回原正文。
    var displayText: String {
        if let renderedText, !renderedText.isEmpty {
            return renderedText
        }
        return answerImages?.text ?? text
    }

    /// 能拿来查找的字：正文，工作组里是各步的思考、工具名、标题、参数里的文字（命令、路径……）和结果。
    var searchable: String {
        guard let steps else { return text }
        return steps.map {
            ([$0.text, $0.name, $0.title ?? ""] + ($0.input?.texts ?? []) + [$0.result]).joined(separator: "\n")
        }.joined(separator: "\n")
    }

    /// 套上单条流式文本/思考追加增量；条目编号、种类或思考步骤不匹配时返回 nil。
    func appending(_ append: ItemAppend) -> Item? {
        guard id == append.id else { return nil }
        var copy = self
        if let stepID = append.stepID, !stepID.isEmpty {
            guard kind == .work, var list = copy.steps,
                  let idx = list.lastIndex(where: { $0.id == stepID }),
                  list[idx].kind == "thinking" else { return nil }
            list[idx].text += append.text
            copy.steps = list
            return copy
        }
        guard kind == .answer || kind == .thought else { return nil }
        copy.text += append.text
        return copy
    }

    /// 套上工作组单步增量（step_patch）；条目不是工作组、编号不匹配或更新下标越界时返回 nil。
    func patchingSteps(_ patch: StepPatch) -> Item? {
        guard kind == .work, id == patch.id else { return nil }
        var list = steps ?? []
        let updates = patch.updates ?? []
        guard updates.allSatisfy({ list.indices.contains($0.index) }) else { return nil }
        for update in updates {
            list[update.index] = update.step
        }
        if let appended = patch.append, !appended.isEmpty {
            list.append(contentsOf: appended)
        }
        var copy = self
        copy.steps = list
        return copy
    }
}

struct Step: Decodable, Sendable, Identifiable {
    let kind: String
    let id: String
    var text: String
    let running: Bool
    let seconds: Int?
    let name: String
    let input: JSONValue?
    let status: String
    let result: String
    let images: [ChatImage]?
    /// 改文件的工具改了什么、怎么画：中枢转来的核心算好的 diff。
    let diff: FileDiff?
    let clipped: Bool?
    /// 这一步起了子代理（发起子代理的工具，或在子代理里跑的技能），点了进子代理页。核心定的。
    let subagent: Bool?
    /// 工具调用开始和结束的时刻（Unix 毫秒），没记录或尚未结束时为 nil。
    let startedAt: Int64?
    let endedAt: Int64?
    /// 工具调用的样子，核心按工具名和参数算好、中枢按界面语言出好字的（docs/core.md「工具调用的样子」）：
    /// 图标类别和一行标题。展开后的详情另经 tool.detail 取（ToolDetailBlock）。
    let icon: String?
    let title: String?
    /// 读写文件工具操作的文件路径（Read、Write、Edit、MultiEdit 等），别的不填。
    let path: String?
    let hasDetail: Bool?

    enum CodingKeys: String, CodingKey {
        case kind, id, text, running, seconds, name, input, status, result, images, diff, clipped, subagent
        case startedAt = "started_at"
        case endedAt = "ended_at"
        case icon, title, path
        case hasDetail = "has_detail"
    }

    var isThinking: Bool { kind == "thinking" }
    var isRunning: Bool { isThinking ? running : status == "running" }
    var failed: Bool { status == "failed" }
    var hasExpandableContent: Bool {
        diff != nil || hasDetail == true || input != nil ||
            !result.isEmpty || filePath != nil || !(images ?? []).isEmpty
    }

    /// 工具调用的已执行或总耗时；还在跑时算到 now，已完成时算到 endedAt，缺少起止时刻时为 nil。
    func elapsed(now: Date) -> Duration? {
        guard !isThinking, let start = startedAt, start > 0 else { return nil }
        if isRunning {
            let nowMs = Int64(now.timeIntervalSince1970 * 1000)
            return .milliseconds(max(nowMs - start, 0))
        }
        guard let end = endedAt, end >= start else { return nil }
        return .milliseconds(end - start)
    }

    /// 这一步关联的文件路径：优先核心 Look 下发的路径，旧核心没带时回退到改动里的路径。
    var filePath: String? { path.nonEmpty ?? diff?.path.nonEmpty }

    /// 工具调用的一行标题；核心没给时是工具名。
    var label: String { title.nonEmpty ?? name }

    /// 图标类别对应的 SF Symbols 名字，认不出的当 wrench。
    var symbol: String { icon.flatMap { Self.symbols[$0] } ?? "wrench.and.screwdriver" }

    static let symbols: [String: String] = [
        "terminal": "terminal",
        "file": "doc.text",
        "image": "photo",
        "video": "film",
        "audio": "music.note",
        "code": "chevron.left.forwardslash.chevron.right",
        "sheet": "tablecells",
        "slide": "rectangle.on.rectangle",
        "pdf": "doc.richtext",
        "archive": "doc.zipper",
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
}

/// 改文件的工具这一步改了什么（items.Diff）：核心按工具名和参数算好的，照着画、不认工具名。
/// created 是画成新文件，overwrite 是整份重写了已有的文件，都不是时是改了其中几处；numbered 是行号是文件里的真实行号
/// （为假时不显示行号）；truncated 是参数被截断过、对比只到截断处；replaceAll 是所有相同的片段都换了。
struct FileDiff: Decodable, Sendable {
    let path: String?
    let created: Bool?
    let overwrite: Bool?
    let numbered: Bool?
    let truncated: Bool?
    let replaceAll: Bool?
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

    enum CodingKeys: String, CodingKey {
        case path, created, overwrite, numbered, truncated, hunks
        case replaceAll = "replace_all"
    }

    var added: Int { hunks.reduce(0) { $0 + $1.lines.filter { $0.kind == "added" }.count } }
    var removed: Int { hunks.reduce(0) { $0 + $1.lines.filter { $0.kind == "removed" }.count } }

    /// 改动方式的说明；普通的改动没有。
    var label: String? {
        if created == true { return String(localized: "新文件") }
        if overwrite == true { return String(localized: "整份重写") }
        if replaceAll == true { return String(localized: "全部替换") }
        return nil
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
    let noClarify: Bool?
    let server: String?
    let message: String?
    let url: String?
    let fields: [Field]?
    /// 要批准的这次工具调用的一行标题（同 Step.title，核心算、中枢按界面语言出字）。
    let title: String?
    let hasDetail: Bool?

    var id: String { requestID }
    /// 工具确认里说的是哪个工具：核心给的标题，没有时是工具名。
    var toolLabel: String { title.nonEmpty ?? toolName ?? "" }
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
        case noClarify = "no_clarify"
        case hasDetail = "has_detail"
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
        let title: String?
        let detail: String?
        let recommended: Bool?

        var displayTitle: String { title.nonEmpty ?? label }
        var displayDetail: String { detail.nonEmpty ?? description }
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
    let harness: String?
    let device: String?
    let local: Bool?

    enum CodingKeys: String, CodingKey {
        case status, app, harness, device, local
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

/// 把 Markdown 里的 `file://` 链接还原成主机上的文件路径，去掉 `#L10-L20` 锚点与查询参数并解码百分号编码。
/// 不是 `file://` 链接或路径为空时返回 nil。
func fileURLPath(_ url: URL) -> String? {
    guard url.scheme?.lowercased() == "file" else { return nil }
    let host = url.host(percentEncoded: false) ?? ""
    var path = url.path(percentEncoded: false)
    if !host.isEmpty && host.lowercased() != "localhost" {
        guard !path.isEmpty else { return nil }
        path = "//\(host)\(path)"
    } else if isWindowsDriveFilePath(path) {
        path = String(path.dropFirst())
    }
    return path.isEmpty ? nil : path
}

private func isWindowsDriveFilePath(_ path: String) -> Bool {
    let chars = Array(path)
    guard chars.count >= 3, chars[0] == "/", chars[2] == ":" else { return false }
    guard chars[1].isASCII && chars[1].isLetter else { return false }
    return chars.count == 3 || chars[3] == "/"
}
