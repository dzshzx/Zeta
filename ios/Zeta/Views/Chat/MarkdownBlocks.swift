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
                        InlineMarkdownText(markdown: cell, math: false).bold()
                    }
                }
                Divider()
                ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                    GridRow {
                        ForEach(0..<header.count, id: \.self) { column in
                            let cell = column < row.count ? row[column] : ""
                            InlineMarkdownText(markdown: cell, math: false)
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

private struct MarkdownLinkContextMenuKey: EnvironmentKey {
    static let defaultValue = true
}

extension EnvironmentValues {
    /// 是否在行内 Markdown 文本块上直接挂链接长按菜单；外层已有整条消息菜单（如 ChatList）时设为 false，改由外层菜单合并链接复制项。
    var markdownLinkContextMenuEnabled: Bool {
        get { self[MarkdownLinkContextMenuKey.self] }
        set { self[MarkdownLinkContextMenuKey.self] = newValue }
    }
}

/// 统一的行内 Markdown 文本视图：单次解析同时完成渲染与链接提取，避免对同一文本重复解析。
struct InlineMarkdownText: View {
    let markdown: String
    var math = true
    @Environment(\.displayScale) private var scale
    @Environment(\.colorScheme) private var scheme
    @Environment(\.markdownLinkContextMenuEnabled) private var linkMenuEnabled

    var body: some View {
        let rendered = MathText.render(markdown, math: math, scale: scale, scheme: scheme)
        rendered.text.copyLinksContextMenu(linkMenuEnabled ? rendered.links : [])
    }
}

extension MathText {
    /// 拼成一个 Text：文字照 MarkdownBlock.inline，公式是图，基线对上四周的字。
    @MainActor
    static func text(_ markdown: String, scale: CGFloat, scheme: ColorScheme) -> Text {
        render(markdown, math: true, scale: scale, scheme: scheme).text
    }

    /// 一次解析同时产出渲染 Text 与去重后的可复制链接，避免视图层二次解析行内 Markdown。
    @MainActor
    static func render(
        _ markdown: String,
        math: Bool,
        scale: CGFloat,
        scheme: ColorScheme
    ) -> (text: Text, links: [MarkdownBlock.CopyableLink]) {
        let parts = math ? segments(markdown) : [.text(markdown)]
        if parts == [.text(markdown)] {
            let attributed = MarkdownBlock.inline(markdown)
            var seen = Set<String>()
            var links: [MarkdownBlock.CopyableLink] = []
            if markdown.contains(":") {
                MarkdownBlock.appendCopyableLinks(from: attributed, seen: &seen, into: &links)
            }
            return (Text(attributed), links)
        }
        let store = MathStore.shared
        let size = MathSize.inline
        var out = Text(verbatim: "")
        var seen = Set<String>()
        var links: [MarkdownBlock.CopyableLink] = []
        for part in parts {
            let next: Text
            switch part {
            case .text(let text):
                let attributed = MarkdownBlock.inline(text)
                if text.contains(":") {
                    MarkdownBlock.appendCopyableLinks(from: attributed, seen: &seen, into: &links)
                }
                next = Text(attributed)
            case .math(let tex):
                if case .loaded(let formula) = store.entry(tex, display: false) {
                    let image = store.image(formula, size: size, scale: scale, scheme: scheme)
                    next = Text(Image(uiImage: image)).baselineOffset(-formula.list.depth * size)
                } else {
                    store.load(tex, display: false)
                    next = Text(verbatim: tex).font(.body.monospaced())
                }
            }
            out = Text("\(out)\(next)")
        }
        return (out, links)
    }
}

extension MarkdownBlock {
    /// 可复制的超链接条目（供长按菜单使用）。
    struct CopyableLink: Equatable {
        let label: String
        let value: String
        let isFilePath: Bool
    }

    /// 从整段 Markdown 文档（排除代码块与公式块）提取全部可复制链接，按出现顺序去重。
    static func copyableLinks(in markdown: String) -> [CopyableLink] {
        guard markdown.contains(":") else { return [] }
        var seen = Set<String>()
        var links: [CopyableLink] = []
        collectCopyableLinks(from: parse(markdown), seen: &seen, into: &links)
        return links
    }

    private static func collectCopyableLinks(
        from blocks: [MarkdownBlock],
        seen: inout Set<String>,
        into result: inout [CopyableLink]
    ) {
        for block in blocks {
            switch block {
            case .paragraph(let text), .heading(_, let text):
                appendIfContainsScheme(text, seen: &seen, into: &result)
            case .list(let entries):
                for entry in entries {
                    appendIfContainsScheme(entry.text, seen: &seen, into: &result)
                }
            case .quote(let text):
                collectCopyableLinks(from: parse(text), seen: &seen, into: &result)
            case .table(let header, let rows):
                for cell in header { appendIfContainsScheme(cell, seen: &seen, into: &result) }
                for row in rows {
                    for cell in row { appendIfContainsScheme(cell, seen: &seen, into: &result) }
                }
            case .code, .math, .rule:
                break
            }
        }
    }

    private static func appendIfContainsScheme(
        _ markdown: String,
        seen: inout Set<String>,
        into result: inout [CopyableLink]
    ) {
        guard markdown.contains(":") else { return }
        appendCopyableLinks(from: inline(markdown), seen: &seen, into: &result)
    }

    /// 从已解析的富文本中提取可复制的链接，按 link 属性切片合并同一链接的样式分段并去重。
    static func appendCopyableLinks(
        from attributed: AttributedString,
        seen: inout Set<String>,
        into result: inout [CopyableLink]
    ) {
        for (url, range) in attributed.runs[\.link] {
            guard let url, let target = copyableTarget(url) else { continue }
            if seen.insert(target.value).inserted {
                let label = String(attributed[range].characters)
                result.append(CopyableLink(label: label, value: target.value, isFilePath: target.isFilePath))
            }
        }
    }

    private static func copyableTarget(_ url: URL) -> (value: String, isFilePath: Bool)? {
        if let path = fileURLPath(url) {
            return (path, true)
        }
        let scheme = url.scheme?.lowercased() ?? ""
        if scheme == "http" || scheme == "https" || scheme == "mailto" || conversationLinkID(url) != nil {
            return (url.absoluteString, false)
        }
        return nil
    }
}

/// 供菜单复用的超链接复制项：单链接直接显示「复制链接/复制路径」，多链接按项列出（或在外层消息菜单中折叠为子菜单）。
struct CopyLinksMenuButtons: View {
    let links: [MarkdownBlock.CopyableLink]
    var nested = false

    var body: some View {
        if links.count == 1, let single = links.first {
            Button {
                UIPasteboard.general.string = single.value
            } label: {
                Label(
                    single.isFilePath ? String(localized: "复制路径") : String(localized: "复制链接"),
                    systemImage: single.isFilePath ? "doc.on.doc" : "link"
                )
            }
        } else if links.count > 1 {
            if nested {
                Menu(String(localized: "复制链接"), systemImage: "link") {
                    linkButtons
                }
            } else {
                linkButtons
            }
        }
    }

    private var linkButtons: some View {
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
}

private extension View {
    /// 文本包含可复制超链接时挂长按菜单。
    @ViewBuilder
    func copyLinksContextMenu(_ links: [MarkdownBlock.CopyableLink]) -> some View {
        if links.isEmpty {
            self
        } else {
            contextMenu {
                CopyLinksMenuButtons(links: links)
            }
        }
    }
}
