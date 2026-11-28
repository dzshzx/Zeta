import Foundation

// 聊天页对话的 MCP 服务器面板（核心桥的 chat.mcp_*，类型是 helper/coreapi 的 MCPServer、MCPStatus、MCPLogin）。
// 和配置页的 McpServer、McpStatus（config.mcp.*，读写配置文件）不是一回事：这里是这个对话的进程连着的。

struct ConvMcpServer: Decodable, Sendable, Identifiable {
    let name: String
    /// Claude Code 原值：connected、failed、needs-auth、pending、disabled。
    let status: String
    let error: String?
    let transport: String?
    let scope: String?
    let tools: [String]?

    var id: String { name }
    /// Zeta 自己挂的（transport 为 sdk），不给操作。
    var builtIn: Bool { transport == "sdk" }
}

struct ConvMcpStatus: Decodable, Sendable {
    let servers: [ConvMcpServer]?
}

struct ConvMcpLogin: Decodable, Sendable {
    let authURL: String
    let callbackExpected: Bool
    let servers: [ConvMcpServer]?

    enum CodingKeys: String, CodingKey {
        case servers
        case authURL = "auth_url"
        case callbackExpected = "callback_expected"
    }
}
