import Foundation

/// 对话工具（Claude Code 或 Antigravity CLI）。
enum Harness {
    static let claude = "claude"
    static let agy = "agy"
    static let all = [claude, agy]

    static func name(_ value: String) -> String {
        value == agy ? "Antigravity" : "Claude Code"
    }
}

/// 子代理可用工具的叫法（AgentsView）：Antigravity CLI 内置工具的中文名，MCP 工具写成「服务器 · 工具」。
/// 聊天里工具调用的样子由核心下发（Step、Prompt 的 icon、title），不用这里。
enum ToolLabels {
    static func title(_ name: String) -> String {
        if let label = agyTitles[name] { return label }
        if name.hasPrefix("mcp__") {
            let parts = name.dropFirst(5).split(separator: "__", maxSplits: 1)
            if parts.count == 2 { return "\(parts[0]) · \(parts[1])" }
        }
        return name
    }

    private static var agyTitles: [String: String] {
        [
            "run_command": String(localized: "运行命令"),
            "read_file": String(localized: "读取文件"),
            "view_file": String(localized: "读取文件"),
            "view_file_outline": String(localized: "查看大纲"),
            "view_code_item": String(localized: "查看符号"),
            "edit_file": String(localized: "编辑文件"),
            "replace_file_content": String(localized: "编辑文件"),
            "multi_replace_file_content": String(localized: "编辑文件"),
            "write_file": String(localized: "写入文件"),
            "write_to_file": String(localized: "写入文件"),
            "grep_search": String(localized: "搜索内容"),
            "find_by_name": String(localized: "查找文件"),
            "list_dir": String(localized: "列出目录"),
            "search_web": String(localized: "网页搜索"),
            "read_url_content": String(localized: "读取网页"),
            "invoke_subagent": String(localized: "调用子代理"),
            "define_subagent": String(localized: "定义子代理"),
            "manage_subagents": String(localized: "管理子代理"),
            "send_message": String(localized: "发送消息"),
            "ask_question": String(localized: "提问"),
            "exit_plan_mode": String(localized: "提交计划"),
            "swarm": String(localized: "多代理协作"),
            "update_steps": String(localized: "更新步骤"),
            "manage_task": String(localized: "管理任务"),
            "command_status": String(localized: "命令状态"),
            "schedule": String(localized: "定时计划"),
            "run_workflow": String(localized: "运行工作流"),
            "call_mcp_tool": String(localized: "MCP 工具"),
            "list_resources": String(localized: "列出资源"),
            "read_resource": String(localized: "读取资源")
        ]
    }
}
