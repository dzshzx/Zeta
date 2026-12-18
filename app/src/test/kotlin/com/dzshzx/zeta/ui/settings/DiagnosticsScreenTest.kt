package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.TestNow
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.serialization.json.Json
import org.junit.Test

class DiagnosticsScreenTest : ComposeUiTest() {
    @Test
    fun debugLogRowsOmitRedundantKindAndFormatHarnessSummary() {
        val transport =
            InMemoryHubTransport().onCore("diag.files") {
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
        val runtime = Fixtures.readyRuntime(app, transport = transport)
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
}
