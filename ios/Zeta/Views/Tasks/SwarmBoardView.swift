import SwiftUI

/// 协同工作板详情页：订阅 `watch {kind: "swarm"}`，按「总览与成员」与「消息板」两个页签展示成员状态、告警、计划、频道与消息流。
struct SwarmBoardView: View {
    @Environment(AppModel.self) private var model
    var openChat: (() -> Void)?

    @State private var board: SwarmPage?
    @State private var tab: BoardTab = .overview
    @State private var memberFilter = ""
    @State private var channelFilter = ""
    @State private var followingLatest = true
    @State private var terminatedExpanded = false
    @State private var loadingEarlier = false
    @State private var highlightedSeq: Int?
    @State private var pendingLocateSeq: Int?
    @State private var statusHint: String?
    @State private var loadError = ""

    enum BoardTab: String, CaseIterable, Identifiable {
        case overview
        case feed

        var id: String { rawValue }
        var label: String {
            switch self {
            case .overview: String(localized: "总览与成员")
            case .feed: String(localized: "消息板")
            }
        }
    }

    private var activeBoard: SwarmPage {
        board ?? SwarmPage.fallback(from: model.state.foregroundChat()?.swarm)
    }

    private var displayedMessages: [SwarmMessage] {
        SwarmFormatting.filterMessages(activeBoard.messages, channel: channelFilter)
    }

    var body: some View {
        let feedMessages = tab == .feed ? displayedMessages : []
        ScrollViewReader { proxy in
            List {
                headerSection
                noticeSections
                if tab == .overview {
                    SwarmOverviewSections(
                        board: activeBoard,
                        terminatedExpanded: $terminatedExpanded)
                } else {
                    SwarmFeedSections(
                        board: activeBoard,
                        messages: feedMessages,
                        memberFilter: memberFilter,
                        channelFilter: channelFilter,
                        followingLatest: followingLatest,
                        loadingEarlier: loadingEarlier,
                        highlightedSeq: highlightedSeq,
                        statusHint: statusHint,
                        onSelectMember: selectMember,
                        onSelectChannel: selectChannel,
                        onToggleFollow: { toggleFollow(proxy: proxy) },
                        onLoadEarlier: loadEarlier,
                        onLocateSeq: locateSeq)
                }
            }
            .onChange(of: feedMessages.last?.seq) { _, lastSeq in
                guard tab == .feed, followingLatest, let lastSeq else { return }
                withAnimation { proxy.scrollTo("swarm-msg-\(lastSeq)", anchor: .bottom) }
            }
            .onChange(of: pendingLocateSeq) { _, _ in
                consumePendingLocate(in: feedMessages, proxy: proxy)
            }
            .onChange(of: feedMessages.map(\.seq)) { _, _ in
                consumePendingLocate(in: feedMessages, proxy: proxy)
            }
        }
        .navigationTitle(activeBoard.title.isEmpty ? String(localized: "协同工作板") : activeBoard.title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let openChat {
                ToolbarItem(placement: .confirmationAction) { Button("完成", action: openChat) }
            }
        }
        .onAppear { model.perform("watch", ["kind": "swarm", "on": true]) }
        .onDisappear { model.perform("watch", ["kind": "swarm", "on": false]) }
        .task(id: "\(model.revision)/\(memberFilter)") { await reload() }
        .refreshable { await reload() }
    }

    private var headerSection: some View {
        Section {
            let summary = SwarmFormatting.subtitle(for: activeBoard)
            if !summary.isEmpty {
                Text(summary)
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            Picker("视图", selection: $tab) {
                ForEach(BoardTab.allCases) { item in
                    Text(item.label).tag(item)
                }
            }
            .pickerStyle(.segmented)
        }
    }

    @ViewBuilder
    private var noticeSections: some View {
        if activeBoard.remoteUnsupported {
            Section {
                let text = activeBoard.remoteNotice.isEmpty
                    ? String(localized: "远端设备暂不支持查看协同工作板详情。")
                    : activeBoard.remoteNotice
                Label(text, systemImage: "info.circle")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                if let openChat {
                    Button("返回所属对话", action: openChat)
                }
            }
        }
        let readWarn = activeBoard.readNotice.isEmpty ? activeBoard.readError : activeBoard.readNotice
        if !readWarn.isEmpty {
            Section {
                Label(readWarn, systemImage: "exclamationmark.triangle")
                    .font(.footnote)
                    .foregroundStyle(.orange)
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

    private func consumePendingLocate(in messages: [SwarmMessage], proxy: ScrollViewProxy) {
        guard let target = pendingLocateSeq, messages.contains(where: { $0.seq == target }) else { return }
        pendingLocateSeq = nil
        highlightedSeq = target
        withAnimation { proxy.scrollTo("swarm-msg-\(target)", anchor: .center) }
        Task {
            try? await Task.sleep(for: .seconds(2))
            if highlightedSeq == target { highlightedSeq = nil }
        }
    }

    private func reload() async {
        let filter = memberFilter
        do {
            let params: [String: any Sendable] = filter.isEmpty ? [:] : ["member": filter]
            let next = try await model.request("swarm", params, as: SwarmPage.self)
            guard filter == memberFilter else { return }
            board = next
            loadError = ""
        } catch {
            guard filter == memberFilter else { return }
            loadError = error.localizedDescription
        }
    }

    private func selectMember(_ next: String) {
        statusHint = nil
        memberFilter = next
    }

    private func selectChannel(_ next: String) {
        statusHint = nil
        channelFilter = next
    }

    private func toggleFollow(proxy: ScrollViewProxy) {
        followingLatest.toggle()
        if followingLatest, let lastSeq = displayedMessages.last?.seq {
            withAnimation { proxy.scrollTo("swarm-msg-\(lastSeq)", anchor: .bottom) }
        }
    }

    private func loadEarlier() {
        guard !loadingEarlier else { return }
        loadingEarlier = true
        statusHint = nil
        let firstSeq = activeBoard.messages.first?.seq ?? 0
        let filter = memberFilter
        Task {
            defer { loadingEarlier = false }
            do {
                var params: [String: any Sendable] = [:]
                if firstSeq > 0 { params["before_seq"] = firstSeq }
                if !filter.isEmpty { params["member"] = filter }
                let reply = try await model.request("swarm.earlier", params, as: SwarmEarlierReply.self)
                guard filter == memberFilter else { return }
                board = reply.board
            } catch {
                guard filter == memberFilter else { return }
                statusHint = error.localizedDescription
            }
        }
    }

    private func locateSeq(_ seq: Int) {
        followingLatest = false
        statusHint = nil
        pendingLocateSeq = nil
        let filter = memberFilter
        Task {
            do {
                var params: [String: any Sendable] = ["locate_seq": seq]
                if !filter.isEmpty { params["member"] = filter }
                let reply = try await model.request("swarm.earlier", params, as: SwarmEarlierReply.self)
                guard filter == memberFilter else { return }
                board = reply.board
                if !reply.found {
                    statusHint = String(localized: "未找到 #\(seq) 号消息")
                    return
                }
                if (reply.locateIndex ?? -1) < 0, !filter.isEmpty {
                    memberFilter = ""
                }
                if !channelFilter.isEmpty,
                   !SwarmFormatting.filterMessages(reply.board.messages, channel: channelFilter)
                       .contains(where: { $0.seq == seq }) {
                    channelFilter = ""
                }
                pendingLocateSeq = seq
            } catch {
                statusHint = error.localizedDescription
            }
        }
    }
}
