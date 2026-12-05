import SwiftUI

/// 核心 system.cpu 返回的主机 CPU 使用率（与 helper/coreapi/system.go 的 CPU 对齐）。
private struct HostCPU: Decodable, Sendable {
    let percent: Int?
    let cores: Int?
}

/// 输入栏上的主机 CPU 负载标识（同桌面版 hostload.go、手机版 HostLoad.kt）：
/// 对话开始后经核心的 system.cpu 每 5 秒问一次，App 在后台或断开连接时自动暂停轮询。
struct HostLoadView: View {
    private static let pollInterval = Duration.seconds(5)
    private static let warningThreshold = 70
    private static let criticalThreshold = 90

    @Environment(AppModel.self) private var model
    @Environment(\.scenePhase) private var scenePhase
    let backend: String
    let connected: Bool

    @State private var cpu: HostCPU?

    private var active: Bool { connected && scenePhase == .active }

    private var label: String {
        if let pct = cpu?.percent {
            return "CPU \(pct)%"
        }
        return "CPU –"
    }

    private var tint: Color {
        guard let pct = cpu?.percent else { return .secondary }
        if pct >= Self.criticalThreshold { return .red }
        if pct >= Self.warningThreshold { return .orange }
        return .secondary
    }

    var body: some View {
        Text(label)
            .font(.caption2.monospacedDigit())
            .foregroundStyle(tint)
            .lineLimit(1)
            .padding(.horizontal, 4)
            .task(id: "\(backend)/\(active)") {
                guard active else { return }
                while !Task.isCancelled {
                    cpu = try? await model.request(
                        "core", ["backend": backend, "method": "system.cpu"], as: HostCPU.self
                    )
                    try? await Task.sleep(for: Self.pollInterval)
                }
            }
    }
}
