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
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.core.app.ApplicationProvider
import androidx.test.platform.app.InstrumentationRegistry
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.FixedMotion
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.PhoneQualifiers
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

/**
 * 整个应用（真的 MainActivity）里页面怎么打开、返回键怎么一层层退回聊天页：聊天里的裸命令 /permissions、/config， 通知深链（无障碍提醒带的
 * Permissions、手机操作页的 Phone），设置首页 › 手机 › 默认思考强度。
 *
 * 盖在下面的页面还在界面树里（SlideInPage 只是盖住它），所以按每页独有的字认「最上面是哪一页」：那一页的字出现了就是开着，没了就是关掉了。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37], qualifiers = PhoneQualifiers)
class AppPagesTest {
    private val app: Application
        get() = ApplicationProvider.getApplicationContext()

    private lateinit var runtime: ZetaRuntime
    private lateinit var transport: InMemoryHubTransport

    /** MainActivity 起来前先装好环境就绪的 runtime（它拿的是本进程登记的那个），连上内存传输。 */
    private val readyRuntimeRule =
        object : ExternalResource() {
            override fun before() {
                // Miuix 对话框和玻璃效果用的 View 动画直接跳到终点（同 ShotTest）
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
                runtime.deviceSettings.updateModelChoices(Backends.LOCAL, Fixtures.modelChoices)
                runtime.deviceSettings.updateClaudeDefaults(
                    Backends.LOCAL,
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

    /** 设置首页独有的一行。 */
    private val settingsHome = Strings.settingsHomeAutoLoadImages()

    private fun shown(text: String) =
        compose.onAllNodesWithText(text).fetchSemanticsNodes().isNotEmpty()

    /** 等到 [text] 出现（[present]）或没了。 */
    private fun await(text: String, present: Boolean = true) =
        awaitMain(5_000) { shown(text) == present }

    /** 只有 [page] 这页的字在：确认最上面是它，[closed] 里那些页已经关掉了。 */
    private fun on(page: String, vararg closed: String) {
        await(page)
        closed.forEach { await(it, present = false) }
    }

    /** 系统返回键。 */
    private fun back() {
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
    }

    /** 通知点进来：界面已经开着，系统把带深链的 Intent 交给 onNewIntent（am start --activity-single-top 同样）。 */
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

    /** /permissions、/config 打开应用里现成的页，返回键回到空白聊天页；都不发起 Claude Code 的一轮。 */
    @Test
    fun configCommandsOpenPagesAndBackReturnsToChat() {
        await(greeting)
        send("/permissions")
        on(Strings.setupToolPermTitle())
        back()
        on(greeting, Strings.setupToolPermTitle())

        // /config 直接打开对话所用工具的子页：返回先回设备页，再回聊天页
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

    /** 无障碍提醒的深链（0.7.0 起发 Permissions）开到权限健康页：返回先回设置首页，再回聊天页。开第二次一样。 */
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

    /** 设置首页 › 手机 › Claude Code › 默认思考强度：点了进它的子页（不是在工具子页上展开下拉），返回键一层层退回聊天页。 */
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
        compose.onNodeWithText(runtime.deviceSettings.backendName(Backends.LOCAL)).performClick()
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

    /** 工具子页读取默认值失败时原地显示错误原因与重试按钮，不退出页面点重试即可恢复显示默认值行。 */
    @Test
    fun hostDefaultsFailureShowsErrorAndRetriesInPlace() {
        val hostPage = Strings.settingsHostDefaultHarness()
        val notRead = Strings.settingsDefaultsNotRead(Harnesses.title(Harnesses.CLAUDE))
        await(greeting)
        compose.runOnIdle {
            runtime.deviceSettings.resetModels(Backends.LOCAL, Harnesses.CLAUDE, reread = false)
        }
        link("Phone")
        back()
        on(settingsHome)
        compose.onNodeWithText(runtime.deviceSettings.backendName(Backends.LOCAL)).performClick()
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
        // 设备页上闲置超时那一行也读不出来、也有重试键：点默认值那一行的
        compose
            .onNode(
                hasContentDescription(Strings.commonRetry()) and hasAnySibling(hasText(notRead)),
            )
            .performClick()
        await(Strings.settingsDefaultsEffort())
        await(notRead, present = false)
    }

    /** 设备页「编程工具」里工具 [harness] 那一行（顶上「新对话默认工具」下拉的值也是工具名，排除它）。 */
    private fun harnessRow(harness: String) =
        compose.onNode(
            hasText(Harnesses.title(harness)) and
                !SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.DropdownList),
        )
}
