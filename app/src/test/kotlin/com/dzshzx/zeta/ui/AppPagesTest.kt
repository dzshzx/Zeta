package com.dzshzx.zeta.ui

import android.animation.ValueAnimator
import android.app.Application
import android.content.Intent
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasAnySibling
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.core.app.ApplicationProvider
import androidx.test.platform.app.InstrumentationRegistry
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.settings.SettingsLink
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37], qualifiers = PhoneQualifiers)
class AppPagesTest {
    private val app: Application
        get() = ApplicationProvider.getApplicationContext()

    private lateinit var runtime: ZetaRuntime
    private lateinit var transport: InMemoryHubTransport

    private val readyRuntimeRule =
        object : ExternalResource() {
            override fun before() {
                // Miuix 对话框和玻璃效果用的 View 动画直接跳到终点（同 ComposeUiTest）
                ValueAnimator::class
                    .java
                    .getMethod("setDurationScale", Float::class.javaPrimitiveType)
                    .invoke(null, 0f)
                transport =
                    InMemoryHubTransport()
                        .installDefaultConvHandlers()
                        .onCall("composer.settings_command") { params ->
                            val cmd =
                                when (params.str("text").orEmpty().trim()) {
                                    "/config" -> "config"
                                    "/permissions" -> "permissions"
                                    else -> ""
                                }
                            buildJsonObject { put("command", cmd) }
                        }
                        .failCall("claudecfg.models", "offline")
                        .failCall("claudecfg.defaults", "offline")
                runtime = Fixtures.readyRuntime(app, transport = transport)
                runtime.deviceSettings.updateModelChoices(
                    Fixtures.workstation.id,
                    Fixtures.modelChoices,
                )
                runtime.deviceSettings.updateClaudeDefaults(
                    Fixtures.workstation.id,
                    ClaudeDefaults("opus", null, mapOf("claude-opus-5-5" to "high"), null),
                )
            }

            override fun after() {
                runCatching { runtime.host.shutdown() }
                runCatching { transport.shutdown() }
                ZetaRuntime.setForTest(null)
            }
        }

    private val compose = createAndroidComposeRule<MainActivity>(effectContext = FixedMotion(0f))

    @get:Rule val rules: RuleChain = RuleChain.outerRule(readyRuntimeRule).around(compose)

    @After
    fun clearLink() {
        SettingsLink.pending = null
    }

    private val greeting = Strings.chatEmptyGreeting()

    private val settingsHome = Strings.settingsHomeAutoLoadImages()

    private fun shown(text: String) =
        compose.onAllNodesWithText(text).fetchSemanticsNodes().isNotEmpty()

    private fun await(text: String, present: Boolean = true) =
        awaitMain(5_000) { shown(text) == present }

    private fun on(page: String, vararg closed: String) {
        await(page)
        closed.forEach { await(it, present = false) }
    }

    private fun back() {
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
    }

    private fun link(page: String) {
        val intent =
            Intent(app, MainActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
                .putExtra(SettingsLink.EXTRA, page)
        compose.runOnUiThread {
            InstrumentationRegistry.getInstrumentation()
                .callActivityOnNewIntent(compose.activity, intent)
        }
        compose.waitForIdle()
    }

    private fun send(text: String) {
        compose.onNode(hasSetTextAction()).performTextInput(text)
        compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
        compose.waitForIdle()
    }

    @Test
    fun configCommandsOpenPagesAndBackReturnsToChat() {
        await(greeting)
        send("/permissions")
        on(Strings.setupToolPermTitle())
        back()
        on(greeting, Strings.setupToolPermTitle())

        send("/config")
        on(Strings.settingsHostDefaults())
        back()
        on(Strings.settingsHostHarnesses(), Strings.settingsHostDefaults())
        back()
        on(greeting, Strings.settingsHostHarnesses())

        compose.runOnIdle {
            assertTrue("命令被当成消息发出去了", runtime.conversations.current.items.isEmpty())
            assertEquals(emptyList<String>(), transport.calls("chat.send").map { it.method })
        }
    }

    @Test
    fun permissionsLinkOpensPermissionHealth() {
        val permissionHealth = Strings.settingsPermGroup()
        await(greeting)
        repeat(2) {
            link("Permissions")
            on(permissionHealth)
            back()
            on(settingsHome, permissionHealth)
            back()
            on(greeting, settingsHome)
        }
    }

    @Test
    fun hostEffortIsASubPageAndBackUnwinds() {
        val hostPage = Strings.settingsHostHarnesses()
        val toolPage = Strings.settingsHostDefaults()
        val effortPage =
            com.dzshzx.zeta.ui.settings.effortFooter(waiting = false, harness = Harnesses.CLAUDE)
        await(greeting)
        link("Phone")
        on(Strings.settingsPhoneTools())
        back()
        on(settingsHome)
        compose
            .onAllNodesWithText(runtime.deviceSettings.backendName(Fixtures.workstation.id))
            .onLast()
            .performClick()
        on(hostPage)
        harnessRow(Harnesses.CLAUDE).performClick()
        on(toolPage)
        compose.onNodeWithText(Strings.settingsDefaultsEffort()).performClick()
        on(effortPage)
        back()
        on(toolPage, effortPage)
        back()
        on(hostPage, toolPage)
        back()
        on(settingsHome, hostPage)
        back()
        on(greeting, settingsHome)
    }

    @Test
    fun hostDefaultsFailureShowsErrorAndRetriesInPlace() {
        val hostPage = Strings.settingsHostDefaultHarness()
        val notRead = Strings.settingsDefaultsNotRead(Harnesses.title(Harnesses.CLAUDE))
        await(greeting)
        compose.runOnIdle {
            runtime.deviceSettings.resetModels(
                Fixtures.workstation.id,
                Harnesses.CLAUDE,
                reread = false,
            )
        }
        link("Phone")
        back()
        on(settingsHome)
        compose
            .onAllNodesWithText(runtime.deviceSettings.backendName(Fixtures.workstation.id))
            .onLast()
            .performClick()
        on(hostPage)
        harnessRow(Harnesses.CLAUDE).performClick()
        on(Strings.settingsHostDefaults())

        await(notRead)
        assertTrue(
            compose
                .onAllNodesWithText("offline", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty(),
        )

        transport.onCall("claudecfg.defaults") {
            Json.parseToJsonElement(
                """{"defaults":{"model":"opus","permissionMode":"default","efforts":[],"effort":"high","compactWindow":0},"local":{"autoCompact":true,"compactPercent":0,"compactPercents":[0,50,70,90],"autoTitle":true,"cwd":"/work"}}""",
            )
        }
        compose
            .onNode(
                hasContentDescription(Strings.commonRetry()) and hasAnySibling(hasText(notRead)),
            )
            .performClick()
        await(Strings.settingsDefaultsEffort())
        await(notRead, present = false)
    }

    private fun harnessRow(harness: String) =
        compose
            .onAllNodes(
                hasText(Harnesses.title(harness)) and
                    !SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.DropdownList),
            )
            .onLast()
}
