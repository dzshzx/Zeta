package com.dzshzx.zeta.ui.settings

import android.app.Application
import android.content.ComponentName
import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeUp
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.PhoneQualifiers
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import java.time.LocalDate
import java.time.LocalTime
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37], qualifiers = PhoneQualifiers)
class ScheduleEditorClosingTest {
    private val register =
        object : ExternalResource() {
            override fun before() {
                val app = ApplicationProvider.getApplicationContext<Application>()
                Shadows.shadowOf(app.packageManager)
                    .addActivityIfNotPresent(ComponentName(app, ComponentActivity::class.java))
                UiLanguage.current = UiLanguage.SOURCE
            }

            override fun after() {
                ZetaRuntime.ifCreated()?.host?.shutdown()
                ZetaRuntime.setForTest(null)
            }
        }
    private val compose = createAndroidComposeRule<ComponentActivity>()

    @get:Rule val rules: RuleChain = RuleChain.outerRule(register).around(compose)

    private val app: Application
        get() = ApplicationProvider.getApplicationContext()

    private fun showScreen(): ZetaRuntime {
        val runtime = Fixtures.readyRuntime(app)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ScheduleScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        return runtime
    }

    private fun advance(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        compose.waitForIdle()
    }

    @Test
    fun tappingSaveTwiceWhileThePageSlidesOutAddsTheTaskOnce() {
        ScheduleStore().update(app) { emptyList() }
        val runtime = showScreen()
        compose.onNode(hasContentDescription(Strings.settingsScheduleNew())).performClick()
        advance(600)
        val fields = compose.onAllNodes(hasSetTextAction())
        fields[0].performTextInput("周报")
        fields[1].performTextInput("汇总这周的进展")
        compose.onNodeWithText(Strings.settingsScheduleName()).performClick()
        compose.mainClock.autoAdvance = false
        val save = compose.onNode(hasContentDescription(Strings.commonSave()))
        save.performClick()
        advance(40)
        assertEquals(1, runtime.schedules.observed.count { it.name == "周报" })
        save.performClick()
        advance(600)
        assertEquals(1, runtime.schedules.observed.count { it.name == "周报" })
    }

    @Test
    fun tappingSaveTwiceBeforeTheNextFrameAddsTheTaskOnce() {
        ScheduleStore().update(app) { emptyList() }
        val runtime = showScreen()
        compose.onNode(hasContentDescription(Strings.settingsScheduleNew())).performClick()
        advance(600)
        val fields = compose.onAllNodes(hasSetTextAction())
        fields[0].performTextInput("日报")
        fields[1].performTextInput("汇总今天的进展")
        compose.onNodeWithText(Strings.settingsScheduleName()).performClick()
        compose.mainClock.autoAdvance = false
        compose.onNode(hasContentDescription(Strings.commonSave())).performTouchInput {
            down(center)
            up()
            down(center)
            up()
        }
        advance(600)
        assertEquals(1, runtime.schedules.observed.count { it.name == "日报" })
    }

    @Test
    fun deletingKeepsTheEditPageWhileItSlidesOut() {
        val runtime = showScreen()
        runtime.schedules.update(app) {
            listOf(
                ScheduledTask(
                    id = "t-del",
                    name = "早间巡检",
                    prompt = "查状态",
                    rule = ScheduleRule.Daily(LocalTime.of(9, 0)),
                    backend = Fixtures.workstation.id,
                ),
            )
        }
        compose.waitForIdle()
        compose.onNodeWithText("早间巡检").performClick()
        advance(600)
        repeat(4) { compose.onRoot().performTouchInput { swipeUp() } }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsScheduleDeleteTask()).performClick()
        advance(600)
        compose.mainClock.autoAdvance = false
        compose.onNodeWithText(Strings.commonDelete()).performClick()
        advance(80)
        assertEquals(0, runtime.schedules.observed.size)
        compose.onAllNodesWithText(Strings.settingsScheduleNew()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.settingsScheduleEdit()).fetchSemanticsNodes().let {
            assertEquals(true, it.isNotEmpty())
        }
        compose.onNodeWithText(Strings.settingsScheduleRunNow()).assertExists()
    }

    @Test
    fun cancelledCwdDialogKeepsTheTypedTextWhileFadingOut() {
        var visible by mutableStateOf(true)
        compose.setContent {
            ZetaTheme {
                MiuixPage(
                    title = "设置",
                    dialogs = {
                        CwdDialog(
                            visible = visible,
                            cwd = "/srv/app",
                            defaultCwd = "/workspace",
                            onConfirm = {},
                            onDismiss = { visible = false },
                        )
                    },
                ) {}
            }
        }
        compose.onNode(hasSetTextAction()).performTextInput("/logs")
        assertEquals(listOf("/srv/app/logs"), fieldTexts())
        compose.mainClock.autoAdvance = false
        visible = false
        repeat(3) {
            compose.mainClock.advanceTimeByFrame()
            compose.waitForIdle()
            assertEquals("淡出途中框里还是刚打的字", listOf("/srv/app/logs"), fieldTexts())
        }
        compose.mainClock.autoAdvance = true
        compose.waitForIdle()
        visible = true
        compose.waitForIdle()
        assertEquals(listOf("/srv/app"), fieldTexts())
    }

    private fun fieldTexts(): List<String> =
        compose.onAllNodes(hasSetTextAction(), useUnmergedTree = true).fetchSemanticsNodes().map {
            it.config[SemanticsProperties.EditableText].text
        }

    @Test
    fun crossingMidnightWhileTheDateDialogIsOpenKeepsThePickedDate() {
        var today by mutableStateOf(LocalDate.of(2026, 12, 5))
        compose.setContent {
            ZetaTheme {
                MiuixPage(
                    title = "设置",
                    dialogs = {
                        DateDialog(
                            visible = true,
                            initial = LocalDate.of(2026, 12, 5),
                            today = today,
                            onConfirm = {},
                            onDismiss = {},
                        )
                    },
                ) {}
            }
        }
        compose.onNodeWithText("今天 · 12月5日 周六").assertExists()
        today = LocalDate.of(2026, 12, 6)
        compose.waitForIdle()
        compose.onNodeWithText("12月5日 周六").assertExists()
        compose.onAllNodesWithText("今天 · 12月6日 周日").assertCountEquals(0)
    }
}
