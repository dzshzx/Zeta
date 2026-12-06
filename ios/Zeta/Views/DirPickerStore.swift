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
/// 未提交标记、列表变淡、能否确认与隐藏文件夹过滤都直接读快照；本类只保留单调 `latestAppliedSeq` 去重、`dismissed` 保护，
/// 并把输入框文本与「显示隐藏文件夹」开关经 `dirpicker.set` 交给中枢。
@MainActor @Observable
final class DirPickerStore {
    let mode: DirPickerMode
    let deviceID: String
    let deviceName: String
    let initialPath: String

    var currentPath = ""
    var inputText = "" {
        didSet {
            guard inputText != oldValue, !applyingSnapshot else { return }
            editedSinceAction = true
            syncToHub()
        }
    }
    var showHidden = false {
        didSet {
            if showHidden != oldValue, !applyingSnapshot { syncToHub() }
        }
    }
    var unchecked: CwdCheck?

    private(set) var dirty = false
    private(set) var dimList = false
    private(set) var parentPath = ""
    private(set) var shortcuts: [DirShortcut] = []
    /// 中枢已按「显示隐藏文件夹」开关过滤好的文件夹。
    private(set) var visibleEntries: [DirEntry] = []
    private(set) var truncated = false
    private(set) var problem = ""
    private(set) var unreachable = ""
    private(set) var loading = true
    private(set) var checking = false

    private weak var model: AppModel?
    private var pickerID: String?
    private var latestAppliedSeq: UInt64 = 0
    private var serverCanConfirm = false
    /// 中枢本身调不通（不是设备连不上）：这时问不到中枢，只能按输入是否为空放行。
    private var transportFailed = false
    /// 上次前往或确认之后用户又改过输入框：这时回包里的路径栏文本是旧的，不能盖掉用户正在输的内容。
    private var editedSinceAction = false
    private var applyingSnapshot = false
    /// 中枢会话还没开好时用户改过输入框或开关：这些改动没发出去，开好后要补发，补发前也不能被快照盖掉。
    private var pendingSync = false
    private var dismissed = false

    init(mode: DirPickerMode, deviceID: String, deviceName: String, initialPath: String) {
        self.mode = mode
        self.deviceID = deviceID
        self.deviceName = deviceName
        self.initialPath = initialPath
    }

    var isUnreachable: Bool { !unreachable.isEmpty }
    var hasProblem: Bool { !problem.isEmpty }
    var canGoUp: Bool { !parentPath.isEmpty }
    var canSubmitInput: Bool { !inputText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    var canConfirm: Bool {
        guard !loading, !checking, pickerID != nil else { return false }
        return transportFailed ? canSubmitInput : serverCanConfirm
    }

    var uncheckedMessage: String {
        guard let unchecked else { return "" }
        let why = unchecked.off ? String(localized: "「连接」未开启") : unchecked.unchecked
        return String(localized: "无法在「\(deviceName)」上校验目录 \(unchecked.path) 是否可访问：\(why)。仍要保存吗？")
    }

    func start(model: AppModel) async {
        guard !dismissed else { return }
        self.model = model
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
            if pendingSync {
                syncToHub()
            }
            await go(["action": "reload"], model: model)
        } catch {
            guard !dismissed else { return }
            loading = false
            failTransport(error)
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
        if isUnreachable {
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
    /// 带上路径栏最新文本，由中枢按它判断能否选定。
    func confirm(model: AppModel) async -> String? {
        guard !dismissed, canConfirm, let id = pickerID else { return nil }
        checking = true
        editedSinceAction = false
        let params: [String: any Sendable] = ["picker_id": id, "input": inputText]
        do {
            let reply = try await model.request("dirpicker.confirm", params, as: DirPickerSnapshot.self)
            guard apply(reply) else {
                checking = false
                return nil
            }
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
        editedSinceAction = false
        var params = extra
        params["picker_id"] = id
        do {
            let reply = try await model.request("dirpicker.go", params, as: DirPickerSnapshot.self)
            _ = apply(reply)
        } catch {
            if error is CancellationError || Task.isCancelled { return }
            guard !dismissed else { return }
            loading = false
            failTransport(error)
        }
    }

    /// 把输入框文本与「显示隐藏文件夹」开关交给中枢；dirpicker.set 只改本地状态、不等网络，直接在主线程上调。
    private func syncToHub() {
        guard !dismissed else { return }
        guard let id = pickerID, let model else {
            pendingSync = true
            return
        }
        pendingSync = false
        let params: [String: any Sendable] = ["picker_id": id, "input": inputText, "show_hidden": showHidden]
        guard let reply = try? model.callCore("dirpicker.set", params, as: DirPickerSnapshot.self) else { return }
        _ = apply(reply, fromSync: true)
    }

    /// 应用一份快照。`fromSync` 为真表示是 dirpicker.set 的回包，输入框以本地为准；
    /// 其余回包在中枢那边没有未提交修改、且本地发起操作后没再改过输入框时，把输入框对齐到中枢的路径栏文本。
    private func apply(_ snap: DirPickerSnapshot, fromSync: Bool = false) -> Bool {
        guard !dismissed, !snap.isStale, !snap.isClosed else { return false }
        if let id = pickerID, snap.pickerID != id { return false }
        guard snap.stateSeq >= latestAppliedSeq else { return false }
        pickerID = snap.pickerID
        latestAppliedSeq = snap.stateSeq
        currentPath = snap.path
        parentPath = snap.parent
        loading = snap.loading
        checking = snap.checking
        visibleEntries = snap.entries
        truncated = snap.truncated
        problem = snap.problemText
        unreachable = snap.unreachableText
        transportFailed = false
        if !snap.shortcuts.isEmpty {
            shortcuts = snap.shortcuts
        }
        serverCanConfirm = snap.canConfirm
        dirty = snap.dirty
        dimList = snap.dimList
        applyingSnapshot = true
        defer { applyingSnapshot = false }
        if !pendingSync {
            showHidden = snap.showHidden
        }
        if !fromSync, !editedSinceAction, !snap.dirty, !snap.input.isEmpty, snap.input != inputText {
            inputText = snap.input
        }
        return true
    }

    private func failTransport(_ error: Error) {
        transportFailed = true
        dimList = false
        unreachable = error.localizedDescription
    }

    private func closeSession(model: AppModel) {
        guard let id = pickerID else { return }
        pickerID = nil
        model.perform("dirpicker.close", ["picker_id": id])
    }
}
