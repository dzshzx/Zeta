import Foundation
import Observation
import SwiftUI

/// 远程目录选择器的用途：决定标题及查不成（连不上 / 「连接」关着）时的处理方式。
enum DirPickerMode {
    case newChat
    case defaultCwd

    var title: LocalizedStringKey {
        switch self {
        case .newChat: "工作目录"
        case .defaultCwd: "默认工作目录"
        }
    }
}

/// 远程目录选择器的状态与核心桥交互（对齐 hub/dirpicker 规则）：
/// 维护五种状态（正常、输入未提交、进不去、连不上、超 2000 项）、隐藏文件夹开关（默认关不保存）与选定核对。
@MainActor @Observable
final class DirPickerStore {
    let mode: DirPickerMode
    let deviceID: String
    let deviceName: String
    let initialPath: String

    var currentPath = ""
    var inputText = "" {
        didSet {
            dirty = inputText.trimmingCharacters(in: .whitespacesAndNewlines) != submittedInput
        }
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
    private(set) var home = ""
    private(set) var shortcuts: [DirShortcut] = []
    private(set) var entries: [DirEntry] = [] {
        didSet { refreshVisibleEntries() }
    }
    private(set) var visibleEntries: [DirEntry] = []
    private(set) var truncated = false
    private(set) var problem = ""
    private(set) var unreachable = ""
    private(set) var loading = false
    private(set) var checking = false

    private var submittedInput = ""
    private var listSeq = 0
    private var checkSeq = 0
    private var dismissed = false

    init(mode: DirPickerMode, deviceID: String, deviceName: String, initialPath: String) {
        self.mode = mode
        self.deviceID = deviceID
        self.deviceName = deviceName
        self.initialPath = initialPath
    }

    var parentPath: String { DirPath.parent(of: currentPath) }
    var isUnreachable: Bool { !unreachable.isEmpty }
    var hasProblem: Bool { !problem.isEmpty }
    var dimList: Bool { !isUnreachable && dirty && problem.isEmpty }
    var canGoUp: Bool { !parentPath.isEmpty }
    var canSubmitInput: Bool { !inputText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    var confirmPath: String? {
        if isUnreachable {
            return DirPath.normalize(inputText, home: home)
        }
        guard !dirty, problem.isEmpty, !currentPath.isEmpty else { return nil }
        return currentPath
    }

    var canConfirm: Bool {
        !loading && !checking && confirmPath != nil
    }

    var uncheckedMessage: String {
        guard let unchecked else { return "" }
        let why = unchecked.off ? String(localized: "「连接」未开启") : unchecked.unchecked
        return String(localized: "无法在「\(deviceName)」上校验目录 \(unchecked.path) 是否可访问：\(why)。仍要保存吗？")
    }

    func start(model: AppModel) async {
        var fallback = ""
        if let got = try? model.callCore("device.dirshortcuts", ["id": deviceID], as: DirShortcutsReply.self) {
            home = got.home
            shortcuts = got.shortcuts
            fallback = got.defaultCwd.isEmpty ? got.home : got.defaultCwd
        }
        let trimmed = initialPath.trimmingCharacters(in: .whitespacesAndNewlines)
        let target = trimmed.isEmpty ? fallback : trimmed
        await load(target.isEmpty ? "/" : target, model: model)
    }

    func submitInput(model: AppModel) async {
        let trimmed = inputText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        await load(trimmed, model: model)
    }

    func reload(model: AppModel) async {
        if isUnreachable, dirty, let norm = DirPath.normalize(inputText, home: home) {
            await load(norm, model: model)
            return
        }
        await load(currentPath.isEmpty ? "/" : currentPath, model: model)
    }

    func cancel() {
        dismissed = true
        loading = false
        checking = false
        listSeq &+= 1
        checkSeq &+= 1
    }

    func load(_ rawPath: String, model: AppModel) async {
        guard !dismissed, !checking else { return }
        listSeq &+= 1
        checkSeq &+= 1
        let seq = listSeq
        checking = false
        loading = true
        problem = ""
        unreachable = ""
        prepareLoad(rawPath)

        do {
            let reply = try await model.request(
                "device.listdir", ["id": deviceID, "path": rawPath], as: DirListReply.self)
            guard !dismissed, seq == listSeq else { return }
            applyList(reply)
        } catch {
            if error is CancellationError || Task.isCancelled { return }
            guard !dismissed, seq == listSeq else { return }
            loading = false
            entries = []
            truncated = false
            problem = ""
            unreachable = error.localizedDescription
        }
    }

    /// 选定当前目录并经 DirChecker 核对；返回非 nil 表示可以采用该路径并关闭选择器。
    func confirm(model: AppModel) async -> String? {
        guard !dismissed, let target = confirmPath, !loading, !checking else { return nil }
        checkSeq &+= 1
        let seq = checkSeq
        checking = true
        let method = mode == .defaultCwd ? "device.checkcwd" : "device.checkdir"
        do {
            let reply = try await model.request(method, ["id": deviceID, "path": target], as: CwdCheck.self)
            guard !dismissed, seq == checkSeq else { return nil }
            checking = false
            return handleCheck(reply, fallbackPath: target)
        } catch {
            if error is CancellationError || Task.isCancelled { return nil }
            guard !dismissed, seq == checkSeq else { return nil }
            checking = false
            let fallback = CwdCheck(path: target, problem: "", unchecked: error.localizedDescription, off: false)
            return handleCheck(fallback, fallbackPath: target)
        }
    }

    func saveAnyway(model: AppModel) -> String? {
        guard let path = unchecked?.path else { return nil }
        unchecked = nil
        model.perform("device.setcwd", ["id": deviceID, "path": path])
        return path
    }

    private func prepareLoad(_ rawPath: String) {
        if let norm = DirPath.normalize(rawPath, home: home) {
            if norm != currentPath {
                entries = []
                truncated = false
            }
            currentPath = norm
            submittedInput = norm
            inputText = norm
        } else {
            entries = []
            truncated = false
            submittedInput = rawPath.trimmingCharacters(in: .whitespacesAndNewlines)
            dirty = false
        }
    }

    private func applyList(_ reply: DirListReply) {
        loading = false
        if !reply.shortcuts.isEmpty {
            shortcuts = reply.shortcuts
        }
        if !reply.path.isEmpty {
            currentPath = reply.path
            if !dirty {
                submittedInput = reply.path
                inputText = reply.path
            }
        }
        if !reply.unreachableText.isEmpty {
            unreachable = reply.unreachableText
            problem = ""
            entries = []
            truncated = false
        } else if !reply.problemText.isEmpty {
            problem = reply.problemText
            unreachable = ""
            entries = []
            truncated = false
        } else {
            problem = ""
            unreachable = ""
            entries = reply.entries
            truncated = reply.truncated
        }
    }

    private func handleCheck(_ reply: CwdCheck, fallbackPath: String) -> String? {
        let resolved = reply.path.isEmpty ? fallbackPath : reply.path
        if !reply.problem.isEmpty {
            showBlockedProblem(reply.problem, path: resolved)
            return nil
        }
        if reply.off || !reply.unchecked.isEmpty, mode == .defaultCwd {
            unchecked = CwdCheck(
                path: resolved, problem: reply.problem, unchecked: reply.unchecked, off: reply.off)
            return nil
        }
        return resolved
    }

    private func showBlockedProblem(_ message: String, path: String) {
        if !path.isEmpty {
            currentPath = path
            submittedInput = path
            inputText = path
        }
        dirty = false
        entries = []
        truncated = false
        unreachable = ""
        problem = message
    }

    private func refreshVisibleEntries() {
        visibleEntries = showHidden ? entries : entries.filter { !$0.isHidden }
    }
}
