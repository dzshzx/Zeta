import SwiftUI

/// 默认思考强度：每个模型一行（设过的、清单里的），最后是「其他模型」（同桌面版 effortPage）。
struct EffortView: View {
    let store: ClaudeConfigStore

    private struct Row: Identifiable {
        let model: String
        let title: String
        let value: String
        let levels: [String]
        var id: String { model }
    }

    var body: some View {
        Form {
            Section {
                if let defaults = store.defaults {
                    ForEach(rows(defaults)) { row in
                        Picker(row.title, selection: Binding { row.value } set: { level in
                            store.setDefault("config.defaults.setEffort", ["model": row.model, "value": level])
                        }) {
                            Text("跟随 \(store.info.names.title)").tag("")
                            ForEach(row.levels, id: \.self) {
                                Text(ConfigLabels.effort($0)).tag($0)
                            }
                            if !row.value.isEmpty, !row.levels.contains(row.value) {
                                Text(ConfigLabels.effort(row.value)).tag(row.value)
                            }
                        }
                        .disabled(store.working)
                    }
                } else {
                    DefaultsPendingRow(store: store)
                }
            } footer: {
                Text(footerText)
            }
        }
        .navigationTitle("默认思考强度")
    }

    private var footerText: String {
        let command = store.info.effortCommand
        if command.isEmpty {
            return String(localized: "此设备上的新对话按所用模型读取此处设置；未单独设置的模型使用「其他模型」配置。")
        }
        return String(localized: "此设备上的新对话按所用模型读取此处设置，与终端内 \(command) 保存的默认配置同步；未单独设置的模型使用「其他模型」配置。")
    }

    private func levels(for modelId: String) -> [String] {
        let modelLevels = store.models.models.first {
            $0.id == modelId && !($0.effortLevels?.isEmpty ?? true)
        }?.effortLevels
        return levels(from: modelLevels)
    }

    private func levels(from modelLevels: [String]?) -> [String] {
        if let modelLevels, !modelLevels.isEmpty {
            return modelLevels
        }
        return store.info.caps.effortLevels
    }

    private func rows(_ defaults: ConfigDefaults) -> [Row] {
        var out: [Row] = []
        var listed = Set<String>()
        for effort in defaults.efforts where listed.insert(effort.model).inserted {
            out.append(Row(
                model: effort.model,
                title: store.modelName(effort.model),
                value: effort.level,
                levels: levels(for: effort.model)))
        }
        for choice in store.models.models where !choice.id.isEmpty {
            if choice.effortLevels?.isEmpty == true { continue }
            guard listed.insert(choice.id).inserted else { continue }
            out.append(Row(
                model: choice.id,
                title: store.modelName(choice.id),
                value: "",
                levels: levels(for: choice.id)))
        }
        out.append(Row(
            model: "",
            title: String(localized: "其他模型"),
            value: defaults.effort,
            levels: store.info.caps.effortLevels))
        return out
    }
}
