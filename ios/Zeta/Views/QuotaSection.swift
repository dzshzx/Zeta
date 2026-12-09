import SwiftUI

/// 订阅额度一节（设置的账号与额度页、输入栏的用量弹框共用）：各窗口用了多少、什么时候重置，额外用量，说明和刷新。
/// 在用中转、还不知道时核心不给额度（accounts.Quota.Shown），调用方就不放这一节；当前账号登录已失效时只说「登录已失效」。
struct QuotaSection: View {
    let quota: QuotaView
    /// 点「刷新」时做的事：向 Claude Code 要一次新的数。
    let refresh: () -> Void

    var body: some View {
        if quota.loginEnded == true {
            Section {
                Text("登录已失效")
            } header: {
                header
            }
        } else {
            details
        }
    }

    private var header: some View {
        HStack {
            Text("订阅额度")
            Spacer()
            Text(quota.plan)
        }
    }

    private var details: some View {
        Section {
            if quota.blocked {
                let until = quota.blockedUntil
                Text(until.isEmpty ? String(localized: "额度已用尽") : String(localized: "额度已用尽，\(until)恢复"))
                    .foregroundStyle(.red)
            }
            if !quota.unavailable {
                ForEach(quota.windows) { window in
                    VStack(alignment: .leading, spacing: 4) {
                        LabeledContent(window.label, value: "\(window.percent)%")
                        ProgressView(value: Self.clampedFraction(window.used)).tint(Self.color(window.severity))
                        if !window.reset.isEmpty {
                            Text(window.reset).font(.caption).foregroundStyle(.secondary)
                        }
                    }
                }
            }
            if let extra = quota.extra {
                let label = extra.label.flatMap { $0.isEmpty ? nil : $0 } ?? String(localized: "额外用量")
                VStack(alignment: .leading, spacing: 4) {
                    LabeledContent(label, value: extra.amount.isEmpty ? String(localized: "已开启") : extra.amount)
                    if let used = extra.used { ProgressView(value: Self.clampedFraction(used)) }
                    if let detail = extra.detail, !detail.isEmpty {
                        Text(detail).font(.caption).foregroundStyle(.secondary)
                    }
                }
            }
            Button(quota.refreshing ? String(localized: "正在刷新") : String(localized: "刷新"),
                   systemImage: "arrow.clockwise", action: refresh)
                .disabled(quota.refreshing)
        } header: {
            header
        } footer: {
            Text(quota.footnote)
        }
    }

    /// 进度条比例收敛到 [0, 1]，非有限数回落 0，避免 ProgressView 越界告警。
    static func clampedFraction(_ value: Double) -> Double {
        guard value.isFinite else { return 0 }
        return min(max(value, 0), 1)
    }

    /// 程度的颜色：快满了红、该注意了橙。
    static func color(_ severity: String) -> Color {
        switch severity {
        case "critical": .red
        case "warning": .orange
        default: .accentColor
        }
    }
}
