package com.dzshzx.zeta.shots

import androidx.compose.runtime.Composable
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.setup.ClaudeAgentsScreen
import com.dzshzx.zeta.ui.setup.ClaudeMcpScreen
import com.dzshzx.zeta.ui.setup.ClaudeMemoryScreen
import com.dzshzx.zeta.ui.setup.ClaudeSkillsScreen
import com.dzshzx.zeta.ui.setup.ConfigDocumentEditor
import com.dzshzx.zeta.ui.setup.LocalHostSetup
import com.dzshzx.zeta.ui.setup.ToolPermissionsScreen
import com.dzshzx.zeta.ui.setup.rememberConfigClient
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import org.junit.Test

/**
 * 设置里主机页「Claude Code 配置」的几页。它们经那台的核心（zeta-helper serve）读 Claude Code 的配置，这里没有 root、起不了核心：
 * 读不出来时卡片里是一行带重试的出错行，不弹框。连核心失败的结果在后台线程上投回来，先等出错行出现。
 */
class SetupClaudeShots : ShotTest() {
    /** 等列表读完（「正在读取…」那一行没了）。 */
    private val awaitLoaded: AndroidComposeTestRule<*, *>.() -> Unit = {
        awaitNodes(hasText(Strings.commonReading()), present = false)
    }

    /** 等读取失败的出错行出现：行尾的重试键在，说明不再是「正在读取…」。 */
    private val awaitLoadError: AndroidComposeTestRule<*, *>.() -> Unit = {
        awaitNodes(hasContentDescription(Strings.commonRetry()))
    }

    @Test
    fun memory() {
        val runtime = Fixtures.readyRuntime(app)
        shoot("claude-memory", prepare = awaitLoadError) {
            ProvideAppModules(runtime) {
                ClaudeMemoryScreen(backend = Backends.LOCAL, onBack = {})
            }
        }
    }

    @Test
    fun skills() {
        val runtime = Fixtures.readyRuntime(app)
        shoot("claude-skills", prepare = awaitLoadError) {
            ProvideAppModules(runtime) {
                ClaudeSkillsScreen(backend = Backends.LOCAL, onBack = {})
            }
        }
    }

    @Test
    fun mcp() {
        val runtime = Fixtures.readyRuntime(app)
        shoot("claude-mcp", prepare = awaitLoadError) {
            ProvideAppModules(runtime) { ClaudeMcpScreen(backend = Backends.LOCAL, onBack = {}) }
        }
    }

    /** 主机用不了（设备页给了去设置的出路）时读不出来：出错行尾是「去设置」，不是重试；顶栏不放刷新和添加。 */
    @Test
    fun mcpNoEnv() {
        val runtime = Fixtures.readyRuntime(app)
        shoot("claude-mcp-no-env", prepare = { awaitNodes(hasText(Strings.setupGoToSetup())) }) {
            ProvideAppModules(runtime, LocalHostSetup provides {}) {
                ClaudeMcpScreen(backend = Backends.LOCAL, onBack = {})
            }
        }
    }

    /** 右上角 + 弹出的添加服务器对话框。 */
    @Test
    fun mcpAdd() {
        // 内存传输让列表读成空的（不是出错），顶栏才有添加
        val transport = InMemoryHubTransport().onCore("config.mcp.list") { JsonArray(emptyList()) }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        shoot(
            "claude-mcp-add",
            prepare = {
                awaitLoaded()
                tapNode(onNodeWithContentDescription(Strings.setupMcpAdd()))
            },
        ) {
            ProvideAppModules(runtime) { ClaudeMcpScreen(backend = Backends.LOCAL, onBack = {}) }
        }
    }

    @Test
    fun agents() {
        val runtime = Fixtures.readyRuntime(app)
        shoot("claude-agents", prepare = awaitLoadError) {
            ProvideAppModules(runtime) {
                ClaudeAgentsScreen(backend = Backends.LOCAL, onBack = {})
            }
        }
    }

    /** 右上角 + 打开的新建 Subagent 编辑页。 */
    @Test
    fun agentEditor() {
        val transport =
            InMemoryHubTransport().onCore("config.agents.list") { JsonArray(emptyList()) }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        shoot(
            "claude-agent-editor",
            prepare = {
                awaitLoaded()
                tapNode(onNodeWithContentDescription(Strings.setupAgentsNew()))
            },
        ) {
            ProvideAppModules(runtime) {
                ClaudeAgentsScreen(backend = Backends.LOCAL, onBack = {})
            }
        }
    }

    /** 编辑页模型下面的「思考强度」一行展开：跟随会话加五档。 */
    @Test
    fun agentEditorEffort() {
        val transport =
            InMemoryHubTransport().onCore("config.agents.list") { JsonArray(emptyList()) }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        shoot(
            "claude-agent-editor-effort",
            prepare = {
                awaitLoaded()
                tapNode(onNodeWithContentDescription(Strings.setupAgentsNew()))
                onNodeWithText(Strings.setupAgentsEffort()).scrollIntoView()
                tap(Strings.setupAgentsEffort())
            },
        ) {
            ProvideAppModules(runtime) {
                ClaudeAgentsScreen(backend = Backends.LOCAL, onBack = {})
            }
        }
    }

    /** 记忆、Subagent 共用的文档编辑页：文件还不存在（读到空文件），切到编辑、改了内容，底下出现保存条。 */
    @Test
    fun documentEditor() {
        val transport =
            InMemoryHubTransport().onCore("config.memory.readFile") {
                Json.parseToJsonElement(NEW_FILE)
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        shoot(
            "claude-document",
            prepare = {
                awaitNodes(hasText(Strings.setupClaudeEdit()))
                tap(Strings.setupClaudeEdit())
                // 预览和编辑之间有个淡入淡出，时钟拨过去编辑框才在
                mainClock.advanceTimeBy(1000)
                waitForIdle()
                onNode(hasSetTextAction()).performTextInput("回答用中文。\n改代码前先说明打算怎么改。")
            },
        ) {
            SampleDocument(runtime, onDelete = {})
        }
    }

    /** 文档编辑页读不出文件时：出错行和重试，不给编辑（没有版本可比，保存会盖掉原文件）。 */
    @Test
    fun documentEditorLoadFailed() {
        val runtime = Fixtures.readyRuntime(app)
        shoot("claude-document-load-failed", prepare = awaitLoadError) { SampleDocument(runtime) }
    }

    /** 读不出规则时：卡片里一行带重试的出错行，写着读取失败的原因；下面各组不显示。 */
    @Test
    fun permissions() {
        val runtime = Fixtures.readyRuntime(app)
        shoot(
            "claude-permissions",
            prepare = { awaitNodes(hasText(Strings.setupToolPermCantRead())) },
        ) {
            ProvideAppModules(runtime) {
                ToolPermissionsScreen(backend = Backends.LOCAL, onBack = {})
            }
        }
    }

    /** 工具权限页点进一个 MCP 服务器，读不出规则时：卡片里一行带重试的出错行，写着失败原因。 */
    @Test
    fun permissionsServerLoadFailed() {
        val transport =
            InMemoryHubTransport().onCore("config.permissions.read") { params ->
                if (params.str("server") != PERM_SERVER) Json.parseToJsonElement(PERM_SERVERS)
                else throw HubException("connection lost")
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        shoot(
            "claude-permissions-server-load-failed",
            prepare = {
                awaitNodes(hasText(Strings.setupToolPermMoreBuiltin()))
                tapNode(scrollListTo(PERM_SERVER))
                awaitLoadError()
            },
        ) {
            ProvideAppModules(runtime) {
                ToolPermissionsScreen(backend = Backends.LOCAL, onBack = {})
            }
        }
    }

    /** 用户配置里的 MCP 服务器进详情后取不到工具清单：「工具」一组里是一行带重试的出错行。 */
    @Test
    fun permissionsServerToolsError() {
        val transport =
            InMemoryHubTransport()
                .onCore("config.mcp.tools") { throw HubException("connect timed out") }
                .onCore("config.permissions.read") { params ->
                    val raw =
                        if (params.str("server") != PERM_SERVER) USER_PERM_SERVERS
                        else USER_PERM_FOCUS
                    Json.parseToJsonElement(raw)
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        shoot(
            "claude-permissions-server-tools-error",
            prepare = {
                awaitNodes(hasText(Strings.setupToolPermMoreBuiltin()))
                tapNode(scrollListTo(PERM_SERVER))
                awaitLoadError()
            },
        ) {
            ProvideAppModules(runtime) {
                ToolPermissionsScreen(backend = Backends.LOCAL, onBack = {})
            }
        }
    }

    /** 两张文档编辑页图共用的样例：用户指令 CLAUDE.md；给了 [onDelete] 时顶栏有删除。 */
    @Composable
    private fun SampleDocument(runtime: ZetaRuntime, onDelete: (() -> Unit)? = null) {
        ProvideAppModules(runtime) {
            ConfigDocumentEditor(
                client = rememberConfigClient(runtime.deviceSettings.backend),
                path = "/home/dzshzx/.claude/CLAUDE.md",
                title = "用户指令",
                fileLabel = "CLAUDE.md",
                placeholder = "比如：回答用中文",
                onBack = {},
                onSaved = {},
                deleteTitle = "删除这条记忆",
                onDelete = onDelete,
            )
        }
    }

    private companion object {
        const val NEW_FILE = """{"content":"","sha":"","exists":false}"""
        const val PERM_SERVER = "gh"
        const val PERM_SERVERS =
            """{"servers":[{"name":"gh","rule":"mcp__gh","scope":"project"}]}"""
        const val USER_PERM_SERVERS =
            """{"servers":[{"name":"gh","rule":"mcp__gh","scope":"user"}]}"""
        const val USER_PERM_FOCUS = """{"focus":{"name":"gh","rule":"mcp__gh","scope":"user"}}"""
    }
}
