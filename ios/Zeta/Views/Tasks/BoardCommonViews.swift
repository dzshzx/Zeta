import SwiftUI

/// 看板顶部的通用告警条目（供协同工作板与多代理执行树看板共用）。
struct BoardAlertItem: Identifiable, Hashable {
    let id: String
    let text: String
    let severity: String
    let targetID: String
}

/// 单条看板告警行：带目标 ID 时渲染为跳转子代理详情页的导航链接。
struct BoardAlertRow: View {
    let item: BoardAlertItem

    private var color: Color {
        item.severity == "error" ? .red : .orange
    }

    var body: some View {
        if !item.targetID.isEmpty {
            NavigationLink(value: TaskPage.subagent(item.targetID)) {
                label
            }
        } else {
            label
        }
    }

    private var label: some View {
        Label {
            Text(item.text).font(.footnote)
        } icon: {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(color)
        }
    }
}

/// 看板顶部的告警分组。
struct BoardAlertsSection: View {
    let items: [BoardAlertItem]

    var body: some View {
        Section("告警") {
            ForEach(items) { item in
                BoardAlertRow(item: item)
            }
        }
    }
}

/// 看板消息流的筛选胶囊按钮。
struct BoardFilterPill: View {
    let title: String
    let selected: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(title)
                .font(.caption)
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(
                    selected ? Color.accentColor.opacity(0.18) : Color.secondary.opacity(0.12),
                    in: .zetaCapsule
                )
                .foregroundStyle(selected ? Color.accentColor : Color.primary)
        }
        .buttonStyle(.plain)
    }
}

/// 看板消息流的「跟随最新」切换图标按钮。
struct BoardFollowLatestButton: View {
    let followingLatest: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: followingLatest ? "arrow.down.circle.fill" : "arrow.down.circle")
                .foregroundStyle(followingLatest ? Color.accentColor : Color.secondary)
        }
        .buttonStyle(.plain)
        .accessibilityLabel("跟随最新")
    }
}
