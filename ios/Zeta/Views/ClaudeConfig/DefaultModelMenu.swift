import SwiftUI

/// 默认模型的菜单（同桌面版 modelChoice）：第一项是不设，接着是各系列最新的，旧版本收在「更多模型」里；设着的不在清单里时也列在上层。
struct DefaultModelMenu: View {
    let store: ClaudeConfigStore
    let defaults: ConfigDefaults

    var body: some View {
        let current = defaults.model == "default" ? "" : defaults.model
        let all = store.models.models
        var top = all.filter { !$0.older }
        let older = all.filter(\.older)
        if !current.isEmpty, !all.contains(where: { $0.value == current }) {
            let extra = ModelChoice(
                value: current, label: ConfigLabels.readableModel(current),
                id: "", older: false, effortLevels: nil, orchestrator: nil, preset: nil)
            top.append(extra)
        }
        let orchestrators = top.filter(\.isOrchestrator)
        let regular = top.filter { !$0.isOrchestrator }
        let defaultLabel = store.models.source == "harness"
            ? String(localized: "\(store.info.names.title) 内置默认值")
            : String(localized: "默认")
        let shown = (top + older).first { $0.value == current }?.label ?? defaultLabel
        let disabled = store.working || store.models.source == "unknown"
        return LabeledContent("默认模型") {
            Menu {
                choice(defaultLabel, value: "", current: current)
                topChoices(orchestrators, regular: regular, current: current)
                if !older.isEmpty {
                    Menu("更多模型") {
                        ForEach(older, id: \.value) { choice($0.label, value: $0.value, current: current) }
                    }
                }
            } label: {
                Text(shown)
            }
            .disabled(disabled)
        }
    }

    @ViewBuilder
    private func topChoices(_ orchestrators: [ModelChoice], regular: [ModelChoice], current: String) -> some View {
        if orchestrators.count >= 2 {
            Menu {
                ForEach(orchestrators, id: \.value) {
                    choice($0.presetLabel, value: $0.value, current: current)
                }
            } label: {
                Text("Orchestrator")
                if let active = orchestrators.first(where: { $0.value == current }) {
                    Text(active.presetLabel)
                }
            }
        } else {
            ForEach(orchestrators, id: \.value) { choice($0.label, value: $0.value, current: current) }
        }
        ForEach(regular, id: \.value) { choice($0.label, value: $0.value, current: current) }
    }

    private func choice(_ label: String, value: String, current: String) -> some View {
        Button {
            if value != current { store.setDefault("config.defaults.setModel", ["value": value]) }
        } label: {
            if value == current { Label(label, systemImage: "checkmark") } else { Text(label) }
        }
    }
}
