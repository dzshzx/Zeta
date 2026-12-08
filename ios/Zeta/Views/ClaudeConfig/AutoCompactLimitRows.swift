import SwiftUI

/// Codex 自动压缩阈值与计数范围选择器（caps.autoCompactLimit 为真时显示在默认设置组内）。
struct AutoCompactLimitRows: View {
    let store: ClaudeConfigStore
    let defaults: ConfigDefaults

    var body: some View {
        Picker("自动压缩阈值", selection: limitBinding) {
            Text("默认").tag(Int64(0))
            ForEach(limitChoices, id: \.self) { Text(ConfigLabels.tokens($0)).tag($0) }
        }
        .disabled(store.working)
        Picker("自动压缩计数范围", selection: scopeBinding) {
            Text("默认").tag("")
            ForEach(scopeChoices, id: \.value) { Text($0.label).tag($0.value) }
        }
        .disabled(store.working)
    }

    private var limitChoices: [Int64] {
        let current = defaults.autoCompactTokenLimit
        let base = ConfigLabels.autoCompactLimits
        return current <= 0 || base.contains(current) ? base : base + [current]
    }

    private var scopeChoices: [HarnessInfo.Option] {
        let current = defaults.autoCompactTokenLimitScope
        let base = store.info.autoCompactLimitScopes
        return current.isEmpty || base.contains { $0.value == current }
            ? base
            : base + [HarnessInfo.Option(value: current, label: current)]
    }

    private var limitBinding: Binding<Int64> {
        Binding {
            defaults.autoCompactTokenLimit
        } set: { value in
            guard value != defaults.autoCompactTokenLimit else { return }
            let scope = value == 0 ? "" : defaults.autoCompactTokenLimitScope
            store.setAutoCompactLimit(value, scope: scope)
        }
    }

    private var scopeBinding: Binding<String> {
        Binding {
            defaults.autoCompactTokenLimitScope
        } set: { scope in
            guard scope != defaults.autoCompactTokenLimitScope else { return }
            store.setAutoCompactLimit(defaults.autoCompactTokenLimit, scope: scope)
        }
    }
}
