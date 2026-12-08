import SwiftUI

/// 默认思考强度：行列表、按模型分档与行过滤规则统一取自 hub/claudecfg 下发的 EffortConfig。
struct EffortView: View {
    let store: ClaudeConfigStore

    var body: some View {
        Form {
            Section {
                if store.defaults == nil {
                    DefaultsPendingRow(store: store)
                } else if let effort = store.effortConfig {
                    ForEach(effort.rows) { row in
                        let title = row.model.isEmpty ? String(localized: "其他模型") : row.title
                        Picker(title, selection: Binding { row.value } set: { level in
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
                } else if !store.effortProblem.isEmpty {
                    RetryRow(
                        title: String(localized: "暂未读取到 \(store.info.names.title) 设置"),
                        summary: store.effortProblem,
                        retry: { Task { await store.retryEffort() } })
                } else {
                    LoadingRow()
                        .task { await store.retryEffort() }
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
}
