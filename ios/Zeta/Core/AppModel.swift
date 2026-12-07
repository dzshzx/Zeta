import Foundation
import Observation
import UIKit

/// 界面读的状态：核心说有变化时（在 Go 的线程上）排一次刷新，攒 50 毫秒经 state.delta 拉取增量并套到本地状态与前台条目上。
/// 操作都转给核心；没成的原因放进 alert。
@MainActor @Observable
final class AppModel {
    static let shared = AppModel()

    private(set) var state = CoreState.empty
    private(set) var items: [Item] = []
    /// 每取到一份新的 state 加一：看着后台任务输出、子代理的页据此重取（taskoutput、subagent），设置各页据此重读自己的那份（账号、设备清单）。
    private(set) var revision = 0
    private(set) var publicKey = ""
    private(set) var publicKeyFingerprint = ""
    /// 已导入的 SSH 私钥元数据清单（按导入顺序）。
    private(set) var importedKeys: [ImportedKey] = []
    /// 钥匙串中密文缺失或无法载入的导入密钥编号集合。
    private(set) var unreadableKeyIDs: Set<String> = []
    /// 设置页设备清单缓存（含每台设备选用的登录密钥）。
    private(set) var devices: [DeviceInfo] = []
    private(set) var version = ""
    /// 中枢编进去的那份工具描述（方法 harnesses 不带 backend）：设备还不在 state 里、或中枢旧得不带描述时用。
    private(set) var builtinHarnesses: [HarnessInfo] = []
    /// 核心起不来的原因（界面整页显示它）。
    private(set) var startProblem: String?
    /// 最近一次操作没成的原因，界面弹出后清掉。
    var alert: String?

    private var core: Core?
    private var starting = false
    private var refreshing = false
    @ObservationIgnored private var lastSeq: UInt64 = 0
    @ObservationIgnored private var lastCursor = ""
    /// 核心尚未就绪时挂起的打开目标，核心启动后立即执行。
    private var pendingRoute: Route?
    /// 按对话编号分桶的串行异步任务链：避免慢对话阻塞主线程或别的对话，同时保持同一对话写操作有序。
    @ObservationIgnored private var convQueues: [String: Task<Void, Never>] = [:]

    /// 起核心。读设置、钥匙串和建设备都在后台线程上做，不卡主线程；起好以后回到主线程取公钥和第一份状态。
    func start() {
        guard core == nil, !starting else { return }
        starting = true
        let lang = Locale.preferredLanguages.first?.hasPrefix("zh") == false ? "en" : "zh-Hans"
        let device = UIDevice.current.name
        Task {
            defer { starting = false }
            do {
                let launched = try await Task.detached { try Self.launch(lang: lang, device: device) }.value
                core = launched.core
                applyKey(launched.key, stored: launched.stored)
                alert = launched.problem
                _ = try? launched.core.call("alerts", [:])
                builtinHarnesses = (try? launched.core.call("harnesses", as: HarnessesReply.self))?.harnesses ?? []
                if let route = pendingRoute {
                    pendingRoute = nil
                    open(route)
                }
                refresh()
                await reloadDevices()
            } catch {
                startProblem = error.localizedDescription
            }
        }
    }

    private struct Launched: Sendable {
        let core: Core
        let key: KeyInfo
        let stored: [KeyStore.StoredKey]
        /// 钥匙串里导入的私钥交不回核心的原因（不该发生），这时仍照常启动。
        let problem: String?
    }

    /// 起核心，并把钥匙串里保存的导入私钥批量交回核心（都在后台线程上）。
    private nonisolated static func launch(lang: String, device: String) throws -> Launched {
        let support = try FileManager.default.url(
            for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true)
        let dir = support.appending(path: "Zeta", directoryHint: .isDirectory)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let core = try Core.start(dir: dir, seed: KeyStore.seed(), lang: lang, device: device) {
            Task { @MainActor in AppModel.shared.scheduleRefresh() }
        }
        var problem: String?
        var stored: [KeyStore.StoredKey] = []
        do {
            stored = try KeyStore.loadAll()
            let loadItems: [[String: any Sendable]] = stored.compactMap { entry in
                guard let pem = entry.pem else { return nil }
                return [
                    "id": entry.meta.id,
                    "name": entry.meta.name,
                    "pem": pem,
                    "created_at": entry.meta.createdAt
                ]
            }
            if !loadItems.isEmpty {
                _ = try core.call("key.load", ["keys": loadItems], as: KeyInfo.self)
            }
        } catch {
            problem = error.localizedDescription
        }
        let keyInfo = try core.call("key", as: KeyInfo.self)
        return Launched(core: core, key: keyInfo, stored: stored, problem: problem)
    }

    func scheduleRefresh() {
        guard !refreshing else { return }
        refreshing = true
        Task {
            try? await Task.sleep(for: .milliseconds(50))
            refreshing = false
            refresh()
        }
    }

    private struct DeltaParams: Encodable, Sendable {
        let since: UInt64
        let cursor: String?
    }

    private func refresh() {
        guard let core else { return }
        do {
            let params = lastSeq == 0
                ? DeltaParams(since: 0, cursor: nil)
                : DeltaParams(since: lastSeq, cursor: lastCursor.isEmpty ? nil : lastCursor)
            let delta = try core.call("state.delta", params: params, as: StateDelta.self)
            let previousForeground = state.foregroundConvID
            let (next, itemsOK) = state.applyDelta(delta)
            state = next
            ToolDetailCache.shared.prune(keeping: Set(next.conversations.compactMap(\.convID)))
            if Self.touchesForeground(delta, previous: previousForeground, next: next.foregroundConvID) {
                items = next.foregroundChat()?.resolvedItems ?? []
            }
            if !delta.full && !itemsOK {
                resync()
                return
            }
            lastSeq = delta.seq
            lastCursor = delta.cursor ?? ""
            revision &+= 1
            Notifier.shared.observe(next)
            LiveActivities.shared.observe(next) { self.deviceName($0) }
            if !next.side.failed.isEmpty { alert = next.side.failed }
        } catch {
            alert = error.localizedDescription
        }
    }

    /// 本次增量涉及前台对话（整份快照、前台切换、前台对话有变化或被移除）时才重算 items，后台对话变化不让前台列表失效。
    private static func touchesForeground(_ delta: StateDelta, previous: String, next: String) -> Bool {
        if delta.full || previous != next { return true }
        return !next.isEmpty && (delta.conversations?.contains { $0.chat.convID == next } == true
            || delta.removedConvIDs?.contains(next) == true)
    }

    /// 重置本地增量游标并拉取整份快照对齐（替代旧 resync 路由）。
    private func resync() {
        lastSeq = 0
        lastCursor = ""
        scheduleRefresh()
    }

    /// 打开或切换聊天页路由；核心还没起好时先记下，起好后立即执行，不丢弃冷启动的打开意图。
    func open(_ route: Route?) {
        guard core != nil else {
            pendingRoute = route
            return
        }
        pendingRoute = nil
        switch route {
        case .session(let backend, let id):
            perform("open", ["backend": backend, "id": id])
        case .new(let backend, _):
            perform("new", ["backend": backend])
        case nil:
            perform("close")
        }
    }

    /// 调核心的一个方法，没成时弹出原因。紧急对话交互直通后台执行，非紧急对话操作按对话分桶异步串行，避免阻塞主线程。
    func perform(_ method: String, _ params: [String: any Sendable] = [:]) {
        guard let core else { return }
        if Self.urgentChatMethods.contains(method) {
            Task {
                await runDetached(core: core, method: method, params: params)
            }
            return
        }
        if Self.queuedChatMethods.contains(method) {
            let key = (params["conv_id"] as? String) ?? state.foregroundConvID
            let previous = convQueues[key]
            convQueues[key] = Task {
                await previous?.value
                await runDetached(core: core, method: method, params: params)
            }
            return
        }
        do {
            _ = try core.call(method, params)
        } catch {
            alert = error.localizedDescription
        }
    }

    private func runDetached(core: Core, method: String, params: [String: any Sendable]) async {
        do {
            _ = try await Task.detached { try core.call(method, params) }.value
        } catch {
            alert = error.localizedDescription
        }
    }

    private static let urgentChatMethods: Set<String> = [
        "interrupt", "answer", "composer.steer", "chat.end"
    ]

    private static let queuedChatMethods: Set<String> = [
        "chat.send", "chat.prepare", "composer.model", "composer.effort", "composer.mode",
        "composer.harness", "composer.set_allow_all", "composer.set_agent",
        "composer.set_extra_dirs", "composer.set_sandbox", "composer.cancel", "composer.compact",
        "composer.take_recalled", "rewrite", "regenerate", "drop", "restorecode", "fork",
        "earlier", "stoptask", "watch", "handover", "elicit", "codechanges"
    ]

    /// 在主线程上调核心的方法 method（很快返回的）并解出结果；没成时抛出原因。
    func callCore<T: Decodable>(_ method: String, _ params: [String: any Sendable] = [:], as type: T.Type) throws -> T {
        guard let core else { throw Core.Failure(message: "core not started") }
        return try core.call(method, params, as: type)
    }

    /// 在后台线程上调核心的方法 method 并等它的结果（会等网络的方法，比如 probe、core，都这样调）；没成时抛出原因。
    func request<T: Decodable & Sendable>(
        _ method: String, _ params: [String: any Sendable] = [:], as type: T.Type
    ) async throws -> T {
        guard let core else { throw Core.Failure(message: "core not started") }
        return try await Task.detached { try core.call(method, params, as: type) }.value
    }

    /// 在后台线程上调核心的方法 method（参数经 Encodable 编码）并等它的结果；没成时抛出原因。
    func request<P: Encodable & Sendable, T: Decodable & Sendable>(
        _ method: String, params: P, as type: T.Type
    ) async throws -> T {
        guard let core else { throw Core.Failure(message: "core not started") }
        return try await Task.detached { try core.call(method, params: params, as: type) }.value
    }

    /// 把设备 backend 的核心方法 method（只有 config.*、diag.*、system.*，见 docs/ios.md「核心桥」）转过去，结果解成 T。
    func device<T: Decodable & Sendable>(
        _ backend: String, _ method: String, _ params: [String: any Sendable] = [:], as type: T.Type
    ) async throws -> T {
        try await request("core", ["backend": backend, "method": method, "params": params], as: type)
    }

    /// 探测地址 target（可指定登录密钥 key，空为自动；最多等约 45 秒），不在主线程上等。
    func probe(_ target: String, key: String = "") async throws -> Probed {
        var params: [String: any Sendable] = ["target": target]
        if !key.isEmpty { params["key"] = key }
        return try await request("probe", params, as: Probed.self)
    }

    /// 添加探测过的设备。
    func add(_ probed: Probed) throws {
        guard let core else { throw Core.Failure(message: "core not started") }
        _ = try core.call("add", ["token": probed.token])
    }

    /// 重新加载设置页设备清单。
    func reloadDevices() async {
        if let list = try? await request("devices", as: [DeviceInfo].self) {
            devices = list
        }
    }

    /// 设备 backend 上工具 name 的描述：那台在 state 里带着的，没有时中枢编进去的；都没有（核心还没起好）时只有名字。
    func harness(_ name: String, on backend: String) -> HarnessInfo {
        HarnessInfo.find(deviceHarnesses(backend), name)
            ?? HarnessInfo.find(builtinHarnesses, name)
            ?? HarnessInfo(name: name)
    }

    /// 设备 backend 上能选的工具（已由中枢过滤掉本版不认识的），按描述里的先后。
    func harnesses(on backend: String) -> [HarnessInfo] {
        let listed = deviceHarnesses(backend)
        return listed.isEmpty ? builtinHarnesses : listed
    }

    private func deviceHarnesses(_ backend: String) -> [HarnessInfo] {
        state.devices.first { $0.id == backend }?.harnesses ?? []
    }

    func deviceName(_ id: String) -> String {
        state.devices.first { $0.id == id }?.name ?? id
    }
}

extension AppModel {
    /// 修改直连设备选用的登录密钥（"" 为自动，"zeta" 为 Zeta 密钥，或导入密钥编号）。
    /// 中枢要等核心循环并同步断开这台设备的 SSH 主连接，网络慢时较久，所以在后台线程上调，没成时弹出原因。
    func setDeviceKey(_ id: String, key: String) {
        Task {
            do {
                _ = try await request("device.setkey", ["id": id, "key": key], as: Ignored.self)
            } catch {
                alert = error.localizedDescription
            }
        }
    }

    /// 当前绑定了指定导入密钥的设备清单。
    func hostsUsingKey(_ id: String) -> [DeviceInfo] {
        devices.filter { $0.via != "debian" && $0.key == id }
    }

    /// 该导入密钥的私钥内容是否在钥匙串中可读且已成功加载。
    func isKeyReadable(_ id: String) -> Bool {
        !unreadableKeyIDs.contains(id)
    }

    /// 将设备或探测结果里的密钥编号转成界面显示名。
    func keyLabel(_ keyID: String) -> String {
        if keyID.isEmpty { return String(localized: "自动") }
        if keyID == ImportedKey.zeta { return String(localized: "Zeta 的密钥") }
        return importedKeys.first { $0.id == keyID }?.name ?? String(localized: "已失效的密钥")
    }

    fileprivate func applyKey(_ keyInfo: KeyInfo, stored: [KeyStore.StoredKey]) {
        publicKey = keyInfo.public
        publicKeyFingerprint = keyInfo.fingerprint
        version = keyInfo.version
        let loadedByID = Dictionary(uniqueKeysWithValues: keyInfo.imported.map { ($0.id, $0) })
        if stored.isEmpty {
            importedKeys = keyInfo.imported
            unreadableKeyIDs = []
            return
        }
        var merged: [ImportedKey] = []
        var badIDs: Set<String> = []
        var seen: Set<String> = []
        for entry in stored {
            seen.insert(entry.meta.id)
            if let loaded = loadedByID[entry.meta.id], entry.pem != nil {
                merged.append(loaded)
            } else {
                merged.append(entry.meta)
                badIDs.insert(entry.meta.id)
            }
        }
        for loaded in keyInfo.imported where !seen.contains(loaded.id) {
            merged.append(loaded)
        }
        importedKeys = merged
        unreadableKeyIDs = badIDs
    }

    /// 导入私钥 text（OpenSSH 或 PEM，有密码时给 passphrase）：核心认得出才保存并写入钥匙串，认不出时抛出原因。
    /// 解密要算一阵（bcrypt），和写钥匙串一起放在后台线程上。
    @discardableResult
    func importKey(name: String, text: String, passphrase: String) async throws -> ImportedKey {
        guard let core else { throw Core.Failure(message: "core not started") }
        let reply = try await Task.detached {
            let reply = try core.call(
                "key.import",
                ["name": name, "key": text, "passphrase": passphrase],
                as: ImportKeyReply.self)
            try KeyStore.save(reply.meta, pem: reply.pem)
            return reply
        }.value
        let item = reply.meta
        unreadableKeyIDs.remove(item.id)
        if let idx = importedKeys.firstIndex(where: { $0.id == item.id || $0.fingerprint == item.fingerprint }) {
            importedKeys[idx] = item
        } else {
            importedKeys.append(item)
        }
        return item
    }

    /// 删除指定导入密钥：从核心移除、断开正使用它的直连、将受影响设备改回自动并删掉钥匙串密文。
    func deleteKey(_ id: String) {
        guard let core else { return }
        Task {
            do {
                let (key, stored) = try await Task.detached {
                    let key = try core.call("key.delete", ["id": id], as: KeyInfo.self)
                    try KeyStore.delete(id: id)
                    let stored = (try? KeyStore.loadAll()) ?? []
                    return (key, stored)
                }.value
                applyKey(key, stored: stored)
                await reloadDevices()
            } catch {
                alert = error.localizedDescription
            }
        }
    }
}
