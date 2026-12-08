import SwiftUI

/// 总览与成员页签：告警、目标与任务计划、成员名册（点击成员或告警跳至成员子代理对话）。
struct SwarmOverviewSections: View {
    let board: SwarmPage
    @Binding var terminatedExpanded: Bool

    var body: some View {
        if !board.alerts.isEmpty {
            alertsSection
        }
        if let plan = board.plan, plan.hasContent {
            planSection(plan)
        }
        membersSection
    }

    private var alertsSection: some View {
        Section("告警") {
            ForEach(board.alerts) { alert in
                let color: Color = alert.severity == "error" ? .red : .orange
                if !alert.conversationId.isEmpty {
                    NavigationLink(value: TaskPage.subagent(alert.conversationId)) {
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

    private func planSection(_ plan: SwarmPlan) -> some View {
        let byName = Dictionary(
            board.members.map { ($0.name.lowercased(), $0) },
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
                    let member = byName[name.lowercased()]
                    HStack(alignment: .top, spacing: 8) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(name).font(.subheadline)
                            if let desc = taskMap[name], !desc.isEmpty {
                                Text(desc).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        Spacer(minLength: 4)
                        if let member, !member.displayStatusLabel.isEmpty {
                            Text(member.displayStatusLabel)
                                .font(.caption)
                                .foregroundStyle(statusColor(member))
                        }
                    }
                }
            }
        }
    }

    private var membersSection: some View {
        let active = board.activeMembers
        let terminated = board.terminatedMembers
        let hasMembers = !active.isEmpty || !terminated.isEmpty
        return Section {
            if !hasMembers {
                if board.loaded {
                    Text("暂无成员").foregroundStyle(.secondary)
                } else {
                    LoadingRow()
                }
            }
            ForEach(active) { member in memberRow(member) }
            if !terminated.isEmpty {
                DisclosureGroup(
                    String(localized: "已终止（\(terminated.count)）"),
                    isExpanded: $terminatedExpanded
                ) {
                    ForEach(terminated) { member in memberRow(member) }
                }
            }
        } header: {
            Text("成员")
        } footer: {
            if hasMembers {
                Text("点击带对话记录的成员可查看其执行步骤。")
            }
        }
    }

    @ViewBuilder
    private func memberRow(_ member: SwarmBoardMember) -> some View {
        if !member.conversationId.isEmpty {
            NavigationLink(value: TaskPage.subagent(member.conversationId)) {
                memberContent(member)
            }
        } else {
            memberContent(member)
        }
    }

    private func memberContent(_ member: SwarmBoardMember) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Circle()
                    .fill(dotColor(member))
                    .frame(width: 8, height: 8)
                Text(member.name).font(.body.weight(.medium))
                if !member.roleLabel.isEmpty {
                    Text(member.roleLabel)
                        .font(.caption2)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(.quaternary, in: .zetaCapsule)
                }
                Spacer(minLength: 4)
                Text(member.displayStatusLabel)
                    .font(.caption)
                    .foregroundStyle(statusColor(member))
            }
            if let failure = member.failure, !failure.text.isEmpty {
                Text(failure.text)
                    .font(.caption)
                    .foregroundStyle(member.alertSeverity == "warning" ? .orange : .red)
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

    private func dotColor(_ member: SwarmBoardMember) -> Color {
        switch member.alertSeverity {
        case "error": return .red
        case "warning": return .orange
        default: break
        }
        switch member.status {
        case "working": return .accentColor
        case "waiting": return .secondary
        default: return .secondary.opacity(0.45)
        }
    }

    private func statusColor(_ member: SwarmBoardMember) -> Color {
        switch member.alertSeverity {
        case "error": .red
        case "warning": .orange
        default: member.status == "working" ? .accentColor : .secondary
        }
    }
}
