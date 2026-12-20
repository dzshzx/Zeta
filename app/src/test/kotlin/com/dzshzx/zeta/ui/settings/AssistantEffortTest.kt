package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isEnabled
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class AssistantEffortTest : ComposeUiTest() {
    private val backend = Fixtures.workstation.id

    private val effortRow = hasText(Strings.settingsFollowEffort()) and hasClickAction()

    /** 中枢的答复：按模型给 JSON，值为 null 时报错。 */
    private val answers = AtomicReference<Map<String, String?>>(emptyMap())

    private val transport =
        InMemoryHubTransport()
            .installDefaultConvHandlers()
            .onCall("harnesscfg.models") {
                Json.parseToJsonElement(
                    """{"source":"harness","models":[""" +
                        """{"value":"neon","label":"Neon","id":"neon"},{"value":"plain","label":"Plain","id":"plain"}]}""",
                )
            }
            .onCall("harnesscfg.defaults") {
                Json.parseToJsonElement(
                    """{"defaults":{"model":"neon"},"local":{"autoTitle":true,"cwd":"/w"}}""",
                )
            }
            .onCall("harnesscfg.assistant_effort") { params ->
                Json.parseToJsonElement(
                    answers.get()[params.str("model").orEmpty()] ?: error("offline"),
                )
            }

    private fun show(model: String?, effort: String?) =
        Fixtures.readyRuntime(app, transport = transport).also { runtime ->
            runtime.settings.assistantBackend = backend
            runtime.settings.assistantHarness = Harnesses.AGY
            runtime.settings.assistantModel = model
            runtime.settings.assistantEffort = effort
            compose.setContent {
                ProvideAppModules(runtime) { ZetaTheme { AssistantSettingsScreen(onBack = {}) } }
            }
        }

    /** 行还在、显示已存的档位，但点不开。 */
    private fun assertStoredButLocked() {
        awaitNodes(hasText("超高"))
        awaitNodes(hasText(Strings.settingsFollowEffort()))
        awaitNodes(effortRow and isEnabled(), present = false)
    }

    private fun pick(title: String, option: String) {
        compose.onNode(hasText(title) and hasClickAction()).performClick()
        awaitNodes(optionNode(option))
        compose.onNode(optionNode(option)).performClick()
    }

    private fun optionNode(option: String): SemanticsMatcher =
        hasText(option) and hasClickAction() and !hasText(Strings.settingsFollowModel())

    private fun awaitAsked(model: String) = awaitUi {
        transport.calls("harnesscfg.assistant_effort").any { it.params.str("model") == model }
    }

    @Test
    fun storedEffortStaysWhileProjectionIsMissing() {
        answers.set(mapOf("neon" to null, "plain" to """{"ready":false,"levels":[]}"""))
        val runtime = show(model = "neon", effort = "xhigh")
        awaitAsked("neon")
        assertStoredButLocked()

        pick(Strings.settingsFollowModel(), "Plain")
        awaitAsked("plain")
        advanceUi()
        assertStoredButLocked()
        assertEquals("plain", runtime.settings.assistantModel)
        assertEquals("xhigh", runtime.settings.assistantEffort)
    }

    @Test
    fun asksAgainOnceDefaultsWithoutModelArrive() {
        val gate = CountDownLatch(1)
        answers.set(mapOf("" to """{"ready":false,"levels":[]}"""))
        transport.onCall("harnesscfg.defaults") {
            gate.await(10, TimeUnit.SECONDS)
            answers.set(mapOf("" to """{"ready":true,"levels":["low","high"]}"""))
            Json.parseToJsonElement(
                """{"defaults":{"model":""},"local":{"autoTitle":true,"cwd":"/w"}}""",
            )
        }
        val runtime = show(model = null, effort = "xhigh")
        awaitUi { !runtime.deviceSettings.modelChoices(backend, Harnesses.AGY).isUnknown }
        advanceUi()
        assertStoredButLocked()
        gate.countDown()
        awaitNodes(effortRow and isEnabled())
        assertEquals("xhigh", runtime.settings.assistantEffort)
    }

    @Test
    fun hubProjectionDecidesLevelsAndClearsOnlyAfterModelChange() {
        answers.set(
            mapOf(
                "neon" to """{"ready":true,"levels":["low","high"]}""",
                "plain" to """{"ready":true,"levels":[]}""",
            ),
        )
        val runtime = show(model = "neon", effort = "max")
        awaitNodes(effortRow and isEnabled())
        assertEquals("打开页面不改已存的档位", "max", runtime.settings.assistantEffort)

        pick(Strings.settingsFollowEffort(), "高")
        awaitUi { runtime.settings.assistantEffort == "high" }

        pick(Strings.settingsFollowModel(), "Plain")
        awaitNodes(effortRow, present = false)
        assertNull(runtime.settings.assistantEffort)
    }
}
