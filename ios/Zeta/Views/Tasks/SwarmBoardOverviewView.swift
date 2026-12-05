import SwiftUI

/// 总览与成员页签：告警、目标与任务计划、成员名册（点击成员或告警跳至成员子代理对话）。
struct SwarmOverviewSections: View {
    let board: SwarmPage
    @Binding var terminatedExpanded: Bool

    var body: some View {
        let entries = SwarmFormatting.roster(members: board.members, alerts: board.alerts)
        if !board.alerts.isEmpty {
            alertsSection
        }
        if let plan = board.plan, plan.hasContent {
            planSection(plan, entries: entries)
        }
        membersSection(entries: entries)
    }

    private var alertsSection: some View {
        Section("告警") {
            ForEach(board.alerts) { alert in
                let convID = SwarmFormatting.resolveConversationId(alert: alert, members: board.members)
                let color: Color = SwarmFormatting.alertTone(for: alert.kind) == .error ? .red : .orange
                if !convID.isEmpty {
                    NavigationLink(value: TaskPage.subagent(convID)) {
                        alertLabel(alert, color: color)
                    }
                } else {
                    alertLabel(alert, color: color)
                }
            }
        }
    }

    private func alertLabel(_ alert: SwarmAlertView, color: Color) -> some View {
        Label {
            Text(alert.displayText).font(.footnote)
        } icon: {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(color)
        }
    }

    private func planSection(_ plan: SwarmPlan, entries: [SwarmRosterEntry]) -> some View {
        let byName = Dictionary(
            entries.map { ($0.member.name.lowercased(), $0) },
            uniquingKeysWith: { first, _ in first })
        let taskMap = plan.tasks ?? [:]
        return Section("目标与计划") {
            if let goal = plan.goal, goal.hasContent {
                VStack(alignment: .leading, spacing: 4) {
                    if !goal.title.isEmpty { Text(goal.title).font(.headline) }
                    if !goal.line.isEmpty { Text(goal.line).font(.footnote).foregroundStyle(.secondary) }
                }
            }
            ForEach(plan.sections) { section in
                if let thread = section.thread, thread.hasHeader {
                    VStack(alignment: .leading, spacing: 2) {
                        if !thread.title.isEmpty { Text(thread.title).font(.subheadline.weight(.semibold)) }
                        if !thread.goal.isEmpty { Text(thread.goal).font(.caption).foregroundStyle(.secondary) }
                    }
                }
                ForEach(section.tasks, id: \.self) { name in
                    let entry = byName[name.lowercased()]
                    HStack(alignment: .top, spacing: 8) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(name).font(.subheadline)
                            if let desc = taskMap[name], !desc.isEmpty {
                                Text(desc).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        Spacer(minLength: 4)
                        if let entry, !entry.statusWord.isEmpty {
                            Text(entry.statusWord)
                                .font(.caption)
                                .foregroundStyle(statusColor(entry))
                        }
                    }
                }
            }
        }
    }

    private func membersSection(entries: [SwarmRosterEntry]) -> some View {
        let sorted = entries.sorted { $0.member.sortRank < $1.member.sortRank }
        let active = sorted.filter { !$0.member.isTerminated }
        let terminated = sorted.filter(\.member.isTerminated)
        return Section {
            if board.members.isEmpty {
                if board.loaded {
                    Text("暂无成员").foregroundStyle(.secondary)
                } else {
                    LoadingRow()
                }
            }
            ForEach(active) { entry in memberRow(entry) }
            if !terminated.isEmpty {
                DisclosureGroup(
                    String(localized: "已终止（\(terminated.count)）"),
                    isExpanded: $terminatedExpanded
                ) {
                    ForEach(terminated) { entry in memberRow(entry) }
                }
            }
        } header: {
            Text("成员")
        } footer: {
            if !board.members.isEmpty {
                Text("点击带对话记录的成员可查看其执行步骤。")
            }
        }
    }

    @ViewBuilder
    private func memberRow(_ entry: SwarmRosterEntry) -> some View {
        let convID = entry.member.conversationId
        if !convID.isEmpty {
            NavigationLink(value: TaskPage.subagent(convID)) {
                memberContent(entry)
            }
        } else {
            memberContent(entry)
        }
    }

    private func memberContent(_ entry: SwarmRosterEntry) -> some View {
        let member = entry.member
        return VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Circle()
                    .fill(dotColor(entry))
                    .frame(width: 8, height: 8)
                Text(member.name).font(.body.weight(.medium))
                if !member.roleLabel.isEmpty {
                    Text(member.roleLabel)
                        .font(.caption2)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(.quaternary, in: Capsule())
                }
                Spacer(minLength: 4)
                Text(entry.statusWord)
                    .font(.caption)
                    .foregroundStyle(statusColor(entry))
            }
            if let failure = member.failure, !failure.text.isEmpty {
                Text(failure.text)
                    .font(.caption)
                    .foregroundStyle(entry.alertTone == .warning ? .orange : .red)
                    .lineLimit(2)
            } else if !member.activity.isEmpty {
                Text(member.activity)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
            }
            Text(SwarmFormatting.memberMetaLine(member))
                .font(.caption2)
                .foregroundStyle(.secondary)
        }
        .padding(.vertical, 2)
    }

    private func dotColor(_ entry: SwarmRosterEntry) -> Color {
        if let alert = entry.alertTone {
            return alert == .error ? .red : .orange
        }
        switch entry.member.status {
        case "working": return .accentColor
        case "waiting": return .secondary
        default: return .secondary.opacity(0.45)
        }
    }

    private func statusColor(_ entry: SwarmRosterEntry) -> Color {
        if let alert = entry.alertTone {
            return alert == .error ? .red : .orange
        }
        return entry.member.status == "working" ? .accentColor : .secondary
    }
}
