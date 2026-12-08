import Foundation

// 会话列表管理、后台任务、子代理、通知用到的 JSON（hub/mobile 的 sessions.go、tasks.go）。

/// state 里侧栏的其余部分。
struct Side: Decodable, Sendable {
    var searching = false
    /// 对话内容搜到哪了：running、done、partial、failed，不在搜时为空。
    var search = ""
    var background: [BackgroundChat] = []
    /// 上次 state 以后别的会话的提醒，只交一次。
    var alerts: [SessionAlert] = []
    var failed = ""
}

/// 后台任务面板「后台对话」的一行。
struct BackgroundChat: Decodable, Sendable, Hashable {
    let backend: String
    let id: String
    let title: String
    /// waiting、answering、background、idle。
    let activity: String
    let tasks: Int
    private let rawHarness: String?

    enum CodingKeys: String, CodingKey {
        case backend, id, title, activity, tasks
        case rawHarness = "harness"
    }

    var harness: String { Harness.named(rawHarness) }
    var key: String { backend + "/" + id }
}

/// 别的会话的提醒：kind 是 finished、waiting、settled。
struct SessionAlert: Decodable, Sendable {
    let backend: String
    let id: String
    let title: String
    let kind: String
}

extension StringProtocol {
    /// 将连续空白与换行压成单个空格并去掉首尾空白，供单行标题与条幅使用。
    var singleLine: String {
        split(whereSeparator: { $0.isWhitespace || $0.isNewline }).joined(separator: " ")
    }
}

/// 对话的一个后台任务（helper/tasks 的 Task）。
struct TaskInfo: Decodable, Sendable, Identifiable, Hashable {
    let id: String
    let kind: String
    let description: String
    let command: String?
    let agentType: String?
    let toolUseID: String?
    let startedAt: Int64
    let endedAt: Int64?
    /// running、completed、failed、stopped、ended。
    let state: String
    let stopping: Bool?
    let progress: String?
    let toolUses: Int?
    let summary: String?
    let error: String?
    let running: Bool
    let readable: Bool

    enum CodingKeys: String, CodingKey {
        case id, kind, description, command, state, stopping, progress, summary, error, running, readable
        case agentType = "agent_type"
        case toolUseID = "tool_use_id"
        case startedAt = "started_at"
        case endedAt = "ended_at"
        case toolUses = "tool_uses"
    }

    /// 跑了多久（还在跑时到 now）。主机的钟和这台的可能对不上，只作参考。
    func elapsed(now: Date) -> Duration {
        let end = endedAt ?? Int64(now.timeIntervalSince1970 * 1000)
        return .milliseconds(max(end - startedAt, 0))
    }

    /// 已运行时间的写法：1h 2m 3s。
    static let elapsedStyle = Duration.UnitsFormatStyle(allowedUnits: [.hours, .minutes, .seconds], width: .narrow)

    var kindLabel: String {
        switch kind {
        case "command": String(localized: "后台命令")
        case "monitor": String(localized: "监视器")
        case "agent": String(localized: "子代理")
        default: String(localized: "后台任务")
        }
    }

    var title: String {
        let desc = description.singleLine
        if !desc.isEmpty { return desc }
        if let command {
            for line in command.split(whereSeparator: \.isNewline) {
                let text = line.singleLine
                if !text.isEmpty { return text }
            }
        }
        return kindLabel
    }

    var stateText: LocalizedStringResource {
        switch state {
        case "running": stopping == true ? "正在停止" : "运行中"
        case "completed": "已完成"
        case "failed": "失败"
        case "stopped": "已停止"
        default: "已结束"
        }
    }
}

/// 任务清单的一项：status 是 pending、in_progress、completed。
struct Todo: Decodable, Sendable, Hashable, Identifiable {
    let key: String
    let content: String
    let activeForm: String
    let status: String

    var id: String { key }

    enum CodingKeys: String, CodingKey {
        case key, content, status
        case activeForm = "active_form"
    }
}

/// 方法 taskoutput 的结果。
struct TaskOutput: Decodable, Sendable {
    let got: Bool
    let text: String
    let totalBytes: Int64
    let truncated: Bool
    let error: String

    enum CodingKeys: String, CodingKey {
        case got, text, truncated, error
        case totalBytes = "total_bytes"
    }
}

/// 方法 subagent 的结果。
struct SubagentPage: Decodable, Sendable {
    let meta: SubagentMeta?
    /// 核心给的状态：running、waiting、loading、read_failed、missing、completed、failed、stopped、killed、unfinished，还没推来时为空。
    let state: String
    /// 协同工作板成员原始状态（working、waiting、killed），非成员时为 nil。
    let swarmStatus: String?
    /// 协同工作板成员在看板上的状态文案（按界面语言出好），非成员时为 nil 或空。
    let swarmStatusText: String?
    let prompt: String
    let toolUses: Int
    let running: Bool
    let failure: String
    /// 子代理执行失败的原因（区别于读记录失败的 failure），缺失时默认为空。
    let error: String
    let items: [Item]
    let rev: Int
    let watched: Bool
    /// 由中枢统一解析好的模型显示名，缺省时回退 meta.model。
    let modelName: String?

    enum CodingKeys: String, CodingKey {
        case meta, state, prompt, running, failure, error, items, rev, watched, modelName, swarmStatusText
        case swarmStatus = "swarm_status"
        case toolUses = "tool_uses"
    }

    init(from decoder: any Decoder) throws {
        let box = try decoder.container(keyedBy: CodingKeys.self)
        meta = try box.decodeIfPresent(SubagentMeta.self, forKey: .meta)
        state = try box.decodeIfPresent(String.self, forKey: .state) ?? ""
        swarmStatus = try box.decodeIfPresent(String.self, forKey: .swarmStatus)
        swarmStatusText = try box.decodeIfPresent(String.self, forKey: .swarmStatusText)
        prompt = try box.decode(String.self, forKey: .prompt)
        toolUses = try box.decode(Int.self, forKey: .toolUses)
        running = try box.decode(Bool.self, forKey: .running)
        failure = try box.decode(String.self, forKey: .failure)
        error = try box.decodeIfPresent(String.self, forKey: .error) ?? ""
        items = try box.decode([Item].self, forKey: .items)
        rev = try box.decode(Int.self, forKey: .rev)
        watched = try box.decode(Bool.self, forKey: .watched)
        modelName = try box.decodeIfPresent(String.self, forKey: .modelName)
    }
}

/// 子代理记录旁的说明。
struct SubagentMeta: Decodable, Sendable {
    let agentType: String
    let description: String
    let model: String
    /// 思考强度（low、medium 这些），不知道时没有。
    let effort: String?
    /// 子代理是否失败结束（缺省为 false）。
    @Zeroed var failed = false

    enum CodingKeys: String, CodingKey {
        case description, model, effort, failed
        case agentType = "agent_type"
    }
}

/// 方法 export 的结果。
struct Exported: Decodable, Sendable {
    let name: String
    let content: String
}

extension ChatState {
    /// 计算对话的去重活跃后台任务数：优先使用中枢下发的 `active_tasks`，缺省时按节点与成员去重回退（无存活进程时不计入执行树与协同工作板活跃数）。
    var dedupActiveTasks: Int {
        if activeTasks > 0 { return activeTasks }
        if !process { return tasks.filter(\.running).count }
        let treeActive = agentTree?.activeCount ?? 0
        let rootStatus = Dictionary(
            (agentTree?.roots ?? []).map { ($0.id, $0.status) },
            uniquingKeysWith: { first, _ in first })
        let extraRunning = tasks.filter { task in
            guard task.running else { return false }
            let status = rootStatus[task.id] ?? task.toolUseID.flatMap { rootStatus[$0] }
            return !(treeActive > 0 && (status == "running" || status == "waiting"))
        }.count
        let swarmWorking = swarm?.workingCount ?? 0
        let swarmInTree = treeActive > 0
            ? (agentTree?.roots ?? []).filter { $0.swarm && $0.status == "running" }.count
            : 0
        let extraSwarm = max(swarmWorking - swarmInTree, 0)
        return extraRunning + treeActive + extraSwarm
    }

    /// 排除已在 `agentTree.roots` 或 `swarm.members` 里登记的代理任务，避免执行树、协同工作板与普通后台任务重复展示。
    var extraBackgroundTasks: [TaskInfo] {
        guard !tasks.isEmpty else { return tasks }
        var covered = Set<String>()
        if let tree = agentTree {
            for root in tree.roots where !root.id.isEmpty {
                covered.insert(root.id)
            }
        }
        if let swarm {
            for member in swarm.members {
                if let convID = member.conversationId, !convID.isEmpty {
                    covered.insert(convID)
                }
            }
        }
        guard !covered.isEmpty else { return tasks }
        return tasks.filter { task in
            !covered.contains(task.id) && task.toolUseID.map { !covered.contains($0) } != false
        }
    }
}
