package com.dzshzx.zeta.core.claude

/**
 * 手机工具服务器（`zeta-phone-use`）的工具在 Claude Code 里的名字：`mcp__zeta-phone-use__工具`（服务器名里字母、数字、_、- 以外的字符换成
 * _）。只管手机工具：定时任务给它写放行规则、工具权限页找它的规则时用；别的 MCP 服务器（含账号的连接器）的名字由核心给（helper/claudecfg 的 McpServerName）。
 */
object McpNames {
    fun server(name: String): String = "mcp__" + name.replace(Regex("[^a-zA-Z0-9_-]"), "_")

    fun tool(server: String, tool: String): String = server(server) + "__" + tool
}
