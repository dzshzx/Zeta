import SwiftUI
import UIKit

/// 代码块：等宽、默认块内横向滚动，顶栏可切换单块折行与复制。
struct CodeBlock: View {
    let language: String
    let text: String
    @Environment(\.markdownWrapCode) private var defaultWrap
    @State private var overrideWrap: Bool?
    @State private var copied = false
    @State private var copySeq = 0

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
                Button(
                    copied ? String(localized: "已复制") : String(localized: "复制"),
                    systemImage: copied ? "checkmark" : "doc.on.doc"
                ) {
                    UIPasteboard.general.string = text
                    copied = true
                    copySeq &+= 1
                }
                .labelStyle(.iconOnly)
                .font(.caption)
                .foregroundStyle(copied ? Color.accentColor : Color.secondary)
            }
            .padding(.horizontal, 10)
            .padding(.top, 6)
            codeBody
        }
        .background(.fill.tertiary, in: .rect(cornerRadius: 12))
        .onChange(of: defaultWrap) { _, _ in overrideWrap = nil }
        .task(id: copySeq) {
            guard copySeq > 0 else { return }
            do {
                try await Task.sleep(for: .milliseconds(1500))
                copied = false
            } catch {}
        }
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
                        Text(MarkdownBlock.inline(cell)).bold()
                    }
                }
                Divider()
                ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                    GridRow {
                        ForEach(0..<header.count, id: \.self) { column in
                            Text(MarkdownBlock.inline(column < row.count ? row[column] : ""))
                        }
                    }
                }
            }
            .font(.callout)
            .textSelection(.enabled)
            .padding(10)
        }
        .background(.fill.quaternary, in: .rect(cornerRadius: 12))
    }
}
