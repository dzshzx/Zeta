package com.dzshzx.zeta.shots

import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.voice.ReadAloud
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Test

class ChatShots : ShotTest() {
    /** 一轮完整的对话：用户消息、展开的工具步骤（含改文件的红绿对比）、回答。 */
    @Test
    fun conversation() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("改 README 的构建命令", oneTurn)
        shoot("chat", prepare = { onNodeWithText(Strings.chatStepsDone(4)).performClick() }) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    /** 顶栏的“更多”菜单：新对话、结束对话、在对话中查找、设置。 */
    @Test
    fun moreMenu() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("改 README 的构建命令", oneTurn)
        shoot(
            "chat-more-menu",
            prepare = { onNodeWithContentDescription(Strings.componentsMore()).performClick() },
        ) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    /** 结束还在进行的对话：确认框说会停掉在做的事。 */
    @Test
    fun endRunningConversation() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("chat.end") {
                buildJsonObject {
                    put("ok", false)
                    put(
                        "confirm",
                        buildJsonObject {
                            put("title", "结束这个对话？")
                            put(
                                "summary",
                                "该对话仍在进行（正在回答、等待确认或有后台任务），结束将一并停止。对话记录会保留，之后可从历史对话中继续。",
                            )
                            put("button", "结束")
                        },
                    )
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.conversations.startNew()
        transport.awaitCall("new")
        runtime.bridge.flush()
        runtime.showChat("改 README 的构建命令", oneTurn)
        runtime.conversations.current.core { it.copy(process = true, busy = true, canEnd = true) }
        shoot(
            "chat-end-confirm",
            prepare = {
                tapNode(onNodeWithContentDescription(Strings.componentsMore()))
                tap(Strings.chatEndChat())
                runtime.bridge.flush()
                waitForIdle()
            },
        ) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    /** 正在朗读这段回答：回答下方的朗读键换成主题色的停止键。 */
    @Test
    fun readingAloud() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("改 README 的构建命令", oneTurn)
        @Suppress("UNCHECKED_CAST")
        val state =
            ReadAloud::class
                .java
                .getDeclaredField("mutableState")
                .apply { isAccessible = true }
                .get(ReadAloud) as MutableStateFlow<ReadAloud.State>
        state.value = ReadAloud.State(id = "a1")
        try {
            shoot("chat-reading-aloud") {
                ProvideAppModules(runtime) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        } finally {
            state.value = ReadAloud.State()
        }
    }

    /** 另一个会话发来的消息（会话互通）：靠右的细边框卡片，标题是「来自对话 名字」；短的直接全露，长的收着露前几行、标题行带展开箭头。 */
    @Test
    fun peerMessages() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("会话互通", peerTurns)
        shoot("chat-peer") {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    /** 点长会话消息的标题行：展开全文，箭头朝下。 */
    @Test
    fun peerMessageOpened() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("会话互通", peerTurns)
        shoot(
            "chat-peer-open",
            prepare = { onNodeWithText(Strings.chatFromSession("dotfiles-3c")).performClick() },
        ) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    /** 用户消息里写了 Markdown：气泡照输入框的样子着色（标记符号调淡，加粗、行内代码、列表记号各有样式），显示的还是原文。 */
    @Test
    fun userMarkdown() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("改构建命令", markdownTurns)
        shoot("chat-user-markdown") {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    /** 查找命中带 Markdown 的用户消息：命中处的底色叠在着色上面，两样都看得见。 */
    @Test
    fun userMarkdownFind() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("改构建命令", markdownTurns)
        shoot(
            "chat-user-markdown-find",
            prepare = {
                onNodeWithContentDescription(Strings.componentsMore()).performClick()
                settle()
                onNodeWithText(Strings.chatFindInChat()).performClick()
                settle()
                onNode(hasSetTextAction()).performTextInput("gradle")
            },
        ) {
            ProvideAppModules(runtime) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    private val markdownTurns =
        listOf(
            UserItem(
                "u1",
                "README 里还是 `./gradlew`，统一换成 `tools/gradle`，**别动** CLAUDE.md\n" +
                    "- 改完跑一遍 `tools/shots Chat`\n" +
                    "- 顺便看看 *docs/* 要不要同步",
            ),
            AnswerItem(
                "a1",
                "改好了：`README.md` 第 12 行换成了 `tools/gradle :app:assembleDebug`，CLAUDE.md 没动。",
                streaming = false,
            ),
        )

    private val peerTurns =
        listOf(
            UserItem("u1", "等 home-repo 那边跑完检查告诉我"),
            AnswerItem("a1", "好，我等它的消息。", streaming = false),
            UserItem("p1", "检查过了，可以合入。", peer = "home-repo-e8"),
            AnswerItem("a2", "收到，开始合入。", streaming = false),
            UserItem(
                "p2",
                "合入时 wt land 报了两处问题：\n" +
                    "1. scripts/check.sh 里 gate_go_goos 多跑了一遍 windows 的 vet；\n" +
                    "2. Zeta 的截图测试在合入前检查里被跳过了，但全量检查会画。\n" +
                    "第一处我已经在 toolbox 修了并用 gate-sync rollout 同步到各仓，第二处是预期行为。\n" +
                    "你那边不用改，等我把 home-repo 合入后再继续。",
                peer = "dotfiles-3c",
            ),
            AnswerItem("a3", "明白，等你合入。", streaming = false),
        )

    private val readme = "/workspace/claude/zeta/README.md"

    private val oneTurn =
        listOf(
            UserItem("u1", "README 里的构建命令还是 ./gradlew，改成 tools/gradle，顺便看看 CLAUDE.md 要不要同步"),
            ThoughtItem("t1", "先找出两个文件里所有直接调用 gradlew 的地方。", streaming = false),
            WorkItem(
                "w1",
                listOf(
                    ToolStep(
                        "s1",
                        "Bash",
                        buildJsonObject {
                            put("command", "grep -n gradlew README.md CLAUDE.md")
                            put("description", "找出直接调用 gradlew 的地方")
                        },
                        ToolStatus.Success,
                        "README.md:12:./gradlew :app:assembleDebug",
                        look = ToolLook("terminal", "找出直接调用 gradlew 的地方"),
                    ),
                    ToolStep(
                        "s2",
                        "Read",
                        buildJsonObject { put("file_path", readme) },
                        ToolStatus.Success,
                        "（README.md 的内容）",
                        look = ToolLook("file", "读取 README.md"),
                    ),
                    ToolStep(
                        "s2-image",
                        "Read",
                        buildJsonObject { put("file_path", "/workspace/demo/docs/build.png") },
                        ToolStatus.Success,
                        "",
                        look = ToolLook("image", "读取 build.png"),
                    ),
                    ToolStep(
                        "s3",
                        "Edit",
                        buildJsonObject {
                            put("file_path", readme)
                            put("old_string", "./gradlew :app:assembleDebug")
                            put("new_string", "tools/gradle :app:assembleDebug")
                        },
                        ToolStatus.Success,
                        "The file has been updated.",
                        look = ToolLook("edit", "编辑 README.md"),
                        diff =
                            FileDiff(
                                created = false,
                                path = readme,
                                numbered = true,
                                hunks =
                                    listOf(
                                        DiffHunk(
                                            listOf(
                                                DiffLine(DiffKind.Context, "## 构建", 10, 10),
                                                DiffLine(DiffKind.Context, "", 11, 11),
                                                DiffLine(
                                                    DiffKind.Removed,
                                                    "./gradlew :app:assembleDebug",
                                                    oldLine = 12,
                                                ),
                                                DiffLine(
                                                    DiffKind.Added,
                                                    "tools/gradle :app:assembleDebug",
                                                    newLine = 12,
                                                ),
                                                DiffLine(DiffKind.Context, "", 13, 13),
                                            ),
                                        ),
                                    ),
                            ),
                    ),
                ),
            ),
            AnswerItem(
                "a1",
                "改好了：\n\n- `README.md` 第 12 行换成了 `tools/gradle :app:assembleDebug`\n" +
                    "- `CLAUDE.md` 里已经是 `tools/gradle`，不用动\n\n要我顺手跑一遍构建确认吗？",
                streaming = false,
            ),
        )
}
