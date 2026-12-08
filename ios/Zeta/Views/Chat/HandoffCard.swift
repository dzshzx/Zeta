import SwiftUI

/// 会话正在别处运行时换掉输入栏的卡片（同桌面版 handoff.go、手机版 ExternalSessionNotice.kt）：
/// 标题、说明与按钮文案由中枢按界面语言统一算出（chat.handoff），闲着时一键接过来（handover）。
/// 接过来、或那边自己退出以后核心解开 blocked，卡片收起。
struct HandoffCardView: View {
    @Environment(AppModel.self) private var model
    let chat: ChatState

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(titleText).font(.headline)
            Text(summaryText)
                .font(.footnote)
                .foregroundStyle(.secondary)
                .textSelection(.enabled)
            Button(buttonText) { model.perform("handover") }
                .buttonStyle(.glassProminent)
                .disabled(chat.handoff?.enabled != true)
                .padding(.top, 4)
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .glassEffect(.regular, in: .zetaRect(ZetaCorner.panel))
    }

    private var titleText: String {
        if let text = chat.handoff?.title, !text.isEmpty { return text }
        return String(localized: "对话正在别处运行")
    }

    private var summaryText: String {
        if let text = chat.handoff?.summary, !text.isEmpty { return text }
        if let problem = chat.handoffProblem, !problem.isEmpty { return problem }
        return String(localized: "正在查询运行状态。")
    }

    private var buttonText: String {
        if let text = chat.handoff?.button, !text.isEmpty { return text }
        return String(localized: "接管对话")
    }
}
