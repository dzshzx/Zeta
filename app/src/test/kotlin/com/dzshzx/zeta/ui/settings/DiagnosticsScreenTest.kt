package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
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
import org.junit.Assert.assertTrue
import org.junit.Test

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
    private class BackCounts {
        var outer = 0
        var diag = 0
    }

    private fun openDropdownWithDiagnostics(): BackCounts {
        val runtime = Fixtures.readyRuntime(app, transport = diagFilesTransport())
        runtime.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation, Fixtures.vps))
        val backs = BackCounts()
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    BackHandler { backs.outer++ }
                    DiagnosticsScreen(onBack = { backs.diag++ })
                }
            }
        }
        awaitUi {
            compose
                .onAllNodes(hasContentDescription(Strings.diagReload()) and isEnabled())
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.waitForIdle()

        compose.scrollListTo("排查断连").assertIsDisplayed()
        compose.onAllNodesWithText(Fixtures.vps.name).assertCountEquals(0)
        compose.onNodeWithText(Strings.diagLogDevice()).assertIsDisplayed().performClick()
        advanceUi(400L)
        compose.onNodeWithText(Fixtures.vps.name).assertExists()
        return backs
    }

    @Test
    fun fileSubpageIsolatesBackDuringTransitions() {
        val backs = openDropdownWithDiagnostics()

        compose.onNodeWithText("排查断连").performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(32L)
        compose.onNodeWithText("/tmp/err.log").assertExists()
        assertEquals(0, backs.outer)
        assertEquals(0, backs.diag)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi(32L)
        compose.onNodeWithText("/tmp/err.log").assertExists()
        assertEquals(0, backs.outer)
        assertEquals(0, backs.diag)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        advanceUi(32L)
        compose.onNodeWithText("/tmp/err.log").assertExists()
        assertEquals(0, backs.outer)
        assertEquals(0, backs.diag)

        advanceUi(800L)
        compose.onAllNodesWithText("/tmp/err.log").assertCountEquals(0)
        compose.onAllNodesWithText(Fixtures.vps.name).assertCountEquals(0)
        assertEquals(0, backs.outer)
        assertEquals(0, backs.diag)
    }

    @Test
    fun openingFileSubpageAutoDismissesDropdownBeforeEnterSettles() {
        val backs = openDropdownWithDiagnostics()

        compose.onNodeWithText("排查断连").performSemanticsAction(SemanticsActions.OnClick)
        advanceUi(32L)
        awaitNodes(hasText(Fixtures.vps.name), present = false)
        val midEnterLeft = compose.onNodeWithText("/tmp/err.log").getUnclippedBoundsInRoot().left
        advanceUi(800L)
        val settledLeft = compose.onNodeWithText("/tmp/err.log").getUnclippedBoundsInRoot().left
        assertTrue(
            "expected midEnterLeft ($midEnterLeft) > settledLeft ($settledLeft)",
            midEnterLeft > settledLeft,
        )
        assertEquals(0, backs.outer)
        assertEquals(0, backs.diag)
    }
}
