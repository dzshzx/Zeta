import SwiftUI

/// 一台设备的页面（同手机版的主机页）：「连接」开关；名字、默认工作目录、新对话默认工具；
/// 「编程工具」列表（每种工具一行，点进去是它的账号与额度、配置）；主机指纹；删除。
struct DeviceSettingsView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let id: String
    @State private var info: DeviceInfo?
    @State private var naming = false
    @State private var nameText = ""
    @State private var movingCwd = false
    @State private var removing = false

    var body: some View {
        Form {
            if let info {
                sections(info)
            }
        }
        .navigationTitle(info?.name ?? "")
        .task(id: model.revision) { await reload() }
        .alert("名称", isPresented: $naming) {
            TextField(info?.original ?? "", text: $nameText)
            Button("取消", role: .cancel) {}
            Button("好") { model.perform("device.rename", ["id": id, "name": nameText]) }
        } message: {
            Text("留空则使用设备默认名称。")
        }
        .sheet(isPresented: $movingCwd) {
            if let info {
                DirPickerSheet(
                    mode: .defaultCwd,
                    deviceID: info.id,
                    deviceName: info.name,
                    initialPath: info.defaultCwd.isEmpty ? info.home : info.defaultCwd
                ) { _ in }
            }
        }
        .confirmationDialog("删除「\(info?.name ?? "")」？", isPresented: $removing, titleVisibility: .visible) {
            Button("删除", role: .destructive) {
                model.perform("remove", ["id": id])
                dismiss()
            }
        } message: {
            Text("仅停止 Zeta 与此设备的连接，不会删除设备上的对话记录。")
        }
    }

    @ViewBuilder
    private func sections(_ info: DeviceInfo) -> some View {
        Section {
            Toggle("连接", isOn: Binding { !info.off } set: { model.perform("connect", ["id": id, "on": $0]) })
        } footer: {
            Text("关闭后，Zeta 将不再连接此设备，设备上的对话仍会继续运行。")
        }
        Section {
            Button {
                nameText = info.customName
                naming = true
            } label: {
                LabeledContent("名称", value: info.name)
            }
            .tint(.primary)
            LabeledContent("地址", value: info.target)
            Button {
                movingCwd = true
            } label: {
                LabeledContent("默认工作目录", value: info.defaultCwd.isEmpty ? info.home : info.defaultCwd)
            }
            .tint(.primary)
            loginKeyPicker(info)
        } footer: {
            if isSelectedKeyInvalid(info) {
                Text("导入的密钥已失效，请重新导入").foregroundStyle(.red)
            }
        }
        Section {
            Picker("新对话默认工具", selection: defaultHarnessBinding(info)) {
                ForEach(model.harnesses(on: id), id: \.name) { item in
                    Text(item.names.title).tag(item.name)
                }
            }
        }
        harnessSection(info)
        Section("主机指纹") {
            Text(info.fingerprint).font(.caption.monospaced()).textSelection(.enabled)
        }
        Section {
            Button("删除设备", role: .destructive) { removing = true }
        }
    }

    /// 「编程工具」：这台设备上的每种工具一行（按中枢给的先后，即界面名字母序），右边是账号额度提示，新对话默认工具带「默认」；
    /// 点进去是这种工具的账号与配置。
    private func harnessSection(_ info: DeviceInfo) -> some View {
        Section {
            ForEach(model.harnesses(on: id), id: \.name) { item in
                NavigationLink {
                    HarnessSettingsView(id: id, harness: item.name)
                } label: {
                    harnessRow(info, item)
                }
                .disabled(info.off)
            }
        } header: {
            Text("编程工具")
        } footer: {
            if info.off { Text("开启「连接」后才能查看账号与配置。") }
        }
    }

    private func harnessRow(_ info: DeviceInfo, _ item: HarnessInfo) -> some View {
        HStack(spacing: 12) {
            HarnessMark(harness: item.name, title: item.names.title, live: false)
            Text(item.names.title)
            if item.name == info.defaultHarness {
                Text("默认")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(.quaternary, in: .zetaCapsule)
            }
            Spacer()
            Text(info.off ? "" : info.hint(for: item.name)).foregroundStyle(.secondary)
        }
    }

    private func defaultHarnessBinding(_ info: DeviceInfo) -> Binding<String> {
        Binding {
            info.defaultHarness
        } set: { next in
            model.perform("device.setharness", ["id": id, "harness": next])
        }
    }

    private func loginKeyPicker(_ info: DeviceInfo) -> some View {
        let missing = isMissingKey(info)
        return Picker("登录密钥", selection: Binding {
            info.key
        } set: { next in
            model.setDeviceKey(id, key: next)
        }) {
            Text("自动").tag("")
            Text("Zeta 的密钥").tag(ImportedKey.zeta)
            ForEach(model.importedKeys) { item in
                Text(item.name).tag(item.id)
            }
            if missing {
                Text("已失效的密钥").tag(info.key)
            }
        }
    }

    private func isMissingKey(_ info: DeviceInfo) -> Bool {
        let current = info.key
        return !current.isEmpty && current != ImportedKey.zeta
            && !model.importedKeys.contains { $0.id == current }
    }

    private func isSelectedKeyInvalid(_ info: DeviceInfo) -> Bool {
        let current = info.key
        if current.isEmpty || current == ImportedKey.zeta { return false }
        return isMissingKey(info) || !model.isKeyReadable(current)
    }

    private func reload() async {
        await model.reloadDevices()
        info = model.devices.first { $0.id == id }
    }
}

/// 设备页里一种工具的页面：这台设备上它的账号与额度、配置（新对话默认、规则与记忆、Skills、MCP 等）。
struct HarnessSettingsView: View {
    @Environment(AppModel.self) private var model
    let id: String
    let harness: String

    var body: some View {
        let info = model.devices.first { $0.id == id }
        Form {
            Section {
                NavigationLink {
                    AccountsView(id: id, harness: harness)
                } label: {
                    LabeledContent("账号与额度", value: info?.hint(for: harness) ?? "")
                }
                NavigationLink {
                    ClaudeConfigView(backend: id, harness: harness)
                } label: {
                    Text("配置")
                }
            }
            .disabled(info?.off ?? true)
        }
        .navigationTitle(model.harness(harness, on: id).names.title)
    }
}
