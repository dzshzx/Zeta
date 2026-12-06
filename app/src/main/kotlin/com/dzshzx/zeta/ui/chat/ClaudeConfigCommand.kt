package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.i18n.Strings

/** 裸命令打开 Zeta 的现有页面；带参数的命令仍交给 CLI。 */
enum class ClaudeConfigCommand(val commandName: String) {
    Config("config"),
    Permissions("permissions");

    private fun description(harness: String): String =
        when (this) {
            Config -> Strings.settingsHostClaudeConfig(Harnesses.title(harness))
            Permissions -> Strings.settingsHostToolPermissions()
        }

    companion object {
        internal fun availableFor(harness: String): List<ClaudeConfigCommand> = entries.filter {
            it != Permissions || Harnesses.desc(harness).caps.permissionRules
        }

        internal fun from(text: String, harness: String = Harnesses.DEFAULT): ClaudeConfigCommand? {
            val command = text.trim()
            return availableFor(harness).firstOrNull { command == "/${it.commandName}" }
        }

        internal fun suggestions(
            commands: List<SlashCommand>,
            enabled: Boolean,
            harness: String = Harnesses.DEFAULT,
        ): List<SlashCommand> {
            if (!enabled) return commands
            val local = availableFor(harness)
            val native = commands.filterNot { command ->
                local.any { it.commandName.equals(command.name, ignoreCase = true) }
            }
            return native + local.map { SlashCommand(it.commandName, it.description(harness), "") }
        }
    }
}
