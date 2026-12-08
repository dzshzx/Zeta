import Foundation

// 多代理执行树与 /boost 看板（hub/mobile/agent_tree.go 的 ChatAgentTree、agent_tree、agent_tree.message）及其展示辅助函数。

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

    var displayName: String {
        [role, label, typeName, id].first { !$0.isEmpty }?.singleLine ?? ""
    }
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

    /// 是否存在非纯协同工作板的执行树内容可供展示。
    var hasBoard: Bool {
        hasNonSwarm && (totalNodes > 0 || roots.contains { !$0.swarm })
    }

    var displayTitle: String {
        title.isEmpty ? AgentTreeFormatting.defaultTitle(mode: mode, boostKind: boostKind) : title
    }

    var nonSwarmNodeCount: Int {
        max(totalNodes, roots.filter { !$0.swarm }.count)
    }

    var activeDetail: String {
        let parts = [activeLabel.singleLine, activeAction.singleLine].filter { !$0.isEmpty }
        let joined = parts.joined(separator: " · ")
        return joined.isEmpty ? idleDetail : joined
    }

    func nonSwarmRootNames(limit: Int? = nil) -> [String] {
        if let limit, limit <= 0 { return [] }
        var seen = Set<String>()
        var names: [String] = []
        for root in roots where !root.swarm {
            let text = (root.role.isEmpty ? root.label : root.role).singleLine
            if !text.isEmpty, seen.insert(text).inserted {
                names.append(text)
                if let limit, names.count >= limit { break }
            }
        }
        return names
    }

    var idleDetail: String {
        let names = nonSwarmRootNames()
        return names.isEmpty ? String(localized: "点击查看阶段与汇报复盘") : names.joined(separator: " · ")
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

    var displayTitle: String {
        [role, label, typeName, id].first { !$0.isEmpty }?.singleLine ?? ""
    }

    var displayStatusLabel: String {
        if !displayStatusText.isEmpty { return displayStatusText }
        if !statusText.isEmpty { return statusText }
        return AgentTreeFormatting.statusFallback(status)
    }

    var modelLabel: String {
        modelName.isEmpty ? model : modelName
    }

    var detailText: String {
        if let failureText = failure?.text, !failureText.isEmpty { return failureText }
        if isRunning && !activity.isEmpty { return activity }
        if !summary.isEmpty { return summary }
        return activity
    }
}

/// `/boost` 流水线的单个执行轮次视图（对应 hub/mobile.BoostRoundView）。
struct BoostRound: Decodable, Sendable, Identifiable, Hashable {
    @Zeroed var index = 0
    @Zeroed var label = ""
    @OrEmpty var stages: [AgentTreeNode]

    var id: Int { index }

    var displayLabel: String {
        label.isEmpty ? String(localized: "第 \(index) 轮") : label
    }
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
    var kindLabel: String { kindText.isEmpty ? AgentTreeFormatting.messageKindFallback(kind) : kindText }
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

/// 移动端只读多代理执行树看板快照（对应 hub/mobile.AgentTreePage）。
struct AgentTreePage: Decodable, Sendable {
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
    @OrEmpty var nodes: [AgentTreeNode]
    @OrEmpty var pipelines: [BoostPipeline]
    @OrEmpty var messages: [AgentTreeMessage]
    @OrEmpty var alerts: [AgentTreeAlert]

    init() {}

    var displayTitle: String {
        title.isEmpty ? AgentTreeFormatting.defaultTitle(mode: mode, boostKind: boostKind) : title
    }

    /// 首次 `conv.agent_tree` 推送尚未到达时，用 `conv.state.agent_tree` 构出初始占位看板。
    static func fallback(from tree: ChatAgentTree?, processAlive: Bool = true) -> AgentTreePage {
        var page = AgentTreePage()
        page.subtitle = String(localized: "正在读取执行树…")
        guard let tree else { return page }
        page.mode = tree.mode.isEmpty ? "tree" : tree.mode
        page.boostKind = tree.boostKind
        page.title = tree.displayTitle
        page.totalNodes = tree.totalNodes
        page.activeCount = processAlive ? tree.activeCount : 0
        page.alertCount = tree.alertCount
        page.nodes = tree.roots.filter { !$0.swarm }.map { root in
            var node = AgentTreeNode()
            node.id = root.id
            node.depth = 1
            node.typeName = root.typeName
            node.role = root.role
            node.label = root.label
            node.status = root.status
            node.statusText = root.statusText
            node.displayStatusText = root.statusText
            node.killed = root.killed
            node.terminated = root.killed || root.status == "killed" || root.status == "stopped"
            node.stageKind = root.stageKind
            return node
        }
        return page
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

/// 节点筛选芯片项（id 与消歧后的显示名）。
struct AgentTreeFilterChoice: Identifiable, Hashable {
    let id: String
    let label: String
}

enum AgentTreeFormatting {
    static func defaultTitle(mode: String, boostKind: String) -> String {
        if mode == "boost" {
            return boostKind == "investigate"
                ? String(localized: "深度调查")
                : String(localized: "深度编码")
        }
        return String(localized: "多代理执行树")
    }

    static func statusFallback(_ status: String) -> String {
        switch status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "running": String(localized: "运行中")
        case "waiting": String(localized: "等待中")
        case "completed": String(localized: "已完成")
        case "failed": String(localized: "出错")
        case "stopped": String(localized: "已停止")
        case "killed": String(localized: "已终止")
        default: status
        }
    }

    static func messageKindFallback(_ kind: String) -> String {
        switch kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "delegate": String(localized: "委派")
        case "report": String(localized: "汇报")
        case "error": String(localized: "报错")
        case "notice": String(localized: "通知")
        default: String(localized: "消息")
        }
    }

    static func nodeMetaLine(_ node: AgentTreeNode) -> String {
        var parts: [String] = []
        if !node.modelLabel.isEmpty { parts.append(node.modelLabel) }
        if node.steps > 0 { parts.append(String(localized: "\(node.steps) 步")) }
        if node.durationMs > 0 {
            let formatted = Duration.milliseconds(node.durationMs).formatted(TaskInfo.elapsedStyle)
            parts.append(formatted)
        }
        if parts.isEmpty && node.toolUses > 0 {
            parts.append(String(localized: "\(node.toolUses) 次工具"))
        }
        return parts.joined(separator: " · ")
    }

    /// 节点筛选芯片的候选列表；同角色重名节点附加序号消歧。
    static func nodeFilterChoices(_ board: AgentTreePage) -> [AgentTreeFilterChoice] {
        let validNodes = board.nodes.filter { !$0.id.isEmpty }
        let baseNames = validNodes.map { node in
            (node.stageLabel.isEmpty ? node.displayTitle : node.stageLabel).singleLine
        }
        var totals: [String: Int] = [:]
        for name in baseNames { totals[name, default: 0] += 1 }
        var seen: [String: Int] = [:]
        return zip(validNodes, baseNames).map { node, base in
            let label: String
            if (totals[base] ?? 0) > 1 {
                let order = (seen[base] ?? 0) + 1
                seen[base] = order
                label = "\(base) #\(order)"
            } else {
                label = base
            }
            return AgentTreeFilterChoice(id: node.id, label: label)
        }
    }

    /// 后台任务页多代理执行树直达卡片的摘要行。
    static func entrySummary(_ tree: ChatAgentTree, processAlive: Bool = true) -> String {
        var parts: [String] = []
        let count = tree.nonSwarmNodeCount
        if count > 0 { parts.append(String(localized: "共 \(count) 个节点")) }
        let running = processAlive && tree.activeCount > 0
        let activeParts = [tree.activeLabel.singleLine, tree.activeAction.singleLine].filter { !$0.isEmpty }
        if running, !activeParts.isEmpty {
            parts.append(activeParts.joined(separator: " · "))
        } else if !running {
            let names = tree.nonSwarmRootNames(limit: 2)
            if !names.isEmpty { parts.append(names.joined(separator: " · ")) }
        }
        return parts.joined(separator: " · ")
    }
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
