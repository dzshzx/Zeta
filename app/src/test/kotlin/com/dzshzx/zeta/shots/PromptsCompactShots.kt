package com.dzshzx.zeta.shots

import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SavedPrompt
import com.dzshzx.zeta.core.SavedPrompts
import com.dzshzx.zeta.core.UsageTurnView
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.PromptsReplaceParamsWire
import com.dzshzx.zeta.core.hub.wire.PromptsReplyWire
import com.dzshzx.zeta.core.hub.wire.SavedPromptWire
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.chat.PromptsUi
import com.dzshzx.zeta.ui.chat.SavedPromptsDialogs
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.settings.HarnessSettingsScreen
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

/** 常用指令（列表、编辑）和自动压缩（设置页一组、用量弹窗里的压缩点）。 */
class PromptsCompactShots : ShotTest() {
    private fun runtime(): ZetaRuntime {
        var stored: List<SavedPrompt> =
            SavedPrompts.add(
                SavedPrompts.add(
                    SavedPrompts.add(emptyList(), "p3", "", "看看 /workspace 还剩多少空间，哪些目录最大"),
                    "p2",
                    "周报",
                    "汇总这周的提交和改动，按项目分组，每组三五行。\n最后列出没做完的事。",
                ),
                "p1",
                "",
                "检查 Git 状态和最近的提交，告诉我有哪些没提交的改动",
            )
        fun reply() =
            HubWireJson.encodeObject(
                PromptsReplyWire.serializer(),
                PromptsReplyWire(stored.map { SavedPromptWire(it.id, it.name, it.text) }),
            )
        val transport =
            InMemoryHubTransport()
                .onCall("prompts") { reply() }
                .onCall("prompts.replace") { params ->
                    stored =
                        HubWireJson.decode(PromptsReplaceParamsWire.serializer(), params, "prompts")
                            .list
                            .map { SavedPrompt(it.id, it.name, it.text) }
                    reply()
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.prompts.load()
        runtime.bridge.flush()
        org.robolectric.Shadows.shadowOf(android.os.Looper.getMainLooper()).idle()
        runtime.showChat(
            "看看磁盘",
            listOf(
                UserItem("u1", "看看 /workspace 还剩多少空间，哪些目录最大"),
                AnswerItem(
                    "a1",
                    "还剩 **38 GB**（共 220 GB）。最大的三个目录：\n\n- `claude/ref` 61 GB\n- `claude/zeta` 9 GB\n- `tmp` 4 GB",
                    streaming = false,
                ),
            ),
        )
        // 40 万压缩窗口，Zeta 设了 70%：压缩点 26.6 万
        runtime.conversations.current.core {
            it.copy(
                usage =
                    UsageView(
                        fraction = 214_300f / 400_000,
                        level = ContextLevel.Warning,
                        context = "214K / 400K · 53.6%",
                        contextKnown = true,
                        compactAt = "266K",
                        compactPercent = 66,
                        model = "Opus 5.5",
                        showTotals = true,
                        showCacheRead = true,
                        showCacheWrite = true,
                        cacheHitRate = "95.9%",
                        input = "1.2K",
                        cacheRead = "205K",
                        cacheWrite = "7.2K",
                        output = "860",
                        cost = "$0.4100",
                        turnCount = 1,
                        turns =
                            listOf(
                                UsageTurnView(
                                    n = 1,
                                    duration = "18 秒",
                                    cost = "$0.4100",
                                    detail = "输入 1.2K · 缓存读 205K (95.9%) · 缓存写 7.2K · 输出 860",
                                ),
                            ),
                    ),
            )
        }
        return runtime
    }

    /** 外面包一层 Miuix 的 Scaffold：常用指令和用量的对话框、菜单要在它里面才显示。 */
    private fun chat(runtime: ZetaRuntime) =
        @Composable {
            ProvideAppModules(runtime) {
                Scaffold {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }

    /** “+”菜单和长按菜单不在这里点，对话框由测试直接打开。 */
    private fun withPrompts(runtime: ZetaRuntime, open: PromptsUi.() -> Unit) =
        @Composable {
            ProvideAppModules(runtime) {
                val ui = remember {
                    PromptsUi(runtime.prompts, runtime.platform::toast, TextFieldState())
                        .apply(open)
                }
                Scaffold {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                    SavedPromptsDialogs(ui)
                }
            }
        }

    @Test
    fun promptList() {
        shoot("prompts-list", content = withPrompts(runtime()) { open() })
    }

    @Test
    fun promptEditor() {
        shoot(
            "prompts-editor",
            content =
                withPrompts(runtime()) {
                    open()
                    startEdit(prompts[1])
                },
        )
    }

    /** 列表里一条的“更多”菜单：编辑、上移、下移、删除。 */
    @Test
    fun promptMenu() {
        shoot(
            "prompts-menu",
            prepare = {
                onAllNodes(hasContentDescription(Strings.composerMoreActions()))
                    .onFirst()
                    .performClick()
            },
            content = withPrompts(runtime()) { open() },
        )
    }

    @Test
    fun promptDelete() {
        shoot("prompts-delete", content = withPrompts(runtime()) { askDelete(prompts[1]) })
    }

    @Test
    fun promptListEmpty() {
        val runtime = runtime()
        runtime.prompts.replace(emptyList())
        shoot("prompts-empty", content = withPrompts(runtime) { open() })
    }

    @Test
    fun usageWithCompactPoint() {
        val runtime = runtime()
        shoot(
            "usage-compact-point",
            prepare = {
                onNode(hasContentDescription(Strings.composerContextUsage(), substring = true))
                    .performClick()
            },
            content = chat(runtime),
        )
    }

    @Test
    fun settingsGroup() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.deviceSettings.setLocalClaude(Backends.LOCAL, compactPercent = 70)
        shoot("settings-compact", prepare = { scrollListTo(Strings.settingsCompactTiming()) }) {
            ProvideAppModules(runtime) {
                HarnessSettingsScreen(
                    backend = Backends.LOCAL,
                    harness = Harnesses.CLAUDE,
                    page = null,
                    onOpen = {},
                    onBack = {},
                )
            }
        }
    }
}
