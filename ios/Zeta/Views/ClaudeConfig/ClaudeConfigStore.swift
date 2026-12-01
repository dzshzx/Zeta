import Observation
import SwiftUI

/// 一台设备的配置页共用的状态：新对话默认、模型清单、本地的几项、闲置超时、CLI 版本（Claude Code 或 Antigravity）。
@MainActor @Observable
final class ClaudeConfigStore {
    let calls: ConfigCalls

    var defaults: ConfigDefaults?
    var defaultsProblem = ""
    var models = ModelChoices.unknown
    var modelsPending = true
    var local: ClaudeLocal?
    var idle: Int?
    var claudeLoaded = false
    var claudeVersion = ""
    var claudeNote = ""
    var updating = false
    var installing = false
    /// 正在改新对话默认。
    var working = false
    var failure: ConfigFailure?
    @ObservationIgnored private var modelsTask: Task<Void, Never>?

    var isAgy: Bool { calls.isAgy }
    var cliBusy: Bool { updating || installing }
    var cliNotInstalled: Bool { claudeLoaded && claudeVersion.isEmpty }
    var cliVersionLabel: String {
        !claudeLoaded ? "…" : claudeVersion.isEmpty ? String(localized: "未安装") : claudeVersion
    }
    var cliSummary: String {
        installing ? String(localized: "正在安装…") : updating ? String(localized: "正在更新…") : claudeNote
    }
    var cliActionLabel: String {
        cliNotInstalled ? String(localized: "安装") : String(localized: "更新")
    }

    init(model: AppModel, backend: String, harness: String = Harness.claude) {
        calls = ConfigCalls(model: model, backend: backend, harness: harness)
    }

    /// 默认工作目录：记忆、MCP、权限页按它找；还没读到时是空串（那边的家目录）。
    var cwd: String { local?.cwd ?? "" }

    func load() async {
        async let defaults: Void = refreshDefaults()
        async let local: Void = loadLocal()
        async let idle: Void = loadIdle()
        async let claude: Void = loadClaude()
        async let models: Void = loadModels()
        _ = await (defaults, local, idle, claude, models)
    }

    func refreshDefaults() async {
        do {
            defaults = try await calls.get("config.defaults.read", as: ConfigDefaults.self)
            defaultsProblem = ""
        } catch {
            defaultsProblem = error.localizedDescription
        }
    }

    private func loadLocal() async {
        do {
            local = try await calls.hub("claudecfg.local", as: ClaudeLocal.self)
        } catch {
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
            let got = try? await calls.hub("claudecfg.models", ["harness": calls.harness], as: ModelChoices.self)
            models = got ?? .unknown
            modelsPending = false
        }
        modelsTask = task
        await task.value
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
        guard !working, defaults != nil else { return }
        working = true
        Task {
            defer { working = false }
            do {
                defaults = try await calls.get(method, params, as: ConfigDefaults.self)
            } catch {
                failure = ConfigFailure(String(localized: "修改失败"), error)
            }
        }
    }

    /// 改本地存的一项（autoCompact、compactPercent、autoTitle）。
    func setLocal(_ key: String, _ value: any Sendable) {
        Task {
            do {
                local = try await calls.hub("claudecfg.setlocal", [key: value], as: ClaudeLocal.self)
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

    /// 未安装时安装，已安装时更新。
    func triggerCLIAction() {
        runCLIAction(install: cliNotInstalled)
    }

    /// 在那台主机上跑 claude update 或 agy update，最多几分钟。
    func updateClaude() {
        runCLIAction(install: false)
    }

    /// 在那台主机上通过官方脚本安装 Claude Code 或 Antigravity CLI，最多几分钟。
    func installClaude() {
        runCLIAction(install: true)
    }

    private func runCLIAction(install: Bool) {
        if install {
            installing = true
        } else {
            updating = true
        }
        claudeNote = ""
        let agy = isAgy
        Task {
            defer {
                updating = false
                installing = false
            }
            do {
                let result = install ? try await calls.installCLI() : try await calls.updateCLI()
                claudeVersion = result.version
                claudeNote = install
                    ? Self.installNote(result, isAgy: agy)
                    : Self.note(result, isAgy: agy)
            } catch {
                claudeNote = install
                    ? String(localized: "安装失败：\(error.localizedDescription)")
                    : String(localized: "更新失败：\(error.localizedDescription)")
            }
        }
    }

    /// 安装完的一句话：成了说新版本，没成说输出的最后一行。
    static func installNote(_ update: ClaudeUpdate, isAgy: Bool = false) -> String {
        if !update.succeeded || update.version.isEmpty {
            let last = update.output.split(separator: "\n").last { !$0.trimmingCharacters(in: .whitespaces).isEmpty }
            let fallback = isAgy
                ? String(localized: "Antigravity CLI 安装失败")
                : String(localized: "Claude Code 安装失败")
            let reason = last.map { String($0) } ?? fallback
            return String(localized: "安装失败：\(reason)")
        }
        return String(localized: "已安装 \(update.version)")
    }

    /// 更新完的一句话：成了说新旧版本，没成说 update 输出的最后一行。
    static func note(_ update: ClaudeUpdate, isAgy: Bool = false) -> String {
        if !update.succeeded {
            let last = update.output.split(separator: "\n").last { !$0.trimmingCharacters(in: .whitespaces).isEmpty }
            let fallback = isAgy ? String(localized: "agy update 执行失败") : String(localized: "claude update 执行失败")
            let reason = last.map { String($0) } ?? fallback
            return String(localized: "更新失败：\(reason)")
        }
        if !update.version.isEmpty, update.version != update.before {
            let before = update.before.isEmpty ? String(localized: "未安装") : update.before
            return String(localized: "已从 \(before) 更新到 \(update.version)")
        }
        return String(localized: "已是最新")
    }

    /// 给人看的模型名：清单里有就用清单的，没有按 ID 写。
    func modelName(_ id: String) -> String {
        if models.source == "relay" || isAgy,
            let found = models.models.first(where: { $0.id == id || $0.value == id }) {
            return found.label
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
