import SwiftUI

/// 会话产物（Antigravity 对话写进会话目录的文件），从聊天页右上角「更多」菜单打开：图片排成两列缩略图，点了看大图；
/// Markdown 和文字各占一行，点开是另一页；认不出的文件只列名字。
struct ArtifactsSheet: View {
    @Environment(\.dismiss) private var dismiss
    let artifacts: [ArtifactInfo]

    private var images: [ArtifactInfo] { artifacts.filter { $0.kind == "image" && $0.image != nil } }
    private var documents: [ArtifactInfo] { artifacts.filter { $0.isDocument } }
    private var others: [ArtifactInfo] {
        artifacts.filter { !$0.isDocument && !($0.kind == "image" && $0.image != nil) }
    }

    var body: some View {
        NavigationStack {
            List {
                if artifacts.isEmpty {
                    Text("这个会话还没有产物").foregroundStyle(.secondary)
                }
                if !images.isEmpty {
                    Section("图片") {
                        LazyVGrid(columns: [GridItem(.flexible(), spacing: 12), GridItem(.flexible())], spacing: 12) {
                            ForEach(images) { item in ArtifactImageTile(item: item) }
                        }
                        .listRowInsets(EdgeInsets(top: 12, leading: 12, bottom: 12, trailing: 12))
                    }
                }
                if !documents.isEmpty {
                    Section("文档") {
                        ForEach(documents) { item in
                            NavigationLink(value: item) { ArtifactRow(item: item) }
                        }
                    }
                }
                if !others.isEmpty {
                    Section {
                        ForEach(others) { item in ArtifactRow(item: item).foregroundStyle(.secondary) }
                    } header: {
                        Text("其他文件")
                    } footer: {
                        Text("这些文件不是图片也不是文字，不能在这里预览。")
                    }
                }
            }
            .navigationTitle("会话产物")
            .navigationBarTitleDisplayMode(.inline)
            .navigationDestination(for: ArtifactInfo.self) { item in ArtifactDocumentView(item: item) }
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("完成") { dismiss() } }
            }
        }
    }
}

extension ArtifactInfo {
    /// 能读成文字的：Markdown 和纯文字。没带种类的按文字。
    var isDocument: Bool { kind == nil || kind == "markdown" || kind == "text" }

    /// 「大小 · 改动时间」；时间认不出时只有大小。
    var meta: String {
        let bytes = size.formatted(.byteCount(style: .file))
        // 小数秒先去掉：ISO8601DateFormatter 默认不认
        guard let updatedAt,
            let date = ISO8601DateFormatter().date(
                from: updatedAt.replacingOccurrences(of: "\\.\\d+", with: "", options: .regularExpression))
        else { return bytes }
        return bytes + " · " + date.formatted(date: .abbreviated, time: .shortened)
    }
}

/// 一张图片产物：缩略图，下面是文件名和大小、时间。
private struct ArtifactImageTile: View {
    let item: ArtifactInfo

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let image = item.image {
                ChatImageView(image: image, maxHeight: 140)
                    .frame(maxWidth: .infinity)
            }
            Text(item.name).font(.footnote).lineLimit(1).truncationMode(.middle)
            Text(item.meta).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
        }
    }
}

/// 列表里的一行产物：文件名、摘要开头的一行、大小和时间。
private struct ArtifactRow: View {
    let item: ArtifactInfo

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(item.name)
            if let summary = item.summary, !summary.isEmpty {
                Text(summary).font(.caption).foregroundStyle(.secondary).lineLimit(2)
            }
            Text(item.meta).font(.caption2).foregroundStyle(.secondary)
        }
    }
}

/// 一份文档产物：Markdown 照回答的样子排，别的文字用等宽字、按块惰性排版。
private struct ArtifactDocumentView: View {
    @Environment(AppModel.self) private var model
    let item: ArtifactInfo
    @State private var content: ArtifactContent?
    @State private var chunks: [String] = []
    @State private var problem = ""

    /// 纯文字每块多少行：一块是惰性列表里的一项。
    private static let chunkLines = 40

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                if let content {
                    if content.kind == "markdown" {
                        MarkdownView(text: content.content)
                    } else {
                        ForEach(Array(chunks.enumerated()), id: \.offset) { _, chunk in
                            Text(chunk).font(.footnote.monospaced()).textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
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
            .padding()
        }
        .navigationTitle(item.name)
        .navigationBarTitleDisplayMode(.inline)
        .task(id: item.name) { await load() }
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
            content = got
        } catch {
            guard !Task.isCancelled else { return }
            problem = error.localizedDescription
        }
    }
}
