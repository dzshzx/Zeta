import SwiftUI

/// 连续的思考与工具调用折成的一张卡：收起时一行（在跑时转圈、说在做什么和已执行时间），展开是各步。
struct WorkView: View {
    let steps: [Step]
    var subagentID: String?
    @State private var expanded = false

    var body: some View {
        let running = steps.last(where: \.isRunning)
        DisclosureGroup(isExpanded: $expanded) {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(steps) { StepView(step: $0, subagentID: subagentID) }
            }
            .padding(.top, 6)
        } label: {
            HStack(spacing: 6) {
                if running != nil {
                    ProgressView().controlSize(.small)
                } else {
                    Image(systemName: "checklist")
                }
                Text(title(running: running)).lineLimit(1)
                if let running, !running.isThinking, running.startedAt ?? 0 > 0 {
                    Spacer(minLength: 4)
                    StepElapsedLabel(step: running)
                }
            }
            .font(.subheadline)
            .foregroundStyle(.secondary)
        }
        .padding(10)
        .background(.fill.quinary, in: .zetaRect(ZetaCorner.card))
    }

    private func title(running: Step?) -> String {
        if let running {
            if running.isThinking { return String(localized: "正在思考") }
            return running.label
        }
        let tools = steps.filter { !$0.isThinking }.count
        return tools == 0 ? String(localized: "思考") : String(localized: "\(tools) 次工具调用")
    }
}

private struct StepView: View {
    let step: Step
    var subagentID: String?

    /// 起了子代理的那一步：点了进子代理页，不在原地展开（同桌面版）。
    private var isSubagent: Bool { step.subagent == true }

    var body: some View {
        if isSubagent {
            NavigationLink {
                SubagentView(toolUseID: step.id)
            } label: {
                stepLabel(showDiff: false)
            }
            .accessibilityHint(Text("查看子代理的步骤"))
        } else if step.isThinking {
            DisclosureGroup {
                MarkdownView(text: step.text)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            } label: {
                Label(thinkingTitle, systemImage: "brain").font(.footnote)
            }
        } else if step.hasExpandableContent {
            DisclosureGroup {
                detail
            } label: {
                stepLabel(showDiff: true).copyPathContextMenu(step.filePath)
            }
        } else {
            stepLabel(showDiff: true).copyPathContextMenu(step.filePath)
        }
    }

    private func stepLabel(showDiff: Bool) -> some View {
        HStack(spacing: 6) {
            leadingIcon
                .frame(width: 16)
            Text(step.label)
                .font(.footnote)
                .lineLimit(1)
            if showDiff, let diff = step.diff {
                Text("+\(diff.added)").font(.caption.monospaced()).foregroundStyle(.green)
                Text("-\(diff.removed)").font(.caption.monospaced()).foregroundStyle(.red)
            }
            Spacer(minLength: 4)
            if step.failed {
                Image(systemName: "xmark.circle.fill")
                    .foregroundStyle(.red)
                    .font(.caption)
            }
            StepElapsedLabel(step: step)
        }
    }

    /// 展开后：改文件的是红绿对比，别的是核心给的详情（命令、参数），后面接结果。
    private var detail: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let diff = step.diff {
                FileChangeView(diff: diff)
            } else {
                if let path = step.filePath {
                    FilePathBar(path: path)
                }
                ToolDetailBlock(
                    stepID: step.id,
                    subagentID: subagentID ?? "",
                    name: step.name,
                    input: step.input,
                    hasDetail: step.hasDetail == true || step.input != nil,
                    running: step.isRunning
                )
                if step.clipped == true {
                    Text("参数过长，仅显示部分内容").font(.caption).foregroundStyle(.secondary)
                }
            }
            ForEach(step.images ?? [], id: \.cacheKey) { ChatImageView(image: $0, subagentID: subagentID) }
            if step.diff == nil {
                ScrollView(.horizontal) {
                    Text(step.result.isEmpty ? String(localized: "（没有输出）") : String(step.result.prefix(4000)))
                        .font(.caption.monospaced())
                        .textSelection(.enabled)
                        .padding(8)
                }
                .background(.fill.tertiary, in: .zetaRect(ZetaCorner.nested))
            }
        }
    }

    private var thinkingTitle: String {
        if step.isRunning { return String(localized: "正在思考") }
        if let seconds = step.seconds { return String(localized: "思考了 \(seconds) 秒") }
        return String(localized: "思考")
    }

    @ViewBuilder
    private var leadingIcon: some View {
        if step.isRunning {
            ProgressView().controlSize(.mini)
        } else {
            Image(systemName: step.symbol)
                .font(.caption)
                .foregroundStyle(.secondary)
        }
    }
}

/// 工具步骤的已执行或总耗时：运行中每秒更新，已完成且满 1 秒时静态显示。
private struct StepElapsedLabel: View {
    let step: Step

    var body: some View {
        if step.isRunning, let startMs = step.startedAt, startMs > 0 {
            let start = Date(timeIntervalSince1970: TimeInterval(startMs) / 1000)
            TimelineView(.periodic(from: start, by: 1)) { context in
                if let duration = step.elapsed(now: context.date) {
                    elapsedText(duration)
                }
            }
        } else if let duration = step.elapsed(now: .now), duration >= .seconds(1) {
            elapsedText(duration)
        }
    }

    private func elapsedText(_ duration: Duration) -> some View {
        Text(duration, format: TaskInfo.elapsedStyle)
            .font(.caption.monospacedDigit())
            .foregroundStyle(.secondary)
            .lineLimit(1)
            .fixedSize()
    }
}
