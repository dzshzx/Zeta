import SwiftUI
import UIKit

/// 会话操作里要先确认或要输入的：删除、结束、归档运行中的确认，改名，导出后的分享面板（同桌面版 sessionops.go）。
struct SessionOps {
    enum Kind {
        case delete, end, archive
    }

    var kind: Kind?
    var targets: [SessionRow] = []
    var onConfirmed: (() -> Void)?
    var renaming: SessionRow?
    var title = ""
    var exported: ExportedFile?

    /// 要确认的操作 kind，对 list 做；list 是空的时什么也不做。
    mutating func ask(_ kind: Kind, _ list: [SessionRow], onConfirmed: (() -> Void)? = nil) {
        guard !list.isEmpty else { return }
        targets = list
        self.onConfirmed = onConfirmed
        self.kind = kind
    }

    /// 结束 list 中仍在运行的会话：存在进行中或外部占用时弹确认框，全部空闲则直接结束。
    mutating func requestEnd(_ list: [SessionRow], model: AppModel, onDone: (() -> Void)? = nil) {
        let running = list.filter { !$0.ended }
        guard !running.isEmpty else { return }
        if running.contains(where: \.endNeedsConfirm) {
            ask(.end, running, onConfirmed: onDone)
        } else {
            model.perform("end", ["sessions": running.map(\.ref)])
            onDone?()
        }
    }

    /// 归档或取消归档 list：归档时其中有进行中或外部占用会话先弹确认框，其余（已结束或空闲运行中）直接结束空闲进程并归档。
    mutating func requestArchive(_ list: [SessionRow], archived: Bool, model: AppModel, onDone: (() -> Void)? = nil) {
        guard !list.isEmpty else { return }
        guard archived else {
            model.perform("archive", ["sessions": list.map(\.ref), "archived": false])
            onDone?()
            return
        }
        let running = list.filter { !$0.ended }
        if running.contains(where: \.endNeedsConfirm) {
            ask(.archive, list, onConfirmed: onDone)
            return
        }
        Self.performArchive(list, model: model)
        onDone?()
    }

    /// 结束 list 中仍在运行的会话并将其归档。
    static func performArchive(_ list: [SessionRow], model: AppModel) {
        let running = list.filter { !$0.ended }
        if !running.isEmpty {
            model.perform("end", ["sessions": running.map(\.ref)])
        }
        model.perform("archive", ["sessions": list.map(\.ref), "archived": true])
    }

    mutating func rename(_ row: SessionRow) {
        renaming = row
        title = row.title
    }
}

/// 导出成的文件（临时目录里），交给分享面板。
struct ExportedFile: Identifiable {
    let url: URL
    var id: URL { url }
}

/// 长按一行的菜单：置顶、改名、归档、结束、导出、删除。
struct SessionMenu: View {
    @Environment(AppModel.self) private var model
    let row: SessionRow
    @Binding var ops: SessionOps

    var body: some View {
        Button(row.pinned ? "取消置顶" : "置顶", systemImage: row.pinned ? "pin.slash" : "pin") {
            model.perform("pin", row.ref)
        }
        Button("重命名", systemImage: "pencil") { ops.rename(row) }
        Button(row.archived ? "取消归档" : "归档", systemImage: "archivebox") {
            ops.requestArchive([row], archived: !row.archived, model: model)
        }
        if !row.ended {
            Button("结束对话", systemImage: "stop.circle") { ops.requestEnd([row], model: model) }
        }
        Button("导出", systemImage: "square.and.arrow.up") { export([row], into: $ops, model: model) }
        Divider()
        Button("删除", systemImage: "trash", role: .destructive) { ops.ask(.delete, [row]) }
    }
}

/// 导出 list：等核心交回 Markdown，存进临时目录的 export/（每次换掉上一次的），弹出分享面板。
@MainActor
func export(_ list: [SessionRow], into ops: Binding<SessionOps>, model: AppModel) {
    Task {
        do {
            let file = try await model.request("export", ["sessions": list.map(\.ref)], as: Exported.self)
            // 只留这一次要分享的那份：上一次导出的（分享面板早已关上）先清掉
            let dir = FileManager.default.temporaryDirectory.appending(path: "export", directoryHint: .isDirectory)
            try? FileManager.default.removeItem(at: dir)
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            let url = dir.appending(path: file.name)
            try Data(file.content.utf8).write(to: url, options: .atomic)
            ops.wrappedValue.exported = ExportedFile(url: url)
        } catch {
            model.alert = error.localizedDescription
        }
    }
}

extension View {
    /// 挂上会话操作的确认框、改名框和分享面板。
    func sessionOps(_ ops: Binding<SessionOps>) -> some View {
        modifier(SessionOpsDialogs(ops: ops))
    }
}

/// 结束或归档确认框的说明（聊天页与侧栏共用）：单条外部占用优先用中枢算好的 handoff.endSummary。
func endConfirmSummary(external: Bool, handoff: HandoffCard? = nil, count: Int = 1) -> String {
    if count > 1 {
        return String(localized: "其中包含仍在进行（正在回答、等待确认或有后台任务）或在别处运行的对话，结束会一并停止。对话内容会保留，之后可从历史对话继续。")
    }
    if external {
        if let endSummary = handoff?.endSummary, !endSummary.isEmpty {
            return endSummary
        }
        return String(localized: "该对话正在别处运行，结束会停止对应进程并中断正在进行的操作。对话内容会保留，之后可从历史对话继续。")
    }
    return String(localized: "该对话仍在进行（正在回答、等待确认或有后台任务），结束会一并停止。对话内容会保留，之后可从历史对话继续。")
}

private struct SessionOpsDialogs: ViewModifier {
    @Environment(AppModel.self) private var model
    @Binding var ops: SessionOps

    private var confirmTitle: String {
        let count = ops.targets.count
        switch ops.kind {
        case .delete: return count == 1 ? String(localized: "删除这个对话？") : String(localized: "删除 \(count) 个对话？")
        case .end: return count == 1 ? String(localized: "结束这个对话？") : String(localized: "结束 \(count) 个对话？")
        case .archive: return count == 1 ? String(localized: "归档并结束这个对话？") : String(localized: "归档 \(count) 个对话？")
        case nil: return ""
        }
    }

    private var confirmMessage: String {
        switch ops.kind {
        case .delete:
            return String(localized: "将一并删除对话记录及对话工具保存的相关数据，且无法恢复。进行中的对话无法删除。")
        case .end:
            return endConfirmMessage(for: ops.targets)
        case .archive:
            return endConfirmMessage(for: ops.targets.filter { !$0.ended })
        case nil:
            return ""
        }
    }

    private func endConfirmMessage(for running: [SessionRow]) -> String {
        let one = running.count == 1 ? running.first : nil
        let handoff: HandoffCard? = one.flatMap { row in
            guard let foreground = model.state.foregroundChat(),
                  foreground.backend == row.backend, foreground.session == row.id else {
                return nil
            }
            return foreground.handoff
        }
        return endConfirmSummary(external: one?.external == true, handoff: handoff, count: running.count)
    }

    func body(content: Content) -> some View {
        content
            .confirmationDialog(
                confirmTitle, isPresented: Binding { ops.kind != nil } set: { if !$0 { ops.kind = nil } },
                titleVisibility: .visible
            ) {
                switch ops.kind {
                case .delete:
                    Button("删除", role: .destructive) { run("delete") }
                case .end:
                    Button("结束", role: .destructive) { run("end") }
                case .archive:
                    Button("归档", role: .destructive) {
                        SessionOps.performArchive(ops.targets, model: model)
                        finish()
                    }
                case nil:
                    EmptyView()
                }
            } message: {
                Text(confirmMessage)
            }
            .alert("重命名", isPresented: Binding { ops.renaming != nil } set: { if !$0 { ops.renaming = nil } }) {
                TextField("标题", text: $ops.title)
                Button("取消", role: .cancel) { ops.renaming = nil }
                Button("好") {
                    if let row = ops.renaming {
                        model.perform("rename", ["backend": row.backend, "id": row.id, "title": ops.title])
                    }
                    ops.renaming = nil
                }
            }
            .sheet(item: $ops.exported) { file in
                ShareSheet(items: [file.url])
                    .presentationDetents([.medium, .large])
            }
    }

    private func run(_ method: String) {
        model.perform(method, ["sessions": ops.targets.map(\.ref)])
        finish()
    }

    private func finish() {
        let done = ops.onConfirmed
        ops.kind = nil
        ops.targets = []
        ops.onConfirmed = nil
        done?()
    }
}

/// 系统的分享面板。
private struct ShareSheet: UIViewControllerRepresentable {
    let items: [URL]

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: items, applicationActivities: nil)
    }

    func updateUIViewController(_ controller: UIActivityViewController, context: Context) {}
}
