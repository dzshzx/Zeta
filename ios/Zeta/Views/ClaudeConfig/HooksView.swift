import SwiftUI

struct HooksView: View {
    let calls: ConfigCalls
    let cwd: String
    @State private var view: AgyHooksView?
    @State private var working = false
    @State private var failure: ConfigFailure?
    @State private var editing: HookForm?

    private var globalToggle: Bool {
        calls.info.caps.hookToggle == HarnessInfo.hookToggleGlobal
    }

    private var hookEvents: [String] {
        calls.info.hookEvents.isEmpty ? HookEditorSheet.defaultEvents : calls.info.hookEvents
    }

    private var defaultHookEvent: String {
        hookEvents.contains("PreToolUse") ? "PreToolUse" : (hookEvents.first ?? "PreToolUse")
    }

    var body: some View {
        List {
            if globalToggle, let view {
                Section {
                    Toggle("启用钩子", isOn: Binding(
                        get: { !view.disabled },
                        set: { toggleGlobal(enabled: $0) }
                    ))
                    .disabled(working)
                } footer: {
                    Text("关闭后将禁用全部钩子。")
                }
            }
            Section {
                if let list = view?.hooks {
                    if list.isEmpty {
                        Text("暂未配置钩子").foregroundStyle(.secondary)
                    }
                    ForEach(list) { hook in
                        hookRow(hook)
                    }
                } else {
                    LoadingRow()
                }
            } footer: {
                let files = calls.info.files
                if !files.hooks.isEmpty, !files.projectHooks.isEmpty {
                    Text("聚合展示用户级（\(files.hooks)）、项目级（\(files.projectHooks)）与只读插件钩子。")
                }
            }
        }
        .navigationTitle("钩子")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("添加", systemImage: "plus") { editing = HookForm(defaultEvent: defaultHookEvent) }
                    .disabled(working)
            }
        }
        .sheet(item: $editing) { form in
            HookEditorSheet(form: form, events: hookEvents, globalToggle: globalToggle) { save($0) }
        }
        .task { await load() }
        .refreshable { await load() }
        .configFailure($failure)
    }

    @ViewBuilder
    private func hookRow(_ hook: AgyHookEntry) -> some View {
        HStack {
            VStack(alignment: .leading, spacing: 2) {
                Text(hook.name)
                Text(summary(hook)).font(.caption).foregroundStyle(.secondary).lineLimit(hook.isReadOnly ? nil : 2)
            }
            Spacer()
            if hook.isReadOnly {
                Text("只读").font(.caption).foregroundStyle(.secondary)
            } else if !globalToggle {
                Toggle("", isOn: Binding(
                    get: { hook.enabled },
                    set: { toggle(hook, enabled: $0) }
                ))
                .labelsHidden()
                .disabled(working)
            }
        }
        .contentShape(Rectangle())
        .onTapGesture {
            if !hook.isReadOnly { editing = HookForm(hook) }
        }
        .swipeActions {
            if !hook.isReadOnly {
                Button("删除", role: .destructive) { remove(hook) }.disabled(working)
            }
        }
    }

    static func scopeLabel(_ scope: String) -> String {
        switch scope {
        case "user": String(localized: "用户级")
        case "project": String(localized: "项目级")
        case "plugin": String(localized: "插件")
        default: scope
        }
    }

    private func summary(_ hook: AgyHookEntry) -> String {
        let scopeText = Self.scopeLabel(hook.scope)
        var parts = [hook.plugin.map { "\(scopeText) (\($0))" } ?? scopeText]
        if let events = hook.events, !events.isEmpty { parts.append(events.joined(separator: ", ")) }
        if !hook.command.isEmpty { parts.append(hook.command) }
        return parts.joined(separator: " · ")
    }

    private func load() async {
        do {
            view = try await calls.get("config.hooks.read", ["cwd": cwd], as: AgyHooksView.self)
        } catch {
            failure = ConfigFailure(String(localized: "读取钩子失败"), error)
        }
    }

    private func toggle(_ hook: AgyHookEntry, enabled: Bool) {
        mutate("config.hooks.setEnabled", [
            "cwd": cwd, "scope": hook.scope, "name": hook.name, "enabled": enabled
        ])
    }

    private func toggleGlobal(enabled: Bool) {
        mutate("config.hooks.setEnabled", [
            "cwd": cwd, "scope": "user", "name": "*", "enabled": enabled
        ])
    }

    private func save(_ form: HookForm) {
        var draft: [String: any Sendable] = [
            "originalName": form.originalName,
            "name": form.name,
            "scope": form.scope,
            "enabled": form.enabled,
            "event": form.event,
            "matcher": form.matcher,
            "command": form.command
        ]
        if let secs = Int(form.timeout), secs > 0 { draft["timeout"] = secs }
        mutate("config.hooks.save", ["cwd": cwd, "draft": draft])
    }

    private func remove(_ hook: AgyHookEntry) {
        mutate("config.hooks.delete", ["cwd": cwd, "scope": hook.scope, "name": hook.name])
    }

    private func mutate(_ method: String, _ params: [String: any Sendable]) {
        guard !working else { return }
        working = true
        Task {
            defer { working = false }
            do {
                view = try await calls.get(method, params, as: AgyHooksView.self)
            } catch {
                failure = ConfigFailure(String(localized: "保存钩子失败"), error)
            }
        }
    }
}

private struct HookForm: Identifiable {
    let id = UUID()
    var originalName = ""
    var name = ""
    var scope = "user"
    var enabled = true
    var event = "PreToolUse"
    var matcher = ""
    var command = ""
    var timeout = ""

    init(defaultEvent: String = "PreToolUse") {
        event = defaultEvent
    }

    init(_ entry: AgyHookEntry) {
        originalName = entry.name
        name = entry.name
        scope = entry.scope
        enabled = entry.enabled
        event = entry.event.isEmpty ? "PreToolUse" : entry.event
        matcher = entry.matcher ?? ""
        command = entry.command
        timeout = entry.timeout.map { $0 > 0 ? String($0) : "" } ?? ""
    }
}

private struct HookEditorSheet: View {
    @Environment(\.dismiss) private var dismiss
    @State var form: HookForm
    let events: [String]
    let globalToggle: Bool
    let onSave: (HookForm) -> Void

    static let defaultEvents = ["SessionStart", "PreInvocation", "PreToolUse", "PostToolUse", "PostInvocation", "Stop"]

    private var canSave: Bool {
        let hasCommand = !form.command.trimmingCharacters(in: .whitespaces).isEmpty
        if globalToggle { return hasCommand }
        return hasCommand && !form.name.trimmingCharacters(in: .whitespaces).isEmpty
    }

    var body: some View {
        NavigationStack {
            Form {
                if !globalToggle {
                    TextField("钩子名称", text: $form.name)
                }
                Picker("范围", selection: $form.scope) {
                    Text("用户级").tag("user")
                    Text("项目级").tag("project")
                    if form.scope != "user", form.scope != "project", !form.scope.isEmpty {
                        Text(HooksView.scopeLabel(form.scope)).tag(form.scope)
                    }
                }
                .disabled(!form.originalName.isEmpty)
                Picker("事件", selection: $form.event) {
                    ForEach(events, id: \.self) { Text($0).tag($0) }
                    if !form.event.isEmpty, !events.contains(form.event) {
                        Text(form.event).tag(form.event)
                    }
                }
                if globalToggle || form.event == "PreToolUse" || form.event == "PostToolUse" {
                    TextField("Matcher（可选）", text: $form.matcher)
                }
                TextField("执行命令", text: $form.command)
                TextField("超时秒数（可选）", text: $form.timeout)
                    .keyboardType(.numberPad)
            }
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .navigationTitle(form.originalName.isEmpty ? "添加钩子" : "编辑钩子")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        onSave(form)
                        dismiss()
                    }
                    .disabled(!canSave)
                }
            }
        }
    }
}
