import SwiftUI

/// 执行树「汇报与交接」页签：节点筛选芯片栏、跟随最新开关与消息卡片流（支持按需拉取并展开/收起全文）。
struct AgentTreeMessagesSections: View {
    let board: AgentTreePage
    let nodeFilter: String
    let followingLatest: Bool
    let expandedMessages: [String: AgentTreeMessageContent]
    let loadingMessageKeys: Set<String>
    let messageErrors: [String: String]
    let onSelectNode: (String) -> Void
    let onToggleFollow: () -> Void
    let onExpandMessage: (AgentTreeMessage) -> Void
    let onCollapseMessage: (String) -> Void

    private var choices: [AgentTreeFilterChoice] {
        AgentTreeFormatting.nodeFilterChoices(board)
    }

    var body: some View {
        filterSection
        messagesSection
    }

    private var filterSection: some View {
        Section {
            HStack(spacing: 8) {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        BoardFilterPill(title: String(localized: "全部"), selected: nodeFilter.isEmpty) {
                            onSelectNode("")
                        }
                        ForEach(choices) { choice in
                            let selected = nodeFilter == choice.id
                            BoardFilterPill(title: choice.label, selected: selected) {
                                onSelectNode(selected ? "" : choice.id)
                            }
                        }
                    }
                }
                BoardFollowLatestButton(followingLatest: followingLatest, action: onToggleFollow)
            }
        }
    }

    private var messagesSection: some View {
        Section {
            if board.messages.isEmpty {
                if !board.loaded {
                    LoadingRow()
                } else if !nodeFilter.isEmpty {
                    Text("当前筛选下没有记录").foregroundStyle(.secondary)
                } else {
                    Text("还没有汇报或交接记录").foregroundStyle(.secondary)
                }
            }
            ForEach(board.messages, id: \.uniqueKey) { msg in
                let key = msg.uniqueKey
                AgentTreeMessageRow(
                    msg: msg,
                    expanded: expandedMessages[key],
                    loading: loadingMessageKeys.contains(key),
                    error: messageErrors[key],
                    onExpand: { onExpandMessage(msg) },
                    onCollapse: { onCollapseMessage(key) })
                    .id("agent-tree-msg-\(key)")
            }
        }
    }
}

private struct AgentTreeMessageRow: View {
    let msg: AgentTreeMessage
    let expanded: AgentTreeMessageContent?
    let loading: Bool
    let error: String?
    let onExpand: () -> Void
    let onCollapse: () -> Void

    private var bodyText: String {
        if let content = expanded?.content, !content.isEmpty {
            return content
        }
        return msg.preview
    }

    private var kindColor: Color {
        switch msg.kind.lowercased() {
        case "report": .accentColor
        case "error": .red
        case "notice": .orange
        default: .secondary
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            headerRow
            if !msg.title.isEmpty {
                Text(msg.title)
                    .font(.subheadline.weight(.semibold))
            }
            if !bodyText.isEmpty {
                Text(bodyText)
                    .font(.callout)
                    .textSelection(.enabled)
            }
            if let error, !error.isEmpty {
                Text("读取全文失败：\(error)")
                    .font(.caption)
                    .foregroundStyle(.red)
            }
            if msg.truncated || expanded != nil {
                footerRow
            }
        }
        .padding(.vertical, 4)
    }

    private var headerRow: some View {
        HStack(spacing: 6) {
            Text(msg.kindLabel)
                .font(.caption2.weight(.medium))
                .padding(.horizontal, 6)
                .padding(.vertical, 2)
                .background(kindColor.opacity(0.14), in: .zetaCapsule)
                .foregroundStyle(kindColor)
            routeLabel
                .lineLimit(1)
            Spacer(minLength: 4)
            if !msg.displayTime.isEmpty {
                Text(msg.displayTime)
                    .font(.caption2.monospacedDigit())
                    .foregroundStyle(.secondary)
            }
        }
    }

    private var routeLabel: some View {
        let sender = msg.displayFrom
        let recipient = msg.displayTo
        return HStack(spacing: 3) {
            Text(sender)
                .font(.subheadline.weight(.semibold))
            if !recipient.isEmpty && recipient != sender {
                Text(verbatim: "→ \(recipient)")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
    }

    private var footerRow: some View {
        HStack(spacing: 8) {
            if let expanded {
                Button("收起全文", action: onCollapse)
                    .font(.caption)
                    .buttonStyle(.bordered)
                    .controlSize(.mini)
                if expanded.truncated {
                    Text("全文超过上限，仅展示前段内容")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            } else {
                Button(action: onExpand) {
                    HStack(spacing: 4) {
                        if loading { ProgressView().controlSize(.mini) }
                        Text(loading ? String(localized: "正在读取全文…") : String(localized: "展开全文"))
                    }
                }
                .font(.caption)
                .buttonStyle(.bordered)
                .controlSize(.mini)
                .disabled(loading)
            }
        }
    }
}
