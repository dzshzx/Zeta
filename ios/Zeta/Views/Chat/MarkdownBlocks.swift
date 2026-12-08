import SwiftUI
import UIKit

/// 代码块：等宽、默认块内横向滚动，顶栏可切换单块折行与复制。
struct CodeBlock: View {
    let language: String
    let text: String
    @Environment(\.markdownWrapCode) private var defaultWrap
    @State private var overrideWrap: Bool?

    private var codeWrap: Bool { overrideWrap ?? defaultWrap }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 10) {
                Text(language).font(.caption).foregroundStyle(.secondary)
                Spacer()
                Button(
                    codeWrap ? String(localized: "取消折行") : String(localized: "自动折行"),
                    systemImage: "arrow.turn.down.left"
                ) {
                    overrideWrap = !codeWrap
                }
                .labelStyle(.iconOnly)
                .font(.caption)
                .foregroundStyle(codeWrap ? Color.accentColor : Color.secondary)
                CopyButton(
                    text: text,
                    label: String(localized: "复制"),
                    copiedLabel: String(localized: "已复制"),
                    tintFeedback: true
                )
                .labelStyle(.iconOnly)
                .font(.caption)
            }
            .padding(.horizontal, 10)
            .padding(.top, 6)
            codeBody
        }
        .background(.fill.tertiary, in: .zetaRect(ZetaCorner.nested))
        .onChange(of: defaultWrap) { _, _ in overrideWrap = nil }
    }

    @ViewBuilder private var codeBody: some View {
        let code = Text(text)
            .font(.callout.monospaced())
            .textSelection(.enabled)
            .padding([.horizontal, .bottom], 10)
            .padding(.top, 4)
        if codeWrap {
            code.frame(maxWidth: .infinity, alignment: .leading)
        } else {
            ScrollView(.horizontal) {
                code.fixedSize(horizontal: true, vertical: false)
            }
        }
    }
}

/// 表格：横向能滚。
struct TableBlock: View {
    let header: [String]
    let rows: [[String]]

    var body: some View {
        ScrollView(.horizontal) {
            Grid(alignment: .leading, horizontalSpacing: 16, verticalSpacing: 6) {
                GridRow {
                    ForEach(Array(header.enumerated()), id: \.offset) { _, cell in
                        Text(MarkdownBlock.inline(cell)).bold().copyLinksContextMenu(cell)
                    }
                }
                Divider()
                ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                    GridRow {
                        ForEach(0..<header.count, id: \.self) { column in
                            let cell = column < row.count ? row[column] : ""
                            Text(MarkdownBlock.inline(cell)).copyLinksContextMenu(cell)
                        }
                    }
                }
            }
            .font(.callout)
            .textSelection(.enabled)
            .padding(10)
        }
        .background(.fill.quaternary, in: .zetaRect(ZetaCorner.nested))
    }
}

extension MarkdownBlock {
    /// 可复制的超链接条目（供长按菜单使用）。
    struct CopyableLink: Equatable {
        let label: String
        let value: String
        let isFilePath: Bool
    }

    /// 提取一段行内 Markdown 中可复制的链接，按出现顺序去重。
    static func copyableLinks(_ markdown: String) -> [CopyableLink] {
        let attributed = inline(markdown)
        var seen = Set<String>()
        var result: [CopyableLink] = []
        for run in attributed.runs {
            guard let url = run.link else { continue }
            let entry: CopyableLink
            if let path = fileURLPath(url) {
                entry = CopyableLink(
                    label: String(attributed[run.range].characters),
                    value: path,
                    isFilePath: true,
                )
            } else if isCopyableURL(url) {
                entry = CopyableLink(
                    label: String(attributed[run.range].characters),
                    value: url.absoluteString,
                    isFilePath: false,
                )
            } else {
                continue
            }
            if seen.insert(entry.value).inserted {
                result.append(entry)
            }
        }
        return result
    }

    private static func isCopyableURL(_ url: URL) -> Bool {
        let scheme = url.scheme?.lowercased() ?? ""
        if scheme == "http" || scheme == "https" || scheme == "mailto" {
            return true
        }
        return conversationLinkID(url) != nil
    }
}

extension View {
    /// 文本包含可复制超链接时挂长按菜单，单链接直接显示「复制链接/复制路径」，多链接按项列出。
    @ViewBuilder
    func copyLinksContextMenu(_ markdown: String) -> some View {
        let links = MarkdownBlock.copyableLinks(markdown)
        if links.count == 1, let single = links.first {
            contextMenu {
                Button(
                    single.isFilePath ? "复制路径" : "复制链接",
                    systemImage: single.isFilePath ? "doc.on.doc" : "link"
                ) {
                    UIPasteboard.general.string = single.value
                }
            }
        } else if links.count > 1 {
            contextMenu {
                ForEach(Array(links.enumerated()), id: \.offset) { _, link in
                    Button {
                        UIPasteboard.general.string = link.value
                    } label: {
                        Label(
                            link.label.isEmpty ? link.value : link.label,
                            systemImage: link.isFilePath ? "doc.on.doc" : "link"
                        )
                    }
                }
            }
        } else {
            self
        }
    }
}
