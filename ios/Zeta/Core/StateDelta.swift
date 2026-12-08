import Foundation

/// 增量补丁中的可省略字段：区分「键缺失（保留旧值）」与「键存在（含显式 [] 或 null，替换或清空）」。
enum PatchField<Value: Sendable>: Sendable {
    case omitted
    case value(Value)

    func resolve(fallback: Value) -> Value {
        switch self {
        case .omitted: fallback
        case .value(let next): next
        }
    }
}

/// 方法 state.delta 的结果：full 为真时带整份 state；为假时只带变化块与活跃对话增量。
struct StateDelta: Decodable, Sendable {
    let seq: UInt64
    let baseSeq: UInt64
    let full: Bool
    let cursor: String?
    let state: CoreState?
    let devices: [Device]?
    let localName: String?
    let busySendMode: String?
    let listed: String?
    let backend: String?
    let sessions: [SessionRow]?
    let problem: String?
    let foregroundConvID: String?
    let conversations: [ChatPatch]?
    let removedConvIDs: [String]?
    let side: Side?
    let accountsChanged: Bool?

    enum CodingKeys: String, CodingKey {
        case seq, full, cursor, state, devices, listed, backend, sessions, problem, conversations, side
        case baseSeq = "base_seq"
        case localName = "local_name"
        case busySendMode = "busy_send_mode"
        case foregroundConvID = "foreground_conv_id"
        case removedConvIDs = "removed_conv_ids"
        case accountsChanged = "accounts_changed"
    }
}

/// 单条活跃对话的增量补丁：复用 ChatState 解码全部字段，同时按 JSON 键是否存在保留 7 个可省略大字段的三态语义。
struct ChatPatch: Decodable, Sendable {
    let chat: ChatState
    let prompts: PatchField<[Prompt]>
    let tasks: PatchField<[TaskInfo]>
    let todos: PatchField<[Todo]>
    let artifacts: PatchField<[ArtifactInfo]?>
    let swarm: PatchField<SwarmState?>
    let agentTree: PatchField<ChatAgentTree?>
    let composer: PatchField<ComposerState?>

    private enum PatchKeys: String, CodingKey {
        case prompts, tasks, todos, artifacts, swarm, composer
        case agentTree = "agent_tree"
    }

    init(from decoder: any Decoder) throws {
        let decoded = try ChatState(from: decoder)
        let box = try decoder.container(keyedBy: PatchKeys.self)
        chat = decoded
        prompts = box.patchField(.prompts, value: decoded.prompts)
        tasks = box.patchField(.tasks, value: decoded.tasks)
        todos = box.patchField(.todos, value: decoded.todos)
        artifacts = box.patchField(.artifacts, value: decoded.artifacts)
        swarm = box.patchField(.swarm, value: decoded.swarm)
        agentTree = box.patchField(.agentTree, value: decoded.agentTree)
        composer = box.patchField(.composer, value: decoded.composer)
    }

    /// 把本补丁合到已有对话上（prev 为 nil 表示新对话）；同时按 ItemsChange 合并条目并返回是否出现下标/条目错位。
    func merge(onto prev: ChatState?) -> (chat: ChatState, itemsOK: Bool) {
        var merged = chat
        let existingItems: [Item]
        if let prev {
            merged.prompts = prompts.resolve(fallback: prev.prompts)
            merged.tasks = tasks.resolve(fallback: prev.tasks)
            merged.todos = todos.resolve(fallback: prev.todos)
            merged.artifacts = artifacts.resolve(fallback: prev.artifacts)
            merged.swarm = swarm.resolve(fallback: prev.swarm)
            merged.agentTree = agentTree.resolve(fallback: prev.agentTree)
            merged.composer = composer.resolve(fallback: prev.composer)
            if merged.items.isEmpty {
                merged.items = prev.items
                return (merged, true)
            }
            existingItems = prev.resolvedItems
        } else {
            if merged.items.isEmpty {
                return (merged, true)
            }
            existingItems = []
        }
        guard let nextItems = ItemsChange.apply(merged.items, to: existingItems) else {
            merged.items = prev?.items ?? []
            return (merged, false)
        }
        merged.items = [ItemsChange(full: true, start: 0, remove: 0, items: nextItems, append: nil, stepPatch: nil)]
        return (merged, true)
    }
}

private extension KeyedDecodingContainer {
    func patchField<Value: Sendable>(_ key: Key, value: Value) -> PatchField<Value> {
        contains(key) ? .value(value) : .omitted
    }
}

extension Side {
    /// 清除一次性瞬态字段（别的会话提醒与失败原因），避免后续未携带 side 的增量重复触发。
    func withoutOneShots() -> Side {
        var copy = self
        copy.alerts = []
        copy.failed = ""
        return copy
    }
}

extension ItemsChange {
    /// 按顺序把一批条目变更套到已有列表上；任一增量下标越界或条目不匹配时返回 nil，提示调用方触发整份重同步。
    static func apply(_ changes: [ItemsChange], to existing: [Item]) -> [Item]? {
        var result = existing
        for change in changes {
            if change.full {
                result = change.items ?? []
            } else if let stepPatch = change.stepPatch {
                guard applyStepPatch(stepPatch, at: change.start, to: &result) else { return nil }
            } else if let append = change.append {
                guard applyAppend(append, at: change.start, to: &result) else { return nil }
            } else {
                guard applySplice(change, to: &result) else { return nil }
            }
        }
        return result
    }

    private static func applyStepPatch(_ patch: StepPatch, at index: Int, to list: inout [Item]) -> Bool {
        guard list.indices.contains(index), let updated = list[index].patchingSteps(patch) else {
            return false
        }
        list[index] = updated
        return true
    }

    private static func applyAppend(_ append: ItemAppend, at index: Int, to list: inout [Item]) -> Bool {
        guard list.indices.contains(index), let updated = list[index].appending(append) else {
            return false
        }
        list[index] = updated
        return true
    }

    private static func applySplice(_ change: ItemsChange, to list: inout [Item]) -> Bool {
        guard change.start >= 0, change.remove >= 0, change.start + change.remove <= list.count else {
            return false
        }
        list.replaceSubrange(change.start..<(change.start + change.remove), with: change.items ?? [])
        return true
    }
}

extension CoreState {
    /// 把一次增量 StateDelta 应用到当前状态上，返回新状态（纯函数，供 AppModel 与单元测试共用）。
    func applying(_ delta: StateDelta) -> CoreState {
        applyDelta(delta).state
    }

    /// 把一次增量 StateDelta 应用到当前状态上，并报告所有活跃对话的条目增量是否全部对得上。
    func applyDelta(_ delta: StateDelta) -> (state: CoreState, itemsOK: Bool) {
        if delta.full, let fullState = delta.state {
            var normalized = Self.normalizeFull(fullState)
            normalized.state.seq = delta.seq
            return normalized
        }
        var next = applyingTopLevel(delta)
        let (merged, itemsOK) = Self.mergeConversations(
            conversations,
            patches: delta.conversations ?? [],
            removed: delta.removedConvIDs ?? []
        )
        next.conversations = merged
        return (next, itemsOK)
    }

    private func applyingTopLevel(_ delta: StateDelta) -> CoreState {
        var next = self
        next.seq = delta.seq
        if let devices = delta.devices { next.devices = devices }
        if let localName = delta.localName { next.localName = localName }
        if let mode = delta.busySendMode { next.busySendMode = mode }
        if let listed = delta.listed { next.listed = listed }
        if let backend = delta.backend { next.backend = backend }
        if let sessions = delta.sessions { next.sessions = sessions }
        if let problem = delta.problem { next.problem = problem }
        if let fgID = delta.foregroundConvID { next.foregroundConvID = fgID }
        next.side = delta.side ?? next.side.withoutOneShots()
        return next
    }

    private static func normalizeFull(_ fullState: CoreState) -> (state: CoreState, itemsOK: Bool) {
        var next = fullState
        var allOK = true
        next.conversations = fullState.conversations.map { conv in
            guard !conv.items.isEmpty else { return conv }
            var copy = conv
            if let applied = ItemsChange.apply(conv.items, to: []) {
                copy.items = [ItemsChange(full: true, start: 0, remove: 0, items: applied, append: nil, stepPatch: nil)]
            } else {
                allOK = false
            }
            return copy
        }
        return (next, allOK)
    }

    private static func mergeConversations(
        _ existing: [ChatState], patches: [ChatPatch], removed: [String]
    ) -> ([ChatState], Bool) {
        let removedSet = Set(removed)
        var merged = existing.compactMap { conv -> ChatState? in
            if let convID = conv.convID, removedSet.contains(convID) { return nil }
            return conv.withoutOneShots()
        }
        var allOK = true
        for patch in patches {
            // 没有对话编号的补丁对不上任何对话，与 Android 一样丢弃，不当成新对话
            guard let convID = patch.chat.convID, !convID.isEmpty else { continue }
            let idx = merged.firstIndex { $0.convID == convID }
            let result = patch.merge(onto: idx.map { merged[$0] })
            if let idx {
                merged[idx] = result.chat
            } else {
                merged.append(result.chat)
            }
            allOK = allOK && result.itemsOK
        }
        merged.sort { ($0.convID ?? "") < ($1.convID ?? "") }
        return (merged, allOK)
    }
}
