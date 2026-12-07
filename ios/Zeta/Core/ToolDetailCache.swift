import Foundation

/// 按对话会话缓存按需取回的工具展开详情，避免同一对话内重复请求 `tool.detail`；离开对话时自动剪除。
@MainActor
final class ToolDetailCache {
    static let shared = ToolDetailCache()

    struct Key: Hashable {
        let subagentID: String
        let stepID: String
        let promptID: String
    }

    private var byConv: [String: [Key: String]] = [:]

    func get(convID: String, key: Key) -> String? {
        byConv[convID]?[key]
    }

    func set(_ text: String, convID: String, key: Key) {
        byConv[convID, default: [:]][key] = text
    }

    func prune(keeping activeConvIDs: Set<String>) {
        byConv = byConv.filter { activeConvIDs.contains($0.key) }
    }
}

private struct ToolDetailQuery: Encodable, Sendable {
    let convID: String?
    let stepID: String?
    let subagentID: String?
    let promptID: String?
    let name: String?
    let input: JSONValue?

    enum CodingKeys: String, CodingKey {
        case convID = "conv_id"
        case stepID = "step_id"
        case subagentID = "subagent_id"
        case promptID = "prompt_id"
        case name, input
    }
}

extension AppModel {
    func cachedToolDetail(
        convID: String?,
        stepID: String = "",
        subagentID: String = "",
        promptID: String = ""
    ) -> String? {
        guard let resolvedConvID = convID.nonEmpty ?? state.foregroundConvID.nonEmpty,
              !stepID.isEmpty || !promptID.isEmpty else {
            return nil
        }
        let key = ToolDetailCache.Key(subagentID: subagentID, stepID: stepID, promptID: promptID)
        return ToolDetailCache.shared.get(convID: resolvedConvID, key: key)
    }

    /// 从会话缓存读取或按需经核心 `tool.detail` 拉取工具/确认展开详情；运行中拿回空串时不写入永久缓存。
    func loadToolDetail(
        convID: String?,
        stepID: String = "",
        subagentID: String = "",
        promptID: String = "",
        name: String = "",
        input: JSONValue? = nil,
        running: Bool = false
    ) async -> String? {
        let resolvedConvID = convID.nonEmpty ?? state.foregroundConvID.nonEmpty
        let hasTarget = !stepID.isEmpty || !promptID.isEmpty
        if let cached = cachedToolDetail(
            convID: resolvedConvID, stepID: stepID, subagentID: subagentID, promptID: promptID
        ) {
            return cached
        }
        let query: ToolDetailQuery
        if let cid = resolvedConvID, hasTarget {
            query = ToolDetailQuery(
                convID: cid,
                stepID: stepID.isEmpty ? nil : stepID,
                subagentID: subagentID.isEmpty ? nil : subagentID,
                promptID: promptID.isEmpty ? nil : promptID,
                name: nil,
                input: nil
            )
        } else if hasTarget, input == nil {
            return nil
        } else {
            query = ToolDetailQuery(
                convID: nil,
                stepID: nil,
                subagentID: nil,
                promptID: nil,
                name: name,
                input: input ?? .object([:])
            )
        }
        guard let got = try? await request("tool.detail", params: query, as: TextResult.self).text else {
            return nil
        }
        if let cid = resolvedConvID, hasTarget, !running || !got.isEmpty {
            let key = ToolDetailCache.Key(subagentID: subagentID, stepID: stepID, promptID: promptID)
            ToolDetailCache.shared.set(got, convID: cid, key: key)
        }
        return got
    }

    /// 带 2 秒退避重试地按需取回工具或确认详情；任务被取消时返回 `nil`。
    func loadToolDetailWithRetry(
        convID: String?,
        stepID: String = "",
        subagentID: String = "",
        promptID: String = "",
        name: String = "",
        input: JSONValue? = nil,
        running: Bool = false
    ) async -> String? {
        while !Task.isCancelled {
            if let got = await loadToolDetail(
                convID: convID,
                stepID: stepID,
                subagentID: subagentID,
                promptID: promptID,
                name: name,
                input: input,
                running: running
            ) {
                return Task.isCancelled ? nil : got
            }
            try? await Task.sleep(for: .seconds(2))
        }
        return nil
    }
}
