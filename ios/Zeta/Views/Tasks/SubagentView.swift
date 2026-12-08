import SwiftUI

/// 子代理页（同手机版 SubagentScreen、桌面版 subagent.go），样子照手机版：头一组是说明、状态、用时、子代理类型、模型、思考强度、
/// 工具调用、所属对话（知道的才列），在跑时最后是停止；下面是出错的原因、交给它的指令（长的先露 5 行，点了展开）和它的步骤，
/// 步骤和聊天里的条目一样画。用时、停止和出错的原因取自它在后台任务清单里的那一项；核心的第一份还没到时，说明、类型、指令由中枢先用那一项的垫上。
struct SubagentView: View {
    @Environment(AppModel.self) private var model
    let toolUseID: String
    /// 回到所属对话：关掉任务面板；从对话条目里直接打开时为 nil。
    var openChat: (() -> Void)?

    @State private var page: SubagentPage?
    @State private var failed = ""
    @State private var promptOpen = false

    /// 它在后台任务清单里的那一项；不在清单里时没有。
    private var task: TaskInfo? {
        model.state.foregroundChat()?.tasks.first {
            $0.kind == "agent" && ($0.toolUseID == toolUseID || $0.id == toolUseID)
        }
    }

    private var errorText: String {
        if let error = page?.error, !error.isEmpty { return error }
        if let error = task?.error, !error.isEmpty { return error }
        if task?.state == "failed", let summary = task?.summary, !summary.isEmpty { return summary }
        return ""
    }

    private var title: String {
        if let text = page?.meta?.description, !text.isEmpty { return text }
        return String(localized: "子代理")
    }

    private var agentType: String { page?.meta?.agentType ?? "" }

    private var prompt: String { page?.prompt ?? "" }

    var body: some View {
        List {
            overview
            if !errorText.isEmpty {
                Section("出错") { Text(errorText).foregroundStyle(.red).textSelection(.enabled) }
            }
            if !prompt.isEmpty {
                Section("委派指令") {
                    Text(prompt)
                        .font(.callout)
                        .lineLimit(promptOpen ? nil : 5)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .contentShape(.rect)
                        .onTapGesture { promptOpen.toggle() }
                }
            }
            Section("步骤") {
                if let page, !page.items.isEmpty {
                    ForEach(page.items) { ItemView(item: $0, subagentID: toolUseID) }
                    if page.running {
                        ProgressView().frame(maxWidth: .infinity)
                    }
                } else {
                    Text(noSteps).foregroundStyle(.secondary)
                }
            }
        }
        .navigationTitle("子代理")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { model.perform("watch", ["kind": "subagent", "id": toolUseID, "on": true]) }
        .onDisappear { model.perform("watch", ["kind": "subagent", "id": toolUseID, "on": false]) }
        .task(id: model.revision) { await load() }
    }

    /// 头一组：说明、状态、用时、子代理类型、模型、思考强度、工具调用、所属对话（知道的才列），在跑时最后是停止。
    private var overview: some View {
        Section {
            Text(title).font(.headline)
            LabeledContent("状态") { Text(stateText).foregroundStyle(stateColor) }
            if let task { TaskElapsedRow(task: task) }
            facts
            if let openChat {
                Button(action: openChat) {
                    chatRow(model.state.foregroundChat()?.title ?? "")
                }
                .foregroundStyle(.primary)
            } else if let chatTitle = model.state.foregroundChat()?.title, !chatTitle.isEmpty {
                chatRow(chatTitle)
            }
            if let task, task.running { StopTaskButton(task: task) }
        }
    }

    @ViewBuilder private func chatRow(_ title: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text("所属对话").font(.caption).foregroundStyle(.secondary)
            Text(title.singleLine).lineLimit(2)
        }
    }

    /// 子代理类型、模型、思考强度、工具调用几行，知道的才列。
    @ViewBuilder private var facts: some View {
        if !agentType.isEmpty { LabeledContent("子代理类型") { Text(agentType).lineLimit(1) } }
        if let used = page?.modelName.nonEmpty ?? page?.meta?.model, !used.isEmpty {
            LabeledContent("模型") { Text(used).lineLimit(1) }
        }
        if let effort = page?.meta?.effort, !effort.isEmpty {
            LabeledContent("思考强度", value: ConfigLabels.effort(effort))
        }
        if let page, page.toolUses > 0 {
            LabeledContent("工具调用") { Text(page.toolUses, format: .number) }
        }
    }

    /// 状态的颜色：在跑是主题色，失败红色，完成和别的不另上色；协同工作板成员沿用看板状态色。
    private var stateColor: Color {
        if let swarmText = page?.swarmStatusText, !swarmText.isEmpty {
            switch page?.state ?? "" {
            case "running": return .accentColor
            case "failed": return .red
            default: return .secondary
            }
        }
        switch page?.state ?? "" {
        case "running": return .accentColor
        case "failed", "read_failed": return .red
        default: return .secondary
        }
    }

    private var stateText: String {
        if let swarmText = page?.swarmStatusText, !swarmText.isEmpty {
            return swarmText
        }
        switch page?.state ?? "" {
        case "running": return String(localized: "运行中")
        case "waiting": return String(localized: "等待中")
        case "completed": return String(localized: "已完成")
        case "failed": return String(localized: "失败")
        case "stopped": return String(localized: "已停止")
        case "killed": return String(localized: "已终止")
        case "missing": return String(localized: "暂无记录")
        case "read_failed": return String(localized: "读取失败")
        case "loading", "": return String(localized: "正在读取")
        default: return String(localized: "未完成")
        }
    }

    private var noSteps: String {
        if !failed.isEmpty { return String(localized: "无法监听：\(failed)") }
        switch page?.state ?? "" {
        case "missing": return String(localized: "记录文件尚未生成")
        case "read_failed": return page?.failure ?? ""
        case "loading", "": return String(localized: "正在读取")
        default: return String(localized: "暂无步骤")
        }
    }

    private func load() async {
        do {
            let next = try await model.request("subagent", ["tool_use_id": toolUseID], as: SubagentPage.self)
            if next.rev != page?.rev || page == nil { page = next }
            failed = ""
        } catch {
            failed = error.localizedDescription
        }
    }
}
