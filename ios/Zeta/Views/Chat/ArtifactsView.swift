import SwiftUI
import UIKit

/// 对话产物（Antigravity 对话写进会话目录的文件），从聊天页右上角「更多」菜单打开。页面不分组、不列图标行，直接露出内容：
/// 图片是一排能横着滑的大图，点了看大图；Markdown 和文字各是一张卡片，上面是正文开头的样子，点开是另一页；
/// 认不出的文件缩成末尾的几个小标签。
struct ArtifactsSheet: View {
    @Environment(\.dismiss) private var dismiss
    let artifacts: [ArtifactInfo]

    private var images: [ArtifactInfo] { artifacts.filter { $0.section == .image } }
    private var documents: [ArtifactInfo] { artifacts.filter { $0.section == .document } }
    private var others: [ArtifactInfo] { artifacts.filter { $0.section == .other } }

    var body: some View {
        NavigationStack {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 12) {
                    if artifacts.isEmpty {
                        Text("这个对话还没有产物").foregroundStyle(.secondary).padding(.horizontal, 16)
                    }
                    if !images.isEmpty {
                        ScrollView(.horizontal, showsIndicators: false) {
                            LazyHStack(spacing: 10) {
                                ForEach(images) { item in ArtifactImageCard(item: item) }
                            }
                            .padding(.horizontal, 16)
                        }
                    }
                    ForEach(documents) { item in
                        NavigationLink(value: item) { ArtifactDocumentCard(item: item) }
                            .buttonStyle(.plain)
                            .padding(.horizontal, 16)
                    }
                    if !others.isEmpty {
                        ArtifactOtherFiles(files: others).padding(.horizontal, 20).padding(.top, 4)
                    }
                }
                .padding(.vertical, 12)
            }
            .background(Color(.systemGroupedBackground))
            .navigationTitle("对话产物")
            .navigationBarTitleDisplayMode(.inline)
            .navigationDestination(for: ArtifactInfo.self) { item in ArtifactDocumentView(item: item) }
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } }
            }
        }
    }
}

/// 产物页上的一块。
enum ArtifactSection { case image, document, other }

extension ArtifactInfo {
    /// 照核心给的 group 归到产物页的哪一块；认不出的分组、没带位置的图片归其余。
    var section: ArtifactSection {
        switch group ?? "" {
        case "image" where image != nil: .image
        case "document": .document
        default: .other
        }
    }

    /// 带单位的文件大小。
    var bytes: String { size.formatted(.byteCount(style: .file)) }

    /// 「大小 · 改动时间」；时间认不出时只有大小。
    var meta: String {
        // 小数秒先去掉：ISO8601DateFormatter 默认不认
        guard let updatedAt,
            let date = ISO8601DateFormatter().date(
                from: updatedAt.replacingOccurrences(of: "\\.\\d+", with: "", options: .regularExpression))
        else { return bytes }
        return bytes + " · " + date.formatted(date: .abbreviated, time: .shortened)
    }
}

/// 一张图片产物：按原比例的大图，文件名和大小压在图底下一条由透明渐到深色的带子上。卡片里画的是缩略图
/// （最长边是卡片高的 1.5 倍乘屏幕倍数），看大图时才取原图。
private struct ArtifactImageCard: View {
    @Environment(\.displayScale) private var displayScale
    let item: ArtifactInfo

    private static let height: CGFloat = 232

    var body: some View {
        if let image = item.image {
            let minEdge = Int((Self.height * displayScale).rounded())
            ChatImageView(
                image: image.thumbnail(minEdge: minEdge, maxEdge: minEdge * 3),
                maxHeight: Self.height, full: image)
                .overlay(alignment: .bottomLeading) {
                    VStack(alignment: .leading, spacing: 1) {
                        Text(item.name).font(.footnote.weight(.medium)).lineLimit(1).truncationMode(.middle)
                        Text(item.bytes).font(.caption2).opacity(0.78)
                    }
                    .foregroundStyle(.white)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 12)
                    .padding(.top, 28)
                    .padding(.bottom, 10)
                    .background(
                        LinearGradient(colors: [.clear, .black.opacity(0.62)], startPoint: .top, endPoint: .bottom))
                    .allowsHitTesting(false)
                }
                .clipShape(.rect(cornerRadius: 12))
                .copyPathContextMenu(item.path)
        }
    }
}

/// 一份文档产物的卡片：上面是正文开头的样子（Markdown 照回答的样子排，别的文字用等宽字），再长的裁掉、往下渐隐；
/// 下面一行小字是文件名、大小和改动时间。预览里的链接点不到，点哪里都是打开这份文档。
private struct ArtifactDocumentCard: View {
    let item: ArtifactInfo

    /// 正文预览最高多少。
    private static let previewHeight: CGFloat = 136

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let preview = item.preview, !preview.isEmpty {
                Group {
                    if item.kind == "markdown" {
                        MarkdownView(text: preview)
                    } else {
                        Text(preview).font(.caption.monospaced()).frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .padding(.horizontal, 16)
                .padding(.top, 14)
                .frame(maxHeight: Self.previewHeight, alignment: .top)
                .clipped()
                .mask(
                    LinearGradient(
                        stops: [.init(color: .black, location: 0.62), .init(color: .clear, location: 1)],
                        startPoint: .top, endPoint: .bottom))
                .allowsHitTesting(false)
            }
            HStack(spacing: 12) {
                Text(item.name).font(.footnote.weight(.medium)).lineLimit(1).truncationMode(.middle)
                Spacer(minLength: 0)
                Text(item.meta).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
        }
        .background(Color(.secondarySystemGroupedBackground))
        .clipShape(.rect(cornerRadius: 20, style: .continuous))
        .contentShape(.rect)
        .copyPathContextMenu(item.path)
    }
}

/// 不能在这里看的文件（不是图片也不是文字）：一行说明，下面是只写文件名和大小的小标签；有路径时点击或长按复制完整路径。
private struct ArtifactOtherFiles: View {
    let files: [ArtifactInfo]

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("不能在这里预览的文件").font(.footnote).foregroundStyle(.secondary)
            ForEach(files) { item in
                ArtifactOtherChip(item: item)
            }
        }
    }
}

private struct ArtifactOtherChip: View {
    let item: ArtifactInfo
    @State private var copied = false

    var body: some View {
        if let path = item.path.nonEmpty {
            let copy = {
                UIPasteboard.general.string = path
                copied = true
            }
            Button(action: copy) {
                chipBody(hasPath: true)
            }
            .buttonStyle(.plain)
            .contextMenu {
                Button("复制路径", systemImage: "doc.on.doc", action: copy)
            }
            .task(id: copied) {
                guard copied else { return }
                try? await Task.sleep(for: .milliseconds(1500))
                copied = false
            }
        } else {
            chipBody(hasPath: false)
        }
    }

    private func chipBody(hasPath: Bool) -> some View {
        HStack(spacing: 8) {
            Text(item.name).lineLimit(1).truncationMode(.middle)
            Text(item.bytes).foregroundStyle(.tertiary)
            if hasPath {
                Image(systemName: copied ? "checkmark" : "doc.on.doc")
                    .font(.caption2)
                    .foregroundStyle(copied ? Color.accentColor : Color.secondary)
            }
        }
        .font(.footnote)
        .foregroundStyle(.secondary)
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(Color(.tertiarySystemFill), in: .rect(cornerRadius: 12, style: .continuous))
    }
}

/// 一份文档产物：Markdown 照回答的样子排，别的文字用等宽字、按块惰性排版；顶栏支持复制全文、复制路径与切换折行。
private struct ArtifactDocumentView: View {
    @Environment(AppModel.self) private var model
    let item: ArtifactInfo
    @State private var content: ArtifactContent?
    @State private var chunks: [String] = []
    @State private var problem = ""
    @State private var wrapLines = false

    private var filePath: String? { item.path.nonEmpty ?? content?.path.nonEmpty }

    /// 纯文字每块多少行：一块是惰性列表里的一项。
    private static let chunkLines = 40

    private var isMarkdown: Bool { content?.kind == "markdown" }

    var body: some View {
        Group {
            if content == nil || isMarkdown || wrapLines {
                ScrollView { documentContent.padding() }
            } else {
                ScrollView([.horizontal, .vertical]) { documentContent.padding() }
                    .background(
                        Color(.secondarySystemGroupedBackground),
                        in: .rect(cornerRadius: 16, style: .continuous))
                    .clipShape(.rect(cornerRadius: 16, style: .continuous))
                    .padding(.horizontal, 16)
                    .padding(.vertical, 8)
            }
        }
        .navigationTitle(item.name)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if content != nil || filePath != nil {
                ToolbarItem(placement: .topBarTrailing) {
                    Menu("更多", systemImage: "ellipsis.circle") {
                        if let content {
                            Button("复制全文", systemImage: "doc.on.doc") {
                                UIPasteboard.general.string = content.content
                            }
                        }
                        if let path = filePath {
                            Button("复制路径", systemImage: "doc.on.doc") {
                                UIPasteboard.general.string = path
                            }
                        }
                        if content != nil {
                            Button {
                                wrapLines.toggle()
                            } label: {
                                Label(
                                    "自动折行",
                                    systemImage: wrapLines ? "checkmark" : "arrow.turn.down.left")
                            }
                        }
                    }
                }
            }
        }
        .task(id: item.name) { await load() }
    }

    @ViewBuilder private var documentContent: some View {
        LazyVStack(alignment: .leading, spacing: 0) {
            if let content {
                if content.kind == "markdown" {
                    MarkdownView(text: content.content)
                        .environment(\.markdownWrapCode, wrapLines)
                } else {
                    ForEach(Array(chunks.enumerated()), id: \.offset) { _, chunk in
                        Text(chunk)
                            .font(.footnote.monospaced())
                            .fixedSize(horizontal: !wrapLines, vertical: false)
                            .textSelection(.enabled)
                            .frame(maxWidth: wrapLines ? .infinity : nil, alignment: .leading)
                    }
                }
                if content.truncated == true {
                    Text("内容较长，只显示了前 512 KiB（共 \(content.size.formatted(.byteCount(style: .file)))）")
                        .font(.caption).foregroundStyle(.secondary).padding(.top, 12)
                }
            } else if !problem.isEmpty {
                Text("读不到这份产物：\(problem)").foregroundStyle(.secondary)
            } else {
                ProgressView().frame(maxWidth: .infinity).padding(.top, 40)
            }
        }
    }

    private func load() async {
        do {
            let got = try await model.request("chat.artifact_read", ["name": item.name], as: ArtifactContent.self)
            guard !Task.isCancelled else { return }
            if got.kind != "markdown" {
                let lines = got.content.split(separator: "\n", omittingEmptySubsequences: false)
                chunks = stride(from: 0, to: lines.count, by: Self.chunkLines).map { start in
                    lines[start..<min(start + Self.chunkLines, lines.count)].joined(separator: "\n")
                }
            }
            wrapLines = got.kind != "markdown"
            content = got
        } catch {
            guard !Task.isCancelled else { return }
            problem = error.localizedDescription
        }
    }
}
