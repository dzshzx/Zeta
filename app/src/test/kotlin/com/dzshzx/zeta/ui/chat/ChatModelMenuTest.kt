package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isSelected
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.shots.modelMenuHub
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.miuix.belowAnchorPopupSpec
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 聊天页顶栏的模型菜单：在「更多模型」里选旧版本。借截图测试的 Robolectric 环境，不出图；菜单的样子见 ModelMenuShots。 */
class ChatModelMenuTest : ShotTest() {
    /** 在「更多模型」里点一个旧版本：这个对话换成它，菜单收起。 */
    @Test
    fun choosingAnOlderModel() {
        val hub = modelMenuHub(app)
        val core = FakeCore().install(hub)
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ChatScreen(
                    hub = hub,
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
        compose.tap("Claude · Opus 5.5")
        compose.tap(Strings.settingsModelMore())
        compose.tap("Opus 4.7")
        assertEquals("claude-opus-4-7", core.next("conv.model").str("value"))
        awaitCore { hub.current.model == "claude-opus-4-7" }
        compose.waitForIdle()
        assertTrue(
            "顶栏换成 Opus 4.7",
            runCatching { compose.onNodeWithText("Claude · Opus 4.7").fetchSemanticsNode() }
                .isSuccess,
        )
        assertTrue("菜单收起了", compose.onAllNodesWithText("Opus 4.6").fetchSemanticsNodes().isEmpty())
    }

    /** 纯函数：锚点贴在触发控件底边往下，最大高度扣除底栏与安全边距后夹在上下限之间。 */
    @Test
    fun belowAnchorSpecPlacesBelowTriggerAndClampsHeight() {
        val trigger = Rect(left = 100f, top = 40f, right = 300f, bottom = 90f)
        val clamped =
            belowAnchorPopupSpec(
                anchorBounds = trigger,
                containerHeightPx = 800f,
                gapPx = 10f,
                safeMarginPx = 20f,
                bottomReservedPx = 150f,
                defaultMaxHeightPx = 600f,
                minMaxHeightPx = 120f,
            )
        assertEquals(Rect(100f, 100f, 300f, 100f), clamped.anchor)
        assertEquals(530f, clamped.maxHeightPx, 0.01f)

        val tiny =
            belowAnchorPopupSpec(
                anchorBounds = trigger,
                containerHeightPx = 260f,
                gapPx = 10f,
                safeMarginPx = 20f,
                bottomReservedPx = 150f,
                defaultMaxHeightPx = 600f,
                minMaxHeightPx = 120f,
            )
        assertEquals(120f, tiny.maxHeightPx, 0.01f)
    }

    /** 顶栏模型菜单展开在触发控件下方（不盖住顶栏），选项很多时限高在底栏上方、不伸到底栏下面。 */
    @Test
    fun modelMenuOpensBelowHeaderAndStaysAboveBottomBar() {
        val hub = modelMenuHub(app)
        val core = FakeCore().install(hub)
        val conversation = hub.current
        conversation.prepare()
        val conv = core.next("conv.open").conv
        core.push(
            """{"type":"conv.items","conv":"$conv","full":true,"items":[""" +
                """{"kind":"user","id":"u1","text":"hi"},""" +
                """{"kind":"answer","id":"a1","text":"hello"}]}""",
        )
        awaitCore { conversation.items.size == 2 }
        val manyModels = (1..24).map { idx -> ComposerModelChoice("m-$idx", "Model Choice $idx") }
        conversation.core {
            it.copy(
                title = "长菜单测试",
                composerModel =
                    ComposerModelMenu(
                        available = true,
                        canOpen = true,
                        harness = true,
                        chosen = "m-1",
                        chosenName = "Model Choice 1",
                        inUse = "Model Choice 1",
                        latest = manyModels,
                    ),
            )
        }
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ChatScreen(
                    hub = hub,
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
        compose.waitForIdle()
        val trigger = compose.onNodeWithText("长菜单测试").getBoundsInRoot()
        val bottomAttach =
            compose.onNodeWithContentDescription(Strings.composerAttach()).getBoundsInRoot()
        compose.tap("长菜单测试")
        val firstItem =
            compose
                .onNode(hasText("Model Choice 1") and isSelected() and IsPlaced)
                .getBoundsInRoot()
        assertTrue(
            "菜单第一项应在顶栏触发控件下方：${firstItem.top} >= ${trigger.bottom}",
            firstItem.top >= trigger.bottom,
        )
        val secondItem = compose.onNode(hasText("Model Choice 2") and IsPlaced).getBoundsInRoot()
        assertTrue(
            "菜单第二项也应在触发控件下方：${secondItem.top} >= ${trigger.bottom}",
            secondItem.top >= trigger.bottom,
        )
        val visibleItems =
            compose
                .onAllNodes(hasText("Model Choice ", substring = true) and IsPlaced)
                .fetchSemanticsNodes()
                .filter { it.boundsInRoot.top >= with(compose.density) { trigger.bottom.toPx() } }
        assertTrue("菜单里应有可见选项", visibleItems.isNotEmpty())
        val lowestBottom = visibleItems.maxOf { it.boundsInRoot.bottom }
        val bottomBarTopPx = with(compose.density) { bottomAttach.top.toPx() }
        assertTrue(
            "菜单可见项底边不应伸到底栏下面：$lowestBottom <= $bottomBarTopPx",
            lowestBottom <= bottomBarTopPx,
        )
    }
}
