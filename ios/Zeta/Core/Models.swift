import Foundation

// 核心交来的 JSON（hub/mobile 的 State、chat/items、helper/prompt）。不用 convertFromSnakeCase：
// 它连工具参数这类字典里的键也改写，带下划线的字段各自写 CodingKeys。

/// 全量状态快照（state.delta 在 full 为真时的 state 字段，以及应用增量后的本地状态）。
struct CoreState: Sendable {
    var seq: UInt64 = 0
    var devices: [Device] = []
    var localName = ""
    var busySendMode = ""
    var listed = ""
    var backend = ""
    var sessions: [SessionRow] = []
    var problem = ""
    var foregroundConvID = ""
    var conversations: [ChatState] = []
    var side = Side()

    static let empty = CoreState()

    /// 当前聊天窗格看着的前台对话；没有前台对话或不在活跃对话表里时为 nil。
    func foregroundChat() -> ChatState? {
        guard !foregroundConvID.isEmpty else { return nil }
        return conversations.first { $0.convID == foregroundConvID }
    }

    /// 按对话编号查找活跃对话；找不到时为 nil。
    func conversation(id: String) -> ChatState? {
        guard !id.isEmpty else { return nil }
        return conversations.first { $0.convID == id }
    }
}

extension CoreState: Decodable {
    enum CodingKeys: String, CodingKey {
        case seq, devices, listed, backend, sessions, problem, conversations, side
        case localName = "local_name"
        case busySendMode = "busy_send_mode"
        case foregroundConvID = "foreground_conv_id"
    }

    init(from decoder: any Decoder) throws {
        let box = try decoder.container(keyedBy: CodingKeys.self)
        seq = try box.decodeOr(.seq, default: 0)
        devices = try box.decodeOr(.devices, default: [])
        localName = try box.decodeOr(.localName, default: "")
        busySendMode = try box.decodeOr(.busySendMode, default: "")
        listed = try box.decodeOr(.listed, default: "")
        backend = try box.decodeOr(.backend, default: "")
        sessions = try box.decodeOr(.sessions, default: [])
        problem = try box.decodeOr(.problem, default: "")
        foregroundConvID = try box.decodeOr(.foregroundConvID, default: "")
        conversations = try box.decodeOr(.conversations, default: [])
        side = try box.decodeOr(.side, default: Side())
    }
}

private extension KeyedDecodingContainer {
    func decodeOr<T: Decodable>(_ key: Key, default value: T) throws -> T {
        try decodeIfPresent(T.self, forKey: key) ?? value
    }
}

struct Device: Decodable, Sendable, Identifiable, Hashable {
    let id: String
    let name: String
    let target: String
    let home: String
    let off: Bool
    let fingerprint: String
    /// 这台设备是否依赖手机本机 Debian 环境；旧中枢没有时为 false。
    private let rawNeedsDebian: Bool?
    /// 这台的工具描述（叫法已按界面语言说好）；旧中枢没有时为 nil
    let harnesses: [HarnessInfo]?

    var needsDebian: Bool { rawNeedsDebian ?? false }

    enum CodingKeys: String, CodingKey {
        case id, name, target, home, off, fingerprint, harnesses
        case rawNeedsDebian = "needs_debian"
    }
}

struct SessionRow: Decodable, Sendable, Hashable {
    let backend: String
    let id: String
    let title: String
    let place: String
    let updated: Int64
    let pinned: Bool
    let external: Bool
    let ended: Bool
    let archived: Bool
    let activity: String
    let tasks: Int
    let snippet: String
    private let rawDraft: String?
    private let rawHarness: String?

    enum CodingKeys: String, CodingKey {
        case backend, id, title, place, updated, pinned, external, ended, archived, activity, tasks, snippet
        case rawDraft = "draft"
        case rawHarness = "harness"
    }

    /// 存着的没发出的草稿的一行预览，没有时为空。
    var draft: String { rawDraft ?? "" }
    /// 会话所属的工具，没写时是默认工具。
    var harness: String { Harness.named(rawHarness) }
    /// 在各台设备之间不重的键。
    var key: String { backend + "/" + id }
    var updatedAt: Date { Date(timeIntervalSince1970: TimeInterval(updated) / 1000) }
    /// 结束或归档前需要二次确认：正在进行（回答中、等待确认或有后台任务）或在别处运行。
    var endNeedsConfirm: Bool {
        external || activity == "waiting" || activity == "answering" || activity == "background" || tasks > 0
    }
}

struct ChatState: Decodable, Sendable {
    let convID: String?
    let backend: String
    let session: String
    let title: String
    let device: String
    let cwd: String
    let off: Bool?
    let opening: Bool
    let problem: String
    let linkProblem: String
    let connected: Bool
    let busy: Bool
    let blocked: Bool
    let status: String
    let model: String
    let earlier: Int
    private var rawPrompts: [Prompt]?
    private var rawItems: [ItemsChange]?
    var composer: ComposerState?

    private var rawTasks: [TaskInfo]?
    private var rawTodos: [Todo]?
    var artifacts: [ArtifactInfo]?
    var swarm: SwarmState?
    var agentTree: ChatAgentTree?
    private let rawActiveTasks: Int?
    private let rawWatchedRev: UInt64?
    let process: Bool
    private var rawFinished: [String]?
    private let rawHarness: String?
    let canSwitchHarness: Bool?
    // 聊天页的操作要的（ChatModels.swift）；旧核心没有时为 nil
    let canRewind: Bool?
    let rewinding: Bool?
    let earlierLoading: Bool?
    let occupant: Occupancy?
    let handing: Bool?
    let handoffProblem: String?
    var handoff: HandoffCard?
    let autoImages: Bool?
    /// 「更多」菜单里「复制会话链接」放进剪贴板的文字（中枢按对话状态给的）；还没有会话号的空白新对话和旧核心没有。
    let sessionLink: String?
    /// 撤回放回输入框、还没取走的那条；换了一条时输入栏调 composer.take_recalled 取进来。
    let recalled: RecalledMessage?

    var prompts: [Prompt] {
        get { rawPrompts ?? [] }
        set { rawPrompts = newValue }
    }
    var items: [ItemsChange] {
        get { rawItems ?? [] }
        set { rawItems = newValue }
    }
    var tasks: [TaskInfo] {
        get { rawTasks ?? [] }
        set { rawTasks = newValue }
    }
    var todos: [Todo] {
        get { rawTodos ?? [] }
        set { rawTodos = newValue }
    }
    /// 正在进行（回答中、等待确认/提问、存在运行中的后台任务或执行树/协同活跃成员）。
    var hasRunningWork: Bool {
        busy || !prompts.isEmpty || dedupActiveTasks > 0
    }
    /// 手动结束对话前是否需要二次确认：正在进行或被外部占用时确认，本端空闲直接结束。
    var endNeedsConfirm: Bool {
        blocked || hasRunningWork
    }
    var finished: [String] {
        get { rawFinished ?? [] }
        set { rawFinished = newValue }
    }
    var harness: String { Harness.named(rawHarness) }
    /// 中枢去重后的活跃后台任务数（旧中枢缺失时为 0）。
    var activeTasks: Int { rawActiveTasks ?? 0 }
    /// 对话已订阅侧栏/看板推送版本号，用于驱动打开中的看板按需重拉。
    var watchedRev: UInt64 { rawWatchedRev ?? 0 }

    /// 合并后的当前条目列表（对规范化后的单条 full 变更直接返回）。
    var resolvedItems: [Item] {
        ItemsChange.apply(items, to: []) ?? items.last(where: \.full)?.items ?? []
    }

    /// 清除一次性瞬态字段（本轮已回复提醒），避免后续增量重复通知。
    func withoutOneShots() -> ChatState {
        var copy = self
        copy.finished = []
        return copy
    }

    enum CodingKeys: String, CodingKey {
        case convID = "conv_id"
        case backend, session, title, device, cwd, off, opening, problem, connected, busy, blocked
        case status, model, earlier, composer
        case rawPrompts = "prompts"
        case rawItems = "items"
        case rawTasks = "tasks"
        case rawTodos = "todos"
        case rawFinished = "finished"
        case artifacts, swarm, process
        case agentTree = "agent_tree"
        case rawActiveTasks = "active_tasks"
        case rawWatchedRev = "watched_rev"
        case rawHarness = "harness"
        case canSwitchHarness = "can_switch_harness"
        case linkProblem = "link_problem"
        case canRewind = "can_rewind", earlierLoading = "earlier_loading", handoffProblem = "handoff_problem"
        case autoImages = "auto_images"
        case sessionLink = "session_link"
        case rewinding, occupant, handing, handoff, recalled
    }
}

/// 「别处运行」接管卡片与结束确认说明（hub/chat.HandoffCard），由中枢按当前界面语言统一算出。
struct HandoffCard: Decodable, Sendable, Hashable {
    let title: String
    let summary: String
    let button: String
    let enabled: Bool
    let place: String?
    let endSummary: String?

    enum CodingKeys: String, CodingKey {
        case title, summary, button, enabled, place
        case endSummary = "end_summary"
    }
}

/// 聊天页的 recalled：只用它的 uuid 认是不是换了一条，内容由核心放进输入栏。
struct RecalledMessage: Decodable, Sendable {
    let uuid: String
}

/// 单条流式文本/思考的追加增量（conv.items 的 append）：stepID 为空时追加到条目正文，否则追加到工作组对应思考步骤。
struct ItemAppend: Decodable, Sendable {
    let id: String
    let stepID: String?
    let text: String

    enum CodingKeys: String, CodingKey {
        case id, text
        case stepID = "step_id"
    }
}

struct StepPatchUpdate: Decodable, Sendable {
    let index: Int
    let step: Step
}

struct StepPatch: Decodable, Sendable {
    let id: String
    let updates: [StepPatchUpdate]?
    let append: [Step]?
}

/// 条目的一次变化：full 时 items 是整份，stepPatch 非空时为工作组单步变更，append 非空时为单条文本追加，否则从 start（JSON 的 at）起去掉 remove 项、换成 items。
struct ItemsChange: Decodable, Sendable {
    let full: Bool
    let start: Int
    let remove: Int
    let items: [Item]?
    let append: ItemAppend?
    let stepPatch: StepPatch?

    enum CodingKeys: String, CodingKey {
        case full, remove, items, append
        case start = "at"
        case stepPatch = "step_patch"
    }
}

/// 方法 probe 的结果。
struct Probed: Decodable, Sendable {
    let token: String
    let summary: String
    let hostname: String
    let fingerprint: String
    let matchedKey: String?

    enum CodingKeys: String, CodingKey {
        case token, summary, hostname, fingerprint
        case matchedKey = "matched_key"
    }
}

/// 任意 JSON（工具参数）。
enum JSONValue: Decodable, Sendable, Hashable {
    case string(String)
    case number(Double)
    case bool(Bool)
    case object([String: JSONValue])
    case array([JSONValue])
    case null

    init(from decoder: any Decoder) throws {
        let box = try decoder.singleValueContainer()
        if box.decodeNil() {
            self = .null
        } else if let value = try? box.decode(Bool.self) {
            self = .bool(value)
        } else if let value = try? box.decode(Double.self) {
            self = .number(value)
        } else if let value = try? box.decode(String.self) {
            self = .string(value)
        } else if let value = try? box.decode([JSONValue].self) {
            self = .array(value)
        } else {
            self = .object(try box.decode([String: JSONValue].self))
        }
    }

    subscript(key: String) -> JSONValue? {
        if case .object(let fields) = self { fields[key] } else { nil }
    }

    var string: String? {
        if case .string(let text) = self { text } else { nil }
    }

    var array: [JSONValue]? {
        if case .array(let items) = self { items } else { nil }
    }
}

/// 原样交回核心用（比如 tool.detail 的 input）。
extension JSONValue: Encodable {
    func encode(to encoder: any Encoder) throws {
        var box = encoder.singleValueContainer()
        switch self {
        case .string(let text): try box.encode(text)
        case .number(let num): try box.encode(num)
        case .bool(let flag): try box.encode(flag)
        case .object(let fields): try box.encode(fields)
        case .array(let items): try box.encode(items)
        case .null: try box.encodeNil()
        }
    }
}

extension String? {
    /// 空串当没有：中枢省掉的字段和给了空串的一样处理。
    var nonEmpty: String? { self?.isEmpty == false ? self : nil }
}

extension JSONValue {
    /// 里面的各段文字（字符串值，按出现的先后），查找用：不看键名，不认是哪个工具的参数。
    var texts: [String] {
        switch self {
        case .string(let value): [value]
        case .object(let fields): fields.keys.sorted().flatMap { fields[$0]?.texts ?? [] }
        case .array(let values): values.flatMap(\.texts)
        case .number, .bool, .null: []
        }
    }
}
