import Observation
import SwiftUI

/// 一台设备的配置页共用的状态：新对话默认、模型清单、本地的几项、闲置超时、CLI 版本（Claude Code 或 Antigravity）。
@MainActor @Observable
final class ClaudeConfigStore {
    let calls: ConfigCalls

    var defaults: ConfigDefaults?
    var effortConfig: EffortConfig?
    var defaultsProblem = ""
    var effortProblem = ""
    var models = ModelChoices.unknown
    var modelsPending = true
    var local: ClaudeLocal?
    var idle: Int?
    enum CLIAction {
        case install
        case update
    }

    var claudeLoaded = false
    var claudeVersion = ""
    var claudeNote = ""
    var busyAction: CLIAction?
    /// 正在改新对话默认。
    var working = false
    var failure: ConfigFailure?
    @ObservationIgnored private var defaultsGen = 0
    @ObservationIgnored private var modelsGen = 0
    @ObservationIgnored private var effortGen = 0
    @ObservationIgnored private var defaultsTask: Task<Void, Never>?
    @ObservationIgnored private var modelsTask: Task<Void, Never>?

    /// 这台这个工具的描述。
    var info: HarnessInfo { calls.info }
    var cliBusy: Bool { busyAction != nil }
    var cliNotInstalled: Bool { claudeLoaded && claudeVersion.isEmpty }
    var cliVersionLabel: String {
        !claudeLoaded ? "…" : claudeVersion.isEmpty ? String(localized: "未安装") : claudeVersion
    }
    var cliSummary: String {
        switch busyAction {
        case .install: String(localized: "正在安装…")
        case .update: String(localized: "正在更新…")
        case nil: claudeNote
        }
    }
    var cliActionLabel: String {
        cliNotInstalled ? String(localized: "安装") : String(localized: "更新")
    }

    init(model: AppModel, backend: String, harness: String) {
        calls = ConfigCalls(model: model, backend: backend, harness: harness)
    }

    /// 默认工作目录：记忆、MCP、权限页按它找；还没读到时是空串（那边的家目录）。
    var cwd: String { local?.cwd ?? "" }

    func load() async {
        async let defaults: Void = refreshDefaults()
        async let idle: Void = loadIdle()
        async let claude: Void = loadClaude()
        async let models: Void = loadModels()
        _ = await (defaults, idle, claude, models)
    }

    func refreshDefaults() async {
        if let existing = defaultsTask {
            await existing.value
            return
        }
        defaultsGen += 1
        let gen = defaultsGen
        let modelsGenAtStart = modelsGen
        let task = Task {
            defer {
                if defaultsGen == gen { defaultsTask = nil }
            }
            defaultsProblem = ""
            do {
                let loaded = try await calls.hub(
                    "claudecfg.defaults",
                    ["harness": calls.harness],
                    as: DeviceDefaults.self)
                guard defaultsGen == gen else { return }
                defaults = loaded.defaults
                local = loaded.local
                defaultsProblem = ""
                if let effort = loaded.effort, modelsGen == modelsGenAtStart {
                    effortGen += 1
                    effortConfig = effort
                    effortProblem = ""
                } else {
                    effortConfig = nil
                    await syncEffort(loaded.defaults, gen: gen)
                }
            } catch {
                guard defaultsGen == gen else { return }
                defaultsProblem = error.localizedDescription
                if local == nil {
                    await loadLocal(gen: gen)
                }
            }
        }
        defaultsTask = task
        await task.value
    }

    func retryDefaults() async {
        guard models.source == "unknown" else {
            await refreshDefaults()
            return
        }
        async let defaults: Void = refreshDefaults()
        async let modelChoices: Void = loadModels()
        _ = await (defaults, modelChoices)
    }

    private func loadLocal(gen: Int) async {
        do {
            let loaded = try await calls.hub("claudecfg.local", ["harness": calls.harness], as: ClaudeLocal.self)
            guard defaultsGen == gen else { return }
            local = loaded
        } catch {
            guard defaultsGen == gen else { return }
            failure = ConfigFailure(String(localized: "读取失败"), error)
        }
    }

    private func loadIdle() async {
        idle = try? await calls.get("system.idle", as: IdleReply.self).minutes
    }

    func loadModels() async {
        if let existing = modelsTask {
            await existing.value
            return
        }
        let task = Task {
            defer { modelsTask = nil }
            modelsPending = true
            let prev = models
            let got = try? await calls.hub("claudecfg.models", ["harness": calls.harness], as: ModelChoices.self)
            let next = got ?? .unknown
            models = next
            if prev != next {
                modelsGen += 1
            }
            modelsPending = false
            if let current = defaults, effortConfig == nil || prev != next {
                await syncEffort(current, gen: defaultsGen)
            }
        }
        modelsTask = task
        await task.value
    }

    func retryEffort() async {
        guard let current = defaults else { return }
        await syncEffort(current, gen: defaultsGen)
    }

    private func syncEffort(_ current: ConfigDefaults, gen: Int) async {
        effortGen += 1
        let reqGen = effortGen
        effortProblem = ""
        do {
            let projected = try await calls.hub(
                "claudecfg.effort",
                ["harness": calls.harness, "defaults": current.effortParams],
                as: EffortConfig.self)
            guard defaultsGen == gen, effortGen == reqGen else { return }
            effortConfig = projected
            effortProblem = ""
        } catch {
            guard defaultsGen == gen, effortGen == reqGen else { return }
            effortConfig = nil
            effortProblem = error.localizedDescription
        }
    }

    private func loadClaude() async {
        do {
            claudeVersion = try await calls.cliVersion()
            claudeLoaded = true
            claudeNote = ""
        } catch {
            claudeNote = String(localized: "无法读取版本：\(error.localizedDescription)")
        }
    }

    /// 改一项新对话默认，写成了换上新的。
    func setDefault(_ method: String, _ params: [String: any Sendable]) {
        guard !working, let prevDefaults = defaults else { return }
        let startModelsGen = modelsGen
        working = true
        defaultsGen += 1
        effortGen += 1
        defaultsTask = nil
        Task {
            defer { working = false }
            do {
                let updated = try await calls.get(method, params, as: ConfigDefaults.self)
                let inputsUnchanged = prevDefaults.sameEffortInputs(as: updated)
                defaultsGen += 1
                let gen = defaultsGen
                defaultsTask = nil
                defaults = updated
                if inputsUnchanged, effortConfig != nil, modelsGen == startModelsGen {
                    return
                }
                if !inputsUnchanged {
                    effortConfig = nil
                }
                await syncEffort(updated, gen: gen)
            } catch {
                failure = ConfigFailure(String(localized: "修改失败"), error)
            }
        }
    }

    /// 写入或清除自动压缩阈值与计数范围（Codex）。
    func setAutoCompactLimit(_ tokens: Int64, scope: String) {
        setDefault("config.defaults.setAutoCompactLimit", ["value": tokens, "scope": scope])
    }

    /// 改本地存的一项（autoCompact、compactPercent、autoTitle）。
    func setLocal(_ key: String, _ value: any Sendable) {
        Task {
            do {
                local = try await calls.hub(
                    "claudecfg.setlocal",
                    ["harness": calls.harness, key: value],
                    as: ClaudeLocal.self)
            } catch {
                failure = ConfigFailure(String(localized: "保存失败"), error)
            }
        }
    }

    func setIdle(_ minutes: Int) {
        Task {
            do {
                idle = try await calls.get("system.set_idle", ["minutes": minutes], as: IdleReply.self).minutes
            } catch {
                failure = ConfigFailure(String(localized: "修改失败"), error)
            }
        }
    }

    /// 未安装时安装，已安装时更新（最多几分钟）。
    func triggerCLIAction() {
        guard claudeLoaded, busyAction == nil else { return }
        let action: CLIAction = cliNotInstalled ? .install : .update
        busyAction = action
        claudeNote = ""
        Task {
            defer { busyAction = nil }
            do {
                let result = action == .install ? try await calls.installCLI() : try await calls.updateCLI()
                claudeVersion = result.version
                claudeNote = result.note
                if result.succeeded, !result.version.isEmpty {
                    await loadModels()
                }
            } catch {
                claudeNote = action == .install
                    ? String(localized: "安装失败：\(error.localizedDescription)")
                    : String(localized: "更新失败：\(error.localizedDescription)")
            }
        }
    }

    /// 给人看的模型名：模型清单里有就用清单的显示名，没有按 ID 写。
    func modelName(_ id: String) -> String {
        if let found = models.models.first(where: { $0.id == id || $0.value == id }) {
            return found.shownName(isRelay: models.source == "relay")
        }
        return ConfigLabels.readableModel(id)
    }
}

extension ModelChoices {
    static let unknown = ModelChoices(source: "unknown")

    init(source: String) {
        self.source = source
    }
}
