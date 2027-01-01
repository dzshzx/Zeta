package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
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
import com.dzshzx.zeta.ui.components.toStableList
import java.io.File
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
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
            SlashCommand("config", "CLI 配置", "key=value"),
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
                Triple("/mc", "/mcp", HarnessConfigCommand.Mcp),
                Triple("/perm", "/permissions", HarnessConfigCommand.Permissions),
            )) {
            field.performTextInput(prefix)
            waitForText(name)
            compose.onNodeWithText(name).performClick()
            waitForFieldText("$name ")
            compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
            awaitUi(5_000L) { opened.lastOrNull() == ("s-a" to command) }
        }
        compose.runOnIdle { assertEquals(3, opened.size) }
    }

    @Test
    fun permissionsCommandIsGatedByHarnessCapabilityInHub() {
        val opened = mutableListOf<HarnessConfigCommand>()
        show(harness = Harnesses.CODEX, customCommands = emptyList()) { _, command ->
            opened += command
        }
        field.performTextInput("/")
        waitForText("/config")
        waitForText("/mcp")
        compose.onAllNodesWithText("/permissions").assertCountEquals(0)
        compose.onNodeWithText("/mcp").performClick()
        waitForFieldText("/mcp ")
        compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
        awaitUi(5_000L) { opened == listOf(HarnessConfigCommand.Mcp) }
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

    @Test
    fun switchingConversationDuringSlashResolutionCancelsSendAndPreservesDraft() {
        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        val draftStore = InMemoryDraftServer()
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().also(draftStore::install).onCall(
                "composer.settings_command",
            ) {
                entered.countDown()
                assertTrue(release.await(5, TimeUnit.SECONDS))
                buildJsonObject { put("command", "") }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        compose.runOnUiThread {
            val convA =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    "s-a",
                    "会话 A",
                    backend = Fixtures.workstation.id,
                )
            val convB =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    "s-b",
                    "会话 B",
                    backend = Fixtures.workstation.id,
                )
            convA.core { it.copy(harness = Harnesses.DEFAULT, commands = commands) }
            convB.core { it.copy(harness = Harnesses.DEFAULT, commands = commands) }
            runtime.conversations.park(convA)
            runtime.conversations.park(convB)
            runtime.conversations.openConversation("s-a")
        }
        val openedConfig = mutableListOf<Pair<String, HarnessConfigCommand>>()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenHarnessConfig = { conv, cmd -> openedConfig += conv.key to cmd },
                    )
                }
            }
        }
        compose.waitForIdle()

        field.performTextInput("/review src/app.kt")
        compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
        assertTrue("应已进入斜杠异步解析 IO", entered.await(5, TimeUnit.SECONDS))

        // IO 尚未返回时草稿仍保留，切到会话 B 立即取消解析
        compose.runOnUiThread { runtime.conversations.openConversation("s-b") }
        compose.waitForIdle()
        release.countDown()
        advanceUi(400)
        runtime.bridge.flush()
        compose.waitForIdle()

        assertEquals(
            "切会话后不得向旧会话发出消息",
            emptyList<String>(),
            transport.calls("chat.send").map { it.method },
        )
        assertTrue("切会话后不得打开配置页", openedConfig.isEmpty())

        // 切回会话 A，原始斜杠草稿（内存与持久化）完好保留
        assertEquals("/review src/app.kt", draftStore.records["s-a"]?.text)
        compose.runOnUiThread {
            val convAReopen =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    "s-a",
                    "会话 A",
                    backend = Fixtures.workstation.id,
                )
            convAReopen.core { it.copy(harness = Harnesses.DEFAULT, commands = commands) }
            runtime.conversations.park(convAReopen)
            runtime.conversations.openConversation("s-a")
        }
        compose.waitForIdle()
        field.assertTextEquals("/review src/app.kt")
    }

    @Test
    fun switchingConversationDuringConfigSlashResolutionPreservesConfigDraft() {
        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        val draftStore = InMemoryDraftServer()
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().also(draftStore::install).onCall(
                "composer.settings_command",
            ) {
                entered.countDown()
                assertTrue(release.await(5, TimeUnit.SECONDS))
                buildJsonObject { put("command", "config") }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        compose.runOnUiThread {
            val convA =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    "s-a",
                    "会话 A",
                    backend = Fixtures.workstation.id,
                )
            val convB =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    "s-b",
                    "会话 B",
                    backend = Fixtures.workstation.id,
                )
            convA.core { it.copy(harness = Harnesses.DEFAULT, commands = commands) }
            convB.core { it.copy(harness = Harnesses.DEFAULT, commands = commands) }
            runtime.conversations.park(convA)
            runtime.conversations.park(convB)
            runtime.conversations.openConversation("s-a")
        }
        val openedConfig = mutableListOf<Pair<String, HarnessConfigCommand>>()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenHarnessConfig = { conv, cmd -> openedConfig += conv.key to cmd },
                    )
                }
            }
        }
        compose.waitForIdle()

        field.performTextInput("/config")
        compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
        assertTrue("应已进入 /config 异步解析 IO", entered.await(5, TimeUnit.SECONDS))

        compose.runOnUiThread { runtime.conversations.openConversation("s-b") }
        compose.waitForIdle()
        release.countDown()
        advanceUi(400)
        runtime.bridge.flush()
        compose.waitForIdle()

        assertTrue("切会话后不得为旧会话打开配置页", openedConfig.isEmpty())
        assertEquals("/config", draftStore.records["s-a"]?.text)
        compose.runOnUiThread {
            val convAReopen =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    "s-a",
                    "会话 A",
                    backend = Fixtures.workstation.id,
                )
            convAReopen.core { it.copy(harness = Harnesses.DEFAULT, commands = commands) }
            runtime.conversations.park(convAReopen)
            runtime.conversations.openConversation("s-a")
        }
        compose.waitForIdle()
        field.assertTextEquals("/config")
    }

    @Test
    fun slashSuggestionsBackspaceExpansionKeepsNewTopCommandDisplayed() {
        val tail = (1..19).map { SlashCommand("z%02d".format(it), "命令 $it", "") }
        val narrowed = listOf(SlashCommand("recompact", "重新压缩", "")) + tail
        val expanded =
            listOf(
                SlashCommand("compact", "压缩上下文", "<说明>"),
                SlashCommand("config", "CLI 配置", "key=value"),
            ) + narrowed
        var items by mutableStateOf(narrowed)
        compose.setContent {
            ZetaTheme {
                SlashSuggestions(
                    suggestions = items.toStableList(),
                    trigger = '/',
                    onPick = {},
                )
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("/recompact").assertIsDisplayed()

        compose.runOnUiThread { items = expanded }
        compose.waitForIdle()
        compose.onNodeWithText("/compact", substring = true).assertIsDisplayed()
    }

    @Test
    fun fileMentionSuggestionsExactMatchPromotionKeepsNewTopEntryDisplayed() {
        val backup = MentionFileEntry("af.kt.bak", "af.kt.bak")
        val exact = MentionFileEntry("d1/d2/af.kt", "af.kt")
        val others =
            (1..18).map { MentionFileEntry("other%02d.kt".format(it), "other%02d.kt".format(it)) }
        var items by mutableStateOf(listOf(backup, exact) + others)
        compose.setContent {
            ZetaTheme {
                FileMentionSuggestions(
                    suggestions = items,
                    onPick = {},
                )
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("@af.kt.bak").assertIsDisplayed()

        compose.runOnUiThread { items = listOf(exact, backup) + others }
        compose.waitForIdle()
        compose.onNodeWithText("@af.kt").assertIsDisplayed()
        compose.onNodeWithText("d1/d2").assertIsDisplayed()
    }
}
