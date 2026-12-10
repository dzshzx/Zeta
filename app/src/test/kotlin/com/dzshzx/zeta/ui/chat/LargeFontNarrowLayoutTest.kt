package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.QuotaSeverity
import com.dzshzx.zeta.core.QuotaView
import com.dzshzx.zeta.core.QuotaWindow
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.TestNow
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.pane.SelectionHeader
import com.dzshzx.zeta.ui.setup.DocumentCardHeader
import com.dzshzx.zeta.ui.setup.DocumentMode
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

/** 大字号和窄屏下各处文字不因固定高度或缺少省略号被裁切。 */
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LargeFontNarrowLayoutTest : ComposeUiTest() {
    private val narrowWidth = 300.dp

    @Test
    fun earlierHistoryRowExpandsUnderLargeFont() {
        val message = "加载更早的聊天记录失败，请检查网络连接后重试"
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(density = 2f, fontScale = 2f)) {
                ZetaTheme(windowBackdrop = false) {
                    Box(Modifier.width(narrowWidth)) {
                        EarlierHistoryRow(
                            skipped = 20,
                            state = EarlierState.Failed(message, retry = true),
                            onLoad = {},
                            modifier = Modifier.testTag("earlier-row"),
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        val rowBounds = compose.onNodeWithTag("earlier-row").getBoundsInRoot()
        val textBounds = compose.onNodeWithText(Strings.chatTapToRetry(message)).getBoundsInRoot()
        assertTrue("大字号下自适应撑高超过 44dp", rowBounds.height > 44.dp)
        assertTrue("文字不被外层行裁切", textBounds.height <= rowBounds.height)
    }

    @Test
    fun selectionHeaderFitsNarrowScreenUnderLargeFont() {
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(density = 2f, fontScale = 2f)) {
                ZetaTheme(windowBackdrop = false) {
                    Box(Modifier.width(narrowWidth).testTag("sel-header")) {
                        SelectionHeader(
                            count = 0,
                            allSelected = false,
                            canSelectAll = true,
                            onToggleAll = {},
                            onExit = {},
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        val header = compose.onNodeWithTag("sel-header").getBoundsInRoot()
        val title = compose.onNodeWithText(Strings.sidebarSelectConversations()).getBoundsInRoot()
        val selectAll =
            compose.onNodeWithContentDescription(Strings.sidebarSelectAll()).getBoundsInRoot()
        assertTrue("标题在全选按钮左侧且不重叠", title.right <= selectAll.left)
        assertTrue("标题垂直完整容纳在顶栏内", title.height <= header.height)
    }

    @Test
    fun chatFindBarKeepsControlsVisibleOnNarrowLargeFont() {
        val find =
            ChatFindState().apply {
                open()
                input = "hello"
                update("hello", emptyList(), emptyMap())
            }
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(density = 2f, fontScale = 2f)) {
                ZetaTheme(windowBackdrop = false) {
                    Box(Modifier.width(narrowWidth)) {
                        ChatFindBar(
                            find = find,
                            earlierLeft = 5,
                            earlierProblem = null,
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        val countBounds = compose.onNodeWithText(Strings.chatFinding()).getBoundsInRoot()
        val closeBounds =
            compose.onNodeWithContentDescription(Strings.chatCloseFind()).getBoundsInRoot()
        assertTrue("计数文本宽度受限，不挤扁搜索框", countBounds.width <= 96.dp)
        assertTrue("关闭按钮在窄屏范围内可见", closeBounds.right <= narrowWidth + 1.dp)
    }

    @Test
    fun documentCardHeaderEllipsizesLongFileLabel() {
        val longName = "very-long-configuration-document-file-name-for-narrow-screen.md"
        compose.setContent {
            CompositionLocalProvider(
                LocalDensity provides Density(density = 2f, fontScale = 1.6f),
            ) {
                ZetaTheme(windowBackdrop = false) {
                    Box(Modifier.width(narrowWidth)) {
                        DocumentCardHeader(
                            fileLabel = longName,
                            sizeLine = "12.4 KiB / 1 MiB",
                            overLimit = false,
                            loading = false,
                            mode = DocumentMode.Preview,
                            onModeChange = {},
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        val labelBounds = compose.onNodeWithText(longName).getBoundsInRoot()
        val previewTabBounds =
            compose.onNodeWithText(Strings.setupClaudePreview()).getBoundsInRoot()
        assertTrue("文件名标签不与右侧分段标签栏重叠", labelBounds.right <= previewTabBounds.left)
    }

    /** 窄屏（375dp）下输入栏底栏满载图标按钮时，停止键保持原尺寸且完整留在屏幕内。 */
    @Test
    fun crowdedComposerBarKeepsStopButtonOnScreen() {
        val transport =
            InMemoryHubTransport().onCore("system.cpu") {
                buildJsonObject {
                    put("percent", 50)
                    put("cores", 8)
                }
            }
        val chat =
            listOf(
                UserItem("u1", "README 里的构建命令还是 ./gradlew，改成 tools/gradle"),
                AnswerItem(
                    "a1",
                    "改好了：README 第 12 行换成了 `tools/gradle :app:assembleDebug`，CLAUDE.md 里已经是 tools/gradle。",
                    streaming = false,
                ),
            )
        val runtime =
            Fixtures.readyRuntime(app, transport = transport).also {
                it.showChat("改 README 的构建命令", chat)
            }
        runtime.accounts
            .quota(Backends.LOCAL)
            .received(
                QuotaView(
                    plan = "Max",
                    windows =
                        listOf(
                            QuotaWindow("5 小时", "31%", 0.31, QuotaSeverity.Normal, "3 小时后重置"),
                            QuotaWindow(
                                "每周 · 全部模型",
                                "95%",
                                0.95,
                                QuotaSeverity.Critical,
                                "周六 01:00 重置",
                            ),
                        ),
                    footnote = "1 分钟前更新",
                    headline =
                        QuotaWindow(
                            "每周 · 全部模型",
                            "95%",
                            0.95,
                            QuotaSeverity.Critical,
                            "周六 01:00 重置",
                        ),
                ),
            )
        runtime.conversations.current.core {
            it.copy(
                lastActivity = TestNow,
                busy = true,
                mode = ConvMode(user = "auto", shown = "auto"),
                effort = "xhigh",
                appliedEffort = "xhigh",
                usage =
                    UsageView(
                        fraction = 214_300f / 400_000,
                        level = ContextLevel.Warning,
                        context = "214K / 400K · 53.6%",
                        contextKnown = true,
                        compactAt = "266K",
                        compactPercent = 66,
                    ),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        awaitNodes(hasContentDescription(Strings.chatDeviceLoadCpu(50)))
        advanceUi()

        val screen = compose.onRoot().getBoundsInRoot()
        val stop = compose.onNodeWithContentDescription(Strings.composerStop()).getBoundsInRoot()
        assertTrue("停止键被挤小了：宽 ${stop.width}", stop.width >= 35.5.dp)
        assertTrue(
            "停止键露出了屏幕：$stop，屏幕 $screen",
            stop.left >= screen.left && stop.right <= screen.right,
        )
        compose.onNodeWithContentDescription(Strings.composerContextUsagePercent(53)).assertExists()
        compose
            .onNodeWithContentDescription(
                Strings.composerPermissionMode(permissionModeLabel("auto")),
            )
            .assertExists()
    }
}
