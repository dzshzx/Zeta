import SwiftUI
import UIKit

/// 聊天列表的一项（种类见 hub/chat/items），样子照桌面版的 chatview：用户消息是靠右的气泡（另一个会话发来的注明来自谁），
/// 回答是 Markdown，带文字的思考是灰色的 Markdown，提示是一行小字，思考与工具折成一张卡。
struct ItemView: View {
    let item: Item
    /// 查找时命中的项铺一层底色。
    var highlighted = false

    var body: some View {
        content
            .padding(highlighted ? 6 : 0)
            .background {
                if highlighted {
                    RoundedRectangle(cornerRadius: 12).fill(.yellow.opacity(0.18))
                }
            }
    }

    @ViewBuilder
    private var content: some View {
        switch item.kind {
        case .user:
            UserBubble(item: item)
        case .answer:
            AnswerText(text: item.text)
        case .thought:
            AnswerText(text: item.text)
                .font(.callout)
                .foregroundStyle(.secondary)
        case .notice:
            Label(item.text, systemImage: item.error == true ? "exclamationmark.triangle" : "info.circle")
                .font(.footnote)
                .foregroundStyle(
                    item.error == true ? AnyShapeStyle(Color.red) : AnyShapeStyle(HierarchicalShapeStyle.secondary))
                .textSelection(.enabled)
        case .work:
            WorkView(steps: item.steps ?? [])
        case .unknown:
            EmptyView()
        }
    }
}

/// 回答的 Markdown；里面引用的图（单独一行的 ![…](…)）照桌面版的 LinkedImageLoader 取。
struct AnswerText: View {
    let text: String

    var body: some View {
        MarkdownView(text: text) { alt, url in
            AnyView(
                VStack(alignment: .leading, spacing: 2) {
                    ChatImageView(image: ChatImage(linked: url))
                    if !alt.isEmpty { Text(alt).font(.caption).foregroundStyle(.secondary) }
                })
        }
    }
}

private struct UserBubble: View {
    let item: Item

    /// 用户消息里图片文件的缩小图和那个文件画成一张（Original），这些文件不再单列。
    private var files: [String] {
        let originals = Set((item.images ?? []).compactMap(\.original))
        return (item.files ?? []).filter { !originals.contains($0) }
    }

    var body: some View {
        HStack {
            Spacer(minLength: 48)
            VStack(alignment: .trailing, spacing: 4) {
                if let peer = item.peer, !peer.isEmpty {
                    Label("来自会话「\(peer)」", systemImage: "arrow.left.arrow.right")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                if let images = item.images, !images.isEmpty {
                    ScrollView(.horizontal) {
                        HStack {
                            ForEach(images, id: \.cacheKey) { ChatImageView(image: $0, maxHeight: 140) }
                        }
                    }
                    .scrollIndicators(.hidden)
                }
                if !item.text.isEmpty {
                    Text(item.text)
                        .textSelection(.enabled)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 10)
                        .background(bubble, in: .rect(cornerRadius: 20))
                }
                ForEach(files, id: \.self) { file in
                    Label(file, systemImage: "doc").font(.caption).foregroundStyle(.secondary).lineLimit(1)
                }
            }
        }
    }

    private var bubble: AnyShapeStyle {
        item.peer?.isEmpty == false
            ? AnyShapeStyle(Color.secondary.opacity(0.2)) : AnyShapeStyle(Color.accentColor.opacity(0.15))
    }
}

/// 连续的思考与工具调用折成的一张卡：收起时一行（在跑时转圈、说在做什么），展开是各步。
private struct WorkView: View {
    let steps: [Step]
    @State private var expanded = false

    var body: some View {
        DisclosureGroup(isExpanded: $expanded) {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(steps) { StepView(step: $0) }
            }
            .padding(.top, 6)
        } label: {
            HStack(spacing: 6) {
                if steps.contains(where: \.isRunning) {
                    ProgressView().controlSize(.small)
                } else {
                    Image(systemName: "checklist")
                }
                Text(title).lineLimit(1)
            }
            .font(.subheadline)
            .foregroundStyle(.secondary)
        }
        .padding(10)
        .background(.fill.quinary, in: .rect(cornerRadius: 14))
    }

    private var title: String {
        if let running = steps.last(where: \.isRunning) {
            if running.isThinking { return String(localized: "正在思考") }
            return running.label
        }
        let tools = steps.filter { !$0.isThinking }.count
        return tools == 0 ? String(localized: "思考") : String(localized: "\(tools) 次工具调用")
    }
}

private struct StepView: View {
    let step: Step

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
        } else {
            DisclosureGroup {
                detail
            } label: {
                stepLabel(showDiff: true).copyPathContextMenu(step.filePath)
            }
        }
    }

    private func stepLabel(showDiff: Bool) -> some View {
        HStack(spacing: 6) {
            status
            Image(systemName: step.symbol)
                .font(.caption)
                .foregroundStyle(.secondary)
            Text(step.label)
                .font(.footnote)
                .lineLimit(1)
            if showDiff, let diff = step.diff {
                Text("+\(diff.added)").font(.caption.monospaced()).foregroundStyle(.green)
                Text("-\(diff.removed)").font(.caption.monospaced()).foregroundStyle(.red)
            }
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
                ToolDetailBlock(name: step.name, input: step.input)
                if step.clipped == true {
                    Text("参数过长，仅显示部分内容").font(.caption).foregroundStyle(.secondary)
                }
            }
            ForEach(step.images ?? [], id: \.cacheKey) { ChatImageView(image: $0) }
            if step.diff == nil {
                ScrollView(.horizontal) {
                    Text(step.result.isEmpty ? String(localized: "（没有输出）") : String(step.result.prefix(4000)))
                        .font(.caption.monospaced())
                        .textSelection(.enabled)
                        .padding(8)
                }
                .background(.fill.tertiary, in: .rect(cornerRadius: 10))
            }
        }
    }

    private var thinkingTitle: String {
        if step.isRunning { return String(localized: "正在思考") }
        if let seconds = step.seconds { return String(localized: "思考了 \(seconds) 秒") }
        return String(localized: "思考")
    }

    @ViewBuilder
    private var status: some View {
        if step.isRunning {
            ProgressView().controlSize(.mini)
        } else if step.failed {
            Image(systemName: "xmark.circle.fill").foregroundStyle(.red).font(.caption)
        } else {
            Image(systemName: "checkmark.circle.fill").foregroundStyle(.green).font(.caption)
        }
    }
}

/// 通用的复制图标按钮，点击后短暂变为对勾反馈。
struct CopyButton: View {
    let text: String
    let label: String
    let copiedLabel: String
    var tintFeedback = false
    @State private var copied = false
    @State private var copySeq = 0

    var body: some View {
        let button = Button(
            copied ? copiedLabel : label,
            systemImage: copied ? "checkmark" : "doc.on.doc"
        ) {
            UIPasteboard.general.string = text
            copied = true
            copySeq &+= 1
        }
        .task(id: copySeq) {
            guard copySeq > 0 else { return }
            do {
                try await Task.sleep(for: .milliseconds(1500))
                copied = false
            } catch {}
        }
        if tintFeedback {
            button.foregroundStyle(copied ? Color.accentColor : Color.secondary)
        } else {
            button
        }
    }
}

extension View {
    /// 长按菜单附带「复制路径」；路径为空时不加。
    @ViewBuilder
    func copyPathContextMenu(_ path: String?) -> some View {
        if let path = path.nonEmpty {
            contextMenu {
                Button("复制路径", systemImage: "doc.on.doc") {
                    UIPasteboard.general.string = path
                }
            }
        } else {
            self
        }
    }
}

/// 文件路径条：单行等宽路径（中间省略）加右侧复制按钮，可选前置变动标签（如新文件、已重写）。
private struct FilePathBar: View {
    let path: String
    var label: String?

    var body: some View {
        HStack(spacing: 6) {
            if let label, !label.isEmpty {
                Text(label).font(.caption).foregroundStyle(.secondary)
            }
            Text(path)
                .font(.caption.monospaced())
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.middle)
            Spacer(minLength: 4)
            CopyButton(
                text: path,
                label: String(localized: "复制路径"),
                copiedLabel: String(localized: "已复制路径")
            )
                .labelStyle(.iconOnly)
                .font(.caption)
        }
    }
}

/// 改文件的红绿对比（同桌面版 filechange.go），照核心下发的 diff 画：各段之间隔一行，行号是文件里的时（numbered）
/// 用新文件的（删掉的行用原文件的），不是时不显示；参数被核心截断过时（truncated）说只画得出一部分。
/// 一行都没有时说是空文件或没有改动；长的只画前 [FileChangeView.maxLines] 行（不是懒加载的，几千行一次排出来会卡）。
struct FileChangeView: View {
    let diff: FileDiff
    static let maxLines = 200

    var body: some View {
        let (hunks, hidden) = shown
        VStack(alignment: .leading, spacing: 4) {
            if let path = diff.path.nonEmpty {
                FilePathBar(path: path, label: diff.label)
            } else if let label = diff.label {
                Text(label).font(.caption).foregroundStyle(.secondary)
            }
            if hunks.isEmpty {
                Text(diff.created == true ? String(localized: "空文件") : String(localized: "没有改动"))
                    .font(.caption).foregroundStyle(.secondary)
            } else {
                ScrollView(.horizontal) {
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(Array(hunks.enumerated()), id: \.offset) { index, hunk in
                            if index > 0 {
                                Text("⋯").font(.caption2).foregroundStyle(.secondary).padding(.vertical, 2)
                            }
                            ForEach(Array(hunk.lines.enumerated()), id: \.offset) { _, line in
                                row(line)
                            }
                        }
                    }
                    .font(.caption.monospaced())
                    .textSelection(.enabled)
                }
                .background(.fill.quaternary, in: .rect(cornerRadius: 10))
            }
            if hidden > 0 {
                Text("还有 \(hidden) 行没显示").font(.caption).foregroundStyle(.secondary)
            }
            if diff.truncated == true {
                Text("变更内容过长，仅显示部分内容").font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    /// 要画的各段（合起来最多 [maxLines] 行）和没画的行数。
    private var shown: (hunks: [FileDiff.Hunk], hidden: Int) {
        var left = Self.maxLines
        var out: [FileDiff.Hunk] = []
        var hidden = 0
        for hunk in diff.hunks {
            let take = min(left, hunk.lines.count)
            if take > 0 { out.append(FileDiff.Hunk(lines: Array(hunk.lines.prefix(take)))) }
            hidden += hunk.lines.count - take
            left -= take
        }
        return (out, hidden)
    }

    private func row(_ line: FileDiff.Line) -> some View {
        let number = diff.numbered == true ? (line.kind == "removed" ? line.old : line.new) : 0
        let sign = line.kind == "added" ? "+" : line.kind == "removed" ? "-" : " "
        let tint: Color =
            line.kind == "added" ? .green.opacity(0.15) : line.kind == "removed" ? .red.opacity(0.15) : .clear
        return HStack(spacing: 6) {
            Text(number > 0 ? String(number) : "")
                .frame(minWidth: 32, alignment: .trailing)
                .foregroundStyle(.secondary)
            Text(sign + line.text)
                .fixedSize()
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 6)
        .background(tint)
    }
}
