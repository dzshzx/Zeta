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

struct SwarmMessage: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var seq = 0
    @Zeroed var agent = ""
    @Zeroed var text = ""
    @Zeroed var time = ""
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

    enum CodingKeys: String, CodingKey {
        case alertId = "id"
        case kind, member, conversationId, detail, since, text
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

    var id: String { name }
    var statusLabel: String { statusText.isEmpty ? status : statusText }
    var roleLabel: String { roleText.isEmpty ? role : roleText }
    var modelLabel: String { modelName.isEmpty ? model : modelName }
    var isTerminated: Bool { status == "killed" || status == "stopped" }

    var sortRank: Int {
        switch status {
        case "working": 0
        case "waiting": 1
        case "stopped": 3
        case "killed": 4
        default: 2
        }
    }
}

struct SwarmPage: Decodable, Sendable {
    @Zeroed var watched = false
    @Zeroed var loaded = false
    @Zeroed var rev = 0
    @Zeroed var id = ""
    @Zeroed var title = ""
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
    @OrEmpty var alerts: [SwarmAlertView]
    @OrEmpty var members: [SwarmBoardMember]
    @OrEmpty var messages: [SwarmMessage]

    init() {}

    /// 首次推送尚未到达时，用 `conv.state.swarm` 构出初始占位看板。
    static func fallback(from swarm: SwarmState?) -> SwarmPage {
        var page = SwarmPage()
        guard let swarm else { return page }
        page.title = swarm.title ?? ""
        page.members = swarm.members.map { member in
            var boardMember = SwarmBoardMember()
            boardMember.name = member.name
            boardMember.role = member.role ?? ""
            boardMember.model = member.model ?? ""
            boardMember.modelName = member.modelName ?? ""
            boardMember.status = member.status
            boardMember.statusText = member.statusText ?? ""
            boardMember.conversationId = member.conversationId ?? ""
            return boardMember
        }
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

enum SwarmAlertTone: Sendable {
    case error
    case warning
}

struct SwarmRosterEntry: Identifiable, Sendable {
    let member: SwarmBoardMember
    let alertTone: SwarmAlertTone?

    var id: String { member.id }

    var statusWord: String {
        switch alertTone {
        case .error: String(localized: "出错")
        case .warning: String(localized: "额度用完")
        case nil: member.statusLabel
        }
    }
}

enum SwarmFormatting {
    static func alertTone(for kind: String) -> SwarmAlertTone? {
        switch kind {
        case "error": .error
        case "quota": .warning
        default: nil
        }
    }

    static func roster(members: [SwarmBoardMember], alerts: [SwarmAlertView]) -> [SwarmRosterEntry] {
        var kindsByMember: [String: Set<String>] = [:]
        for alert in alerts {
            kindsByMember[alert.member.lowercased(), default: []].insert(alert.kind)
        }
        return members.map { member in
            let kinds = kindsByMember[member.name.lowercased()] ?? []
            var tones = kinds.compactMap(alertTone(for:))
            if let failure = member.failure {
                tones.append(alertTone(for: failure.kind) ?? .error)
            }
            let tone: SwarmAlertTone? = tones.contains(.error) ? .error : tones.first
            return SwarmRosterEntry(member: member, alertTone: tone)
        }
    }

    static func resolveConversationId(alert: SwarmAlertView, members: [SwarmBoardMember]) -> String {
        if !alert.conversationId.isEmpty { return alert.conversationId }
        return members.first { $0.name.caseInsensitiveCompare(alert.member) == .orderedSame }?.conversationId ?? ""
    }

    static func visibleChannels(_ channels: [SwarmChannel]) -> [SwarmChannel] {
        channels.filter { !$0.name.isEmpty && $0.name.caseInsensitiveCompare("main") != .orderedSame && !$0.archived }
    }

    static func filterMessages(_ messages: [SwarmMessage], channel: String) -> [SwarmMessage] {
        guard !channel.isEmpty else { return messages }
        return messages.filter { msg in
            msg.channel.caseInsensitiveCompare(channel) == .orderedSame
                || msg.channelMentions.contains { $0.caseInsensitiveCompare(channel) == .orderedSame }
        }
    }

    static func shortTime(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        let chars = Array(trimmed)
        if chars.count == 8, chars[2] == ":", chars[5] == ":" {
            return String(chars[0..<5])
        }
        if chars.count >= 16, chars[4] == "-", chars[7] == "-", chars[13] == ":" {
            let sep = chars[10]
            if sep == " " || sep == "T" {
                return String(chars[5..<10]) + " " + String(chars[11..<16])
            }
        }
        return trimmed
    }

    static func subtitle(for board: SwarmPage) -> String {
        if !board.loaded, board.members.isEmpty, !board.remoteUnsupported {
            return String(localized: "正在读取…")
        }
        let entries = roster(members: board.members, alerts: board.alerts)
        let ended = entries.filter(\.member.isTerminated)
        let live = entries.filter { !$0.member.isTerminated }
        let working = board.members.isEmpty
            ? board.workingCount
            : live.filter { $0.alertTone == nil && $0.member.status == "working" }.count
        let waiting = live.filter { $0.alertTone == nil && $0.member.status == "waiting" }.count
        let errored = live.filter { $0.alertTone == .error }.count
        let outOfQuota = live.filter { $0.alertTone == .warning }.count
        var parts: [String] = []
        if working > 0 { parts.append(String(localized: "\(working) 工作中")) }
        if waiting > 0 { parts.append(String(localized: "\(waiting) 等待")) }
        if errored > 0 { parts.append(String(localized: "\(errored) 出错")) }
        if outOfQuota > 0 { parts.append(String(localized: "\(outOfQuota) 额度用完")) }
        if !ended.isEmpty { parts.append(String(localized: "\(ended.count) 已终止")) }
        if !board.lastPostTime.isEmpty {
            parts.append(String(localized: "最新消息 \(shortTime(board.lastPostTime))"))
        }
        return parts.joined(separator: " · ")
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
