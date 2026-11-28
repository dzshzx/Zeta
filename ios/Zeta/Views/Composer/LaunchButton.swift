import SwiftUI

/// 新对话的「启动项」（`--agent`、`--add-dir`，Antigravity 另有 `--sandbox`）：发第一条消息前才能改（`can_edit_launch`）。
struct LaunchButton: View {
    @Environment(AppModel.self) private var model
    let composer: ComposerState
    let harness: String
    @State private var open = false

    private var isAgy: Bool { harness == Harness.agy }

    /// 有设置时按钮上带 ●；沙箱只有 Antigravity 有，Claude 对话不看它。
    private var hasActiveOptions: Bool {
        (isAgy && composer.sandbox == true)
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
            .glassEffect(.regular.interactive(), in: .capsule)
        }
        .tint(.primary)
        .sheet(isPresented: $open) {
            LaunchSheet(
                isAgy: isAgy,
                agent: composer.agent ?? "",
                dirsRaw: (composer.extraDirs ?? []).joined(separator: "\n"),
                sandbox: composer.sandbox ?? false
            ) { agent, dirs, sandbox in
                let agy = isAgy
                Task {
                    _ = try? await model.request("composer.set_agent", ["value": agent], as: Ignored.self)
                    _ = try? await model.request("composer.set_extra_dirs", ["dirs": dirs], as: Ignored.self)
                    // 沙箱只给 Antigravity：Claude 对话发了核心答 errSandboxAgyOnly
                    if agy {
                        _ = try? await model.request("composer.set_sandbox", ["sandbox": sandbox], as: Ignored.self)
                    }
                }
            }
        }
    }
}

private struct LaunchSheet: View {
    @Environment(\.dismiss) private var dismiss
    let isAgy: Bool
    @State var agent: String
    @State var dirsRaw: String
    @State var sandbox: Bool
    let onSave: (String, [String], Bool) -> Void

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    if isAgy {
                        Toggle("终端沙箱 (--sandbox)", isOn: $sandbox)
                    }
                    TextField("子代理名称 (--agent，可选)", text: $agent)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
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
            .navigationTitle(isAgy ? String(localized: "Antigravity 启动选项") : String(localized: "Claude Code 启动选项"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        let dirs = dirsRaw
                            .split(separator: "\n")
                            .map { $0.trimmingCharacters(in: .whitespaces) }
                            .filter { !$0.isEmpty }
                        onSave(agent.trimmingCharacters(in: .whitespaces), dirs, sandbox)
                        dismiss()
                    }
                }
            }
        }
    }
}
