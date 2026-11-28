import SwiftUI
import UIKit

/// 聊天页「更多」里的「MCP 服务器」（只在 Claude Code 对话里）：这个对话的进程连着的服务器，开关、重连、登录只对这个对话生效，
/// 不改配置文件（核心桥的 chat.mcp_*）。点「登录」后在同一个弹层里换成登录视图。核心答的出错照原样显示在面板里。
struct McpPanelSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.openURL) private var openURL

    @State private var servers: [ConvMcpServer]?
    @State private var loading = false
    /// 读列表没成的原因，显示在列表上方。
    @State private var problem = ""
    /// 正在操作的那一行；有时别的操作都禁用。
    @State private var working: String?
    /// 操作没成的原因，显示在那一行下面。
    @State private var rowProblems: [String: String] = [:]
    @State private var login: McpLoginStep?

    var body: some View {
        NavigationStack {
            Group {
                if let login {
                    McpLoginView(step: login, back: { self.login = nil }, done: finishLogin, refresh: refreshAfterLogin)
                } else {
                    list
                }
            }
        }
        .presentationDetents([.medium, .large])
        .task { await load() }
    }

    private var list: some View {
        List {
            Section {
                Text("只对这个对话生效；要长期增删服务器去「设置 → 设备 → Claude Code 配置 → MCP 服务器」。")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                if !problem.isEmpty {
                    Text(problem).font(.footnote).foregroundStyle(.red)
                }
            }
            content
        }
        .navigationTitle("MCP 服务器")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("刷新") { Task { await load() } }
                    .disabled(loading || working != nil)
            }
        }
    }

    @ViewBuilder
    private var content: some View {
        if loading && servers == nil {
            Section { LoadingRow() }
        } else if let servers {
            if servers.isEmpty {
                Section { Text("这个对话没有连着 MCP 服务器").foregroundStyle(.secondary) }
            }
            let own = servers.filter { !$0.builtIn }
            let builtIn = servers.filter(\.builtIn)
            if !own.isEmpty {
                Section { ForEach(own) { row($0) } }
            }
            if !builtIn.isEmpty {
                Section { ForEach(builtIn) { row($0) } }
            }
        }
    }

    private func row(_ server: ConvMcpServer) -> some View {
        McpServerRow(
            server: server, problem: rowProblems[server.name], working: working == server.name,
            locked: working != nil || loading, act: { act(server, $0) })
    }

    private func load() async {
        loading = true
        defer { loading = false }
        do {
            let status = try await model.request("chat.mcp_status", as: ConvMcpStatus.self)
            servers = status.servers ?? []
            problem = ""
            rowProblems = [:]
        } catch {
            problem = error.localizedDescription
        }
    }

    private func act(_ server: ConvMcpServer, _ action: McpAction) {
        let name = server.name
        working = name
        rowProblems[name] = nil
        Task {
            defer { working = nil }
            do {
                if case .login = action {
                    try await startLogin(name)
                    return
                }
                let (method, params) = action.request(name)
                let status = try await model.request(method, params, as: ConvMcpStatus.self)
                servers = status.servers ?? []
            } catch {
                rowProblems[name] = error.localizedDescription
            }
        }
    }

    /// 要登录时打开浏览器、换成登录视图；不用登录时核心已经重连好，换上返回的状态。
    private func startLogin(_ name: String) async throws {
        let answer = try await model.request("chat.mcp_login", ["name": name], as: ConvMcpLogin.self)
        guard !answer.authURL.isEmpty else {
            if let next = answer.servers { servers = next }
            return
        }
        if let url = URL(string: answer.authURL) { openURL(url) }
        login = McpLoginStep(name: name, authURL: answer.authURL, callbackExpected: answer.callbackExpected)
    }

    private func finishLogin(_ next: [ConvMcpServer]) {
        servers = next
        login = nil
    }

    private func refreshAfterLogin() {
        login = nil
        Task { await load() }
    }
}

/// 一行右边能做的事。
enum McpAction {
    case toggle(Bool), reconnect, login, logout

    func request(_ name: String) -> (String, [String: any Sendable]) {
        switch self {
        case .toggle(let enabled): ("chat.mcp_toggle", ["name": name, "enabled": enabled])
        case .reconnect: ("chat.mcp_reconnect", ["name": name])
        case .login: ("chat.mcp_login", ["name": name])
        case .logout: ("chat.mcp_logout", ["name": name])
        }
    }
}

/// 一台服务器：状态点、名字、下一行小字，右边按状态一个操作（Zeta 自己挂的不给操作）。
private struct McpServerRow: View {
    let server: ConvMcpServer
    let problem: String?
    let working: Bool
    let locked: Bool
    let act: (McpAction) -> Void

    var body: some View {
        HStack(spacing: 12) {
            Circle().fill(dotColor).frame(width: 8, height: 8)
            VStack(alignment: .leading, spacing: 2) {
                Text(server.name).font(.body.weight(.medium))
                Text(subtitle)
                    .font(.caption)
                    .foregroundStyle(server.status == "failed" ? Color.red : Color.secondary)
                    .lineLimit(4)
                if let problem, !problem.isEmpty {
                    Text(problem).font(.caption).foregroundStyle(.red)
                }
            }
            Spacer(minLength: 8)
            if working {
                ProgressView()
            } else if !server.builtIn {
                action.disabled(locked)
            }
        }
        .contextMenu {
            if canLogout {
                Button("退出登录", systemImage: "rectangle.portrait.and.arrow.right") { act(.logout) }
                    .disabled(locked)
            }
        }
    }

    /// 退出登录只给连着的远程服务器（http、sse）。
    private var canLogout: Bool {
        !server.builtIn && server.status == "connected" && ["http", "sse"].contains(server.transport ?? "")
    }

    @ViewBuilder
    private var action: some View {
        switch server.status {
        case "connected", "disabled":
            Toggle("启用", isOn: Binding(get: { server.status == "connected" }, set: { act(.toggle($0)) }))
                .labelsHidden()
        case "needs-auth":
            Button("登录") { act(.login) }
                .buttonStyle(.borderedProminent)
                .controlSize(.small)
        case "failed":
            Button("重连") { act(.reconnect) }
                .buttonStyle(.bordered)
                .controlSize(.small)
        default:
            EmptyView()
        }
    }

    private var dotColor: Color {
        switch server.status {
        case "connected": .green
        case "needs-auth": .orange
        case "failed": .red
        default: .gray
        }
    }

    private var subtitle: String {
        if server.builtIn {
            return [McpPanelLabels.status(server), String(localized: "Zeta 提供")].joined(separator: " · ")
        }
        if server.status == "failed", let error = server.error, !error.isEmpty {
            return error
        }
        var parts = [McpPanelLabels.status(server)]
        if server.status == "needs-auth" {
            parts.append(McpLabels.type(server.transport ?? ""))
        } else if server.status != "pending" {
            parts.append(McpPanelLabels.scope(server.scope ?? ""))
        }
        return parts.filter { !$0.isEmpty }.joined(separator: " · ")
    }
}

enum McpPanelLabels {
    /// 配置在哪一级，叫法同另两端的 MCP 面板（配置页的 McpLabels.scope 是那一页自己的说法）；认不得的照原值。
    static func scope(_ scope: String) -> String {
        switch scope {
        case "user": String(localized: "用户级")
        case "project": String(localized: "项目级")
        case "local": String(localized: "仅此项目")
        case "claudeai": String(localized: "claude.ai 连接器")
        default: scope
        }
    }

    static func status(_ server: ConvMcpServer) -> String {
        switch server.status {
        case "connected": String(localized: "已连接 · \(server.tools?.count ?? 0) 个工具")
        case "disabled": String(localized: "已关闭")
        case "needs-auth": String(localized: "需要登录")
        case "failed": String(localized: "出错")
        case "pending": String(localized: "连接中")
        default: server.status
        }
    }
}

/// 登录视图要的：服务器、登录网址、登录后要不要粘贴浏览器最后的网址（claude.ai 连接器不要）。
struct McpLoginStep {
    let name: String
    let authURL: String
    let callbackExpected: Bool
}

/// 登录视图：说明三步、再次打开和复制登录网址、粘贴回调网址后提交；出错留在这里能重新粘贴。
private struct McpLoginView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.openURL) private var openURL
    let step: McpLoginStep
    let back: () -> Void
    let done: ([ConvMcpServer]) -> Void
    let refresh: () -> Void

    @State private var callback = ""
    @State private var submitting = false
    @State private var problem = ""

    var body: some View {
        List {
            if step.callbackExpected {
                Section {
                    numbered(1, "已在浏览器打开登录页（没打开就点下面的按钮）")
                    numbered(2, "登录并同意授权")
                    numbered(3, "浏览器会跳到 localhost 开头的网址，显示打不开也没关系，复制地址栏里的整段网址粘贴到这里")
                    links
                }
                Section {
                    TextField("粘贴浏览器地址栏里的网址", text: $callback, axis: .vertical)
                        .lineLimit(1...4)
                        .font(.footnote.monospaced())
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.URL)
                        .submitLabel(.done)
                    if !problem.isEmpty {
                        Text(problem).font(.footnote).foregroundStyle(.red)
                    }
                    Button(action: submit) {
                        HStack {
                            Spacer()
                            if submitting { ProgressView() } else { Text("提交") }
                            Spacer()
                        }
                    }
                    .disabled(blank || submitting)
                }
            } else {
                Section {
                    Text("在浏览器里登录完成后，回来点刷新")
                    links
                }
                Section {
                    Button("刷新", action: refresh)
                }
            }
        }
        .navigationTitle(String(localized: "登录 \(step.name)"))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button("取消", action: back).disabled(submitting)
            }
        }
    }

    private var blank: Bool { callback.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    private func numbered(_ index: Int, _ text: LocalizedStringKey) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Text(verbatim: "\(index).").monospacedDigit()
            Text(text)
        }
        .font(.subheadline)
    }

    private var links: some View {
        HStack(spacing: 8) {
            Button("再次打开登录页") {
                if let url = URL(string: step.authURL) { openURL(url) }
            }
            if step.callbackExpected {
                Button("复制登录网址") { UIPasteboard.general.string = step.authURL }
            }
        }
        .buttonStyle(.bordered)
        .controlSize(.small)
    }

    private func submit() {
        let url = callback.trimmingCharacters(in: .whitespacesAndNewlines)
        submitting = true
        problem = ""
        Task {
            defer { submitting = false }
            do {
                let status = try await model.request(
                    "chat.mcp_login_callback", ["name": step.name, "callback_url": url], as: ConvMcpStatus.self)
                done(status.servers ?? [])
            } catch {
                problem = error.localizedDescription
            }
        }
    }
}
