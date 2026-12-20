package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextInputSelection
import androidx.compose.ui.text.TextRange
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SlashCommand
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.ZetaHubClient
import com.dzshzx.zeta.core.hub.fakeHubAssets
import com.dzshzx.zeta.core.hub.realHubClient
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.io.File
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

class SlashSuggestionsScreenTest : ComposeUiTest() {
    @get:Rule val tempDirRule = TestDir("slash-suggestions-screen")
    private var realHub: ZetaHubClient? = null

    private val commands =
        listOf(
            SlashCommand("compact", "压缩上下文", "<说明>"),
            SlashCommand("clear", "清空对话", ""),
            SlashCommand("review", "审查改动", ""),
            SlashCommand("config", "Claude Code 配置", "key=value"),
        )

    @After
    fun closeHub() {
        runCatching { realHub?.shutdown() }
        realHub = null
    }

    private fun startHubTransport(): InMemoryHubTransport {
        val dir = File(tempDirRule.file, "hub").apply { mkdirs() }
        val assets = fakeHubAssets(tempDirRule.file, "slash-screen")
        val client =
            realHubClient(SshKey.generate("slash-screen"), assets, dir, "Pixel-Slash").also {
                assertTrue(it.start() > 0L)
                realHub = it
            }
        return InMemoryHubTransport().apply {
            for (method in
                listOf("composer.suggest", "composer.complete", "composer.settings_command")) {
                onCall(method) { params -> client.call(method, params) }
            }
        }
    }

    private fun show(
        harness: String = Harnesses.DEFAULT,
        customCommands: List<SlashCommand> = commands,
        onOpenHarnessConfig: ((Conversation, HarnessConfigCommand) -> Unit)? = null,
    ) {
        val runtime = Fixtures.readyRuntime(app, transport = startHubTransport())
        compose.runOnUiThread {
            val conversation =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    "s-a",
                    "会话",
                    backend = Fixtures.workstation.id,
                )
            conversation.core { it.copy(harness = harness, commands = customCommands) }
            runtime.conversations.park(conversation)
            runtime.conversations.openConversation("s-a")
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenHarnessConfig = onOpenHarnessConfig,
                    )
                }
            }
        }
    }

    private val field
        get() = compose.onNode(hasSetTextAction())

    private fun waitForText(text: String, substring: Boolean = false) =
        awaitNodes(hasText(text, substring = substring))

    private fun waitForFieldText(expected: String) {
        awaitUi(5_000L) {
            runCatching {
                    field.assertTextEquals(expected)
                    true
                }
                .getOrDefault(false)
        }
    }

    @Test
    fun localConfigCommandsAreSuggestedAndOpenForTheCurrentConversation() {
        val opened = mutableListOf<Pair<String, HarnessConfigCommand>>()
        show { conversation, command -> opened += conversation.key to command }
        for ((prefix, name, command) in
            listOf(
                Triple("/conf", "/config", HarnessConfigCommand.Config),
                Triple("/perm", "/permissions", HarnessConfigCommand.Permissions),
            )) {
            field.performTextInput(prefix)
            waitForText(name)
            compose.onNodeWithText(name).performClick()
            waitForFieldText("$name ")
            compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
            awaitUi(5_000L) { opened.lastOrNull() == ("s-a" to command) }
        }
        compose.runOnIdle { assertEquals(2, opened.size) }
    }

    @Test
    fun permissionsCommandIsGatedByHarnessCapabilityInHub() {
        val opened = mutableListOf<HarnessConfigCommand>()
        show(harness = Harnesses.CODEX, customCommands = emptyList()) { _, command ->
            opened += command
        }
        field.performTextInput("/")
        waitForText("/config")
        compose.onAllNodesWithText("/permissions").assertCountEquals(0)
        compose.onNodeWithText("/config").performClick()
        waitForFieldText("/config ")
        compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
        awaitUi(5_000L) { opened == listOf(HarnessConfigCommand.Config) }
    }

    @Test
    fun suggestsMidTextAndReplacesTheWord() {
        show()
        field.performTextInput("帮我 /co")
        waitForText("/compact", substring = true)
        compose.onAllNodesWithText("/review").assertCountEquals(0)
        compose.onNodeWithText("/compact", substring = true).performClick()
        waitForFieldText("帮我 /compact ")

        field.performTextInput("你好/c")
        compose.waitForIdle()
        compose.onAllNodesWithText("/clear").assertCountEquals(0)

        field.performTextInput(" 再 /re 完")
        val text = "帮我 /compact 你好/c 再 /re 完"
        field.performTextInputSelection(TextRange(text.indexOf("/re") + 2))
        waitForText("/review")
        compose.onNodeWithText("/review").performClick()
        waitForFieldText("帮我 /compact 你好/c 再 /review 完")
        field.performTextInput("x")
        field.assertTextEquals("帮我 /compact 你好/c 再 /review x完")
    }

    @Test
    fun codexDollarSuggestsOnlySkillsAndIgnoresUnknownVariables() {
        val codexCmds =
            listOf(
                SlashCommand("compact", "压缩上下文", ""),
                SlashCommand("grill-me", "深度访谈", "", kind = "skill"),
                SlashCommand("simplify", "精简代码", "", kind = "skill"),
            )
        show(harness = Harnesses.CODEX, customCommands = codexCmds)
        field.performTextInput("\$")
        waitForText("\$grill-me")
        compose.onAllNodesWithText("\$compact").assertCountEquals(0)
        compose.onAllNodesWithText("/compact").assertCountEquals(0)
        compose.onNodeWithText("\$grill-me").performClick()
        waitForFieldText("\$grill-me ")

        field.performTextInput("\$HOME")
        compose.waitForIdle()
        compose.onAllNodesWithText("\$grill-me").assertCountEquals(0)
        compose.onAllNodesWithText("\$simplify").assertCountEquals(0)
    }
}
