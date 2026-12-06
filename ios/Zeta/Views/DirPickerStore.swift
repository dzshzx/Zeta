import Foundation
import Observation
import SwiftUI

/// 远程目录选择器的用途：决定标题及查不成（连不上 / 「连接」关着）时的处理方式。
enum DirPickerMode {
    case newChat
    case defaultCwd

    var wireValue: String {
        switch self {
        case .newChat: "new_chat"
        case .defaultCwd: "default_cwd"
        }
    }

    var title: LocalizedStringKey {
        switch self {
        case .newChat: "工作目录"
        case .defaultCwd: "默认工作目录"
        }
    }
}

/// 远程目录选择器的极薄视图绑定适配器：状态机留在 Go 中枢 `hub/dirpicker.State`，
/// 本类仅保留单调 `latestAppliedSeq` 去重、`dismissed` 保护、本地输入框 `dirty` 叠加与隐藏项本地过滤。
@MainActor @Observable
final class DirPickerStore {
    let mode: DirPickerMode
    let deviceID: String
    let deviceName: String
    let initialPath: String

    var currentPath = ""
    var inputText = "" {
        didSet { updateDirty() }
    }
    var showHidden = false {
        didSet {
            if showHidden != oldValue {
                refreshVisibleEntries()
            }
        }
    }
    var unchecked: CwdCheck?

    private(set) var dirty = false
    private(set) var parentPath = ""
    private(set) var shortcuts: [DirShortcut] = []
    private(set) var entries: [DirEntry] = [] {
        didSet { refreshVisibleEntries() }
    }
    private(set) var visibleEntries: [DirEntry] = []
    private(set) var truncated = false
    private(set) var problem = ""
    private(set) var unreachable = ""
    private(set) var loading = true
    private(set) var checking = false

    private var pickerID: String?
    private var latestAppliedSeq: UInt64 = 0
    private var serverCanConfirm = false
    private var invalidInput: String?
    private var dismissed = false

    init(mode: DirPickerMode, deviceID: String, deviceName: String, initialPath: String) {
        self.mode = mode
        self.deviceID = deviceID
        self.deviceName = deviceName
        self.initialPath = initialPath
    }

    var isUnreachable: Bool { !unreachable.isEmpty }
    var hasProblem: Bool { !problem.isEmpty }
    var dimList: Bool { !isUnreachable && dirty && problem.isEmpty }
    var canGoUp: Bool { !parentPath.isEmpty }
    var canSubmitInput: Bool { !inputText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    var canConfirm: Bool {
        guard !loading, !checking, pickerID != nil else { return false }
        if isUnreachable {
            return dirty ? canSubmitInput : serverCanConfirm
        }
        return serverCanConfirm && !dirty
    }

    var uncheckedMessage: String {
        guard let unchecked else { return "" }
        let why = unchecked.off ? String(localized: "「连接」未开启") : unchecked.unchecked
        return String(localized: "无法在「\(deviceName)」上校验目录 \(unchecked.path) 是否可访问：\(why)。仍要保存吗？")
    }

    func start(model: AppModel) async {
        guard !dismissed else { return }
        var params: [String: any Sendable] = ["id": deviceID, "mode": mode.wireValue]
        if !initialPath.isEmpty {
            params["current"] = initialPath
        }
        do {
            let opened = try model.callCore("dirpicker.open", params, as: DirPickerSnapshot.self)
            guard apply(opened) else {
                model.perform("dirpicker.close", ["picker_id": opened.pickerID])
                return
            }
            await go(["action": "reload"], model: model)
        } catch {
            guard !dismissed else { return }
            loading = false
            unreachable = error.localizedDescription
        }
    }

    func submitInput(model: AppModel) async {
        let trimmed = inputText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        await go(["path": trimmed], model: model)
    }

    func load(_ path: String, model: AppModel) async {
        await go(["path": path], model: model)
    }

    func enter(_ name: String, model: AppModel) async {
        await go(["action": "enter", "name": name], model: model)
    }

    func goUp(model: AppModel) async {
        await go(["action": "up"], model: model)
    }

    func reload(model: AppModel) async {
        var params: [String: any Sendable] = ["action": "reload"]
        if isUnreachable, dirty {
            params["input"] = inputText
        }
        await go(params, model: model)
    }

    func cancel(model: AppModel) {
        dismissed = true
        loading = false
        checking = false
        closeSession(model: model)
    }

    /// 选定当前目录并经 Go 中枢核对；返回非 nil 表示可以采用该路径并关闭选择器。
    func confirm(model: AppModel) async -> String? {
        guard !dismissed, canConfirm, let id = pickerID else { return nil }
        checking = true
        var params: [String: any Sendable] = ["picker_id": id]
        if isUnreachable {
            params["input"] = inputText
        }
        do {
            let reply = try await model.request("dirpicker.confirm", params, as: DirPickerSnapshot.self)
            guard apply(reply) else { return nil }
            switch reply.confirmOutcome {
            case "accept":
                let resolved = reply.confirmPath.nonEmpty ?? currentPath
                closeSession(model: model)
                return resolved
            case "ask_save":
                let resolved = reply.confirmPath.nonEmpty ?? currentPath
                unchecked = CwdCheck(
                    path: resolved,
                    problem: "",
                    unchecked: reply.uncheckedReason ?? "",
                    off: reply.off ?? false)
                return nil
            default:
                return nil
            }
        } catch {
            if error is CancellationError || Task.isCancelled { return nil }
            guard !dismissed else { return nil }
            checking = false
            let fallback = inputText.trimmingCharacters(in: .whitespacesAndNewlines).nonEmpty ?? currentPath
            if mode == .defaultCwd {
                unchecked = CwdCheck(path: fallback, problem: "", unchecked: error.localizedDescription, off: false)
                return nil
            }
            closeSession(model: model)
            return fallback
        }
    }

    func saveAnyway(model: AppModel) -> String? {
        guard let path = unchecked?.path else { return nil }
        unchecked = nil
        model.perform("device.setcwd", ["id": deviceID, "path": path])
        closeSession(model: model)
        return path
    }

    private func go(_ extra: [String: any Sendable], model: AppModel) async {
        guard !dismissed, !checking, let id = pickerID else { return }
        loading = true
        dirty = false
        invalidInput = nil
        var params = extra
        params["picker_id"] = id
        do {
            let reply = try await model.request("dirpicker.go", params, as: DirPickerSnapshot.self)
            _ = apply(reply)
        } catch {
            if error is CancellationError || Task.isCancelled { return }
            guard !dismissed else { return }
            loading = false
            unreachable = error.localizedDescription
        }
    }

    private func apply(_ snap: DirPickerSnapshot) -> Bool {
        guard !dismissed, !snap.isStale, !snap.isClosed else { return false }
        if let id = pickerID, snap.pickerID != id { return false }
        guard snap.stateSeq >= latestAppliedSeq else { return false }
        pickerID = snap.pickerID
        latestAppliedSeq = snap.stateSeq
        currentPath = snap.path
        parentPath = snap.parent
        loading = snap.loading
        checking = snap.checking
        entries = snap.entries
        truncated = snap.truncated
        problem = snap.problemText
        unreachable = snap.unreachableText
        if !snap.shortcuts.isEmpty {
            shortcuts = snap.shortcuts
        }
        serverCanConfirm = snap.canConfirm
        syncInput(from: snap)
        return true
    }

    private func syncInput(from snap: DirPickerSnapshot) {
        if snap.problemKind == "invalid" {
            if !snap.input.isEmpty { inputText = snap.input }
            invalidInput = inputText
            dirty = false
            return
        }
        invalidInput = nil
        let forceSync = snap.confirmOutcome == "blocked"
        if !snap.path.isEmpty, !dirty || forceSync {
            inputText = snap.path
            dirty = false
        }
    }

    private func updateDirty() {
        if let invalidInput {
            dirty = inputText != invalidInput
        } else {
            dirty = inputText.trimmingCharacters(in: .whitespacesAndNewlines) != currentPath
        }
    }

    private func closeSession(model: AppModel) {
        guard let id = pickerID else { return }
        pickerID = nil
        model.perform("dirpicker.close", ["picker_id": id])
    }

    private func refreshVisibleEntries() {
        visibleEntries = showHidden ? entries : entries.filter { !$0.isHidden }
    }
}
