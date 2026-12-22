package com.dzshzx.zeta.ui

import android.app.Application
import android.content.ComponentName
import android.os.Looper
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.whileStarted
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [37])
class PageStackTest {
    private val register =
        object : ExternalResource() {
            override fun before() {
                val app = ApplicationProvider.getApplicationContext<Application>()
                Shadows.shadowOf(app.packageManager)
                    .addActivityIfNotPresent(ComponentName(app, ComponentActivity::class.java))
            }
        }
    private val compose = createAndroidComposeRule<ComponentActivity>()

    @get:Rule val rules: RuleChain = RuleChain.outerRule(register).around(compose)

    private val tasks = AppPage.Tasks("k")

    @Test
    fun laterPageIsOnTopAndBackClosesItFirst() {
        val stack = PageStack()
        stack.open(AppPage.RemoteHosts)
        stack.open(tasks)
        assertEquals(tasks, stack.top)
        stack.pop()
        assertEquals(listOf(AppPage.RemoteHosts), stack.pages)
    }

    @Test
    fun openingAnOpenKindMovesItToTheTop() {
        val stack = PageStack(listOf(AppPage.Settings, AppPage.RemoteHosts, tasks))
        stack.open(AppPage.Settings)
        assertEquals(listOf(AppPage.RemoteHosts, tasks, AppPage.Settings), stack.pages)
        stack.open(AppPage.Tasks("*"))
        assertEquals(listOf(AppPage.RemoteHosts, AppPage.Settings, AppPage.Tasks("*")), stack.pages)
    }

    @Test
    fun closeAllClearsStack() {
        val stack =
            PageStack(
                listOf(AppPage.Settings, AppPage.RemoteHosts, AppPage.Artifacts("k"), tasks),
            )
        stack.closeAll()
        assertEquals(emptyList<AppPage>(), stack.pages)
    }

    @Test
    fun closingPagesStayInPlaceWhileTheyAnimateOut() {
        val s = AppPage.Settings
        val r = AppPage.RemoteHosts
        val a = AppPage.Artifacts("k")
        assertEquals(listOf(s, r), drawOrder(listOf(s, r), listOf(s)))
        assertEquals(listOf(s, r, a), drawOrder(listOf(s, r, a), listOf(a)))
        assertEquals(listOf(s, r, a), drawOrder(listOf(s, r), listOf(s, r, a)))
        assertEquals(listOf(r, s), drawOrder(listOf(s, r), listOf(r, s)))
    }

    @Test
    fun drawsInStackOrderAndBackClosesTheTop() {
        val stack = PageStack()
        val hits = mutableListOf<AppPage>()
        compose.setContent {
            Host(stack) { page -> Box(Modifier.fillMaxSize().clickable { hits += page }) }
        }
        compose.runOnIdle {
            stack.open(AppPage.RemoteHosts)
            stack.open(tasks)
        }
        compose.onRoot().performClick()
        assertEquals(listOf<AppPage>(tasks), hits)

        back()
        compose.runOnIdle { assertEquals(listOf(AppPage.RemoteHosts), stack.pages) }
        compose.onRoot().performClick()
        assertEquals(listOf(tasks, AppPage.RemoteHosts), hits)
    }

    @Test
    fun touchesDoNotLeakToThePageBelow() {
        val stack = PageStack(listOf(AppPage.Settings))
        val hits = mutableListOf<AppPage>()
        compose.setContent {
            Host(stack) { page ->
                if (page == AppPage.Settings) Box(Modifier.fillMaxSize().clickable { hits += page })
            }
        }
        compose.runOnIdle { stack.open(AppPage.RemoteHosts) }
        compose.onRoot().performClick()
        assertEquals(emptyList<AppPage>(), hits)
    }

    @Test
    fun pagesBelowTheTopDoNotTakeTheBackKey() {
        val stack = PageStack()
        val handled = mutableListOf<AppPage>()
        compose.setContent {
            Host(stack) { page -> if (page == AppPage.Settings) BackHandler { handled += page } }
        }
        compose.runOnIdle { stack.open(AppPage.Settings) }
        back()
        assertEquals(listOf<AppPage>(AppPage.Settings), handled)

        compose.runOnIdle { stack.open(AppPage.RemoteHosts) }
        back()
        compose.runOnIdle { assertEquals(listOf<AppPage>(AppPage.Settings), stack.pages) }
        assertEquals(listOf<AppPage>(AppPage.Settings), handled)

        back()
        assertEquals(listOf<AppPage>(AppPage.Settings, AppPage.Settings), handled)
    }

    @Test
    fun stackSurvivesRecreation() {
        val restoration = StateRestorationTester(compose)
        lateinit var stack: PageStack
        restoration.setContent { stack = rememberPageStack() }
        val sub = AppPage.Subagent("k", "toolu_1")
        compose.runOnIdle {
            stack.open(AppPage.RemoteHosts)
            stack.open(tasks)
            stack.open(AppPage.Settings)
            stack.open(sub)
        }
        restoration.emulateSavedInstanceStateRestore()
        compose.runOnIdle {
            assertEquals(listOf(AppPage.RemoteHosts, tasks, AppPage.Settings, sub), stack.pages)
        }
    }

    @Test
    fun settledTopPageOccludesUnderlyingDrawsAndResumesOnPop() {
        val stack = PageStack()
        var counter by mutableIntStateOf(0)
        var seenInUi = -1
        var underlyingDraws = 0
        var savedText = ""
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize()) {
                    ProvidePageOcclusion(occluded = stack.occludesUnderlying) {
                        val seen = whileStarted { counter }
                        seenInUi = seen
                        val remembered by rememberSaveable { mutableStateOf("kept") }
                        savedText = remembered
                        Box(
                            Modifier.fillMaxSize().drawBehind {
                                counter
                                underlyingDraws++
                            },
                        )
                    }
                    Host(stack) { Box(Modifier.fillMaxSize().background(Color.White)) }
                }
            }
        }
        compose.waitForIdle()
        assertFalse(stack.occludesUnderlying)
        assertEquals(0, seenInUi)

        compose.runOnIdle { stack.open(AppPage.Settings) }
        compose.waitForIdle()
        assertTrue("全屏子页进场静止后应标记遮挡底层", stack.occludesUnderlying)

        val drawsAtSettle = underlyingDraws
        repeat(3) { step ->
            compose.runOnIdle { counter = step + 1 }
            compose.waitForIdle()
        }
        assertEquals("被静止全屏页遮挡期间，底层 whileStarted 不应继续推进", 0, seenInUi)
        assertEquals("被静止全屏页遮挡期间，底层不应发生重绘", drawsAtSettle, underlyingDraws)

        back()
        assertFalse("退出栈顶页后应立刻解除遮挡恢复底层", stack.occludesUnderlying)
        assertEquals("恢复后应补齐遮挡期间累积的最新状态", 3, seenInUi)
        assertEquals("底层局部状态应完好保留", "kept", savedText)

        compose.runOnIdle { counter = 4 }
        compose.waitForIdle()
        assertEquals(4, seenInUi)
        assertTrue(underlyingDraws > drawsAtSettle)
    }

    @Test
    fun occludedUnderlyingDynamicBackHandlerDoesNotHijackForegroundPage() {
        val stack = PageStack()
        var dynamicOverlayOpen by mutableStateOf(false)
        var underlyingBackHits = 0
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize()) {
                    ProvidePageOcclusion(
                        occluded = { stack.occludesUnderlying },
                        isolateNavigation = { stack.hasVisiblePages },
                    ) {
                        Box(Modifier.fillMaxSize()) {
                            if (dynamicOverlayOpen) {
                                // 模拟 ChatFindBar / ComposerStatusSheet 在根宿主之后动态挂载
                                com.dzshzx.zeta.ui.components.BackHandler {
                                    underlyingBackHits++
                                    dynamicOverlayOpen = false
                                }
                            }
                        }
                    }
                    Host(stack) { Box(Modifier.fillMaxSize().background(Color.White)) }
                }
            }
        }
        compose.waitForIdle()

        // 在主宿主之后动态打开底层查找栏，再推入前景设置页（SC-01）
        compose.runOnIdle { dynamicOverlayOpen = true }
        compose.waitForIdle()
        compose.runOnIdle { stack.open(AppPage.Settings) }
        compose.waitForIdle()

        back()
        compose.runOnIdle {
            assertEquals("返回应先关闭前景设置页而非被底层隐形浮层劫持", emptyList<AppPage>(), stack.pages)
            assertEquals("被遮挡底层返回处理器不应收到前景页返回", 0, underlyingBackHits)
            assertTrue("底层浮层状态应保持未被悄悄关闭", dynamicOverlayOpen)
        }

        // 前景页退出后，底层返回处理器恢复生效
        back()
        compose.runOnIdle {
            assertEquals("恢复前台后返回应交还给底层查找栏", 1, underlyingBackHits)
            assertFalse(dynamicOverlayOpen)
        }
    }

    @Test
    fun exitingPageBackGuardAbsorbsRapidBackUntilAnimationCompletes() {
        val stack = PageStack()
        var drawerBackHits = 0
        fun step(ms: Long) {
            compose.waitForIdle()
            compose.mainClock.advanceTimeBy(ms)
            Shadows.shadowOf(Looper.getMainLooper()).idle()
            compose.waitForIdle()
        }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize()) {
                    ProvidePageOcclusion(
                        occluded = { stack.occludesUnderlying },
                        isolateNavigation = { stack.hasVisiblePages },
                    ) {
                        com.dzshzx.zeta.ui.components.BackHandler { drawerBackHits++ }
                    }
                    com.dzshzx.zeta.ui.components.BackHandler(enabled = stack.hasVisiblePages) {
                        if (stack.any) stack.pop()
                    }
                    PageStackHost(stack) { Box(Modifier.fillMaxSize().background(Color.White)) }
                }
            }
        }
        step(300)

        // 场景 A：双页栈弹出栈顶页，退场动画中段连按 Back 不应穿透弹出第二页
        compose.runOnIdle {
            stack.open(AppPage.Settings)
            stack.open(AppPage.RemoteHosts)
        }
        step(400)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(100)
        assertEquals(
            "首按 Back 应弹出栈顶 RemoteHosts (shown=${stack.shownPages}, drawerBackHits=$drawerBackHits)",
            listOf<AppPage>(AppPage.Settings),
            stack.pages,
        )
        assertTrue("退场中段 RemoteHosts 仍在 shown 中", stack.hasExitingPages)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(50)
        assertEquals(
            "退场动画期间连按 Back 不得穿透弹出 Settings",
            listOf<AppPage>(AppPage.Settings),
            stack.pages,
        )
        assertEquals(0, drawerBackHits)

        // 等待退场动画结束，再按 Back 关闭 Settings
        step(300)
        assertFalse(stack.hasExitingPages)

        // 场景 B：最后一页退场中段连按 Back 不应穿透关闭底层抽屉（SC-02）
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(100)
        assertEquals(emptyList<AppPage>(), stack.pages)
        assertTrue("Settings 退场中段应继续保有退出守门", stack.hasVisiblePages)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(50)
        assertEquals("Settings 退场中段连按 Back 不得穿透到底层抽屉", 0, drawerBackHits)

        // 退场彻底结束后，返回键重新归还底层抽屉
        step(300)
        assertFalse(stack.hasVisiblePages)
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(100)
        assertEquals("退场完成后返回键应正常送达底层抽屉", 1, drawerBackHits)
    }

    @Test
    fun disposingProvidePageOcclusionDestroysChildLifecycle() {
        var mounted by mutableStateOf(true)
        var capturedLifecycle: Lifecycle? = null
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                if (mounted) {
                    ProvidePageOcclusion(occluded = false) {
                        capturedLifecycle = LocalLifecycleOwner.current.lifecycle
                    }
                }
            }
        }
        compose.waitForIdle()
        val child = requireNotNull(capturedLifecycle)
        assertTrue(child.currentState.isAtLeast(Lifecycle.State.STARTED))

        compose.runOnIdle { mounted = false }
        compose.waitForIdle()
        assertEquals(
            "ProvidePageOcclusion 离树时子生命周期应迁移到 DESTROYED",
            Lifecycle.State.DESTROYED,
            child.currentState,
        )
    }

    @Composable
    private fun Host(stack: PageStack, page: @Composable (AppPage) -> Unit) {
        BackHandler(enabled = stack.any) { stack.pop() }
        PageStackHost(stack, page)
    }

    private fun back() {
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
    }
}
