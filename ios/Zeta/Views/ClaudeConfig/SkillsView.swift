import SwiftUI
import UniformTypeIdentifiers

/// Skills（同桌面版 skills.go）：工具的 Skill 目录（描述的 files.skills）下每个含 SKILL.md 的文件夹是一个。能单独启停的
/// （caps.skillToggle）开关写工具自己的配置，文件不动；从 ZIP 导入，已经有同名的先问替换不替换。账号同步的、别的目录里的只列出来。
struct SkillsView: View {
    let calls: ConfigCalls
    @State private var data: SkillsPage?
    @State private var picking = false
    @State private var importing = false
    @State private var pending: PendingZip?
    @State private var deleting: Skill?
    @State private var failure: ConfigFailure?

    private struct PendingZip {
        let name: String
        let file: String
        let zip: String
    }

    /// 能导入的 ZIP 的上限（helper/coreapi.MaxSkillZip）。
    private static let maxZip = 45 << 20

    var body: some View {
        Form {
            Section {
                Button {
                    picking = true
                } label: {
                    HStack {
                        TitledRow(
                            title: String(localized: "从 ZIP 导入"),
                            summary: importing
                                ? String(localized: "正在检查并安装…") : String(localized: "选择包含 SKILL.md 的 Skill 压缩包"))
                        Spacer()
                        if importing { ProgressView() }
                    }
                }
                .disabled(importing)
            }
            userSection
            if let synced = data?.synced, !synced.isEmpty {
                Section {
                    ForEach(synced, id: \.name) { skill in
                        LabeledContent {
                            if !skill.enabled { Text("已停用") }
                        } label: {
                            TitledRow(title: skill.name, summary: ConfigLabels.clip(Self.orNone(skill.description), 90))
                        }
                    }
                } header: {
                    // 有账号网站的工具，这一段是账号同步来的；没有的是别的目录里只读的
                    Text(calls.info.names.site.isEmpty
                        ? "其他目录 · \(String(synced.count))"
                        : "账号同步 · \(String(synced.count))")
                } footer: {
                    syncedFooter
                }
            }
        }
        .navigationTitle("Skills")
        .task { await load() }
        .refreshable { await load() }
        .fileImporter(isPresented: $picking, allowedContentTypes: [.zip]) { picked($0) }
        .confirmationDialog(
            "替换 Skill？", isPresented: Binding { pending != nil } set: { if !$0 { pending = nil } },
            titleVisibility: .visible, presenting: pending
        ) { zip in
            Button("替换", role: .destructive) { install(file: zip.file, zip: zip.zip, replace: true) }
        } message: { zip in
            Text("已存在名为“\(zip.name)”的 Skill，替换将覆盖其全部现有文件。")
        }
        .confirmationDialog(
            "删除 Skill", isPresented: Binding { deleting != nil } set: { if !$0 { deleting = nil } },
            titleVisibility: .visible, presenting: deleting
        ) { skill in
            Button("删除", role: .destructive) { delete(skill) }
        } message: { skill in
            Text("将删除“\(skill.name)”的整个文件夹，后续需重新导入方可恢复。")
        }
        .configFailure($failure)
    }

    private var userSection: some View {
        Section {
            if let data {
                if data.user.isEmpty {
                    TitledRow(
                        title: String(localized: "暂无 Skill"),
                        summary: String(localized: "从 ZIP 导入，或让 \(calls.info.names.title) 生成"))
                }
                ForEach(data.user, id: \.name) { skill in
                    row(skill)
                }
            } else {
                LoadingRow()
            }
        } header: {
            Text("用户安装 · \(String(data?.user.count ?? 0))")
        } footer: {
            let info = calls.info
            VStack(alignment: .leading, spacing: 8) {
                Text("安装在 \(info.files.skills)，修改对之后新建的对话生效。")
                if info.caps.skillToggle { Text("关闭后文件仍会保留，但 \(info.names.short) 不再调用。") }
            }
        }
    }

    /// 只读那一组的说明：在账号网站上管的说网站，别的目录里的列出目录。
    @ViewBuilder private var syncedFooter: some View {
        let info = calls.info
        if !info.names.site.isEmpty {
            Text("在 \(info.names.site) 中管理，此处仅支持查看。")
        } else if !info.files.readonlySkills.isEmpty {
            let dirs = info.files.readonlySkills.joined(separator: String(localized: "、"))
            Text("来自 \(dirs) 等目录的只读技能，此处仅支持查看。")
        }
    }

    @ViewBuilder
    private func row(_ skill: Skill) -> some View {
        let title = !skill.title.isEmpty && skill.title != skill.name ? "\(skill.title)（\(skill.name)）" : skill.name
        let summary = skill.valid
            ? ConfigLabels.clip(Self.orNone(skill.description), 90) : String(localized: "缺少 SKILL.md")
        let detail = skill.valid ? Self.orNone(skill.description)
            : String(localized: "此文件夹缺少 SKILL.md，\(calls.info.names.title) 不会将其识别为 Skill。")
        Group {
            if calls.info.caps.skillToggle {
                Toggle(isOn: Binding { skill.enabled } set: { setEnabled(skill, $0) }) {
                    TitledRow(title: title, summary: summary)
                }
            } else {
                TitledRow(title: title, summary: summary)
            }
        }
        .contextMenu {
            Button("说明", systemImage: "info.circle") { failure = ConfigFailure(title: skill.name, message: detail) }
            Button("删除", systemImage: "trash", role: .destructive) { deleting = skill }
        }
        .swipeActions {
            Button("删除", role: .destructive) { deleting = skill }
        }
    }

    static func orNone(_ text: String) -> String { text.isEmpty ? String(localized: "无描述") : text }

    private func load() async {
        do {
            data = try await calls.get("config.skills.list", as: SkillsPage.self)
        } catch {
            failure = ConfigFailure(String(localized: "读取 Skills 失败"), error)
        }
    }

    private func picked(_ result: Result<URL, any Error>) {
        do {
            let url = try result.get()
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            let bytes = try Data(contentsOf: url)
            guard bytes.count <= Self.maxZip else {
                failure = ConfigFailure(
                    title: String(localized: "安装失败"), message: String(localized: "文件超过 45 MB，不符合 Skill 压缩包要求"))
                return
            }
            install(file: url.lastPathComponent, zip: bytes.base64EncodedString(), replace: false)
        } catch {
            failure = ConfigFailure(String(localized: "安装失败"), error)
        }
    }

    private func install(file: String, zip: String, replace: Bool) {
        importing = true
        Task {
            defer { importing = false }
            do {
                let result = try await calls.get(
                    "config.skills.import", ["fileName": file, "zip": zip, "replace": replace], as: SkillImport.self)
                if result.exists {
                    pending = PendingZip(name: result.name, file: file, zip: zip)
                    return
                }
                let title = result.replaced ? String(localized: "已替换") : String(localized: "已安装")
                let message = result.enabled
                    ? String(localized: "“\(result.name)”已安装，\(calls.info.names.title) 将按需调用。")
                    : String(localized: "“\(result.name)”已安装，但当前处于停用状态，开启开关后方可使用。")
                failure = ConfigFailure(title: title, message: message)
                await load()
            } catch {
                failure = ConfigFailure(String(localized: "安装失败"), error)
            }
        }
    }

    private func setEnabled(_ skill: Skill, _ enabled: Bool) {
        Task {
            do {
                try await calls.run(
                    "config.skills.setEnabled", ["name": skill.name, "title": skill.title, "enabled": enabled])
            } catch {
                failure = ConfigFailure(enabled ? String(localized: "启用失败") : String(localized: "停用失败"), error)
            }
            await load()
        }
    }

    private func delete(_ skill: Skill) {
        Task {
            do {
                try await calls.run("config.skills.delete", ["name": skill.name])
            } catch {
                failure = ConfigFailure(String(localized: "删除失败"), error)
            }
            await load()
        }
    }
}
