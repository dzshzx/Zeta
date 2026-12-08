package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.Harnesses

/** 中枢识别出的本地设置命令跳转目标（对应 `hub/chat.ConfigCommand` / `PermissionsCommand`）。 */
enum class ClaudeConfigCommand(val commandName: String) {
    Config("config"),
    Permissions("permissions");

    companion object {
        internal fun fromHubName(raw: String): ClaudeConfigCommand? = entries.firstOrNull {
            it.commandName == raw
        }

        /** 仅在中枢未挂载或 RPC 失败时兜底，避免 `/config` 与 `/permissions` 误发给远端 CLI。 */
        internal fun fallback(text: String, harness: String): ClaudeConfigCommand? =
            when (text.trim()) {
                "/${Config.commandName}" -> Config
                "/${Permissions.commandName}" ->
                    Permissions.takeIf { Harnesses.desc(harness).caps.permissionRules }
                else -> null
            }
    }
}
