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
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.PhoneQualifiers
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

/** 定时任务编辑页和它的对话框在退场动画期间的样子：页面滑出、对话框淡出时还画着，这段时间里不能重复保存，内容也不能跳。 动画按真实时长走（不用截图测试的零时长），时钟手动推。 */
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

    private fun showScreen() {
        val runtime = Fixtures.readyRuntime(app)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ScheduleScreen(
                        backend = Backends.LOCAL,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
        compose.waitForIdle()
    }

    /** 推 [ms] 毫秒的时钟（页面滑入、滑出这类动画走到那一刻）。 */
    private fun advance(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        compose.waitForIdle()
    }

    @Test
    fun tappingSaveTwiceWhileThePageSlidesOutAddsTheTaskOnce() {
        ScheduleStore.update(app) { emptyList() }
        showScreen()
        compose.onNode(hasContentDescription(Strings.settingsScheduleNew())).performClick()
        advance(600)
        val fields = compose.onAllNodes(hasSetTextAction())
        fields[0].performTextInput("周报")
        fields[1].performTextInput("汇总这周的进展")
        // 先点一下空白处让输入框失去焦点，免得第一下点对勾只是收起输入框
        compose.onNodeWithText(Strings.settingsScheduleName()).performClick()
        compose.mainClock.autoAdvance = false
        val save = compose.onNode(hasContentDescription(Strings.commonSave()))
        save.performClick()
        advance(40)
        assertEquals(1, ScheduleStore.observed.count { it.name == "周报" })
        // 退场动画 220ms，第二下落在它中间
        save.performClick()
        advance(600)
        assertEquals(1, ScheduleStore.observed.count { it.name == "周报" })
    }

    @Test
    fun tappingSaveTwiceBeforeTheNextFrameAddsTheTaskOnce() {
        ScheduleStore.update(app) { emptyList() }
        showScreen()
        compose.onNode(hasContentDescription(Strings.settingsScheduleNew())).performClick()
        advance(600)
        val fields = compose.onAllNodes(hasSetTextAction())
        fields[0].performTextInput("日报")
        fields[1].performTextInput("汇总今天的进展")
        compose.onNodeWithText(Strings.settingsScheduleName()).performClick()
        compose.mainClock.autoAdvance = false
        // 两下在同一次注入里、事件时间不往前走，中间不出帧：页面还没重组成退场状态，挡输入的那一层还没装上
        compose.onNode(hasContentDescription(Strings.commonSave())).performTouchInput {
            down(center)
            up()
            down(center)
            up()
        }
        advance(600)
        assertEquals(1, ScheduleStore.observed.count { it.name == "日报" })
    }

    @Test
    fun deletingKeepsTheEditPageWhileItSlidesOut() {
        ScheduleStore.update(app) {
            listOf(
                ScheduledTask(
                    id = "t-del",
                    name = "早间巡检",
                    prompt = "查状态",
                    rule = ScheduleRule.Daily(LocalTime.of(9, 0)),
                ),
            )
        }
        showScreen()
        compose.onNodeWithText("早间巡检").performClick()
        advance(600)
        repeat(4) { compose.onRoot().performTouchInput { swipeUp() } }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsScheduleDeleteTask()).performClick()
        advance(600)
        compose.mainClock.autoAdvance = false
        compose.onNodeWithText(Strings.commonDelete()).performClick()
        advance(80)
        assertEquals(0, ScheduleStore.observed.size)
        // 滑出途中还是编辑页：标题、运行记录、删除都在，没有闪成新建页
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
            ZetaTheme(windowBackdrop = false) {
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
        // 再打开时从调用方的值重新填
        visible = true
        compose.waitForIdle()
        assertEquals(listOf("/srv/app"), fieldTexts())
    }

    /** 画面上各个输入框里的字（不合并语义树，取的是输入框自己的节点）。 */
    private fun fieldTexts(): List<String> =
        compose.onAllNodes(hasSetTextAction(), useUnmergedTree = true).fetchSemanticsNodes().map {
            it.config[SemanticsProperties.EditableText].text
        }

    @Test
    fun crossingMidnightWhileTheDateDialogIsOpenKeepsThePickedDate() {
        var today by mutableStateOf(LocalDate.of(2026, 12, 5))
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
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
        // 开着的时候过了午夜：选中的还是 12 月 5 日，不被新的范围重新限制到 12 月 6 日
        today = LocalDate.of(2026, 12, 6)
        compose.waitForIdle()
        compose.onNodeWithText("12月5日 周六").assertExists()
        compose.onAllNodesWithText("今天 · 12月6日 周日").assertCountEquals(0)
    }
}
