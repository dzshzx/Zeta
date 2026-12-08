import SwiftUI

/// 新对话还没开始时切换 Claude Code 与 Antigravity（composer.harness）。
struct HarnessMenu: View {
    @Environment(AppModel.self) private var model
    let harness: String
    /// 新对话所在的设备：列那台能用的工具
    let backend: String

    var body: some View {
        Menu {
            Picker("对话工具", selection: choice) {
                ForEach(model.harnesses(on: backend), id: \.name) { item in
                    Text(item.names.title).tag(item.name)
                }
            }
        } label: {
            HStack(spacing: 5) {
                Image(systemName: HarnessIcon(harness).symbol)
                Text(model.harness(harness, on: backend).names.title)
                Image(systemName: "chevron.up.chevron.down")
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
            .font(.footnote.weight(.medium))
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .glassEffect(.regular.interactive(), in: .zetaCapsule)
        }
        .tint(.primary)
    }

    private var choice: Binding<String> {
        Binding(get: { harness }, set: { model.choose("composer.harness", $0) })
    }
}

/// 左下角的「+」：图片、文件一组，常用指令一组（点了填进输入框，最后一项管理）。
struct AttachMenu: View {
    @Environment(AppModel.self) private var model
    let enabled: Bool
    let pickPhotos: () -> Void
    let takePhoto: () -> Void
    let pickFiles: () -> Void
    let insert: (String) -> Void
    let manage: () -> Void

    var body: some View {
        Menu {
            Section {
                Button("图片", systemImage: "photo", action: pickPhotos)
                if CameraPicker.available {
                    Button("拍照", systemImage: "camera", action: takePhoto)
                }
                Button("文件", systemImage: "paperclip", action: pickFiles)
            }
            .disabled(!enabled)
            Section("常用指令") {
                ForEach(model.savedPrompts().list) { prompt in
                    Button(prompt.title) { insert(prompt.text) }
                }
                Button("管理常用指令", systemImage: "star", action: manage)
            }
        } label: {
            Label("添加", systemImage: "plus")
                .labelStyle(.iconOnly)
                .frame(width: 32, height: 32)
        }
    }
}

/// 权限模式：这个对话选的，没选过时是进程此刻用的（同桌面版 modeMenu）。
struct ModeMenu: View {
    @Environment(AppModel.self) private var model
    let composer: ComposerState
    let harness: String
    let backend: String

    var body: some View {
        Menu {
            if let allowAll = composer.allowAll {
                Section("模式") { modePicker }
                Section("工具放行") { allowAllToggle(allowAll) }
            } else {
                modePicker
            }
        } label: {
            Label(label, systemImage: icon)
                .labelStyle(.iconOnly)
                .foregroundStyle(tint)
                .frame(width: 32, height: 32)
        }
    }

    private var modePicker: some View {
        Picker("权限模式", selection: choice) {
            ForEach(composer.modes, id: \.value) { mode in
                Text(mode.name).tag(mode.value)
            }
        }
    }

    /// Antigravity 对话的「本对话全部放行」：菜单里的 Toggle 画成可勾选的一项；锁定时由设置决定，勾着且不能点。
    private func allowAllToggle(_ allowAll: AllowAll) -> some View {
        Toggle(isOn: Binding(get: { allowAll.enabled }, set: { model.setAllowAll($0) })) {
            Text("本对话全部放行")
            Text(allowAll.locked ? "设置里已是全部放行" : "只管这一个对话，不改设置")
        }
        .disabled(allowAll.locked)
    }

    private var label: String {
        composer.modeLabel
    }

    private var choice: Binding<String> {
        Binding(get: { composer.mode }, set: { model.choose("composer.mode", $0) })
    }

    /// 按钮按哪一档风险等级画：开着本对话全部放行时一律显示危险警示，否则按工具描述里的风险等级。
    private var shownRisk: String {
        if composer.allowAll?.enabled == true {
            return HarnessInfo.Option.riskDanger
        }
        return model.harness(harness, on: backend).permissionModeRisk(composer.mode)
    }

    /// 同桌面版 modeIcon：safe/未指定灰色，plan 青色，edits 紫色，auto 蓝色，danger 红色。
    private var icon: String {
        switch shownRisk {
        case HarnessInfo.Option.riskPlan: "map"
        case HarnessInfo.Option.riskEdits: "pencil.circle"
        case HarnessInfo.Option.riskAuto: "a.circle"
        case HarnessInfo.Option.riskDanger: "exclamationmark.shield"
        default: "checkmark.shield"
        }
    }

    private var tint: Color {
        switch shownRisk {
        case HarnessInfo.Option.riskPlan: .cyan
        case HarnessInfo.Option.riskEdits: .purple
        case HarnessInfo.Option.riskAuto: .blue
        case HarnessInfo.Option.riskDanger: .red
        default: .secondary
        }
    }
}

/// 模型：Claude Code 时最上面是「默认」，各系列最新的直接列，旧版本收进「更多模型」；中转只列它报的（同桌面版 modelMenu）。
struct ModelMenuButton: View {
    @Environment(AppModel.self) private var model
    let menu: ModelMenu

    var body: some View {
        Menu {
            if menu.harness {
                choice(String(localized: "默认"), value: nil, chosen: menu.chosen.isEmpty)
            }
            if !menu.orchestratorChoices.isEmpty {
                Menu {
                    ForEach(menu.orchestratorChoices, id: \.value) { option in
                        choice(option.name, value: option.value, chosen: option.value == menu.chosen)
                    }
                } label: {
                    Text("Orchestrator")
                    if let active = menu.orchestratorChoices.first(where: { $0.value == menu.chosen }) {
                        Text(active.name)
                    }
                }
            }
            ForEach(menu.latest, id: \.value) { option in
                choice(option.name, value: option.value, chosen: option.value == menu.chosen)
            }
            if !menu.older.isEmpty {
                Menu("更多模型") {
                    ForEach(menu.older, id: \.value) { option in
                        choice(option.name, value: option.value, chosen: option.value == menu.chosen)
                    }
                }
            }
        } label: {
            Text(label).font(.footnote).lineLimit(1)
        }
        .disabled(!menu.canOpen)
    }

    private var label: String {
        if !menu.chosenName.isEmpty { return menu.chosenName }
        if !menu.inUse.isEmpty {
            // 在用的不是「默认」现在指向的那个（照会话记录接着别的模型）时只写它的名字
            return menu.inUseDefault ? String(localized: "默认（\(menu.inUse)）") : menu.inUse
        }
        return String(localized: "默认")
    }

    private func choice(_ name: String, value: String?, chosen: Bool) -> some View {
        Button {
            model.choose("composer.model", value)
        } label: {
            if chosen {
                Label(name, systemImage: "checkmark")
            } else {
                Text(name)
            }
        }
    }
}

/// 思考强度：「默认」（实际生效的写在括号里）和几档（同桌面版 effortMenu）。
struct EffortMenu: View {
    @Environment(AppModel.self) private var model
    let composer: ComposerState

    static let levels = ["low", "medium", "high", "xhigh", "max", "ultra"]

    static func name(_ value: String) -> String {
        switch value {
        case "low": String(localized: "低")
        case "medium": String(localized: "中")
        case "high": String(localized: "高")
        case "xhigh": String(localized: "超高")
        case "max": String(localized: "最高")
        case "ultra": String(localized: "极致")
        default: value
        }
    }

    private var availableLevels: [String] {
        composer.effortLevels ?? Self.levels
    }

    private var pickerLevels: [String] {
        guard !composer.effort.isEmpty, !availableLevels.contains(composer.effort) else {
            return availableLevels
        }
        return availableLevels + [composer.effort]
    }

    @ViewBuilder
    var body: some View {
        if !availableLevels.isEmpty {
            Menu {
                Picker("思考强度", selection: choice) {
                    Text("默认").tag("")
                    ForEach(pickerLevels, id: \.self) { level in
                        Text(Self.name(level)).tag(level)
                    }
                }
            } label: {
                Text(label).font(.footnote).lineLimit(1)
            }
        }
    }

    private var label: String {
        if !composer.effort.isEmpty { return String(localized: "思考 \(Self.name(composer.effort))") }
        if !composer.appliedEffort.isEmpty { return String(localized: "思考 默认（\(Self.name(composer.appliedEffort))）") }
        return String(localized: "思考 默认")
    }

    private var choice: Binding<String> {
        Binding(
            get: { composer.effort },
            set: { model.choose("composer.effort", $0.isEmpty ? nil : $0) })
    }
}

/// 上下文用量的圆环：按程度变色，点开是用量弹框。
struct UsageRing: View {
    let usage: UsageInfo
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            Gauge(value: min(max(usage.fraction ?? 0, 0), 1)) {
                Text("上下文")
            }
            .gaugeStyle(.accessoryCircularCapacity)
            .tint(UsageSheet.color(usage.level))
            .scaleEffect(0.45)
            .frame(width: 28, height: 28)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }

    private var label: String {
        guard let fraction = usage.fraction else { return String(localized: "上下文") }
        return String(localized: "上下文 \(Int(fraction * 100))%")
    }
}
