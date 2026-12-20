package com.dzshzx.zeta.core.harness

/** 手机工具服务器（`zeta-phone-use`）的工具名规则：`mcp__zeta-phone-use__工具`（服务器名里字母、数字、_、- 以外的字符换成 `_`）。 */
object McpNames {
    fun server(name: String): String = "mcp__" + name.replace(Regex("[^a-zA-Z0-9_-]"), "_")

    fun tool(server: String, tool: String): String = server(server) + "__" + tool
}
