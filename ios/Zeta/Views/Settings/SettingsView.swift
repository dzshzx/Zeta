import SwiftUI
import UIKit

/// 设置首页（同手机版的设置首页）：常规、设备（每台一行，右边写额度已用比例或在用的中转）、SSH 密钥、诊断、关于。
struct SettingsView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    NavigationLink {
                        GeneralSettingsView()
                    } label: {
                        Label("常规", systemImage: "gearshape")
                    }
                }
                devicesSection
                Section {
                    NavigationLink {
                        SshKeysView()
                    } label: {
                        LabeledContent {
                            if !model.importedKeys.isEmpty {
                                Text("\(model.importedKeys.count)")
                            }
                        } label: {
                            Label("SSH 密钥", systemImage: "key")
                        }
                    }
                }
                Section {
                    NavigationLink {
                        DiagnosticsView()
                    } label: {
                        Label("诊断", systemImage: "stethoscope")
                    }
                    NavigationLink {
                        AboutView()
                    } label: {
                        Label("关于", systemImage: "info.circle")
                    }
                }
            }
            .navigationTitle("设置")
            .navigationBarTitleDisplayMode(.inline)
            .task { model.perform("settings.open") }
            .task(id: model.revision) { await model.reloadDevices() }
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(role: .close) { dismiss() }
                }
            }
        }
    }

    private var devicesSection: some View {
        Section("设备") {
            ForEach(model.devices) { device in
                NavigationLink {
                    DeviceSettingsView(id: device.id)
                } label: {
                    LabeledContent {
                        Text(device.hint)
                    } label: {
                        Text(device.name)
                        Text(device.target)
                    }
                }
            }
            NavigationLink {
                AddDeviceView()
            } label: {
                Label("添加设备", systemImage: "plus")
            }
        }
    }
}

/// SSH 密钥管理页（同手机版 SshKeysScreen）：查看/复制/分享 Zeta 公钥、管理多把已导入密钥、删除确认列出受影响设备。
struct SshKeysView: View {
    @Environment(AppModel.self) private var model
    @State private var showingOwn = false
    @State private var inspected: ImportedKey?
    @State private var deleting: ImportedKey?
    /// 在详情页里点了「删除密钥」的那一把：等详情页关掉后（sheet 的 onDismiss）再交给 deleting 弹确认框，
    /// sheet 关闭动画期间弹宿主页的确认框可能不出现。
    @State private var pendingDelete: ImportedKey?

    var body: some View {
        Form {
            ownKeySection
            importedKeysSection
            Section("导入密钥") {
                NavigationLink {
                    ImportKeyView()
                } label: {
                    Label("导入私钥", systemImage: "plus")
                }
            }
        }
        .navigationTitle("SSH 密钥")
        .task(id: model.revision) { await model.reloadDevices() }
        .sheet(isPresented: $showingOwn) { OwnKeySheet(publicKey: model.publicKey) }
        .sheet(item: $inspected, onDismiss: {
            if let item = pendingDelete {
                pendingDelete = nil
                deleting = item
            }
        }, content: { item in
            ImportedKeySheet(
                item: item,
                readable: model.isKeyReadable(item.id),
                onDelete: {
                    pendingDelete = item
                    inspected = nil
                }
            )
        })
        .confirmationDialog(
            "删除密钥「\(deleting?.name ?? "")」？",
            isPresented: Binding { deleting != nil } set: { if !$0 { deleting = nil } },
            titleVisibility: .visible
        ) {
            Button("删除密钥", role: .destructive) {
                if let item = deleting {
                    deleting = nil
                    model.deleteKey(item.id)
                }
            }
        } message: {
            Text(deleteMessage)
        }
    }

    private var ownKeySection: some View {
        Section {
            Button {
                showingOwn = true
            } label: {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Zeta 的公钥").foregroundStyle(.primary)
                    Text(ownSummary).font(.caption).foregroundStyle(.secondary)
                }
            }
            .disabled(model.publicKey.isEmpty)
        } header: {
            Text("Zeta 直连密钥")
        } footer: {
            Text("Zeta 直连时使用此密钥登录：复制公钥并添加到远程设备的 ~/.ssh/authorized_keys。私钥仅保存在本机钥匙串中，无法导出。")
        }
    }

    private var importedKeysSection: some View {
        Section {
            if model.importedKeys.isEmpty {
                Text("尚未导入密钥").foregroundStyle(.secondary)
            } else {
                ForEach(model.importedKeys) { entry in
                    importedRow(entry)
                }
            }
        } header: {
            Text("已导入的密钥")
        } footer: {
            Text("直连设备未指定密钥时，优先依次尝试已导入的密钥，再尝试 Zeta 的密钥，成功后自动记住。私钥仅保存在本机钥匙串中，口令不保存。")
        }
    }

    private func importedRow(_ entry: ImportedKey) -> some View {
        let readable = model.isKeyReadable(entry.id)
        return Button {
            inspected = entry
        } label: {
            VStack(alignment: .leading, spacing: 4) {
                Text(entry.name).foregroundStyle(.primary)
                if readable {
                    Text(keySummary(entry)).font(.caption).foregroundStyle(.secondary)
                } else {
                    Text("导入的密钥已失效，请重新导入").font(.caption).foregroundStyle(.red)
                }
            }
        }
        .swipeActions {
            Button("删除", role: .destructive) { deleting = entry }
        }
    }

    private var ownSummary: String {
        if model.publicKey.isEmpty { return String(localized: "正在读取…") }
        if model.publicKeyFingerprint.isEmpty { return "ssh-ed25519" }
        return "ssh-ed25519 · \(model.publicKeyFingerprint)"
    }

    private func keySummary(_ entry: ImportedKey) -> String {
        [entry.algorithm, entry.fingerprint].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private var deleteMessage: String {
        guard let deleting else { return "" }
        let hosts = model.hostsUsingKey(deleting.id).map(\.name)
        if hosts.isEmpty {
            return String(localized: "删除后无法恢复，但不会影响远程设备上的 ~/.ssh/authorized_keys。")
        }
        let bullets = hosts.map { "• \($0)" }.joined(separator: "\n")
        return String(localized: "以下设备正在使用此密钥：\n\(bullets)\n确认删除后，这些设备的登录密钥将改回「自动」。")
    }
}

private struct OwnKeySheet: View {
    @Environment(\.dismiss) private var dismiss
    let publicKey: String

    var body: some View {
        NavigationStack {
            Form {
                Section("Zeta 的公钥") {
                    Text(publicKey)
                        .font(.caption.monospaced())
                        .textSelection(.enabled)
                }
                Section {
                    Button("复制公钥", systemImage: "doc.on.doc") {
                        UIPasteboard.general.string = publicKey
                        dismiss()
                    }
                    ShareLink(item: publicKey) {
                        Label("分享公钥", systemImage: "square.and.arrow.up")
                    }
                }
            }
            .navigationTitle("Zeta 的公钥")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(role: .close) { dismiss() }
                }
            }
        }
    }
}

private struct ImportedKeySheet: View {
    @Environment(\.dismiss) private var dismiss
    let item: ImportedKey
    let readable: Bool
    let onDelete: () -> Void

    var body: some View {
        NavigationStack {
            Form {
                if !readable {
                    Section {
                        Label("导入的密钥已失效，请重新导入", systemImage: "exclamationmark.triangle")
                            .foregroundStyle(.red)
                    }
                }
                Section("公钥") {
                    Text(item.publicKey)
                        .font(.caption.monospaced())
                        .textSelection(.enabled)
                    if !item.algorithm.isEmpty {
                        LabeledContent("算法", value: item.algorithm)
                    }
                    LabeledContent("指纹") {
                        Text(item.fingerprint).font(.caption.monospaced())
                    }
                }
                Section {
                    Button("复制公钥", systemImage: "doc.on.doc") {
                        UIPasteboard.general.string = item.publicKey
                        dismiss()
                    }
                    ShareLink(item: item.publicKey) {
                        Label("分享公钥", systemImage: "square.and.arrow.up")
                    }
                }
                Section {
                    Button("删除密钥", systemImage: "trash", role: .destructive, action: onDelete)
                }
            }
            .navigationTitle(item.name)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(role: .close) { dismiss() }
                }
            }
        }
    }
}

/// 常规：自动加载网络图片、回复中发新消息；界面语言跟随系统（跳到系统设置里本 App 的语言），外观跟随系统。
struct GeneralSettingsView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.openURL) private var openURL
    @State private var autoLoad = false
    @State private var syncedAutoLoad = false
    @State private var busySendMode = "queue"
    @State private var syncedBusySendMode = "queue"
    @State private var loaded = false

    var body: some View {
        Form {
            Section {
                Toggle("自动加载网络图片", isOn: $autoLoad)
                    .disabled(!loaded)
                    .onChange(of: autoLoad) { _, enabled in
                        guard loaded, enabled != syncedAutoLoad else { return }
                        syncedAutoLoad = enabled
                        model.perform("prefs.set", ["auto_load_remote_images": enabled])
                    }
                Picker("回复中发新消息", selection: $busySendMode) {
                    Text("排队等待").tag("queue")
                    Text("立即插话").tag("steer")
                }
                .disabled(!loaded)
                .onChange(of: busySendMode) { _, mode in
                    guard loaded, mode != syncedBusySendMode else { return }
                    syncedBusySendMode = mode
                    model.perform("prefs.set", ["busy_send_mode": mode])
                }
            } footer: {
                Text("关闭自动加载时，回复中的网络图片需点击后加载。")
            }
            Section {
                Button("界面语言", systemImage: "globe") {
                    if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
                }
            } footer: {
                Text("界面语言跟随系统，也可在系统设置中为 Zeta 单独指定；外观跟随系统的浅色与深色模式。")
            }
        }
        .navigationTitle("常规")
        .task {
            if let prefs = try? await model.request("prefs", as: Prefs.self) {
                syncedAutoLoad = prefs.autoLoadRemoteImages
                autoLoad = prefs.autoLoadRemoteImages
                let mode = prefs.busySendMode == "steer" ? "steer" : "queue"
                syncedBusySendMode = mode
                busySendMode = mode
            }
            loaded = true
        }
    }
}
