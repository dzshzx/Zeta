import Foundation

// 多代理执行树与 /boost 看板（hub/mobile/agent_tree.go 的 ChatAgentTree、agent_tree、agent_tree.message）。

/// 对话慢变状态里的单个顶层子代理根节点摘要（对应 hub/mobile.ChatAgentTreeRoot）。
struct ChatAgentTreeRoot: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var id = ""
    @Zeroed var typeName = ""
    @Zeroed var role = ""
    @Zeroed var label = ""
    @Zeroed var status = ""
    @Zeroed var killed = false
    @Zeroed var swarm = false
    @Zeroed var statusText = ""
    @Zeroed var stageKind = ""
}

/// 聊天底条与后台任务页入口卡片共用的多代理执行树摘要投影（对应 hub/chat.AgentTreeEntrySummary）。
struct AgentTreeEntrySummary: Decodable, Sendable, Hashable {
    @Zeroed var title = ""
    @Zeroed var primaryRootTitle = ""
    @Zeroed var nodeCount = 0
    @Zeroed var running = false
    @Zeroed var activeCount = 0
    @Zeroed var alertCount = 0
    @Zeroed var activeDetail = ""
    @Zeroed var idleDetail = ""
    @Zeroed var stripHeadline = ""
    @Zeroed var stripDetail = ""
    @Zeroed var stripTone = ""
    @Zeroed var entrySummary = ""
    @Zeroed var entryEndText = ""
    @Zeroed var entryEndTone = ""
}

/// 对话慢变状态里的多代理执行树摘要（对应 hub/mobile.ChatAgentTree）。
struct ChatAgentTree: Decodable, Sendable, Hashable {
    @Zeroed var mode = ""
    @Zeroed var boostKind = ""
    @Zeroed var title = ""
    @Zeroed var hasNonSwarm = false
    @Zeroed var totalNodes = 0
    @Zeroed var activeCount = 0
    @Zeroed var alertCount = 0
    @Zeroed var activeLabel = ""
    @Zeroed var activeAction = ""
    @OrEmpty var roots: [ChatAgentTreeRoot]
    var entry: AgentTreeEntrySummary?
    var fallback: AgentTreePage?

    /// 是否存在非纯协同工作板的执行树内容可供展示。
    var hasBoard: Bool {
        hasNonSwarm && (totalNodes > 0 || roots.contains { !$0.swarm })
    }

    var displayTitle: String {
        if let entryTitle = entry?.title, !entryTitle.isEmpty { return entryTitle }
        return title.isEmpty ? String(localized: "多代理执行树") : title
    }
}

/// 执行树节点失败时的归类详情（对应 sessionproto.AgentFailure，仅含 error / quota）。
struct AgentTreeFailure: Decodable, Sendable, Hashable {
    @Zeroed var kind = ""
    @Zeroed var text = ""
}

/// 移动端执行树看板中的单个子代理节点视图（对应 hub/mobile.AgentTreeNodeView）。
struct AgentTreeNode: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var id = ""
    @Zeroed var parentId = ""
    @Zeroed var depth = 0
    @Zeroed var typeName = ""
    @Zeroed var role = ""
    @Zeroed var label = ""
    @Zeroed var model = ""
    @Zeroed var status = ""
    @Zeroed var waitReason = ""
    @Zeroed var killed = false
    @Zeroed var swarmMember = false
    @Zeroed var steps = 0
    @Zeroed var toolUses = 0
    @Zeroed var activity = ""
    @Zeroed var activityKind = ""
    @Zeroed var summary = ""
    var failure: AgentTreeFailure?
    @Zeroed var spawnStepIndex = 0
    @Zeroed var startedAt: Int64 = 0
    @Zeroed var updatedAt: Int64 = 0
    @Zeroed var transcriptMtime: Int64 = 0
    @Zeroed var stageKind = ""
    @Zeroed var stageLabel = ""
    @Zeroed var displayTitle = ""
    @Zeroed var detailText = ""
    @Zeroed var metaLine = ""
    @Zeroed var statusText = ""
    @Zeroed var displayStatusText = ""
    @Zeroed var modelName = ""
    @Zeroed var terminated = false
    @Zeroed var alertSeverity = ""
    @Zeroed var durationMs: Int64 = 0

    init() {}

    var isRunning: Bool {
        status.caseInsensitiveCompare("running") == .orderedSame
    }

    var resolvedTitle: String {
        displayTitle.isEmpty ? id : displayTitle
    }

    var displayStatusLabel: String {
        if !displayStatusText.isEmpty { return displayStatusText }
        return statusText.isEmpty ? status : statusText
    }
}

/// `/boost` 流水线的单个执行轮次视图（对应 hub/mobile.BoostRoundView）。
struct BoostRound: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var index = 0
    @Zeroed var label = ""
    @OrEmpty var stages: [AgentTreeNode]

    var id: Int { index }
}

/// 按协调者投影出的 `/boost` 流水线视图（对应 hub/mobile.BoostPipelineView）。
struct BoostPipeline: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var kind = ""
    @Zeroed var title = ""
    let coordinator: AgentTreeNode
    @OrEmpty var rounds: [BoostRound]

    var id: String {
        coordinator.id.isEmpty ? "\(kind):\(title)" : coordinator.id
    }
}

/// 移动端看板汇报流中的单条预览消息（对应 hub/mobile.AgentTreeMessageView）。
struct AgentTreeMessage: Decodable, Sendable, Hashable {
    @Zeroed var id = ""
    @Zeroed var nodeId = ""
    @Zeroed var fromId = ""
    @Zeroed var fromLabel = ""
    @Zeroed var toId = ""
    @Zeroed var toLabel = ""
    @Zeroed var kind = ""
    @Zeroed var title = ""
    @Zeroed var preview = ""
    @Zeroed var truncated = false
    @Zeroed var read = false
    @Zeroed var timestamp: Int64 = 0
    @Zeroed var time = ""
    @Zeroed var shortTime = ""
    @Zeroed var kindText = ""

    /// 跨节点唯一键，避免不同收件节点里的消息 ID 冲突。
    var uniqueKey: String { "\(nodeId):\(id)" }
    var displayFrom: String { fromLabel.isEmpty ? fromId : fromLabel }
    var displayTo: String { toLabel.isEmpty ? toId : toLabel }
    var displayTime: String { shortTime.isEmpty ? time : shortTime }
    var kindLabel: String { kindText.isEmpty ? kind : kindText }
}

/// 移动端看板告警视图（对应 hub/mobile.AgentTreeAlertView）。
struct AgentTreeAlert: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var alertId = ""
    @Zeroed var kind = ""
    @Zeroed var nodeId = ""
    @Zeroed var label = ""
    @Zeroed var detail = ""
    @Zeroed var since: Int64 = 0
    @Zeroed var text = ""
    @Zeroed var severity = ""

    enum CodingKeys: String, CodingKey {
        case alertId = "id"
        case kind, nodeId, label, detail, since, text, severity
    }

    var id: String { alertId.isEmpty ? "\(kind):\(nodeId):\(since)" : alertId }

    var displayText: String {
        [text, detail, label, nodeId].first { !$0.isEmpty } ?? ""
    }
}

/// 节点筛选芯片项（id 与中枢消歧后的显示名，对应 hub/chat.AgentTreeFilterChoice）。
struct AgentTreeFilterChoice: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var id = ""
    @Zeroed var label = ""
}

/// 移动端只读多代理执行树看板快照（对应 hub/mobile.AgentTreePage）。
struct AgentTreePage: Decodable, Sendable, Hashable {
    @Zeroed var watched = false
    @Zeroed var loaded = false
    @Zeroed var rev = 0
    @Zeroed var sessionId = ""
    @Zeroed var mode = ""
    @Zeroed var boostKind = ""
    @Zeroed var title = ""
    @Zeroed var subtitle = ""
    @Zeroed var totalNodes = 0
    @Zeroed var activeCount = 0
    @Zeroed var alertCount = 0
    @Zeroed var totalMessages = 0
    @Zeroed var readError = ""
    @Zeroed var readNotice = ""
    @Zeroed var stale = false
    @Zeroed var nodeFilter = ""
    @OrEmpty var filterChoices: [AgentTreeFilterChoice]
    @OrEmpty var nodes: [AgentTreeNode]
    @OrEmpty var pipelines: [BoostPipeline]
    @OrEmpty var messages: [AgentTreeMessage]
    @OrEmpty var alerts: [AgentTreeAlert]

    init() {}

    var displayTitle: String {
        title.isEmpty ? String(localized: "多代理执行树") : title
    }
}

/// 按需取单条消息全文的应答结果（对应 sessionproto.AgentTreeMessageContent）。
struct AgentTreeMessageContent: Decodable, Sendable, Hashable {
    @Zeroed var id = ""
    @Zeroed var nodeId = ""
    @Zeroed var fromId = ""
    @Zeroed var fromLabel = ""
    @Zeroed var toId = ""
    @Zeroed var toLabel = ""
    @Zeroed var title = ""
    @Zeroed var content = ""
    @Zeroed var truncated = false
    @Zeroed var timestamp: Int64 = 0
    @Zeroed var time = ""
}

extension AppModel {
    /// 订阅或取消订阅当前前台对话的多代理执行树推送（watch {kind: "agent_tree"}）。
    func watchAgentTree(on watching: Bool) {
        perform("watch", ["kind": "agent_tree", "on": watching])
    }

    /// 读取当前前台对话的多代理执行树看板快照（agent_tree）；nodeId 非空时按节点筛选汇报流。
    func fetchAgentTree(nodeId: String = "") async throws -> AgentTreePage {
        let params: [String: any Sendable] = nodeId.isEmpty ? [:] : ["node_id": nodeId]
        return try await request("agent_tree", params, as: AgentTreePage.self)
    }

    /// 按需拉取执行树内指定节点的一条消息全文（agent_tree.message）。
    func loadAgentTreeMessage(
        nodeId: String, messageId: String, convID: String = ""
    ) async throws -> AgentTreeMessageContent {
        var params: [String: any Sendable] = ["node_id": nodeId, "message_id": messageId]
        if !convID.isEmpty { params["conv_id"] = convID }
        return try await request("agent_tree.message", params, as: AgentTreeMessageContent.self)
    }
}
