import SwiftUI

/// 聊天页：条目从上往下，滚动停在最新的；底下是等你回应的确认（有时）和输入栏，都浮在内容上面。
struct ChatView: View {
    @Environment(AppModel.self) private var model
    @State private var mcpShown = false
    @State private var artifactsShown = false
    @State private var confirmingEnd = false

    var body: some View {
        if let chat = model.state.foregroundChat() {
            content(chat)
                .navigationTitle(chat.title)
                .navigationSubtitle(subtitle(chat))
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    let artifacts = chat.artifacts ?? []
                    let link = chat.sessionLink ?? ""
                    let canEnd = chat.process || chat.blocked
                    // MCP 服务器面板只有描述里有 mcp_panel 的工具有；对话产物有了才列出来；复制对话链接要有会话号，空白新对话没有
                    let mcpPanel = model.harness(chat.harness, on: chat.backend).caps.mcpPanel
                    if canEnd || mcpPanel || !artifacts.isEmpty || !link.isEmpty {
                        ToolbarItem(placement: .primaryAction) {
                            Menu("更多", systemImage: "ellipsis.circle") {
                                if canEnd {
                                    Button("结束对话", systemImage: "stop.circle", role: .destructive) {
                                        if chat.endNeedsConfirm {
                                            confirmingEnd = true
                                        } else {
                                            model.perform("chat.end")
                                        }
                                    }
                                }
                                if mcpPanel {
                                    Button("MCP 服务器", systemImage: "server.rack") { mcpShown = true }
                                        .disabled(!chat.connected || chat.blocked)
                                }
                                if !artifacts.isEmpty {
                                    Button("产物 (\(artifacts.count))", systemImage: "folder") { artifactsShown = true }
                                }
                                if !link.isEmpty {
                                    Button("复制对话链接", systemImage: "link") { UIPasteboard.general.string = link }
                                }
                            }
                        }
                    }
                }
                .confirmationDialog("结束这个对话？", isPresented: $confirmingEnd, titleVisibility: .visible) {
                    Button("结束", role: .destructive) { model.perform("chat.end") }
                } message: {
                    if chat.blocked, let endSummary = chat.handoff?.endSummary, !endSummary.isEmpty {
                        Text(endSummary)
                    } else if chat.blocked {
                        Text("该对话正在别处运行，结束会停止对应进程并中断正在进行的操作。对话内容会保留，之后可从历史对话继续。")
                    } else {
                        Text("该对话仍在进行（正在回答、等待确认或有后台任务），结束会一并停止。对话内容会保留，之后可从历史对话继续。")
                    }
                }
                .sheet(isPresented: $mcpShown) { McpPanelSheet() }
                .sheet(isPresented: $artifactsShown) { ArtifactsSheet(artifacts: chat.artifacts ?? []) }
        }
    }

    private func subtitle(_ chat: ChatState) -> String {
        let tool = model.harness(chat.harness, on: chat.backend).names.title
        return [chat.device, tool, chat.cwd].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func isOff(_ chat: ChatState) -> Bool {
        chat.off == true || model.state.devices.first { $0.id == chat.backend }?.off == true
    }

    @ViewBuilder
    private func content(_ chat: ChatState) -> some View {
        ChatList(chat: chat)
            .overlay {
                if isOff(chat) {
                    ContentUnavailableView {
                        Label("「\(chat.device)」已断开", systemImage: "wifi.slash")
                    } description: {
                        Text("Zeta 当前未连接该设备，设备上的对话仍会继续运行。重新连接后可继续查看。")
                    } actions: {
                        Button("重新连接") { model.perform("connect", ["id": chat.backend, "on": true]) }
                            .buttonStyle(.glassProminent)
                    }
                } else if chat.opening {
                    ProgressView("正在打开")
                } else if !chat.problem.isEmpty {
                    ContentUnavailableView(
                        "无法打开此对话", systemImage: "exclamationmark.triangle", description: Text(chat.problem))
                }
            }
            .safeAreaInset(edge: .bottom) {
                if !isOff(chat) {
                    bottomBar(chat)
                }
            }
    }

    /// 浮在底部的：连接的问题、别处运行、等你回应的确认、输入栏。
    private func bottomBar(_ chat: ChatState) -> some View {
        VStack(spacing: 10) {
            if !chat.linkProblem.isEmpty {
                Banner(text: Text(chat.linkProblem), icon: "wifi.exclamationmark")
            }
            if chat.blocked {
                HandoffCardView(chat: chat)
            }
            ChatTaskBar(chat: chat)
            if let prompt = chat.prompts.first {
                PromptCard(prompt: prompt)
                    .id(prompt.requestID)
            }
            ComposerView(chat: chat) {
                confirmingEnd = true
            }
        }
        .padding(.horizontal)
        .padding(.bottom, 8)
    }
}

/// 一行灰色的小字提示，带图标（连接的问题、别处运行、会话列表读不成）。
struct Banner: View {
    let text: Text
    let icon: String

    var body: some View {
        Label { text } icon: { Image(systemName: icon) }
            .font(.footnote)
            .foregroundStyle(.secondary)
    }
}
