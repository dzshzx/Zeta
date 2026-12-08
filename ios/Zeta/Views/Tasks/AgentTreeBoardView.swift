import SwiftUI

/// 多代理执行树与 `/boost` 看板详情页：订阅 `watch {kind: "agent_tree"}`，
/// 按「总览与阶段」与「汇报与交接」双页签展示阶段流水线、节点树、告警与节点间消息流。
struct AgentTreeBoardView: View {
    @Environment(AppModel.self) private var model
    var openChat: (() -> Void)?

    @State private var board: AgentTreePage?
    @State private var tab: BoardTab = .overview
    @State private var nodeFilter = ""
    @State private var followingLatest = true
    @State private var expandedMessages: [String: AgentTreeMessageContent] = [:]
    @State private var loadingMessageKeys: Set<String> = []
    @State private var messageErrors: [String: String] = [:]
    @State private var loadError = ""

    enum BoardTab: String, CaseIterable, Identifiable {
        case overview
        case messages

        var id: String { rawValue }
    }

    private var activeBoard: AgentTreePage {
        let chat = model.state.foregroundChat()
        if let board { return board }
        if let fallback = chat?.agentTree?.fallback { return fallback }
        var loading = AgentTreePage()
        loading.subtitle = String(localized: "正在读取执行树…")
        return loading
    }

    private var refreshKey: String {
        let chat = model.state.foregroundChat()
        return "\(chat?.convID ?? "")/\(chat?.watchedRev ?? 0)/\(nodeFilter)"
    }

    private var messageCount: Int {
        max(activeBoard.totalMessages, activeBoard.messages.count)
    }

    var body: some View {
        let messages = activeBoard.messages
        ScrollViewReader { proxy in
            List {
                headerSection
                noticeSections
                if tab == .overview {
                    AgentTreeOverviewSections(board: activeBoard)
                } else {
                    AgentTreeMessagesSections(
                        board: activeBoard,
                        nodeFilter: nodeFilter,
                        followingLatest: followingLatest,
                        expandedMessages: expandedMessages,
                        loadingMessageKeys: loadingMessageKeys,
                        messageErrors: messageErrors,
                        onSelectNode: selectNode,
                        onToggleFollow: { toggleFollow(proxy: proxy) },
                        onExpandMessage: expandMessage,
                        onCollapseMessage: collapseMessage)
                }
            }
            .simultaneousGesture(DragGesture(minimumDistance: 8).onChanged { _ in
                if tab == .messages && followingLatest {
                    followingLatest = false
                }
            })
            .onChange(of: messages.last?.uniqueKey) { _, lastKey in
                guard tab == .messages, followingLatest, let lastKey else { return }
                withAnimation { proxy.scrollTo("agent-tree-msg-\(lastKey)", anchor: .bottom) }
            }
            .onChange(of: tab) { _, nextTab in
                guard nextTab == .messages, followingLatest, let lastKey = messages.last?.uniqueKey else { return }
                withAnimation { proxy.scrollTo("agent-tree-msg-\(lastKey)", anchor: .bottom) }
            }
        }
        .navigationTitle(activeBoard.displayTitle)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let openChat {
                ToolbarItem(placement: .confirmationAction) { Button("完成", action: openChat) }
            }
        }
        .onAppear { model.watchAgentTree(on: true) }
        .onDisappear { model.watchAgentTree(on: false) }
        .task(id: refreshKey) { await reload() }
        .refreshable { await reload() }
    }

    private var headerSection: some View {
        Section {
            if !activeBoard.subtitle.isEmpty {
                Text(activeBoard.subtitle)
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            Picker("视图", selection: $tab) {
                Text("总览与阶段").tag(BoardTab.overview)
                Text("汇报与交接 (\(messageCount))").tag(BoardTab.messages)
            }
            .pickerStyle(.segmented)
        }
    }

    @ViewBuilder
    private var noticeSections: some View {
        let readWarn = activeBoard.readNotice.isEmpty ? activeBoard.readError : activeBoard.readNotice
        if !readWarn.isEmpty {
            Section {
                Label(readWarn, systemImage: "exclamationmark.triangle")
                    .font(.footnote)
                    .foregroundStyle(.red)
            }
        }
        if !loadError.isEmpty {
            Section {
                Label(loadError, systemImage: "exclamationmark.triangle")
                    .font(.footnote)
                    .foregroundStyle(.red)
            }
        }
    }

    private func reload() async {
        let filter = nodeFilter
        do {
            let next = try await model.fetchAgentTree(nodeId: filter)
            guard filter == nodeFilter else { return }
            board = next
            loadError = ""
        } catch {
            guard filter == nodeFilter else { return }
            loadError = error.localizedDescription
        }
    }

    private func selectNode(_ next: String) {
        nodeFilter = next
    }

    private func toggleFollow(proxy: ScrollViewProxy) {
        followingLatest.toggle()
        if followingLatest, let lastKey = activeBoard.messages.last?.uniqueKey {
            withAnimation { proxy.scrollTo("agent-tree-msg-\(lastKey)", anchor: .bottom) }
        }
    }

    private func expandMessage(_ msg: AgentTreeMessage) {
        let key = msg.uniqueKey
        guard !loadingMessageKeys.contains(key) else { return }
        loadingMessageKeys.insert(key)
        messageErrors.removeValue(forKey: key)
        let convID = model.state.foregroundChat()?.convID ?? ""
        Task {
            defer { loadingMessageKeys.remove(key) }
            do {
                let full = try await model.loadAgentTreeMessage(
                    nodeId: msg.nodeId, messageId: msg.id, convID: convID)
                expandedMessages[key] = full
            } catch {
                messageErrors[key] = error.localizedDescription
            }
        }
    }

    private func collapseMessage(_ key: String) {
        expandedMessages.removeValue(forKey: key)
        messageErrors.removeValue(forKey: key)
    }
}
