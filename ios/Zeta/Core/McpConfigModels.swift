import Foundation

// 设备配置页的 MCP 服务器模型（config.mcp.*，照 helper/coreapi/config.go 的 JSON）。

struct McpServer: Decodable, Sendable, Hashable {
    let name: String
    let scope: String
    let type: String
    let url: String
    let command: String
    @OrEmpty var args: [String]
    @OrEmpty var envKeys: [String]
    @OrEmpty var headerKeys: [String]
    let bearer: Bool
    let authHeader: Bool
    let oauth: Bool
    let shadowedBy: String
    let state: McpState?

    var key: String { scope + "/" + name }
    var target: String { type == "stdio" ? ([command] + args).joined(separator: " ") : url }

    static func == (lhs: McpServer, rhs: McpServer) -> Bool {
        lhs.key == rhs.key && lhs.target == rhs.target && lhs.state == rhs.state
    }
    func hash(into hasher: inout Hasher) { hasher.combine(key) }
}

struct McpState: Decodable, Sendable, Hashable {
    let state: String
    let issue: String
}

/// 账号的连接器：name 是原名，登录等操作用它；label 是核心给的显示名（缺了按空，显示时退回原名）。
struct McpConnector: Decodable, Sendable, Hashable {
    let name: String
    @Zeroed var label = ""
    let state: McpState

    /// 给人看的名字：核心给的显示名，没有时是原名。
    var shownName: String { label.isEmpty ? name : label }
}

struct McpStatus: Decodable, Sendable {
    let servers: [String: McpState]?
    @OrEmpty var connectors: [McpConnector]
}

struct McpTool: Decodable, Sendable, Hashable {
    let name: String
    let description: String
}
