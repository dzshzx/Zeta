import PhotosUI
import SwiftUI
import UIKit

/// 等确认的重新生成、删除一轮、还原代码（同桌面版 msgactions.go 的 confirm）：对哪条用户消息，之后还有几轮。
struct RoundConfirm: Identifiable {
    enum Kind {
        case regenerate, drop, restore
    }

    let kind: Kind
    let user: Item
    let later: Int

    var id: String { user.id }
}

/// 确认框：先问核心还原代码会动到哪些文件（codechanges）；这条消息之后改过文件时，重新生成、删除可以同时还原代码，
/// 还原代码可以同时删除这一轮。
struct RoundConfirmSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let confirm: RoundConfirm
    let cwd: String

    @State private var asked = false
    @State private var changes: CodeChanges?
    @State private var failed: String?
    @State private var withCode = true
    @State private var alsoDrop = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Text(summary).foregroundStyle(.secondary)
                    if let changes, !changes.files.isEmpty {
                        Text("改动了 \(changes.files.count) 个文件，+\(changes.insertions) -\(changes.deletions)")
                            .font(.footnote)
                    }
                }
                if let changes, confirm.kind == .restore {
                    Section("将还原的文件") {
                        ForEach(changes.files.prefix(20), id: \.self) { file in
                            Text(relative(file)).font(.footnote.monospaced()).lineLimit(1)
                        }
                        if changes.files.count > 20 {
                            Text("还有 \(changes.files.count - 20) 个").font(.footnote).foregroundStyle(.secondary)
                        }
                    }
                }
                if changes != nil {
                    Section {
                        if confirm.kind == .restore {
                            Toggle(isOn: $alsoDrop) {
                                Text(confirm.later > 0 ? LocalizedStringKey("同时删除这一轮和之后的对话") : "同时删除这一轮")
                            }
                        } else {
                            Toggle("同时还原代码", isOn: $withCode)
                        }
                    }
                }
            }
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消", role: .cancel) { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(button, role: confirm.kind == .regenerate ? nil : .destructive) {
                        run()
                        dismiss()
                    }
                    .disabled(confirm.kind == .restore && changes == nil)
                }
            }
            .task { await ask() }
        }
        .presentationDetents([.medium, .large])
    }

    private func ask() async {
        do {
            changes = try await model.request("codechanges", ["target": confirm.user.id], as: CodeChanges?.self)
        } catch {
            failed = error.localizedDescription
        }
        asked = true
    }

    private func run() {
        let target = confirm.user.id
        let code = changes != nil && withCode
        switch confirm.kind {
        case .regenerate: model.perform("regenerate", ["target": target, "code": code])
        case .drop: model.perform("drop", ["target": target, "code": code])
        case .restore: model.perform("restorecode", ["target": target, "drop": alsoDrop])
        }
    }

    private var title: String {
        switch confirm.kind {
        case .regenerate: String(localized: "重新生成这一轮？")
        case .drop: String(localized: "删除这一轮？")
        case .restore: String(localized: "还原代码？")
        }
    }

    private var button: String {
        switch confirm.kind {
        case .regenerate: String(localized: "重新生成")
        case .drop: String(localized: "删除")
        case .restore: String(localized: "还原")
        }
    }

    private var summary: String {
        let later = confirm.later
        switch confirm.kind {
        case .regenerate:
            return later > 0
                ? String(localized: "将移除此消息之后的回复及后续 \(later) 轮对话，并按原样重新发送。")
                : String(localized: "将移除此消息之后的回复，并按原样重新发送。")
        case .drop:
            return later > 0
                ? String(localized: "将删除本轮及后续 \(later) 轮对话。")
                : String(localized: "将删除本轮对话。")
        case .restore:
            if let failed { return String(localized: "无法查询待还原文件：\(failed)") }
            if !asked { return String(localized: "正在检查此消息之后变更的文件…") }
            if changes == nil { return String(localized: "此消息之后没有可还原的文件变更。") }
            return String(localized: "将文件还原至发送此消息前的状态。")
        }
    }

    private func relative(_ file: String) -> String {
        let base = cwd.hasSuffix("/") ? cwd : cwd + "/"
        return !cwd.isEmpty && file.hasPrefix(base) ? String(file.dropFirst(base.count)) : file
    }
}

/// 改写一条消息：发出后剪掉它和之后的内容，换成改过的（conv.rewrite）。原消息里的图和非图片附件列在上面，
/// 能去掉不要的，也能新选图片附上；发送时取回留下的旧图并与新选图片一起带上，取不回来的不带并说一声。
struct RewriteSheet: View {
    private struct AddedPhoto: Identifiable {
        let id = UUID()
        let image: UIImage
        let base64: String
    }

    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    let item: Item
    @State private var text = ""
    @State private var images: [ChatImage] = []
    @State private var addedPhotos: [AddedPhoto] = []
    @State private var files: [String] = []
    @State private var pickingPhotos = false
    @State private var pickerItems: [PhotosPickerItem] = []
    @State private var sending = false

    private var hasContent: Bool {
        !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            || !images.isEmpty
            || !addedPhotos.isEmpty
            || !files.isEmpty
    }

    var body: some View {
        NavigationStack {
            VStack(spacing: 8) {
                attachmentsStrip
                TextEditor(text: $text)
                    .padding(.horizontal)
            }
            .navigationTitle("改写消息")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消", role: .cancel) { dismiss() }
                }
                ToolbarItem(placement: .primaryAction) {
                    Button("添加图片", systemImage: "photo.badge.plus") { pickingPhotos = true }
                        .disabled(sending)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("发送") { Task { await send() } }
                        .disabled(sending || !hasContent)
                }
            }
            .photosPicker(
                isPresented: $pickingPhotos, selection: $pickerItems, maxSelectionCount: 20, matching: .images
            )
            .onChange(of: pickerItems) { _, picked in
                guard !picked.isEmpty else { return }
                pickerItems = []
                Task { await appendPhotos(picked) }
            }
            .onAppear {
                text = item.text
                images = item.images ?? []
                let imageOriginals = Set(images.compactMap(\.original))
                files = (item.files ?? []).filter { !imageOriginals.contains($0) }
            }
        }
        .presentationDetents([.medium, .large])
    }

    @ViewBuilder
    private var attachmentsStrip: some View {
        if !images.isEmpty || !addedPhotos.isEmpty {
            ScrollView(.horizontal) {
                HStack(spacing: 8) {
                    ForEach(images, id: \.cacheKey) { image in
                        ChatImageView(image: image, maxHeight: 72)
                            .overlay(alignment: .topTrailing) {
                                removeBadge { images.removeAll { $0.cacheKey == image.cacheKey } }
                            }
                    }
                    ForEach(addedPhotos) { photo in
                        Image(uiImage: photo.image)
                            .resizable()
                            .scaledToFill()
                            .frame(width: 72, height: 72)
                            .clipShape(.zetaRect(ZetaCorner.control))
                            .overlay(alignment: .topTrailing) {
                                removeBadge { addedPhotos.removeAll { $0.id == photo.id } }
                            }
                    }
                }
                .padding(.horizontal)
            }
        }
        if !files.isEmpty {
            ScrollView(.horizontal) {
                HStack(spacing: 6) {
                    ForEach(files, id: \.self) { path in
                        HStack(spacing: 4) {
                            Image(systemName: "doc")
                                .font(.caption)
                                .foregroundStyle(.secondary)
                            Text(URL(fileURLWithPath: path).lastPathComponent)
                                .font(.caption)
                                .lineLimit(1)
                            Button("移除", systemImage: "xmark.circle.fill") {
                                files.removeAll { $0 == path }
                            }
                            .labelStyle(.iconOnly)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                        }
                        .padding(.horizontal, 8)
                        .padding(.vertical, 5)
                        .background(.quaternary, in: .zetaCapsule)
                    }
                }
                .padding(.horizontal)
            }
        }
    }

    private func removeBadge(_ action: @escaping () -> Void) -> some View {
        Button("移除", systemImage: "xmark.circle.fill", action: action)
            .labelStyle(.iconOnly)
            .symbolRenderingMode(.palette)
            .foregroundStyle(.white, .black.opacity(0.6))
            .padding(4)
    }

    private func appendPhotos(_ items: [PhotosPickerItem]) async {
        for picked in items {
            guard let raw = try? await picked.loadTransferable(type: Data.self),
                let uiImage = UIImage(data: raw),
                let jpeg = uiImage.jpegData(compressionQuality: 0.9)
            else { continue }
            addedPhotos.append(AddedPhoto(image: uiImage, base64: jpeg.base64EncodedString()))
        }
    }

    /// 取回留下的图（实时收到的带着数据的就地用，别的经 image 取），合并新选图片和留下的文件附件，再交给核心改写。
    private func send() async {
        sending = true
        // 几张同时取，顺序照旧
        let got = await withTaskGroup(of: (Int, String?).self) { group in
            for (index, image) in images.enumerated() {
                group.addTask { (index, try? await ImageStore.base64(image, model: model)) }
            }
            var out = [String?](repeating: nil, count: images.count)
            for await (index, data) in group { out[index] = data }
            return out
        }
        var pictures: [[String: String]] = zip(images, got).compactMap { image, data in
            data.map { ["data": $0, "original": image.original ?? ""] }
        }
        let lost = images.count - pictures.count
        for added in addedPhotos {
            pictures.append(["data": added.base64, "original": ""])
        }
        let keptImageFiles = Set(images.compactMap(\.original))
        let keptOtherFiles = Set(files)
        let finalFiles = (item.files ?? []).filter { keptImageFiles.contains($0) || keptOtherFiles.contains($0) }
        model.perform("rewrite", ["target": item.id, "text": text, "files": finalFiles, "images": pictures])
        if lost > 0 { model.alert = String(localized: "有 \(lost) 张图片无法加载，发送时已跳过。") }
        dismiss()
    }
}
