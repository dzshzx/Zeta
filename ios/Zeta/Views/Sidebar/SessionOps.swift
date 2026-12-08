import SwiftUI
import UIKit

/// 会话操作里要先确认或要输入的：删除、由中枢下发确认文案的结束/归档，改名，导出后的分享面板（同桌面版 sessionops.go）。
struct SessionOps {
    enum Pending {
        case delete([SessionRow])
        case end([SessionRow], ActionConfirm)
        case archive([SessionRow], ActionConfirm)
    }

    var pending: Pending?
    var onConfirmed: (() -> Void)?
    var renaming: SessionRow?
    var title = ""
    var exported: ExportedFile?

    /// 弹出删除 list 的确认框；list 为空时什么也不做。
    mutating func askDelete(_ list: [SessionRow], onConfirmed: (() -> Void)? = nil) {
        guard !list.isEmpty else { return }
        self.onConfirmed = onConfirmed
        pending = .delete(list)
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

/// 结束 list 中仍在运行的会话：确认判定与确认文案由中枢统一返回。
@MainActor
func requestEnd(
    _ list: [SessionRow],
    into ops: Binding<SessionOps>,
    model: AppModel,
    onDone: (() -> Void)? = nil
) {
    let running = list.filter { !$0.ended }
    guard !running.isEmpty else { return }
    Task {
        do {
            let reply = try await model.request("end", ["sessions": running.map(\.ref)], as: ActionReply.self)
            if let confirm = reply.confirm {
                ops.wrappedValue.onConfirmed = onDone
                ops.wrappedValue.pending = .end(running, confirm)
            } else {
                onDone?()
            }
        } catch {
            model.alert = error.localizedDescription
        }
    }
}

/// 归档或取消归档 list：确认判定、确认文案与归档前停进程编排由中枢统一处理。
@MainActor
func requestArchive(
    _ list: [SessionRow],
    archived: Bool,
    into ops: Binding<SessionOps>,
    model: AppModel,
    onDone: (() -> Void)? = nil
) {
    guard !list.isEmpty else { return }
    Task {
        do {
            let reply = try await model.request(
                "archive",
                ["sessions": list.map(\.ref), "archived": archived],
                as: ActionReply.self
            )
            if let confirm = reply.confirm {
                ops.wrappedValue.onConfirmed = onDone
                ops.wrappedValue.pending = .archive(list, confirm)
            } else {
                onDone?()
            }
        } catch {
            model.alert = error.localizedDescription
        }
    }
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
            requestArchive([row], archived: !row.archived, into: $ops, model: model)
        }
        if !row.ended {
            Button("结束对话", systemImage: "stop.circle") { requestEnd([row], into: $ops, model: model) }
        }
        Button("导出", systemImage: "square.and.arrow.up") { export([row], into: $ops, model: model) }
        Divider()
        Button("删除", systemImage: "trash", role: .destructive) { ops.askDelete([row]) }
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

private struct SessionOpsDialogs: ViewModifier {
    @Environment(AppModel.self) private var model
    @Binding var ops: SessionOps

    private var confirmTitle: String {
        switch ops.pending {
        case .delete(let targets):
            return targets.count == 1
                ? String(localized: "删除这个对话？")
                : String(localized: "删除 \(targets.count) 个对话？")
        case .end(_, let confirm), .archive(_, let confirm):
            return confirm.title
        case nil:
            return ""
        }
    }

    private var confirmMessage: String {
        switch ops.pending {
        case .delete:
            return String(localized: "将一并删除对话记录及对话工具保存的相关数据，且无法恢复。进行中的对话无法删除。")
        case .end(_, let confirm), .archive(_, let confirm):
            return confirm.summary
        case nil:
            return ""
        }
    }

    @ViewBuilder
    private var confirmActions: some View {
        switch ops.pending {
        case .delete(let targets):
            Button("删除", role: .destructive) {
                model.perform("delete", ["sessions": targets.map(\.ref)])
                finish()
            }
        case .end(let targets, let confirm):
            Button(confirm.button, role: .destructive) {
                model.perform("end", ["sessions": targets.map(\.ref), "confirmed": true])
                finish()
            }
        case .archive(let targets, let confirm):
            Button(confirm.button, role: .destructive) {
                model.perform("archive", [
                    "sessions": targets.map(\.ref),
                    "archived": true,
                    "confirmed": true
                ])
                finish()
            }
        case nil:
            EmptyView()
        }
    }

    func body(content: Content) -> some View {
        content
            .confirmationDialog(
                confirmTitle,
                isPresented: Binding { ops.pending != nil } set: {
                    if !$0 {
                        ops.pending = nil
                        ops.onConfirmed = nil
                    }
                },
                titleVisibility: .visible
            ) {
                confirmActions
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

    private func finish() {
        let done = ops.onConfirmed
        ops.pending = nil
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
