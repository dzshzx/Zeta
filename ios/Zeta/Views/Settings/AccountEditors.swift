import SwiftUI
import UIKit

/// 添加账号（同桌面版的登录）：核心在设备上起登录命令、给出授权网址；在 Safari 里打开它授权，把授权码或回调网址贴回来。
struct LoginSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.openURL) private var openURL
    let id: String
    let harness: String
    let login: LoginState?
    let working: String
    @State private var code = ""

    private var info: HarnessInfo { model.harness(harness, on: id) }
    /// 粘贴的是回调网址或授权码（不是带 # 的授权码）
    private var codeOrURL: Bool { info.login == HarnessInfo.loginCodeOrURL }

    /// 授权网址下面的说明：用哪家的账号登录照描述的 names.provider，之后粘贴什么照登录格式。
    private var openNote: String {
        let provider = info.names.provider
        let signIn = provider.isEmpty
            ? String(localized: "使用要添加的账号登录并授权") : String(localized: "使用 \(provider) 账号登录并授权")
        return codeOrURL
            ? String(localized: "打开页面后，\(signIn)；完成后复制页面显示的授权码，或复制跳转后的完整回调网址。")
            : String(localized: "打开页面后，\(signIn)，随后获取页面显示的授权码。")
    }

    var body: some View {
        NavigationStack {
            Form {
                if let login {
                    Section {
                        Text(login.url).font(.caption.monospaced()).textSelection(.enabled)
                        Button("在 Safari 中打开", systemImage: "safari") {
                            if let url = URL(string: login.url) { openURL(url) }
                        }
                        Button("复制网址", systemImage: "doc.on.doc") { UIPasteboard.general.string = login.url }
                    } header: {
                        Text("授权网址")
                    } footer: {
                        Text(openNote)
                    }
                    Section {
                        TextField(codeOrURL ? String(localized: "授权码或回调网址") : String(localized: "授权码"),
                                  text: $code, axis: .vertical)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .font(.body.monospaced())
                        Button("提交") {
                            model.perform("accounts.code", ["id": id, "harness": harness, "code": code])
                        }
                        .disabled(!working.isEmpty || code.trimmingCharacters(in: .whitespaces).isEmpty)
                    } header: {
                        Text(codeOrURL ? "授权码或回调网址" : "授权码")
                    } footer: {
                        if !login.notice.isEmpty {
                            Text(login.notice).foregroundStyle(.red)
                        } else if !working.isEmpty {
                            Text(working)
                        } else {
                            Text(codeOrURL
                                ? "粘贴授权码，或粘贴包含 code= 的完整回调网址（http://localhost…）。"
                                : "将授权页面显示的完整授权码粘贴到此处，中间包含一个 #。")
                        }
                    }
                }
            }
            .navigationTitle("添加账号")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消", role: .cancel) {
                        model.perform("accounts.cancel", ["id": id, "harness": harness])
                    }
                }
            }
        }
    }
}

/// 打开中转编辑页时的样子：添加时都空着，编辑时照那个中转。
struct RelayEditing: Identifiable {
    let id = UUID()
    let name: String
    let baseUrl: String
    let model: String

    var create: Bool { name.isEmpty }
}

/// 添加或编辑中转：名称（加好后不能改）、地址、密钥（遮着，能显示；Zeta 改不了的灰着说明）、默认模型（能向中转要模型列表）。
/// 草稿在核心里（relay.draft），保存、拉模型列表都由核心做。
struct RelayEditor: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let id: String
    let harness: String
    let start: RelayEditing
    let draft: RelayDraft?
    let working: String
    @State private var name = ""
    @State private var baseUrl = ""
    @State private var key = ""
    @State private var defaultModel = ""
    @State private var showKey = false

    private var relay: HarnessInfo.Relay { model.harness(harness, on: id).relay }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("名称", text: $name).disabled(!start.create)
                    TextField(
                        relay.urlOptional ? String(localized: "地址（可选，https://…）") : String(localized: "地址（https://…）"),
                        text: $baseUrl
                    )
                    .keyboardType(.URL)
                } footer: {
                    VStack(alignment: .leading, spacing: 4) {
                        if !start.create { Text("添加后无法修改名称。") }
                        if relay.urlOptional { Text("留空时直连官方接口；使用自定义接入点时再填写地址。") }
                    }
                }
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                keySection
                modelSection
                if draft?.current == true {
                    Text("当前正在使用该中转：修改仅对新启动的对话进程生效。如需删除，请先切换至其他账号或中转。")
                        .font(.footnote).foregroundStyle(.secondary)
                }
            }
            .navigationTitle(start.create ? "添加中转" : "编辑中转")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { toolbar }
        }
        .onAppear {
            name = start.name
            baseUrl = start.baseUrl
            defaultModel = start.model
        }
        .onChange(of: [name, baseUrl, key, defaultModel]) { push() }
        .onChange(of: draft?.saved == true) { _, saved in if saved { dismiss() } }
        .onDisappear { model.perform("relay.close") }
    }

    private var keySection: some View {
        Section {
            HStack {
                Group {
                    if showKey {
                        TextField(keyPlaceholder, text: $key)
                    } else {
                        SecureField(keyPlaceholder, text: $key)
                    }
                }
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                let toggle = showKey ? String(localized: "隐藏") : String(localized: "显示")
                Button(toggle, systemImage: showKey ? "eye.slash" : "eye") { showKey.toggle() }
                    .labelStyle(.iconOnly)
                    .buttonStyle(.borderless)
            }
            .disabled(!keyEditable)
        } header: {
            Text("密钥")
        } footer: {
            if !keyEditable {
                Text("该中转的密钥不由 Zeta 保存，请在设备上的配置中修改。")
            }
        }
    }

    private var modelSection: some View {
        Section {
            TextField("默认模型（可选）", text: $defaultModel)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            if let models = draft?.models, !models.isEmpty {
                Picker("从列表选择", selection: $defaultModel) {
                    Text("不设置").tag("")
                    ForEach(models) { item in
                        Text(item.displayName ?? item.id).tag(item.id)
                    }
                }
            }
            Button {
                model.perform("relay.fetch", ["id": id, "harness": harness])
            } label: {
                HStack {
                    Text("获取模型列表")
                    if draft?.loading == true {
                        Spacer()
                        ProgressView()
                    }
                }
            }
            .disabled(draft?.canFetch != true)
        } header: {
            Text("默认模型")
        } footer: {
            if let problem = draft?.modelsProblem, !problem.isEmpty {
                Text(problem).foregroundStyle(.red)
            } else if !working.isEmpty {
                Text(working)
            }
        }
    }

    @ToolbarContentBuilder
    private var toolbar: some ToolbarContent {
        ToolbarItem(placement: .cancellationAction) {
            Button("取消", role: .cancel) { dismiss() }
        }
        ToolbarItem(placement: .confirmationAction) {
            Button("保存") { model.perform("relay.save", ["id": id, "harness": harness]) }
                .disabled(draft?.ready != true || !working.isEmpty)
        }
    }

    /// 能不能填密钥：添加时都能，编辑时照核心说的（用户自己放的、密钥不是从文件读的中转不能）。
    private var keyEditable: Bool { start.create || draft?.keyEditable == true }

    private var keyPlaceholder: String {
        if !start.create, draft?.hasKey == true { return String(localized: "已保存，留空则保持不变") }
        return relay.keyHint.isEmpty ? String(localized: "API 密钥") : String(localized: "API 密钥（\(relay.keyHint)）")
    }

    private func push() {
        model.perform(
            "relay.draft",
            ["id": id, "harness": harness, "name": name, "base_url": baseUrl, "key": key, "model": defaultModel])
    }
}
