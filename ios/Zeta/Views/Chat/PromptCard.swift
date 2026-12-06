import SwiftUI
import UIKit

/// 等你回应的请求，在输入栏上面（同桌面版 prompts.go、手机版 PromptSheet.kt、ElicitationSheet.kt）：工具确认、计划审批、
/// Claude 的提问、MCP 服务器的表单或网址。回应的格式是 helper/prompt 的 Reply；MCP 的经核心桥的 elicit。
/// 只有明确点按钮才算回应。后台子代理发起的，上面写「来自子代理：说明」。
struct PromptCard: View {
    @Environment(AppModel.self) private var model
    let prompt: Prompt

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let agent = prompt.agentLabel, !agent.isEmpty {
                Label("来自子代理：\(agent)", systemImage: "person.2")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            if !prompt.isPermission {
                ElicitPrompt(prompt: prompt)
            } else if let questions = prompt.questions, !questions.isEmpty {
                QuestionsPrompt(
                    questions: questions,
                    noClarify: prompt.noClarify == true,
                    answer: answer
                )
            } else if prompt.isPlan == true {
                PlanPrompt(prompt: prompt, answer: answer)
            } else {
                ToolPrompt(prompt: prompt, answer: answer)
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .glassEffect(.regular, in: .rect(cornerRadius: 24))
    }

    private func answer(_ reply: [String: any Sendable]) {
        model.perform("answer", ["request_id": prompt.requestID, "reply": reply])
    }
}

/// 一段等宽的原文（命令、参数、预览），太长时在框里滚动。
struct DetailBlock: View {
    let text: String

    var body: some View {
        ScrollView {
            Text(text)
                .font(.footnote.monospaced())
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(8)
        }
        .frame(maxHeight: 160)
        .fixedSize(horizontal: false, vertical: true)
        .background(.fill.tertiary, in: .rect(cornerRadius: 12))
    }
}

/// 工具调用展开后的详情（命令、整份参数、Write 的整个文件）：不随推送下发，出现时经 tool.detail 按步骤或确认请求里的
/// 名字和参数取，按界面语言出好（docs/core.md「工具调用的样子」）；没有详情时不占地方。
struct ToolDetailBlock: View {
    @Environment(AppModel.self) private var model
    let name: String
    let input: JSONValue?
    @State private var text: String?

    var body: some View {
        let query = ToolDetailQuery(name: name, input: input)
        VStack(alignment: .leading, spacing: 0) {
            if let text, !text.isEmpty {
                DetailBlock(text: text)
            } else {
                Color.clear.frame(height: 0)
            }
        }
        .task(id: query) {
            // 参数换了先清掉旧的；取不到（核心没起、出错）时隔一会儿再取，不把失败当成没有详情。任务被换掉后晚到的结果不用
            text = nil
            while !Task.isCancelled {
                if let got = try? await model.request("tool.detail", params: query, as: TextResult.self).text {
                    if !Task.isCancelled { text = got }
                    return
                }
                try? await Task.sleep(for: .seconds(2))
            }
        }
    }
}

/// tool.detail 的参数：步骤的 name、input，或确认请求的 tool_name、input，原样交回。
private struct ToolDetailQuery: Encodable, Hashable, Sendable {
    let name: String
    let input: JSONValue?
}

/// 工具确认：核心给的标题和详情（命令、参数）；Claude Code 给了「以后不再问」的建议时可以勾上；拒绝时可以写理由让 Claude 换个做法。
private struct ToolPrompt: View {
    let prompt: Prompt
    let answer: ([String: any Sendable]) -> Void
    @State private var remember = false
    @State private var feedback = ""

    var body: some View {
        Text("允许 \(prompt.toolLabel)？").font(.headline)
        ToolDetailBlock(name: prompt.toolName ?? "", input: prompt.input)
        if let reason = prompt.reason, !reason.isEmpty {
            Text(reason).font(.footnote).foregroundStyle(.secondary)
        }
        if !(prompt.suggestions ?? []).isEmpty {
            Toggle(isOn: $remember) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("以后不再询问")
                    ForEach(prompt.suggestionLines ?? [], id: \.self) { line in
                        Text(line).font(.caption).foregroundStyle(.secondary)
                    }
                }
            }
            .font(.footnote)
        }
        TextField("拒绝时可说明替代方案", text: $feedback, axis: .vertical)
            .lineLimit(1...4)
            .textFieldStyle(.roundedBorder)
        HStack {
            Button("拒绝", role: .cancel) { answer(["kind": "deny", "feedback": feedback]) }
                .buttonStyle(.glass)
            Spacer()
            Button("允许") { answer(["kind": remember ? "allow_always" : "allow"]) }
                .buttonStyle(.glassProminent)
        }
    }
}

private struct PlanPrompt: View {
    let prompt: Prompt
    let answer: ([String: any Sendable]) -> Void
    @State private var feedback = ""

    var body: some View {
        Text("批准这个计划？").font(.headline)
        ScrollView {
            MarkdownView(text: prompt.input?["plan"]?.string ?? "")
                .font(.footnote)
        }
        .frame(maxHeight: 240)
        TextField("拒绝时可说明修改意见", text: $feedback, axis: .vertical)
            .lineLimit(1...4)
            .textFieldStyle(.roundedBorder)
        HStack {
            Button("不批准") { answer(["kind": "deny", "feedback": feedback]) }
                .buttonStyle(.glass)
                .disabled(feedback.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            Spacer()
            Button("逐项确认") { answer(["kind": "approve_plan", "mode": "default"]) }
                .buttonStyle(.glass)
            Button("批准并自动接受改动") { answer(["kind": "approve_plan", "mode": "acceptEdits"]) }
                .buttonStyle(.glassProminent)
        }
    }
}

/// 一行选项：单选是圆圈，多选是方框；圆圈对齐首行，可选附克制小标签（如「推荐」）。
struct ChoiceRow: View {
    let picked: Bool
    let multi: Bool
    let label: String
    let detail: String
    var badge: String?
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(alignment: .top, spacing: 8) {
                Image(systemName: icon)
                    .foregroundStyle(picked ? Color.accentColor : Color.secondary)
                    .padding(.top, 2)
                VStack(alignment: .leading, spacing: 3) {
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Text(label).font(.subheadline.weight(detail.isEmpty ? .regular : .medium))
                        if let badge, !badge.isEmpty {
                            Text(badge)
                                .font(.caption2.weight(.medium))
                                .foregroundStyle(.secondary)
                                .padding(.horizontal, 6)
                                .padding(.vertical, 2)
                                .background(.fill.tertiary, in: RoundedRectangle(cornerRadius: 4))
                        }
                    }
                    if !detail.isEmpty {
                        Text(detail).font(.caption).foregroundStyle(.secondary)
                    }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
    }

    private var icon: String {
        switch (picked, multi) {
        case (true, true): "checkmark.square.fill"
        case (true, false): "checkmark.circle.fill"
        case (false, true): "square"
        case (false, false): "circle"
        }
    }
}
