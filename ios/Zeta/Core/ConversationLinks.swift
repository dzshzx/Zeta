import Foundation

/// 回答或思考中提取出的一条 `conversation://` 会话引用。
struct ConversationLink: Decodable, Sendable, Hashable {
    let id: String
    let label: String?
    let exists: Bool
}

/// 校验并提取 `conversation://<id>` URL 中的会话 ID（8~64 位十六进制或连字符）。
func conversationLinkID(_ url: URL) -> String? {
    guard url.scheme?.lowercased() == "conversation" else { return nil }
    let host = url.host(percentEncoded: false) ?? ""
    guard !host.isEmpty, url.path(percentEncoded: false).isEmpty else { return nil }
    guard host.range(of: "^[0-9a-fA-F-]{8,64}$", options: .regularExpression) != nil else { return nil }
    return host
}

private struct LookupSessionItem: Decodable, Sendable {
    let id: String
    let file: String
}

extension AppModel {
    /// 处理回答或思考里点击的 `conversation://<id>` 链接：先查列表缓存，未命中则向当前主机核心发 `sessions.lookup` 核实；
    /// 找不到时不发起 `conv.open`，直接给出提示。
    func openConversationLink(id: String) {
        let backend = state.foregroundChat()?.backend ?? state.backend
        guard !backend.isEmpty else {
            alert = String(localized: "当前主机上找不到该会话")
            return
        }
        if state.foregroundChat()?.session == id { return }
        if state.sessions.contains(where: { $0.backend == backend && $0.id == id }) {
            Notifier.shared.opening = .session(backend: backend, id: id)
            return
        }
        Task {
            do {
                let rows = try await device(
                    backend,
                    "sessions.lookup",
                    ["sessions": [id]],
                    as: [LookupSessionItem].self,
                )
                if let match = rows.first(where: { $0.id == id && !$0.file.isEmpty }) {
                    Notifier.shared.opening = .session(backend: backend, id: match.id)
                } else {
                    alert = String(localized: "当前主机上找不到该会话")
                }
            } catch {
                alert = String(localized: "当前主机上找不到该会话")
            }
        }
    }
}
