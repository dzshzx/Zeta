package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.Harnesses
import kotlinx.serialization.Serializable

@Serializable
enum class HarnessConfigCommand(val commandName: String) {
    Config("config"),
    Mcp("mcp"),
    Permissions("permissions");

    companion object {
        internal fun fromHubName(raw: String): HarnessConfigCommand? = entries.firstOrNull {
            it.commandName == raw
        }

        /** 仅在中枢未挂载或 RPC 失败时兜底，避免 `/config`、`/mcp` 与 `/permissions` 误发给远端 CLI。 */
        internal fun fallback(text: String, harness: String): HarnessConfigCommand? =
            when (text.trim()) {
                "/${Config.commandName}" -> Config
                "/${Mcp.commandName}" -> Mcp
                "/${Permissions.commandName}" ->
                    Permissions.takeIf {
                        Harnesses.desc(Harnesses.resolveOrDefault(harness)).caps.permissionRules
                    }
                else -> null
            }
    }
}
