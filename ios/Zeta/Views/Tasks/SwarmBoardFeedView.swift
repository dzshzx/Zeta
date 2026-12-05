import SwiftUI

/// 协同工作板「消息板」页签：按成员/频道筛选、跟随最新、加载更早消息与 `#序号` 定位跳转。
struct SwarmFeedSections: View {
    let board: SwarmPage
    let messages: [SwarmMessage]
    let memberFilter: String
    let channelFilter: String
    let followingLatest: Bool
    let loadingEarlier: Bool
    let highlightedSeq: Int?
    let statusHint: String?
    let onSelectMember: (String) -> Void
    let onSelectChannel: (String) -> Void
    let onToggleFollow: () -> Void
    let onLoadEarlier: () -> Void
    let onLocateSeq: (Int) -> Void

    private var memberChoices: [String] {
        var seen = Set<String>()
        var names: [String] = []
        for member in board.members where !member.name.isEmpty && seen.insert(member.name).inserted {
            names.append(member.name)
        }
        if names.isEmpty {
            for msg in board.messages where !msg.agent.isEmpty && seen.insert(msg.agent).inserted {
                names.append(msg.agent)
            }
        }
        return names
    }

    private var channels: [SwarmChannel] {
        SwarmFormatting.visibleChannels(board.channels)
    }

    var body: some View {
        filterSection
        if let statusHint, !statusHint.isEmpty {
            Section {
                Text(statusHint).font(.footnote).foregroundStyle(.secondary)
            }
        }
        if board.omitted > 0 {
            Section {
                Button(action: onLoadEarlier) {
                    HStack {
                        Spacer()
                        if loadingEarlier {
                            ProgressView()
                        } else {
                            Text("加载更早的 \(board.omitted) 条消息")
                        }
                        Spacer()
                    }
                }
                .disabled(loadingEarlier)
            }
        }
        messagesSection
    }

    private var filterSection: some View {
        Section {
            HStack(spacing: 8) {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        filterPill(title: String(localized: "全部"), selected: memberFilter.isEmpty) {
                            onSelectMember("")
                        }
                        ForEach(memberChoices, id: \.self) { name in
                            let selected = memberFilter.caseInsensitiveCompare(name) == .orderedSame
                            filterPill(title: name, selected: selected) {
                                onSelectMember(selected ? "" : name)
                            }
                        }
                    }
                }
                Button(action: onToggleFollow) {
                    Image(systemName: followingLatest ? "arrow.down.circle.fill" : "arrow.down.circle")
                        .foregroundStyle(followingLatest ? Color.accentColor : Color.secondary)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("跟随最新")
            }
            if !channels.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(channels) { channel in
                            let selected = channelFilter.caseInsensitiveCompare(channel.name) == .orderedSame
                            filterPill(title: "#\(channel.name)", selected: selected) {
                                onSelectChannel(selected ? "" : channel.name)
                            }
                        }
                    }
                }
            }
        }
    }

    private var messagesSection: some View {
        Section {
            if messages.isEmpty {
                if !board.loaded {
                    LoadingRow()
                } else if !memberFilter.isEmpty || !channelFilter.isEmpty {
                    Text("当前筛选条件下暂无消息").foregroundStyle(.secondary)
                } else {
                    Text("暂无消息").foregroundStyle(.secondary)
                }
            }
            ForEach(messages) { msg in
                SwarmPostRow(
                    msg: msg,
                    highlighted: highlightedSeq == msg.seq,
                    onLocateSeq: onLocateSeq)
                    .id("swarm-msg-\(msg.seq)")
            }
        }
    }

    private func filterPill(title: String, selected: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title)
                .font(.caption)
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(selected ? Color.accentColor.opacity(0.18) : Color.secondary.opacity(0.12), in: Capsule())
                .foregroundStyle(selected ? Color.accentColor : Color.primary)
        }
        .buttonStyle(.plain)
    }
}

private struct SwarmPostRow: View {
    let msg: SwarmMessage
    let highlighted: Bool
    let onLocateSeq: (Int) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Text("#\(msg.seq)")
                    .font(.caption.monospacedDigit().weight(.semibold))
                    .foregroundStyle(.secondary)
                Text(msg.agent)
                    .font(.subheadline.weight(.semibold))
                if !msg.channel.isEmpty, msg.channel.caseInsensitiveCompare("main") != .orderedSame {
                    Text("#\(msg.channel)")
                        .font(.caption2)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(.quaternary, in: Capsule())
                }
                Spacer(minLength: 4)
                if !msg.time.isEmpty {
                    Text(SwarmFormatting.shortTime(msg.time))
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(.secondary)
                }
            }
            if !msg.recipientsText.isEmpty {
                Text(msg.recipientsText)
                    .font(.caption)
                    .foregroundStyle(Color.accentColor)
            }
            if !msg.text.isEmpty {
                Text(msg.text)
                    .font(.callout)
                    .textSelection(.enabled)
            }
            if !msg.seqRefs.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(msg.seqRefs, id: \.self) { ref in
                            Button("#\(ref)") { onLocateSeq(ref) }
                                .font(.caption.monospacedDigit())
                                .buttonStyle(.bordered)
                                .controlSize(.mini)
                        }
                    }
                }
            }
        }
        .padding(.vertical, 4)
        .listRowBackground(highlighted ? Color.accentColor.opacity(0.12) : nil)
    }
}
