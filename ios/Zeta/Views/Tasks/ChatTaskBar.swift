import SwiftUI

/// 输入栏上方的两条（同手机版 TodoStrip、BackgroundTaskStrip，桌面版 todostrip.go、taskStrip）：
/// 任务清单条，一行说做到第几项、正在做哪一项，点开是整份清单；全部做完、这一轮也结束了就不显示，× 收掉这一份，清单再变时重新出来。
/// 后台任务条，把多代理执行树、协同工作板与其余后台任务归并为单条，按来源一步直达或进入任务汇总页。
struct ChatTaskBar: View {
    let chat: ChatState

    @State private var dismissed: [Todo]?
    @State private var expanded = false
    @State private var presentedSheet: StripDestination?

    private enum StripDestination: String, Identifiable {
        case agentTree
        case swarm
        case tasks

        var id: String { rawValue }
    }

    private struct StripSummary {
        let title: String
        let detail: String
        let symbol: String
        let destination: StripDestination
    }

    private var todos: [Todo]? {
        let list = chat.todos
        if list.isEmpty || list == dismissed { return nil }
        if !chat.busy && list.allSatisfy({ $0.status == "completed" }) { return nil }
        return list
    }

    private var stripSummary: StripSummary? {
        let tree = chat.agentTree
        let hasTree = tree?.hasNonSwarm == true
        let swarm = chat.swarm
        let hasSwarm = swarm?.hasBoard == true
        let extraTasks = chat.extraBackgroundTasks
        if !hasTree && !hasSwarm && extraTasks.isEmpty { return nil }
        if hasTree, let tree, !hasSwarm, extraTasks.isEmpty {
            return agentTreeSummary(tree)
        }
        if hasSwarm, let swarm, !hasTree, extraTasks.isEmpty {
            return swarmSummary(swarm)
        }
        if !extraTasks.isEmpty, !hasTree, !hasSwarm {
            return extraTasksSummary(extraTasks)
        }
        return coexistSummary(
            extraTasks: extraTasks,
            swarm: hasSwarm ? swarm : nil,
            tree: hasTree ? tree : nil)
    }

    var body: some View {
        let summary = stripSummary
        VStack(spacing: 6) {
            if let todos { todoStrip(todos) }
            if let summary { taskStrip(summary) }
        }
        .sheet(item: $presentedSheet) { destination in
            NavigationStack {
                switch destination {
                case .agentTree:
                    AgentTreeBoardView(openChat: { presentedSheet = nil })
                        .taskPages { presentedSheet = nil }
                case .swarm:
                    SwarmBoardView(openChat: { presentedSheet = nil })
                        .taskPages { presentedSheet = nil }
                case .tasks:
                    ChatTasksView()
                }
            }
        }
    }

    /// 清单条一行里说的：正在做的那一项用进行时，没在做时是下一项。
    private static func line(_ todo: Todo) -> String {
        todo.status == "in_progress" ? todo.activeForm : todo.content
    }

    private func todoStrip(_ list: [Todo]) -> some View {
        let current = list.first { $0.status == "in_progress" } ?? list.first { $0.status == "pending" }
        let done = list.filter { $0.status == "completed" }.count
        let position = min(done + (list.contains { $0.status == "in_progress" } ? 1 : 0), list.count)
        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                Button { withAnimation { expanded.toggle() } } label: {
                    HStack(spacing: 8) {
                        Image(systemName: "checklist")
                        Text(verbatim: "\(position)/\(list.count)").monospacedDigit()
                        Text(current.map(Self.line) ?? String(localized: "全部完成"))
                            .lineLimit(1)
                        Spacer(minLength: 0)
                        Image(systemName: expanded ? "chevron.down" : "chevron.right")
                    }
                }
                .foregroundStyle(.primary)
                Button("收起", systemImage: "xmark") { dismissed = list }
                    .labelStyle(.iconOnly)
                    .foregroundStyle(.secondary)
            }
            if expanded {
                ForEach(list) { todo in
                    Label {
                        Text(todo.content)
                            .strikethrough(todo.status == "completed")
                            .foregroundStyle(todo.status == "completed" ? .secondary : .primary)
                    } icon: {
                        Image(systemName: todo.status == "completed" ? "checkmark.circle.fill"
                              : todo.status == "in_progress" ? "circle.dotted.circle" : "circle")
                    }
                }
            }
        }
        .font(.footnote)
        .padding(10)
        .glassEffect(.regular, in: .zetaRect(ZetaCorner.card))
    }

    private func taskStrip(_ summary: StripSummary) -> some View {
        Button { presentedSheet = summary.destination } label: {
            HStack(spacing: 8) {
                Image(systemName: summary.symbol)
                VStack(alignment: .leading, spacing: 1) {
                    Text(summary.title).lineLimit(1)
                    if !summary.detail.isEmpty {
                        Text(summary.detail)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: 0)
                Image(systemName: "chevron.right").foregroundStyle(.secondary)
            }
            .font(.footnote)
            .padding(10)
        }
        .foregroundStyle(.primary)
        .glassEffect(.regular.interactive(), in: .zetaRect(ZetaCorner.card))
    }

    private func agentTreeSummary(_ tree: ChatAgentTree) -> StripSummary {
        let baseTitle = tree.displayTitle.singleLine
        if chat.process && tree.activeCount > 0 {
            let status = String(localized: "\(tree.activeCount) 项运行中")
            return StripSummary(
                title: "\(baseTitle) · \(status)",
                detail: tree.activeDetail,
                symbol: tree.alertCount > 0 ? "exclamationmark.triangle" : "arrow.triangle.branch",
                destination: .agentTree)
        }
        let nodes = String(localized: "共 \(tree.nonSwarmNodeCount) 个节点")
        return StripSummary(
            title: "\(baseTitle) · \(nodes)",
            detail: tree.idleDetail,
            symbol: "arrow.triangle.branch",
            destination: .agentTree)
    }

    private func swarmSummary(_ swarm: SwarmState) -> StripSummary {
        let activeCount = swarm.activeMembers.count
        let title = if swarm.remoteUnsupported == true {
            String(localized: "协同工作板")
        } else {
            String(localized: "协同工作板 · \(activeCount) 个成员")
        }
        let detail = swarm.title?.singleLine ?? ""
        return StripSummary(
            title: title,
            detail: detail,
            symbol: "person.3",
            destination: .swarm)
    }

    private func extraTasksSummary(_ extraTasks: [TaskInfo]) -> StripSummary {
        let running = extraTasks.filter(\.running)
        if let last = running.last {
            let progress = last.progress?.singleLine ?? ""
            return StripSummary(
                title: String(localized: "\(running.count) 个后台任务运行中"),
                detail: progress.isEmpty ? last.title : progress,
                symbol: "timer",
                destination: .tasks)
        }
        return StripSummary(
            title: String(localized: "所有后台任务均已结束"),
            detail: "",
            symbol: "timer",
            destination: .tasks)
    }

    private func coexistSummary(
        extraTasks: [TaskInfo], swarm: SwarmState?, tree: ChatAgentTree?
    ) -> StripSummary {
        let activeTotal = chat.dedupActiveTasks
        var sourceNames: [String] = []
        if let tree { sourceNames.append(tree.displayTitle.singleLine) }
        if swarm != nil { sourceNames.append(String(localized: "协同工作板")) }
        let sources = sourceNames.joined(separator: String(localized: "与"))
        let title: String = if activeTotal > 0, !sources.isEmpty {
            String(localized: "\(activeTotal) 项运行中 · 含\(sources)")
        } else if activeTotal > 0 {
            String(localized: "\(activeTotal) 个后台任务运行中")
        } else {
            String(localized: "后台运行 · 含\(sources)")
        }
        let detail = coexistDetail(runningExtra: extraTasks.filter(\.running), tree: tree, swarm: swarm)
        return StripSummary(title: title, detail: detail, symbol: "timer", destination: .tasks)
    }

    private func coexistDetail(
        runningExtra: [TaskInfo], tree: ChatAgentTree?, swarm: SwarmState?
    ) -> String {
        var parts: [String] = []
        if chat.process, let tree, tree.activeCount > 0 {
            parts.append(tree.activeDetail)
        }
        if let first = runningExtra.first {
            let progress = first.progress?.singleLine ?? ""
            parts.append(progress.isEmpty ? first.title : progress)
        }
        if let swarm {
            let label = swarm.title?.singleLine ?? ""
            if !label.isEmpty { parts.append(label) }
        }
        if parts.isEmpty, let tree {
            parts.append(tree.idleDetail)
        }
        return parts.joined(separator: " · ")
    }
}
