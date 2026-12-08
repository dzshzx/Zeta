import SwiftUI

/// 用量弹框（同手机版 UsageControls.kt、桌面版 usageDetails）：订阅额度（在用中转时没有这一节）、上下文（按程度变色和说明、
/// 自动压缩点）、本对话累计、各轮明细，最下面是压缩上下文。打开时让核心看一眼额度够不够新。
struct UsageSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let composer: ComposerState
    let busy: Bool
    let connected: Bool

    /// 上下文用量按程度的颜色：快满了红、该注意了黄、平时是主色。
    static func color(_ level: String) -> Color {
        switch level {
        case "critical": .red
        case "warning": .orange
        default: .accentColor
        }
    }

    private var usage: UsageInfo { composer.usage }

    var body: some View {
        NavigationStack {
            List {
                if let quota = composer.quota {
                    QuotaSection(quota: quota) { model.perform("composer.quota", ["force": true]) }
                }
                contextSection
                if usage.showTotals {
                    totalsSection
                }
                if !usage.turns.isEmpty {
                    turnsSection
                }
                Section {
                    Button("压缩上下文", systemImage: "arrow.down.right.and.arrow.up.left") {
                        model.perform("composer.compact")
                        dismiss()
                    }
                    .disabled(!connected || busy)
                }
            }
            .navigationTitle("用量")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("完成") { dismiss() }
                }
            }
        }
        .presentationDetents([.medium, .large])
        .onAppear { model.perform("composer.quota", ["force": false]) }
    }

    private var contextSection: some View {
        Section("上下文") {
            LabeledContent("上下文", value: usage.context.isEmpty ? "—" : usage.context)
            if let fraction = usage.fraction {
                ProgressView(value: min(max(fraction, 0), 1))
                    .tint(Self.color(usage.level))
            }
            ForEach(notes, id: \.self) { note in
                Text(note).font(.footnote).foregroundStyle(.secondary)
            }
        }
    }

    /// 上下文一节的说明（同桌面版 contextNotes）：非默认或告警状态、「模型 · 思考强度」、「自动压缩点 · 压缩次数」。
    private var notes: [String] {
        [contextStatusNote, contextMetaNote, contextCompactNote].compactMap { $0 }
    }

    private var contextStatusNote: String? {
        let critical = usage.level == "critical"
        if !usage.contextKnown { return String(localized: "首轮后显示") }
        if usage.autoCompactOff {
            return critical ? String(localized: "接近上限，请手动压缩") : String(localized: "自动压缩已关")
        }
        if critical { return String(localized: "接近上限，即将自动压缩") }
        if usage.contextEstimated { return String(localized: "估算值") }
        return nil
    }

    private var contextMetaNote: String? {
        var meta: [String] = []
        if !usage.model.isEmpty { meta.append(usage.model) }
        if !usage.appliedEffort.isEmpty {
            meta.append(
                String(
                    localized: "usage.effortMeta",
                    defaultValue: "思考 \(ConfigLabels.effort(usage.appliedEffort))",
                )
            )
        }
        return meta.isEmpty ? nil : meta.joined(separator: " · ")
    }

    private var contextCompactNote: String? {
        var parts: [String] = []
        if !usage.compactAt.isEmpty {
            parts.append(
                usage.compactPercent.map { String(localized: "自动压缩 \(usage.compactAt) (\($0)%)") }
                    ?? String(localized: "自动压缩 \(usage.compactAt)"))
        }
        if usage.compactions > 0 {
            parts.append(String(localized: "已压缩 \(usage.compactions) 次"))
        }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    private var totalsSection: some View {
        Section {
            LabeledContent("输入", value: usage.input)
            if usage.showCacheRead {
                LabeledContent("缓存读取", value: usage.cacheRead)
                LabeledContent("缓存率", value: usage.cacheHitRate)
            }
            if usage.showCacheWrite {
                LabeledContent("缓存写入", value: usage.cacheWrite)
            }
            LabeledContent("输出", value: usage.output)
            LabeledContent("费用", value: usage.cost)
        } header: {
            if usage.turnCount == 0 {
                Text("本对话累计")
            } else {
                Text("本对话累计（\(usage.turnCount) 轮）")
            }
        } footer: {
            if !totalsNote.isEmpty { Text(totalsNote) }
        }
    }

    /// 累计下面的说明（同桌面版 totalsNote）。
    private var totalsNote: String {
        var notes: [String] = []
        if usage.costPartial { notes.append(String(localized: "部分轮次未计费")) }
        if usage.earlier { notes.append(String(localized: "未含更早历史")) }
        return notes.joined(separator: " · ")
    }

    private func turnTitle(_ turn: UsageTurn) -> String {
        turn.duration.isEmpty
            ? String(localized: "第 \(turn.number) 轮") : String(localized: "第 \(turn.number) 轮 · \(turn.duration)")
    }

    private var turnsSection: some View {
        Section("各轮") {
            ForEach(usage.turns) { turn in
                VStack(alignment: .leading, spacing: 2) {
                    HStack {
                        Text(turnTitle(turn))
                        Spacer()
                        Text(turn.cost).monospacedDigit()
                    }
                    .font(.subheadline)
                    if !turn.detail.isEmpty {
                        Text(turn.detail)
                            .font(.caption)
                            .monospacedDigit()
                            .foregroundStyle(.secondary)
                    }
                }
            }
        }
    }
}
