package com.dzshzx.zeta.ui.settings

import android.os.Looper
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isEnabled
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performSemanticsAction
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.TestNow
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Shadows.shadowOf

private fun diagFilesTransport(): InMemoryHubTransport =
    InMemoryHubTransport()
        .onCore("diag.files") {
            Json.parseToJsonElement(
                """
                {
                  "files": [
                    {
                      "kind": "running",
                      "path": "/tmp/err.log",
                      "size": 2048,
                      "modified": ${TestNow - 60_000L},
                      "title": "排查断连"
                    },
                    {
                      "kind": "debug",
                      "path": "/tmp/agy.log",
                      "size": 4096,
                      "modified": ${TestNow - 120_000L},
                      "harness": "${Harnesses.AGY}"
                    }
                  ]
                }
                """
                    .trimIndent(),
            )
        }
        .onCore("diag.tail") {
            Json.parseToJsonElement(
                """
                {
                  "text": "stderr sample",
                  "size": 13,
                  "truncated": false
                }
                """
                    .trimIndent(),
            )
        }

class DiagnosticsScreenTest : ComposeUiTest() {
    @Test
    fun debugLogRowsOmitRedundantKindAndFormatHarnessSummary() {
        val runtime = Fixtures.readyRuntime(app, transport = diagFilesTransport())
        compose.setContent {
            ProvideAppModules(runtime) { ZetaTheme { DiagnosticsScreen(onBack = {}) } }
        }
        compose.scrollListTo(Strings.diagStderrTitle())
        awaitNodes(hasText("排查断连"))
        compose.scrollListTo("排查断连").assertIsDisplayed()
        compose.onNodeWithText(Strings.diagLogRunning()).assertIsDisplayed()

        compose.scrollListTo("agy.log").assertIsDisplayed()
        compose.onAllNodesWithText(Strings.diagLogDebug()).assertCountEquals(0)
        compose
            .onAllNodes(
                hasText("${Harnesses.shortTitle(Harnesses.AGY)} · ", substring = true),
            )
            .assertCountEquals(1)
    }

    @Test
    fun diagnosticsNavigationIsolationCoversOpenAndTransitionStates() {
        assertFalse(
            shouldIsolateDiagnosticsNavigation(
                hasSubPage = false,
                transitionVisibleOrTransitioning = false,
            ),
        )
        assertTrue(
            shouldIsolateDiagnosticsNavigation(
                hasSubPage = true,
                transitionVisibleOrTransitioning = false,
            ),
        )
        assertTrue(
            shouldIsolateDiagnosticsNavigation(
                hasSubPage = false,
                transitionVisibleOrTransitioning = true,
            ),
        )
        assertTrue(
            shouldIsolateDiagnosticsNavigation(
                hasSubPage = true,
                transitionVisibleOrTransitioning = true,
            ),
        )
    }

    @Test
    fun openingAndClosingRunLogSubpageHandlesBackWithoutTriggeringOuterBack() {
        val runtime = Fixtures.readyRuntime(app)
        var outerBacks = 0
        var diagBacks = 0
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    BackHandler { outerBacks++ }
                    DiagnosticsScreen(onBack = { diagBacks++ })
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithText(Strings.diagViewRunLog()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.diagFilterTopic()).assertIsDisplayed()

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.diagFilterTopic()).assertCountEquals(0)
        assertEquals(0, outerBacks)
        assertEquals(0, diagBacks)
    }
}

class DiagnosticsScreenMotionTest : ComposeUiTest(motionScale = 1f) {
    private fun stepClock(ms: Long) {
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(ms)
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
    }

    @Test
    fun fileSubpageIsolatesUnderlyingDropdownBackDuringEnterAndExitTransitions() {
        val runtime = Fixtures.readyRuntime(app, transport = diagFilesTransport())
        runtime.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation, Fixtures.vps))
        var outerBacks = 0
        var diagBacks = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    BackHandler { outerBacks++ }
                    DiagnosticsScreen(onBack = { diagBacks++ })
                }
            }
        }

        // 等待 diag.files 异步加载落定（刷新按钮恢复可用），避免滚动时列表仍挂载 LoadingSpinner 无限时钟
        awaitUi {
            compose
                .onAllNodes(hasContentDescription(Strings.diagReload()) and isEnabled())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.waitForIdle()

        // 滚至 "排查断连" 使紧邻的 LogDeviceGroup 与 stderr 同屏挂载，展开双主机下拉菜单
        compose.scrollListTo("排查断连").assertIsDisplayed()
        compose.onAllNodesWithText(Fixtures.vps.name).assertCountEquals(0)
        compose.onNodeWithText(Strings.diagLogDevice()).assertIsDisplayed().performClick()
        stepClock(400L)
        compose.onNodeWithText(Fixtures.vps.name).assertExists()

        // 通过语义动作直接打开 DiagPage.File（避开菜单暗幕拦截指针），推进进入进场中段（occluded == false）
        compose.onNodeWithText("排查断连").performSemanticsAction(SemanticsActions.OnClick)
        stepClock(32L)
        compose.onNodeWithText("/tmp/err.log").assertExists()
        compose.onNodeWithText(Fixtures.vps.name).assertExists()

        // 验证进场隔离：派发返回键应由 SlideInPage 消费并转入退场，底层下拉菜单不得 LIFO 劫持关闭
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        stepClock(32L)
        compose.onNodeWithText("/tmp/err.log").assertExists()
        compose.onNodeWithText(Fixtures.vps.name).assertExists()
        assertEquals(0, outerBacks)
        assertEquals(0, diagBacks)

        // 验证退场隔离：趁子页仍在退场中段再派发返回键，底层下拉菜单仍被隔离且不穿透外层
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        stepClock(32L)
        compose.onNodeWithText("/tmp/err.log").assertExists()
        compose.onNodeWithText(Fixtures.vps.name).assertExists()
        assertEquals(0, outerBacks)
        assertEquals(0, diagBacks)

        // 验证落定归还：待子页彻底退完后底层下拉菜单依然保持展开，此时派发返回键正常关闭菜单
        stepClock(800L)
        compose.onAllNodesWithText("/tmp/err.log").assertCountEquals(0)
        compose.onNodeWithText(Fixtures.vps.name).assertExists()
        assertEquals(0, outerBacks)
        assertEquals(0, diagBacks)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        stepClock(600L)
        compose.onAllNodesWithText(Fixtures.vps.name).assertCountEquals(0)
        assertEquals(0, outerBacks)
        assertEquals(0, diagBacks)
    }
}
