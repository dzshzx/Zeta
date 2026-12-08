package com.dzshzx.zeta.shots

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.core.DraftImage
import com.dzshzx.zeta.core.DraftRecord
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionStatus.Activity
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.DraftsReplyWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.OptionalField
import com.dzshzx.zeta.core.hub.wire.SessionWire
import com.dzshzx.zeta.core.hub.wire.SideWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ConversationSidePaneScaffold
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageTopBar
import com.dzshzx.zeta.ui.pane.SessionPane
import java.time.Instant
import java.time.LocalDate
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Test

/** 侧栏（会话列表）：分组列表（含草稿标记）、长按菜单、多选、删除确认、重命名、搜索。侧栏放在聊天页的推移容器里，展开着。 */
class SessionPaneShots : ShotTest() {
    private val todayStart =
        LocalDate.ofInstant(Instant.ofEpochMilli(ShotNow), ShotZone)
            .atStartOfDay(ShotZone)
            .toInstant()
            .toEpochMilli()

    private fun session(
        id: String,
        cwd: String,
        title: String,
        updated: Long,
        preview: String = "",
        external: Boolean = false,
        archived: Boolean = false,
        live: Boolean = true,
        sessionLink: String = "Claude Code conversation $id\ncwd: $cwd",
    ) =
        SessionSummary(
            id,
            "/home/dzshzx/.claude/projects/-w/$id.jsonl",
            cwd,
            title,
            preview,
            updated,
            external = external,
            archived = archived,
            live = live,
            sessionLink = sessionLink,
        )

    private val sessions =
        listOf(
            session("s1", "/workspace/claude/zeta", "侧栏迁到 Miuix", todayStart + 3 * 60_000),
            session("s2", "/workspace/claude/zeta", "修复登录页的布局", todayStart + 2 * 60_000),
            session("s3", "/workspace/claude", "整理下载目录", todayStart + 60_000, external = true),
            session("s4", "/workspace/claude/ops", "排查 web-01 磁盘告警", todayStart - 3 * 86_400_000L),
            session(
                "s5",
                "/workspace/claude",
                "",
                todayStart - 5 * 86_400_000L,
                preview = "把周报里的表格整理成一页，再发到群里",
                live = false,
            ),
            session(
                "s6",
                "/workspace/claude",
                "很久以前的对话",
                todayStart - 9 * 86_400_000L,
                live = false,
            ),
            session(
                "s7",
                "/workspace/claude",
                "已经归档的对话",
                todayStart - 20 * 86_400_000L,
                archived = true,
                live = false,
            ),
        )

    private val draftRecords =
        listOf(
            DraftRecord(
                "s4",
                "先看 df -h 的输出，再决定删哪些日志",
                0,
                0,
                emptyList(),
                emptyList(),
                at = 3,
            ),
            DraftRecord(
                "s6",
                "",
                0,
                0,
                listOf(
                    DraftImage("i1", "image/jpeg", 1),
                    DraftImage("i2", "image/jpeg", 1),
                ),
                emptyList(),
                at = 2,
            ),
            DraftRecord("s2", "正看着的对话不标", 0, 0, emptyList(), emptyList(), at = 1),
        )

    private val draftPreviews =
        mapOf(
            "s4" to "先看 df -h 的输出，再决定删哪些日志",
            "s6" to "2 张图片",
            "s2" to "正看着的对话不标",
        )

    private fun SessionSummary.toWire() =
        SessionWire(
            backend = backend,
            id = id,
            harness = harness,
            title = title,
            place = cwd,
            updated = updated,
            pinned = id == "s4",
            external = external,
            ended = !live,
            archived = archived,
            file = file,
            cwd = cwd,
            preview = preview,
            sessionLink = sessionLink,
        )

    /** s4、s6 有没发出的草稿（一份是文字，一份只有图片）；正看着的 s2 也有，但不标。 */
    private fun runtime(pinnedIds: Set<String> = setOf("s4")): ZetaRuntime {
        val wireSessions = sessions.map { it.toWire().copy(pinned = it.id in pinnedIds) }
        val transport =
            InMemoryHubTransport()
                .setSnapshot(
                    StateWire(
                        seq = 1L,
                        sessions = wireSessions,
                        side = SideWire(),
                    ),
                )
                .onCall("drafts.list") {
                    HubWireJson.encodeObject(
                        DraftsReplyWire.serializer(),
                        DraftsReplyWire(previews = draftPreviews),
                    )
                }
        transport.onCall("search") { params ->
            val q = (params["query"] as? JsonPrimitive)?.content.orEmpty().lowercase()
            val matched =
                sessions
                    .filter {
                        it.title.lowercase().contains(q) ||
                            it.preview.lowercase().contains(q) ||
                            it.cwd.lowercase().contains(q)
                    }
                    .map { it.toWire().copy(pinned = it.id in pinnedIds) }
            transport.pushDelta(
                StateDeltaWire(
                    seq = transport.nextSeq(),
                    sessions = OptionalField.Present(matched),
                    side =
                        OptionalField.Present(
                            SideWire(searching = true, search = "done"),
                        ),
                ),
            )
            InMemoryHubTransport.OK_REPLY
        }
        return Fixtures.readyRuntime(app, transport = transport).also {
            it.drafts.applyHubDrafts(draftRecords, draftPreviews)
            it.sessionList.replacePinnedKeys(pinnedIds)
        }
    }

    /** 各种状态各一行：在回答、正看着的闲着、等你确认、后台任务、有新回答；s5 起进程已结束（灰着），其余只是历史记录。 */
    private val statuses =
        mapOf(
            "s1" to SessionStatus(Activity.Answering),
            "s2" to SessionStatus(Activity.Idle),
            "s3" to SessionStatus(Activity.Waiting),
            "s4" to SessionStatus(Activity.Background, tasks = 2),
            "s5" to SessionStatus(Activity.Unread),
        )

    @Composable
    private fun Pane(runtime: ZetaRuntime) =
        ProvideAppModules(runtime) {
            PaneShot(sessions, currentSessionId = "s2", statusOf = statuses::get) {
                Box(Modifier.fillMaxSize()) {
                    PageTopBar(
                        title = "",
                        isContentScrolled = false,
                        backdrop = null,
                        navigationIcon = {
                            IconActionButton(MiuixSymbolIcons.Sidebar, Strings.chatHistory()) {}
                        },
                    )
                }
            }
        }

    private fun AndroidComposeTestRule<*, *>.longPress(text: String) {
        onNodeWithText(text).performTouchInput { longClick() }
        mainClock.advanceTimeBy(600)
    }

    @Test
    fun list() {
        val runtime = runtime()
        shoot("pane") { Pane(runtime) }
    }

    @Test
    fun menu() {
        val runtime = runtime()
        shoot("pane-menu", prepare = { longPress("整理下载目录") }) { Pane(runtime) }
    }

    /** 长按菜单展开「更多」二级菜单：重命名、复制链接、导出、分享与分隔线下的删除。 */
    @Test
    fun menuMore() {
        val runtime = runtime()
        shoot(
            "pane-menu-more",
            prepare = {
                longPress("整理下载目录")
                tap(Strings.componentsMore())
            },
        ) {
            Pane(runtime)
        }
    }

    /** 在浅色、深色两种真实玻璃模式下模拟长按不松手直接拖动，拍完后取消手势防止污染下一轮。 */
    private fun shootDragging(
        name: String,
        fromText: String,
        pinnedIds: Set<String> = setOf("s4"),
        deltaPx: AndroidComposeTestRule<*, *>.() -> Float,
    ) {
        var dark by mutableStateOf(false)
        var currentRuntime by mutableStateOf(runtime(pinnedIds))
        compose.mainClock.autoAdvance = false
        compose.setContent {
            key(dark) {
                ZetaTheme(darkTheme = dark, windowBackdrop = true) { Pane(currentRuntime) }
            }
        }
        for (mode in listOf(false, true)) {
            currentRuntime = runtime(pinnedIds)
            dark = mode
            settle(500)
            val dy = compose.deltaPx()
            val node = compose.onAllNodesWithText(fromText).onFirst()
            node.performTouchInput { down(center) }
            compose.mainClock.advanceTimeBy(500)
            settle(120)
            val steps = 8
            repeat(steps) {
                node.performTouchInput { moveBy(Offset(0f, dy / steps), delayMillis = 16L) }
                compose.mainClock.advanceTimeBy(24)
            }
            settle(150)
            capture(compose.onRoot(), "$name-${if (mode) "dark" else "light"}")
            compose.onRoot().performTouchInput { cancel() }
            settle(100)
        }
    }

    /** 同组内拖动：长按不松手往上拖到「对话」组第一行位置，整行液态玻璃卡浮起，其余行实时下移让位。 */
    @Test
    fun dragSameGroup() {
        shootDragging(
            name = "pane-drag-same",
            fromText = "整理下载目录",
            deltaPx = {
                val fromCenter =
                    onNodeWithText("整理下载目录").getUnclippedBoundsInRoot().let {
                        (it.top + it.bottom) / 2
                    }
                val toCenter =
                    onNodeWithText("侧栏迁到 Miuix").getUnclippedBoundsInRoot().let {
                        (it.top + it.bottom) / 2
                    }
                with(density) { (toCenter - fromCenter).toPx() }
            },
        )
    }

    /** 跨组拖进置顶区：普通对话拖过「对话」标题进入「置顶」组第二位，底下「对话」标题与列表平滑下移让位。 */
    @Test
    fun dragIntoPinned() {
        shootDragging(
            name = "pane-drag-pin",
            fromText = "整理下载目录",
            deltaPx = {
                val fromCenter =
                    onNodeWithText("整理下载目录").getUnclippedBoundsInRoot().let {
                        (it.top + it.bottom) / 2
                    }
                val chatsHeaderTop =
                    onNodeWithText(Strings.sidebarChats()).getUnclippedBoundsInRoot().top
                with(density) { (chatsHeaderTop - fromCenter).toPx() - 12f }
            },
        )
    }

    /** 还没有置顶会话时拖起普通会话：拖到「对话」标题上方现出「置顶」标题，落入「置顶」组首位。 */
    @Test
    fun dragIntoEmptyPinned() {
        shootDragging(
            name = "pane-drag-pin-empty",
            fromText = "整理下载目录",
            pinnedIds = emptySet(),
            deltaPx = {
                val fromCenter =
                    onNodeWithText("整理下载目录").getUnclippedBoundsInRoot().let {
                        (it.top + it.bottom) / 2
                    }
                val headerTop =
                    onNodeWithText(Strings.sidebarChats()).getUnclippedBoundsInRoot().top
                with(density) { (headerTop - fromCenter).toPx() - 24f }
            },
        )
    }

    @Test
    fun select() {
        val runtime = runtime()
        shoot(
            "pane-select",
            prepare = {
                longPress("整理下载目录")
                tap(Strings.sidebarSelect())
                onNodeWithText("排查 web-01 磁盘告警").performClick()
            },
        ) {
            Pane(runtime)
        }
    }

    /** 长按一个还在运行的对话点「结束」：先弹确认框（闲着的也问）。 */
    @Test
    fun end() {
        val runtime = runtime()
        shoot(
            "pane-end",
            prepare = {
                longPress("修复登录页的布局")
                tap(Strings.sidebarEnd())
            },
        ) {
            Pane(runtime)
        }
    }

    /** 多选后点底部的「结束」：已经结束的不算，确认框说其中有还在进行的。 */
    @Test
    fun endMany() {
        val runtime = runtime()
        shoot(
            "pane-end-many",
            prepare = {
                longPress("侧栏迁到 Miuix")
                tap(Strings.sidebarSelect())
                onNodeWithText("排查 web-01 磁盘告警").performClick()
                onNodeWithText(Strings.sidebarEnd()).performClick()
            },
        ) {
            Pane(runtime)
        }
    }

    @Test
    fun delete() {
        val runtime = runtime()
        shoot(
            "pane-delete",
            prepare = {
                longPress("很久以前的对话")
                tap(Strings.componentsMore())
                tap(Strings.sidebarDelete())
            },
        ) {
            Pane(runtime)
        }
    }

    @Test
    fun rename() {
        val runtime = runtime()
        shoot(
            "pane-rename",
            prepare = {
                longPress("修复登录页的布局")
                tap(Strings.componentsMore())
                onNodeWithText(Strings.sidebarRename()).performClick()
            },
        ) {
            Pane(runtime)
        }
    }

    @Test
    fun search() {
        val runtime = runtime()
        shoot("pane-search", prepare = { onNode(hasSetTextAction()).performTextInput("对话") }) {
            Pane(runtime)
        }
    }
}

/** 截图里展开的侧栏：会话列表 [sessions]，正看着 [currentSessionId]，各会话的状态取 [statusOf]；回调都空着。 */
@Composable
internal fun PaneShot(
    sessions: List<SessionSummary>,
    currentSessionId: String? = null,
    statusOf: (String) -> SessionStatus? = { null },
    content: @Composable () -> Unit = { Box(Modifier.fillMaxSize()) },
) {
    ConversationSidePaneScaffold(
        visible = true,
        backHandlerEnabled = true,
        onOpen = {},
        onDismiss = {},
        pane = { width, revealed, modifier ->
            SessionPane(
                width = width,
                sessions = sessions,
                currentSessionId = currentSessionId,
                revealed = revealed,
                statusOf = statusOf,
                onNewChat = {},
                onOpen = {},
                onDelete = {},
                onRename = { _, _ -> },
                onArchive = { _, _ -> },
                onOpenSettings = {},
                modifier = modifier,
            )
        },
        content = content,
    )
}
