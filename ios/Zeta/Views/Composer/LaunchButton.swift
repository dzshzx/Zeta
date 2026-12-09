import SwiftUI

/// 新对话的「启动项」（`--agent`、`--add-dir`，描述里有 sandbox 的工具另有 `--sandbox`）：发第一条消息前才能改（`can_edit_launch`）。
struct LaunchButton: View {
    @Environment(AppModel.self) private var model
    let composer: ComposerState
    /// 对话所用工具的描述
    let info: HarnessInfo
    let backend: String
    let harness: String
    @State private var open = false

    /// 有设置时按钮上带 ●；没有沙箱的工具不看它。
    private var hasActiveOptions: Bool {
        (info.caps.sandbox && composer.sandbox == true)
            || !(composer.agent ?? "").isEmpty
            || !(composer.extraDirs ?? []).isEmpty
    }

    var body: some View {
        Button {
            open = true
        } label: {
            HStack(spacing: 4) {
                Image(systemName: "slider.horizontal.3")
                Text(hasActiveOptions ? "启动项 ●" : "启动项")
            }
            .font(.footnote.weight(.medium))
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .glassEffect(.regular.interactive(), in: .zetaCapsule)
        }
        .tint(.primary)
        .sheet(isPresented: $open) {
            LaunchSheet(
                title: String(localized: "\(info.names.title) 启动选项"),
                hasSandbox: info.caps.sandbox,
                hasAgents: !info.files.agents.isEmpty,
                backend: backend,
                harness: harness,
                agent: composer.agent ?? "",
                dirsRaw: (composer.extraDirs ?? []).joined(separator: "\n"),
                sandbox: composer.sandbox ?? false
            ) { agent, dirs, sandbox in
                Task {
                    _ = try? await model.request("composer.set_agent", ["value": agent], as: Ignored.self)
                    _ = try? await model.request("composer.set_extra_dirs", ["dirs": dirs], as: Ignored.self)
                    // 没有沙箱的工具发了核心答 errSandboxAgyOnly
                    if info.caps.sandbox {
                        _ = try? await model.request("composer.set_sandbox", ["sandbox": sandbox], as: Ignored.self)
                    }
                }
            }
        }
    }
}

private struct LaunchSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let title: String
    let hasSandbox: Bool
    let hasAgents: Bool
    let backend: String
    let harness: String
    @State var agent: String
    @State var dirsRaw: String
    @State var sandbox: Bool
    @State private var candidates: [String] = []
    let onSave: (String, [String], Bool) -> Void

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    if hasSandbox {
                        Toggle("终端沙箱 (--sandbox)", isOn: $sandbox)
                    }
                    TextField("子代理名称 (--agent，可选)", text: $agent)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                if !candidates.isEmpty {
                    Section("可用子代理") {
                        ForEach(candidates, id: \.self) { name in
                            let selected = agent.trimmingCharacters(in: .whitespaces) == name
                            Button {
                                agent = selected ? "" : name
                            } label: {
                                HStack {
                                    Text(name)
                                    Spacer()
                                    if selected {
                                        Image(systemName: "checkmark").foregroundStyle(.tint)
                                    }
                                }
                            }
                            .tint(.primary)
                        }
                    }
                }
                Section {
                    TextEditor(text: $dirsRaw)
                        .frame(minHeight: 80)
                        .font(.footnote.monospaced())
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                } header: {
                    Text("附加目录 (--add-dir)")
                } footer: {
                    Text("每行填写一个绝对目录路径。")
                }
            }
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .task { await loadAgents() }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        onSave(agent.trimmingCharacters(in: .whitespaces), dirsRaw.nonEmptyLines, sandbox)
                        dismiss()
                    }
                }
            }
        }
    }

    private func loadAgents() async {
        guard hasAgents else { return }
        let calls = ConfigCalls(model: model, backend: backend, harness: harness)
        guard let list = try? await calls.get("config.agents.list", as: ListOf<Subagent>.self).items else { return }
        var seen = Set<String>()
        candidates = list.map { $0.name.trimmingCharacters(in: .whitespaces) }.filter {
            !$0.isEmpty && seen.insert($0).inserted
        }
    }
}
