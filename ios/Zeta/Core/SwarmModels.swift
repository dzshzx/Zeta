import Foundation

// 协同工作板看板（hub/mobile/swarm.go 的 swarm、swarm.earlier 结果）及其展示辅助函数。

struct SwarmControl: Decodable, Sendable, Hashable {
    @Zeroed var operation = ""
    @Zeroed var channel = ""
    @Zeroed var topic = ""
    @OrEmpty var members: [String]

    enum CodingKeys: String, CodingKey {
        case operation = "op"
        case channel, topic, members
    }
}

/// 协同工作板消息正文拆出的单个词法片段（hub/chat.SwarmTextToken）：plain、code、mention、seq_ref。
struct SwarmTextToken: Decodable, Sendable, Hashable {
    @Zeroed var kind = ""
    @Zeroed var text = ""
    @Zeroed var seq = 0
}

struct SwarmMessage: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var seq = 0
    @Zeroed var agent = ""
    @Zeroed var text = ""
    @Zeroed var time = ""
    @Zeroed var shortTime = ""
    @Zeroed var timestamp: Int64 = 0
    @Zeroed var kind = ""
    @Zeroed var requestId = ""
    @Zeroed var channel = ""
    var control: SwarmControl?
    @OrEmpty var mentions: [String]
    @Zeroed var all = false
    @OrEmpty var channelMentions: [String]
    @OrEmpty var viaChannel: [String]
    @OrEmpty var seqRefs: [Int]
    @OrEmpty var tokens: [SwarmTextToken]

    var id: Int { seq }

    /// 拼出帖子头部的收件人提示（`@all`、`@member`、`@#channel`）。
    var recipientsText: String {
        var targets: [String] = []
        if all { targets.append("@all") }
        for name in mentions where !name.isEmpty && !targets.contains("@\(name)") {
            targets.append("@\(name)")
        }
        for name in channelMentions where !name.isEmpty && !targets.contains("@#\(name)") {
            targets.append("@#\(name)")
        }
        return targets.joined(separator: " ")
    }
}

struct SwarmChannel: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var name = ""
    @Zeroed var topic = ""
    @Zeroed var createdBy = ""
    @Zeroed var archived = false

    var id: String { name }
}

struct SwarmPlanGoal: Decodable, Sendable, Hashable {
    @Zeroed var title = ""
    @Zeroed var line = ""

    var hasContent: Bool { !title.isEmpty || !line.isEmpty }
}

struct SwarmPlanThread: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var threadId = ""
    @Zeroed var title = ""
    @Zeroed var goal = ""
    @OrEmpty var tasks: [String]

    enum CodingKeys: String, CodingKey {
        case threadId = "id"
        case title, goal, tasks
    }

    var id: String { threadId.isEmpty ? title : threadId }
    var hasHeader: Bool { !title.isEmpty || !goal.isEmpty }
}

struct SwarmPlan: Decodable, Sendable, Hashable {
    var goal: SwarmPlanGoal?
    var tasks: [String: String]?
    @OrEmpty var threads: [SwarmPlanThread]

    var hasContent: Bool {
        goal?.hasContent == true || !(tasks ?? [:]).isEmpty || !threads.isEmpty
    }

    /// 按任务线分段；未归入任何一条线的任务放在最后一段。
    var sections: [SwarmPlanSection] {
        let taskMap = tasks ?? [:]
        let covered = Set(threads.flatMap(\.tasks))
        var result = threads.map { SwarmPlanSection(id: "thread:\($0.id)", thread: $0, tasks: $0.tasks) }
        let extra = taskMap.keys.filter { !covered.contains($0) }.sorted()
        if !extra.isEmpty {
            result.append(SwarmPlanSection(id: "extra", thread: nil, tasks: extra))
        }
        return result
    }
}

struct SwarmPlanSection: Identifiable {
    let id: String
    let thread: SwarmPlanThread?
    let tasks: [String]
}

struct SwarmFailure: Decodable, Sendable, Hashable {
    @Zeroed var kind = ""
    @Zeroed var text = ""
}

struct SwarmAlertView: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var alertId = ""
    @Zeroed var kind = ""
    @Zeroed var member = ""
    @Zeroed var conversationId = ""
    @Zeroed var detail = ""
    @Zeroed var since: Int64 = 0
    @Zeroed var text = ""
    @Zeroed var severity = ""

    enum CodingKeys: String, CodingKey {
        case alertId = "id"
        case kind, member, conversationId, detail, since, text, severity
    }

    var id: String { alertId.isEmpty ? "\(kind):\(member):\(since)" : alertId }

    var displayText: String {
        if !text.isEmpty { return text }
        if !detail.isEmpty { return detail }
        return member
    }
}

struct SwarmBoardMember: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var name = ""
    @Zeroed var role = ""
    @Zeroed var roleText = ""
    @Zeroed var model = ""
    @Zeroed var modelName = ""
    @Zeroed var status = ""
    @Zeroed var statusText = ""
    @Zeroed var displayStatusText = ""
    @Zeroed var wakeMode = ""
    @Zeroed var conversationId = ""
    @Zeroed var steps = 0
    @Zeroed var activity = ""
    @Zeroed var activityKind = ""
    @Zeroed var posts = 0
    @Zeroed var lastPostSeq = 0
    @Zeroed var lastPostTime = ""
    @Zeroed var unread = 0
    @OrEmpty var channels: [String]
    var failure: SwarmFailure?
    @Zeroed var isRoleWorker = false
    @Zeroed var terminated = false
    @Zeroed var alertSeverity = ""

    var id: String { name }
    var statusLabel: String { statusText.isEmpty ? status : statusText }
    var displayStatusLabel: String { displayStatusText.isEmpty ? statusLabel : displayStatusText }
    var roleLabel: String { roleText.isEmpty ? role : roleText }
    var modelLabel: String { modelName.isEmpty ? model : modelName }
}

struct SwarmPage: Decodable, Sendable {
    @Zeroed var watched = false
    @Zeroed var loaded = false
    @Zeroed var rev = 0
    @Zeroed var id = ""
    @Zeroed var title = ""
    @Zeroed var subtitle = ""
    @Zeroed var backend = ""
    @Zeroed var remoteUnsupported = false
    @Zeroed var remoteNotice = ""
    @Zeroed var head = 0
    @Zeroed var boardEpoch = 0
    @Zeroed var workingCount = 0
    @Zeroed var alertCount = 0
    @Zeroed var omitted = 0
    @Zeroed var total = 0
    @Zeroed var readError = ""
    @Zeroed var readNotice = ""
    @Zeroed var stale = false
    @Zeroed var lastPostTime = ""
    @Zeroed var memberFilter = ""
    var plan: SwarmPlan?
    @OrEmpty var channels: [SwarmChannel]
    @OrEmpty var visibleChannels: [SwarmChannel]
    @OrEmpty var alerts: [SwarmAlertView]
    @OrEmpty var members: [SwarmBoardMember]
    @OrEmpty var activeMembers: [SwarmBoardMember]
    @OrEmpty var terminatedMembers: [SwarmBoardMember]
    @OrEmpty var messages: [SwarmMessage]

    init() {}

    /// 首次推送尚未到达时，用 `conv.state.swarm` 构出初始占位看板。
    static func fallback(from swarm: SwarmState?) -> SwarmPage {
        var page = SwarmPage()
        let loading = String(localized: "正在读取…")
        guard let swarm else {
            page.subtitle = loading
            return page
        }
        page.title = swarm.title ?? ""
        if !(swarm.remoteUnsupported ?? false), swarm.members.isEmpty {
            page.subtitle = loading
        }
        let mapped = swarm.members.map { member in
            var boardMember = SwarmBoardMember()
            boardMember.name = member.name
            boardMember.role = member.role ?? ""
            boardMember.model = member.model ?? ""
            boardMember.modelName = member.modelName ?? ""
            boardMember.status = member.status
            boardMember.statusText = member.statusText ?? ""
            boardMember.displayStatusText = member.statusText ?? ""
            boardMember.conversationId = member.conversationId ?? ""
            boardMember.terminated = member.status == "killed" || member.status == "stopped"
            return boardMember
        }
        page.members = mapped
        page.activeMembers = mapped.filter { !$0.terminated }
        page.terminatedMembers = mapped.filter(\.terminated)
        return page
    }
}

struct SwarmEarlierReply: Decodable, Sendable {
    @OrEmpty var messages: [SwarmMessage]
    @Zeroed var omitted = 0
    @Zeroed var total = 0
    @Zeroed var boardEpoch = 0
    @Zeroed var stale = false
    @Zeroed var located = false
    @Zeroed var found = false
    @Zeroed var locateSeq = 0
    var locateIndex: Int?
    let board: SwarmPage
}

enum SwarmFormatting {
    static func filterMessages(_ messages: [SwarmMessage], channel: String) -> [SwarmMessage] {
        guard !channel.isEmpty else { return messages }
        return messages.filter { msg in
            msg.channel.caseInsensitiveCompare(channel) == .orderedSame
                || msg.channelMentions.contains { $0.caseInsensitiveCompare(channel) == .orderedSame }
        }
    }

    static func memberMetaLine(_ member: SwarmBoardMember) -> String {
        var parts: [String] = []
        if !member.modelLabel.isEmpty { parts.append(member.modelLabel) }
        parts.append(String(localized: "\(member.steps) 步"))
        parts.append(String(localized: "\(member.posts) 条消息"))
        parts.append(String(localized: "\(member.unread) 未读"))
        return parts.joined(separator: " · ")
    }
}
