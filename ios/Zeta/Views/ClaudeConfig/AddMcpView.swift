import SwiftUI

/// 添加 MCP 服务器（同桌面版 addServerDialog）：HTTP、SSE 填地址和可选的 Bearer Token，命令行的填命令、参数和环境变量。
/// 加到用户配置，所有项目可用；名称、地址、参数与环境变量由核心解析校验。
struct AddMcpView: View {
    let calls: ConfigCalls
    let added: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var type = "http"
    @State private var name = ""
    @State private var url = ""
    @State private var token = ""
    @State private var command = ""
    @State private var args = ""
    @State private var env = ""
    @State private var problem = ""
    @State private var working = false

    var body: some View {
        NavigationStack {
            Form {
                Picker("类型", selection: $type) {
                    Text(verbatim: "HTTP").tag("http")
                    Text(verbatim: "SSE").tag("sse")
                    Text("命令").tag("stdio")
                }
                Section {
                    TextField("名称，例如 github", text: $name)
                    if type == "stdio" {
                        TextField("命令，例如 npx", text: $command)
                        TextField("参数（可选，以空格分隔）", text: $args)
                        TextField("环境变量（可选，每行一个 KEY=VALUE）", text: $env, axis: .vertical)
                            .lineLimit(2...6)
                    } else {
                        TextField("服务器地址 https://", text: $url).keyboardType(.URL)
                        SecureField("Bearer Token（可选）", text: $token)
                    }
                }
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .disabled(working)
                if !problem.isEmpty {
                    Section {
                        Label(problem, systemImage: "exclamationmark.triangle").foregroundStyle(.red)
                    }
                }
            }
            .navigationTitle("添加服务器")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }.disabled(working)
                }
                ToolbarItem(placement: .confirmationAction) {
                    if working { ProgressView() } else { Button("添加") { add() } }
                }
            }
        }
    }

    private var trimmedName: String { name.trimmingCharacters(in: .whitespaces) }

    /// 表单还差什么；没问题时为空（仅做名称/命令判空即时响应，其余解析与校验由核心完成）。
    private var missing: String {
        if trimmedName.isEmpty {
            return String(localized: "请输入名称")
        }
        if type == "stdio", command.trimmingCharacters(in: .whitespaces).isEmpty {
            return String(localized: "请输入要运行的命令")
        }
        return ""
    }

    private func add() {
        problem = missing
        guard problem.isEmpty else { return }
        let method: String
        let params: [String: any Sendable]
        if type == "stdio" {
            method = "config.mcp.addStdio"
            params = [
                "name": trimmedName,
                "command": command.trimmingCharacters(in: .whitespaces),
                "argsText": args,
                "envText": env
            ]
        } else {
            method = "config.mcp.addHttp"
            params = [
                "name": trimmedName,
                "type": type,
                "url": url.trimmingCharacters(in: .whitespaces),
                "token": token.trimmingCharacters(in: .whitespaces)
            ]
        }
        working = true
        Task {
            defer { working = false }
            do {
                try await calls.run(method, params)
                added()
                dismiss()
            } catch {
                problem = error.localizedDescription
            }
        }
    }
}
