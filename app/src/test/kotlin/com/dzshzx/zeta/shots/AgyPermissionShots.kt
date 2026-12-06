package com.dzshzx.zeta.shots

import androidx.compose.runtime.Composable
import androidx.compose.ui.test.onNodeWithContentDescription
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.conv.AllowAll
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.chat.permissionModeLabel
import com.dzshzx.zeta.ui.chat.permissionModesOf
import com.dzshzx.zeta.ui.settings.HostSettingsScreen
import com.dzshzx.zeta.ui.setup.AgySettingsScreen
import org.junit.Test

/** Antigravity 的权限：聊天页权限菜单（模式四项加本对话全部放行）、设备页的新对话默认、Antigravity 专有设置页。 */
class AgyPermissionShots : ShotTest() {
    /**
     * Antigravity 对话，状态照中枢推来的摆：输入栏显示模式 [mode]、四种模式、本对话全部放行 [allowAll]（核心定的开着、锁定）。 设置里的默认值是
     * agentMode [defaultMode]（没写时核心答 auto）和 toolPermission [toolPermission]。
     */
    private fun agyHub(
        mode: String = "acceptEdits",
        allowAll: AllowAll = AllowAll(),
        defaultMode: String = "auto",
        toolPermission: String = "request-review",
    ): ConversationHub {
        val hub = Fixtures.readyHub(app)
        hub.showChat(TITLE, chat)
        hub.current.core {
            it.copy(
                harness = Harnesses.AGY,
                mode = ConvMode(shown = mode),
                modes = permissionModesOf(Harnesses.AGY),
                allowAll = allowAll,
            )
        }
        hub.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults(
                model = null,
                permissionMode = defaultMode,
                efforts = emptyMap(),
                effort = null,
                toolPermission = toolPermission,
            ),
            Harnesses.AGY,
        )
        return hub
    }

    @Composable
    private fun Chat(hub: ConversationHub) {
        ChatScreen(
            hub = hub,
            onOpenPane = {},
            onOpenSettings = {},
            onOpenInstall = {},
            onOpenLogin = {},
        )
    }

    @Composable
    private fun Host(hub: ConversationHub) {
        HostSettingsScreen(
            hub = hub,
            backend = Backends.LOCAL,
            onBack = {},
            onOpenLinux = {},
            onShowChat = {},
            initialHarness = Harnesses.AGY,
        )
    }

    private fun shootChatMenu(name: String, mode: String, hub: ConversationHub) =
        shoot(
            name,
            prepare = {
                tapNode(
                    onNodeWithContentDescription(
                        Strings.composerPermissionMode(permissionModeLabel(mode)),
                    ),
                )
            },
        ) {
            Chat(hub)
        }

    /** 本对话全部放行开着、可点。 */
    @Test
    fun chatAllowAllOn() =
        shootChatMenu(
            "agy-chat-allow-all-on",
            "acceptEdits",
            agyHub(mode = "acceptEdits", allowAll = AllowAll(on = true)),
        )

    /** 本对话全部放行开着、菜单收起：底栏权限按钮是红色感叹号。 */
    @Test
    fun chatAllowAllChip() {
        val hub = agyHub(mode = "acceptEdits", allowAll = AllowAll(on = true))
        shoot("agy-chat-allow-all-chip") { Chat(hub) }
    }

    /** 设置里的默认工具放行已是全部放行：核心给的开着且锁定，这一项打勾、不可点。 */
    @Test
    fun chatAllowAllFromSettings() =
        shootChatMenu(
            "agy-chat-allow-all-from-settings",
            "acceptEdits",
            agyHub(
                mode = "acceptEdits",
                allowAll = AllowAll(on = true, locked = true),
                toolPermission = "always-proceed",
            ),
        )

    /** 全部放行关着，模式是自动判断（设置里没写 agentMode 时核心答的）。 */
    @Test
    fun chatAllowAllOff() = shootChatMenu("agy-chat-allow-all-off", "auto", agyHub(mode = "auto"))

    /** 设置 › 设备 › Antigravity：新对话默认一组，默认模式与默认工具放行相邻。 */
    @Test
    fun hostDefaults() {
        val hub = agyHub(mode = "auto")
        shoot(
            "agy-host-defaults",
            prepare = { scrollListTo(Strings.settingsDefaultsAgyToolPerm()).scrollIntoView() },
        ) {
            Host(hub)
        }
    }

    /** 点开「默认模式」。 */
    @Test
    fun hostDefaultModeMenu() {
        val hub = agyHub(mode = "auto")
        shoot(
            "agy-host-default-mode-menu",
            prepare = {
                scrollListTo(Strings.settingsDefaultsAgyToolPerm()).scrollIntoView()
                tap(Strings.settingsDefaultsAgyMode())
            },
        ) {
            Host(hub)
        }
    }

    /** 点开「默认工具放行」。 */
    @Test
    fun hostToolPermMenu() {
        val hub = agyHub(mode = "auto")
        shoot(
            "agy-host-tool-perm-menu",
            prepare = {
                scrollListTo(Strings.settingsDefaultsAgyToolPerm()).scrollIntoView()
                tap(Strings.settingsDefaultsAgyToolPerm())
            },
        ) {
            Host(hub)
        }
    }

    /** Antigravity 专有设置页最上面的策略一组（工具权限那一行已去掉）。 */
    @Test
    fun agySettings() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        core.respond = { call ->
            if (call.method == "config.agy.settings.read") AGY_SETTINGS else core.defaultReply(call)
        }
        shoot("agy-settings") {
            AgySettingsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
    }

    /** 同一页往下滚：自定义模型与 GCP、沙箱代理两组各有几个输入框，应竖着排开，不叠在一起。 */
    @Test
    fun agySettingsFields() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        core.respond = { call ->
            if (call.method == "config.agy.settings.read") AGY_SETTINGS else core.defaultReply(call)
        }
        shoot(
            "agy-settings-fields",
            prepare = { scrollListTo(Strings.setupAgyTrustedWorkspaces()).scrollIntoView() },
        ) {
            AgySettingsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
    }

    private val chat =
        listOf(
            UserItem("u1", "README 里的构建命令还是 ./gradlew，改成 tools/gradle"),
            AnswerItem(
                "a1",
                "改好了：README 第 12 行换成了 `tools/gradle :app:assembleDebug`。",
                streaming = false,
            ),
        )

    private companion object {
        const val TITLE = "改 README 的构建命令"
        const val AGY_SETTINGS =
            """{"toolPermission":"request-review","enableTerminalSandbox":true,""" +
                """"allowNonWorkspaceAccess":false,"artifactReviewPolicy":"agent-decides",""" +
                """"useG1Credits":false,"queuedMessages":"queue"}"""
    }
}
