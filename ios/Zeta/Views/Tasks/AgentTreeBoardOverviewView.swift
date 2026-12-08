import SwiftUI

/// 执行树「总览与阶段」页签：可点击告警横幅、`/boost` 按协调调度 + 第 N 轮阶段分组卡片，或普通多层树缩进列表。
struct AgentTreeOverviewSections: View {
    let board: AgentTreePage

    var body: some View {
        if !board.alerts.isEmpty {
            BoardAlertsSection(items: board.alerts.map {
                BoardAlertItem(
                    id: $0.id,
                    text: $0.displayText,
                    severity: $0.severity,
                    targetID: $0.nodeId)
            })
        }
        if board.mode == "boost", !board.pipelines.isEmpty {
            boostPipelineSections
        } else {
            genericNodesSection
        }
    }

    @ViewBuilder
    private var boostPipelineSections: some View {
        let count = board.pipelines.count
        ForEach(Array(board.pipelines.enumerated()), id: \.element.id) { idx, pipeline in
            let isLastPipeline = idx == count - 1
            let coordHeader = count == 1 || pipeline.title.isEmpty
                ? String(localized: "协调调度")
                : "\(String(localized: "协调调度")) · \(pipeline.title)"
            Section {
                AgentTreeNodeRow(node: pipeline.coordinator, showStagePill: false, indentLevel: 0)
            } header: {
                Text(coordHeader)
            } footer: {
                if isLastPipeline && pipeline.rounds.isEmpty {
                    Text("点击任意节点进入子代理查看页，查看完整步骤。")
                }
            }
            ForEach(Array(pipeline.rounds.enumerated()), id: \.element.id) { roundIdx, round in
                let isLastGroup = isLastPipeline && roundIdx == pipeline.rounds.count - 1
                Section {
                    ForEach(round.stages) { stage in
                        AgentTreeNodeRow(node: stage, showStagePill: true, indentLevel: 0)
                    }
                } header: {
                    Text(round.displayLabel)
                } footer: {
                    if isLastGroup {
                        Text("点击任意节点进入子代理查看页，查看完整步骤。")
                    }
                }
            }
        }
    }

    private var genericNodesSection: some View {
        Section {
            if board.nodes.isEmpty {
                if board.loaded {
                    Text("暂无执行节点").foregroundStyle(.secondary)
                } else {
                    LoadingRow()
                }
            }
            ForEach(board.nodes) { node in
                let indent = min(max(node.depth - 1, 0), 4)
                AgentTreeNodeRow(
                    node: node,
                    showStagePill: !node.stageLabel.isEmpty,
                    indentLevel: indent)
            }
        } header: {
            Text("执行节点")
        } footer: {
            if !board.nodes.isEmpty {
                Text("点击任意节点进入子代理查看页，查看完整步骤。")
            }
        }
    }
}

/// 单个执行树节点行：状态圆点、可选阶段标签、角色名、动作或摘要、元信息与右侧状态词。
private struct AgentTreeNodeRow: View {
    let node: AgentTreeNode
    let showStagePill: Bool
    let indentLevel: Int

    var body: some View {
        if !node.id.isEmpty {
            NavigationLink(value: TaskPage.subagent(node.id)) {
                rowContent
            }
        } else {
            rowContent
        }
    }

    private var rowContent: some View {
        let metaLine = AgentTreeFormatting.nodeMetaLine(node)
        return VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Circle()
                    .fill(dotColor)
                    .frame(width: 8, height: 8)
                if showStagePill && !node.stageLabel.isEmpty {
                    Text(node.stageLabel)
                        .font(.caption2.weight(.medium))
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(.quaternary, in: .zetaCapsule)
                }
                Text(node.displayTitle)
                    .font(.body.weight(.medium))
                    .lineLimit(1)
                Spacer(minLength: 4)
                Text(node.displayStatusLabel)
                    .font(.caption)
                    .foregroundStyle(statusColor)
            }
            if !node.detailText.isEmpty {
                Text(node.detailText)
                    .font(.caption)
                    .foregroundStyle(detailColor)
                    .lineLimit(2)
            }
            if !metaLine.isEmpty {
                Text(metaLine)
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
        }
        .padding(.leading, CGFloat(indentLevel) * 14)
        .padding(.vertical, 2)
    }

    private var detailColor: Color {
        if let failureText = node.failure?.text, !failureText.isEmpty {
            return node.alertSeverity == "warning" ? .orange : .red
        }
        return node.isRunning ? .primary : .secondary
    }

    private var dotColor: Color {
        switch node.alertSeverity {
        case "error": return .red
        case "warning": return .orange
        default: break
        }
        switch node.status.lowercased() {
        case "running": return .accentColor
        case "completed": return .green
        case "failed": return .red
        case "waiting": return .secondary
        default: return .secondary.opacity(0.45)
        }
    }

    private var statusColor: Color {
        switch node.alertSeverity {
        case "error": return .red
        case "warning": return .orange
        default: break
        }
        switch node.status.lowercased() {
        case "running": return .accentColor
        case "completed": return .green
        case "failed": return .red
        default: return .secondary
        }
    }
}

/// 后台任务汇总页顶部的多代理执行树直达卡片。
struct AgentTreeEntrySection: View {
    let tree: ChatAgentTree
    let processAlive: Bool

    var body: some View {
        Section("多代理执行树") {
            NavigationLink(value: TaskPage.agentTreeBoard) {
                HStack(spacing: 10) {
                    Image(systemName: "arrow.triangle.branch")
                        .foregroundStyle(.secondary)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(tree.displayTitle.singleLine).lineLimit(1)
                        let summary = AgentTreeFormatting.entrySummary(tree, processAlive: processAlive)
                        if !summary.isEmpty {
                            Text(summary)
                                .font(.caption)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                    }
                    Spacer(minLength: 4)
                    if tree.alertCount > 0 {
                        Text("\(tree.alertCount) 告警")
                            .font(.caption)
                            .foregroundStyle(.orange)
                    } else if processAlive && tree.activeCount > 0 {
                        Text("\(tree.activeCount) 运行中")
                            .font(.caption)
                            .foregroundStyle(Color.accentColor)
                    }
                }
            }
        }
    }
}
