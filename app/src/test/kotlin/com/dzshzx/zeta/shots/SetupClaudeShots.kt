package com.dzshzx.zeta.shots

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.setup.ClaudeAgentsScreen
import com.dzshzx.zeta.ui.setup.ClaudeMcpScreen
import com.dzshzx.zeta.ui.setup.ClaudeMemoryScreen
import com.dzshzx.zeta.ui.setup.ClaudeSkillsScreen
import com.dzshzx.zeta.ui.setup.ConfigDocumentEditor
import com.dzshzx.zeta.ui.setup.LocalHostSetup
import com.dzshzx.zeta.ui.setup.ToolPermissionsScreen
import org.junit.Test

/**
 * 设置里主机页「Claude Code 配置」的几页。它们经那台的核心（zeta-helper serve）读 Claude Code 的配置，这里没有 root、起不了核心：
 * 读不出来时卡片里是一行带重试的出错行，不弹框。连核心失败的结果在后台线程上投回来，先等出错行出现。
 */
class SetupClaudeShots : ShotTest() {
    /** 等读取失败的结果投回来、页面上出现 [text]：每轮时钟走一帧，10 秒内等不到就失败。 */
    private fun AndroidComposeTestRule<*, *>.awaitText(text: String) =
        awaitMain(10_000) {
            mainClock.advanceTimeByFrame()
            onAllNodesWithText(text, substring = true).fetchSemanticsNodes().isNotEmpty()
        }

    /** 等列表读完（「正在读取…」那一行没了）。 */
    private val awaitLoaded: AndroidComposeTestRule<*, *>.() -> Unit = {
        awaitMain(10_000) {
            mainClock.advanceTimeByFrame()
            onAllNodesWithText(Strings.setupClaudeLoading()).fetchSemanticsNodes().isEmpty()
        }
    }

    /** 等读取失败的出错行出现：行尾的重试键在，说明不再是「正在读取…」。 */
    private val awaitLoadError: AndroidComposeTestRule<*, *>.() -> Unit = {
        awaitMain(10_000) {
            mainClock.advanceTimeByFrame()
            onAllNodesWithContentDescription(Strings.commonRetry())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
    }

    @Test
    fun memory() {
        val hub = Fixtures.readyHub(app)
        shoot("claude-memory", prepare = awaitLoadError) {
            ClaudeMemoryScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
    }

    @Test
    fun skills() {
        val hub = Fixtures.readyHub(app)
        shoot("claude-skills", prepare = awaitLoadError) {
            ClaudeSkillsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
    }

    @Test
    fun mcp() {
        val hub = Fixtures.readyHub(app)
        shoot("claude-mcp", prepare = awaitLoadError) {
            ClaudeMcpScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
    }

    /** 主机用不了（设备页给了去设置的出路）时读不出来：出错行尾是「去设置」，不是重试；顶栏不放刷新和添加。 */
    @Test
    fun mcpNoEnv() {
        val hub = Fixtures.readyHub(app)
        shoot("claude-mcp-no-env", prepare = { awaitText(Strings.setupGoToSetup()) }) {
            CompositionLocalProvider(LocalHostSetup provides {}) {
                ClaudeMcpScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
            }
        }
    }

    /** 右上角 + 弹出的添加服务器对话框。 */
    @Test
    fun mcpAdd() {
        val hub = Fixtures.readyHub(app)
        // 假核心让列表读成空的（不是出错），顶栏才有添加
        FakeCore().install(hub)
        shoot(
            "claude-mcp-add",
            prepare = {
                awaitLoaded()
                onNodeWithContentDescription(Strings.setupMcpAdd()).performClick()
            },
        ) {
            ClaudeMcpScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
    }

    @Test
    fun agents() {
        val hub = Fixtures.readyHub(app)
        shoot("claude-agents", prepare = awaitLoadError) {
            ClaudeAgentsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
    }

    /** 右上角 + 打开的新建 Subagent 编辑页。 */
    @Test
    fun agentEditor() {
        val hub = Fixtures.readyHub(app)
        FakeCore().install(hub)
        shoot(
            "claude-agent-editor",
            prepare = {
                awaitLoaded()
                onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
                mainClock.advanceTimeBy(600)
                onNodeWithText(Strings.setupAgentsEffort()).assertExists()
            },
        ) {
            ClaudeAgentsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
    }

    /** 编辑页模型下面的「思考强度」一行展开：跟随会话加五档。 */
    @Test
    fun agentEditorEffort() {
        val hub = Fixtures.readyHub(app)
        FakeCore().install(hub)
        shoot(
            "claude-agent-editor-effort",
            prepare = {
                awaitLoaded()
                onNodeWithContentDescription(Strings.setupAgentsNew()).performClick()
                mainClock.advanceTimeBy(600)
                onNodeWithText(Strings.setupAgentsEffort()).scrollIntoView()
                tap(Strings.setupAgentsEffort())
                onNode(hasText(Strings.coreEffortXHigh()) and IsPlaced).assertExists()
            },
        ) {
            ClaudeAgentsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
    }

    /** 记忆、Subagent 共用的文档编辑页：文件还不存在（读到空文件），切到编辑、改了内容，底下出现保存条。 */
    @Test
    fun documentEditor() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        core.respond = { call ->
            if (call.method == "config.memory.readFile") NEW_FILE else core.defaultReply(call)
        }
        shoot(
            "claude-document",
            prepare = {
                awaitMain(10_000) {
                    mainClock.advanceTimeByFrame()
                    onAllNodesWithText(Strings.setupClaudeEdit()).fetchSemanticsNodes().isNotEmpty()
                }
                tap(Strings.setupClaudeEdit())
                // 预览和编辑之间有个淡入淡出，时钟拨过去编辑框才在
                mainClock.advanceTimeBy(1000)
                waitForIdle()
                onNode(hasSetTextAction()).performTextInput("回答用中文。\n改代码前先说明打算怎么改。")
            },
        ) {
            ConfigDocumentEditor(
                client = ClaudeConfigCore.of(hub, hub.backend),
                path = "/home/dzshzx/.claude/CLAUDE.md",
                title = "用户指令",
                fileLabel = "CLAUDE.md",
                placeholder = "比如：回答用中文",
                onBack = {},
                onSaved = {},
                deleteTitle = "删除这条记忆",
                onDelete = {},
            )
        }
    }

    /** 文档编辑页读不出文件时：出错行和重试，不给编辑（没有版本可比，保存会盖掉原文件）。 */
    @Test
    fun documentEditorLoadFailed() {
        val hub = Fixtures.readyHub(app)
        shoot("claude-document-load-failed", prepare = awaitLoadError) {
            ConfigDocumentEditor(
                client = ClaudeConfigCore.of(hub, hub.backend),
                path = "/home/dzshzx/.claude/CLAUDE.md",
                title = "用户指令",
                fileLabel = "CLAUDE.md",
                placeholder = "比如：回答用中文",
                onBack = {},
                onSaved = {},
            )
        }
    }

    /** 读不出规则时：卡片里一行带重试的出错行，写着读取失败的原因；下面各组不显示。 */
    @Test
    fun permissions() {
        val hub = Fixtures.readyHub(app)
        shoot("claude-permissions", prepare = { awaitText(Strings.setupToolPermCantRead()) }) {
            ToolPermissionsScreen(hub = hub, backend = Backends.LOCAL, onBack = {})
        }
    }

    private companion object {
        const val NEW_FILE = """{"content":"","sha":"","exists":false}"""
    }
}
