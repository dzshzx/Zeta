import SwiftUI

/// 编辑额外工作目录（permissions.additionalDirectories）：每行一条路径，全部清空则移除该配置。
struct AdditionalDirsSheet: View {
    let store: PermissionsStore
    @Environment(\.dismiss) private var dismiss
    @State private var text = ""
    @State private var saving = false
    @State private var problem = ""

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextEditor(text: $text)
                        .frame(minHeight: 140)
                        .font(.footnote.monospaced())
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                } header: {
                    Text("额外工作目录")
                } footer: {
                    Text("每行填写一个目录路径；全部留空保存可清空配置。")
                }
                if !problem.isEmpty {
                    Section { Text(problem).foregroundStyle(.red) }
                }
            }
            .disabled(saving)
            .navigationTitle("额外工作目录")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if saving { ProgressView() } else { Button("保存") { save() } }
                }
            }
            .onAppear {
                text = (store.data?.additionalDirectories ?? []).joined(separator: "\n")
            }
        }
    }

    private func save() {
        saving = true
        problem = ""
        store.setAdditionalDirectories(text.nonEmptyLines) { failed in
            saving = false
            if failed.isEmpty { dismiss() } else { problem = failed }
        }
    }
}

/// 编辑自动放行模式规则（settings.json 顶层的 autoMode）：四组规则每行一条，全空则清空配置。
struct AutoModeEditSheet: View {
    let store: PermissionsStore
    @Environment(\.dismiss) private var dismiss
    @State private var allowText = ""
    @State private var environmentText = ""
    @State private var hardDenyText = ""
    @State private var softDenyText = ""
    @State private var saving = false
    @State private var problem = ""

    var body: some View {
        NavigationStack {
            Form {
                ruleEditorSection(
                    title: "允许规则（allow）",
                    footer: "每行一条规则，命中时允许自动放行。",
                    text: $allowText)
                ruleEditorSection(
                    title: "环境说明（environment）",
                    footer: "每行一条环境上下文，供自动判断模式参考。",
                    text: $environmentText)
                ruleEditorSection(
                    title: "硬性拒绝（hard_deny）",
                    footer: "每行一条规则，命中时始终阻止自动放行。",
                    text: $hardDenyText)
                ruleEditorSection(
                    title: "软性拒绝（soft_deny）",
                    footer: "每行一条规则，四组全部留空保存将清空 autoMode 配置。",
                    text: $softDenyText)
                if !problem.isEmpty {
                    Section { Text(problem).foregroundStyle(.red) }
                }
            }
            .disabled(saving)
            .navigationTitle("自动放行模式规则")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if saving { ProgressView() } else { Button("保存") { save() } }
                }
            }
            .onAppear {
                let cfg = store.data?.autoMode
                allowText = (cfg?.allow ?? []).joined(separator: "\n")
                environmentText = (cfg?.environment ?? []).joined(separator: "\n")
                hardDenyText = (cfg?.hardDeny ?? []).joined(separator: "\n")
                softDenyText = (cfg?.softDeny ?? []).joined(separator: "\n")
            }
        }
    }

    private func ruleEditorSection(
        title: LocalizedStringKey,
        footer: LocalizedStringKey,
        text: Binding<String>
    ) -> some View {
        Section {
            TextEditor(text: text)
                .frame(minHeight: 80)
                .font(.footnote.monospaced())
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
        } header: {
            Text(title)
        } footer: {
            Text(footer)
        }
    }

    private func save() {
        let cfg = AutoModeConfig(
            allow: allowText.nonEmptyLines,
            environment: environmentText.nonEmptyLines,
            hardDeny: hardDenyText.nonEmptyLines,
            softDeny: softDenyText.nonEmptyLines)
        saving = true
        problem = ""
        store.setAutoMode(cfg.isEmpty ? nil : cfg) { failed in
            saving = false
            if failed.isEmpty { dismiss() } else { problem = failed }
        }
    }
}
