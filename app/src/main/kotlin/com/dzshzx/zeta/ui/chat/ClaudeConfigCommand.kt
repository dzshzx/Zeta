package com.dzshzx.zeta.ui.chat

/** 中枢识别出的本地设置命令跳转目标（对应 `hub/chat.ConfigCommand` / `PermissionsCommand`）。 */
enum class ClaudeConfigCommand(val commandName: String) {
    Config("config"),
    Permissions("permissions");

    companion object {
        internal fun fromHubName(raw: String): ClaudeConfigCommand? = entries.firstOrNull {
            it.commandName == raw
        }
    }
}
