import SwiftUI
import UniformTypeIdentifiers

/// 添加设备：输入地址并可选登录密钥，检查连接（核对能登录、装着 Claude Code 或 agy，记下主机指纹），确认后添加。
struct AddDeviceView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var target = ""
    @State private var selectedKey = ""
    @State private var probing = false
    @State private var probed: Probed?
    @State private var problem: String?

    var body: some View {
        Form {
            Section {
                TextField("用户@主机[:端口]", text: $target)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .keyboardType(.URL)
                    .onChange(of: target) { probed = nil }
                Picker("登录密钥", selection: $selectedKey) {
                    Text("自动").tag("")
                    Text("Zeta 的密钥").tag(ImportedKey.zeta)
                    ForEach(model.importedKeys) { item in
                        Text(item.name).tag(item.id)
                    }
                }
                .onChange(of: selectedKey) { probed = nil }
                .onChange(of: model.importedKeys) { _, keys in
                    if !selectedKey.isEmpty, selectedKey != ImportedKey.zeta,
                       !keys.contains(where: { $0.id == selectedKey }) {
                        selectedKey = ""
                    }
                }
                Button {
                    Task { await probe() }
                } label: {
                    HStack {
                        Text("检查连接")
                        if probing {
                            Spacer()
                            ProgressView()
                        }
                    }
                }
                .disabled(probing || target.trimmingCharacters(in: .whitespaces).isEmpty)
            } footer: {
                Text("""
                    请先将设置中 Zeta 的公钥添加到目标设备的 ~/.ssh/authorized_keys。\
                    设备须为 arm64 或 x86-64 架构的 Linux，并已安装 bash 及 Claude Code、Antigravity CLI 或 Codex CLI。
                    """)
            }
            if let problem {
                Section {
                    Label(problem, systemImage: "exclamationmark.triangle").foregroundStyle(.red)
                }
            }
            if let probed {
                probedSection(probed)
            }
            Section {
                NavigationLink {
                    SshKeysView()
                } label: {
                    Label("管理 SSH 密钥", systemImage: "key")
                }
            }
        }
        .navigationTitle("添加设备")
    }

    @ViewBuilder
    private func probedSection(_ found: Probed) -> some View {
        Section("已找到设备") {
            LabeledContent("主机名", value: found.hostname)
            LabeledContent("环境", value: found.summary)
            if let matched = found.matchedKey, !matched.isEmpty {
                LabeledContent("登录密钥", value: model.keyLabel(matched))
            }
            LabeledContent("主机指纹") {
                Text(found.fingerprint).font(.caption.monospaced())
            }
        }
        Section {
            Button("添加这台设备") { add(found) }
                .buttonStyle(.glassProminent)
                .frame(maxWidth: .infinity)
        }
    }

    private func probe() async {
        probing = true
        problem = nil
        probed = nil
        do {
            probed = try await model.probe(target, key: selectedKey)
        } catch {
            problem = error.localizedDescription
        }
        probing = false
    }

    private func add(_ found: Probed) {
        do {
            try model.add(found)
            dismiss()
        } catch {
            problem = error.localizedDescription
        }
    }
}

/// 导入私钥：可起名，从文件选取或粘贴，有密码时填上。核心认得出才去掉密码存进钥匙串。
struct ImportKeyView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var autoName = ""
    @State private var text = ""
    @State private var passphrase = ""
    @State private var picking = false
    @State private var problem: String?
    @State private var saving = false

    private enum ReadOutcome: Sendable {
        case loaded(name: String, text: String)
        case tooLarge
        case invalid
    }

    var body: some View {
        Form {
            Section("名称") {
                TextField("可选（留空按指纹命名）", text: $name)
                    .autocorrectionDisabled()
            }
            Section {
                TextEditor(text: $text)
                    .font(.caption.monospaced())
                    .frame(minHeight: 160)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                Button("从文件选取", systemImage: "folder") { picking = true }
            } header: {
                Text("私钥")
            } footer: {
                Text("粘贴或选取 OpenSSH、PEM 格式的私钥文件（例如 ~/.ssh/id_ed25519），请勿选择 .pub 公钥。")
            }
            Section {
                SecureField("无密码请留空", text: $passphrase)
            } header: {
                Text("密码")
            } footer: {
                Text("导入后会移除密码并将私钥存入本机钥匙串，之后不再提示输入。")
            }
            if let problem {
                Section {
                    Label(problem, systemImage: "exclamationmark.triangle").foregroundStyle(.red)
                }
            }
            Section {
                Button("导入") { Task { await save() } }
                    .buttonStyle(.glassProminent)
                    .frame(maxWidth: .infinity)
                    .disabled(saving || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .navigationTitle("导入私钥")
        .fileImporter(isPresented: $picking, allowedContentTypes: [.item]) { result in Task { await load(result) } }
    }

    /// 读文件放在后台线程（上限 256 KiB，防止误选大文件），选中文件后自动以文件名作为默认名称。
    private func load(_ result: Result<URL, any Error>) async {
        do {
            let url = try result.get()
            let outcome = try await Task.detached { () throws -> ReadOutcome in
                let scoped = url.startAccessingSecurityScopedResource()
                defer { if scoped { url.stopAccessingSecurityScopedResource() } }
                if let size = try url.resourceValues(forKeys: [.fileSizeKey]).fileSize,
                   size > ImportedKey.maxKeyBytes {
                    return .tooLarge
                }
                let data = try Data(contentsOf: url)
                if data.count > ImportedKey.maxKeyBytes { return .tooLarge }
                guard let content = String(bytes: data, encoding: .utf8) else { return .invalid }
                let pickedName = url.lastPathComponent.trimmingCharacters(in: .whitespacesAndNewlines)
                return .loaded(name: pickedName, text: content)
            }.value
            applyRead(outcome)
        } catch {
            problem = error.localizedDescription
        }
    }

    private func applyRead(_ outcome: ReadOutcome) {
        switch outcome {
        case .loaded(let pickedName, let content):
            text = content
            if !pickedName.isEmpty, name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || name == autoName {
                name = pickedName
                autoName = pickedName
            }
            problem = nil
        case .tooLarge:
            problem = String(localized: "密钥文件过大")
        case .invalid:
            problem = String(localized: "该文件不是有效的私钥格式")
        }
    }

    private func save() async {
        saving = true
        defer { saving = false }
        do {
            try await model.importKey(name: name, text: text, passphrase: passphrase)
            dismiss()
        } catch {
            problem = error.localizedDescription
        }
    }
}
