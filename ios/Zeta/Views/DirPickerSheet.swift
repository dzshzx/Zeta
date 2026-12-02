import SwiftUI
import UIKit

/// 远程主机目录选择器（Sheet，新对话工作目录与设备默认工作目录共用）。
struct DirPickerSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss

    @State private var store: DirPickerStore
    let onSelect: (String) -> Void

    init(
        mode: DirPickerMode,
        deviceID: String,
        deviceName: String,
        initialPath: String,
        onSelect: @escaping (String) -> Void
    ) {
        _store = State(initialValue: DirPickerStore(
            mode: mode, deviceID: deviceID, deviceName: deviceName, initialPath: initialPath))
        self.onSelect = onSelect
    }

    var body: some View {
        @Bindable var bindable = store
        NavigationStack {
            VStack(spacing: 0) {
                headerBar(text: $bindable.inputText)
                contentArea(showHidden: $bindable.showHidden)
            }
            .background(Color(uiColor: .systemGroupedBackground))
            .navigationTitle(store.mode.title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消", role: .cancel) {
                        store.cancel()
                        dismiss()
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if store.checking {
                        ProgressView()
                    } else {
                        Button("使用") {
                            Task {
                                if let chosen = await store.confirm(model: model) {
                                    onSelect(chosen)
                                    dismiss()
                                }
                            }
                        }
                        .disabled(!store.canConfirm)
                    }
                }
            }
            .alert("无法校验", isPresented: uncheckedShown) {
                Button("取消", role: .cancel) {}
                Button("仍然保存") {
                    if let saved = store.saveAnyway(model: model) {
                        onSelect(saved)
                        dismiss()
                    }
                }
            } message: {
                Text(store.uncheckedMessage)
            }
        }
        .task { await store.start(model: model) }
        .onDisappear { store.cancel() }
    }

    private func headerBar(text: Binding<String>) -> some View {
        VStack(spacing: 10) {
            DirPathBar(
                text: text,
                showGo: store.dirty,
                canGo: store.canSubmitInput
            ) {
                Task { await store.submitInput(model: model) }
            }
            if !store.shortcuts.isEmpty {
                DirShortcutBar(shortcuts: store.shortcuts) { path in
                    Task { await store.load(path, model: model) }
                }
            }
        }
        .disabled(store.checking)
        .padding(.top, 8)
        .padding(.bottom, 6)
    }

    @ViewBuilder
    private func contentArea(showHidden: Binding<Bool>) -> some View {
        if store.isUnreachable {
            DirUnreachableView(reason: store.unreachable) {
                Task { await store.reload(model: model) }
            }
            .disabled(store.checking)
        } else {
            folderList(showHidden: showHidden)
                .disabled(store.checking)
        }
    }

    private func folderList(showHidden: Binding<Bool>) -> some View {
        List {
            Section {
                if store.canGoUp {
                    DirParentRow(parentPath: store.parentPath) {
                        Task { await store.load(store.parentPath, model: model) }
                    }
                }
                folderSectionBody
            } header: {
                Text("「\(store.deviceName)」上的文件夹")
            }
            .opacity(store.dimList ? 0.45 : 1)

            if !store.hasProblem {
                Section {
                    Toggle("显示隐藏文件夹", isOn: showHidden)
                }
            }
        }
        .listStyle(.insetGrouped)
        .contentMargins(.top, 4, for: .scrollContent)
    }

    @ViewBuilder
    private var folderSectionBody: some View {
        let visible = store.visibleEntries
        if store.loading && visible.isEmpty && store.problem.isEmpty {
            LoadingRow()
        } else if store.hasProblem {
            Text(store.problem)
                .font(.subheadline)
                .foregroundStyle(.red)
        } else if visible.isEmpty && !store.loading {
            Text("此目录下没有子文件夹")
                .foregroundStyle(.secondary)
        } else {
            ForEach(visible) { entry in
                DirFolderRow(entry: entry) {
                    Task {
                        let next = DirPath.child(of: store.currentPath, name: entry.name)
                        await store.load(next, model: model)
                    }
                }
            }
            if store.truncated {
                Text("仅显示前 2000 个文件夹，可直接输入路径")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
    }

    private var uncheckedShown: Binding<Bool> {
        Binding(
            get: { store.unchecked != nil },
            set: { shown in if !shown { store.unchecked = nil } })
    }
}

private struct DirPathBar: View {
    @Binding var text: String
    let showGo: Bool
    let canGo: Bool
    let onSubmit: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            TextField("", text: $text, prompt: Text(verbatim: "/home/…"))
                .font(.subheadline.monospaced())
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.go)
                .onSubmit(onSubmit)
            if !text.isEmpty {
                Button {
                    text = ""
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .foregroundStyle(.tertiary)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("清除路径")
            }
            if showGo {
                Button("前往", action: onSubmit)
                    .font(.subheadline.weight(.medium))
                    .disabled(!canGo)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .background(Color(uiColor: .secondarySystemGroupedBackground), in: .capsule)
        .padding(.horizontal, 16)
    }
}

private struct DirShortcutBar: View {
    let shortcuts: [DirShortcut]
    let pick: (String) -> Void

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(shortcuts) { item in
                    Button {
                        pick(item.path)
                    } label: {
                        HStack(spacing: 4) {
                            if item.isRecent {
                                Image(systemName: "clock")
                                    .font(.caption2)
                                    .foregroundStyle(.secondary)
                            }
                            Text(item.title)
                                .lineLimit(1)
                        }
                        .font(.footnote)
                        .foregroundStyle(.primary)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .background(Color(uiColor: .secondarySystemGroupedBackground), in: .capsule)
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 16)
        }
    }
}

private struct DirParentRow: View {
    let parentPath: String
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: 10) {
                Image(systemName: "arrow.up")
                    .foregroundStyle(.blue)
                Text("上级目录")
                    .foregroundStyle(.primary)
                Spacer(minLength: 8)
                Text(parentPath)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.head)
            }
        }
    }
}

private struct DirFolderRow: View {
    let entry: DirEntry
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: 10) {
                Image(systemName: "folder.fill")
                    .foregroundStyle(.blue)
                Text(entry.name)
                    .foregroundStyle(.primary)
                    .lineLimit(1)
                Spacer(minLength: 8)
                if !entry.linkTarget.isEmpty {
                    Text(verbatim: "→ \(entry.linkTarget)")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                Image(systemName: "chevron.right")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.tertiary)
            }
        }
    }
}

private struct DirUnreachableView: View {
    let reason: String
    let retry: () -> Void

    var body: some View {
        VStack(spacing: 10) {
            Spacer()
            Text("无法浏览")
                .font(.headline)
            Text(reason)
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .padding(.horizontal, 24)
            Text("无法浏览时仍可直接输入路径")
                .font(.footnote)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .padding(.horizontal, 24)
            Button("重试", action: retry)
                .padding(.top, 6)
            Spacer()
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}
