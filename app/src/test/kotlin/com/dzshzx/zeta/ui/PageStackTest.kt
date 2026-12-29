package com.dzshzx.zeta.ui

import android.app.Application
import android.content.ComponentName
import androidx.activity.ComponentActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.navigationevent.NavigationEvent
import androidx.navigationevent.compose.LocalNavigationEventDispatcherOwner
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalPageNavigationIsolated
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
                                BackHandler {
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
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize()) {
                    ProvidePageOcclusion(
                        occluded = { stack.occludesUnderlying },
                        isolateNavigation = { stack.hasVisiblePages },
                    ) {
                        BackHandler { drawerBackHits++ }
                    }
                    BackHandler(enabled = stack.hasVisiblePages) {
                        if (stack.any) stack.pop()
                    }
                    PageStackHost(stack) { Box(Modifier.fillMaxSize().background(Color.White)) }
                }
            }
        }
        compose.advanceUi(300)

        // 场景 A：双页栈弹出栈顶页，退场动画中段连按 Back 不应穿透弹出第二页
        compose.runOnIdle {
            stack.open(AppPage.Settings)
            stack.open(AppPage.RemoteHosts)
        }
        compose.advanceUi(400)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.advanceUi(100)
        assertEquals(
            "首按 Back 应弹出栈顶 RemoteHosts (shown=${stack.shownPages}, drawerBackHits=$drawerBackHits)",
            listOf<AppPage>(AppPage.Settings),
            stack.pages,
        )
        assertTrue("退场中段 RemoteHosts 仍在 shown 中", stack.hasExitingPages)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.advanceUi(50)
        assertEquals(
            "退场动画期间连按 Back 不得穿透弹出 Settings",
            listOf<AppPage>(AppPage.Settings),
            stack.pages,
        )
        assertEquals(0, drawerBackHits)

        // 等待退场动画结束，再按 Back 关闭 Settings
        compose.advanceUi(300)
        assertFalse(stack.hasExitingPages)

        // 场景 B：最后一页退场中段连按 Back 不应穿透关闭底层抽屉（SC-02）
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.advanceUi(100)
        assertEquals(emptyList<AppPage>(), stack.pages)
        assertTrue("Settings 退场中段应继续保有退出守门", stack.hasVisiblePages)

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.advanceUi(50)
        assertEquals("Settings 退场中段连按 Back 不得穿透到底层抽屉", 0, drawerBackHits)

        // 退场彻底结束后，返回键重新归还底层抽屉
        compose.advanceUi(300)
        assertFalse(stack.hasVisiblePages)
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.advanceUi(100)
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

    @Test
    fun topIsExitingAndHandleEscapeSwallowExitingTopWithoutDroppingNewPage() {
        val stack = PageStack()
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                PageStackHost(stack) { Box(Modifier.fillMaxSize().background(Color.White)) }
            }
        }
        compose.advanceUi(200)
        assertFalse(stack.topIsExiting)
        assertFalse("空栈 Esc 不应被页面栈消费", stack.handleEscape())

        // 1. 双页栈弹出栈顶：退场期 topIsExiting 为真，Esc 被吞且不穿透弹出下层 Settings
        compose.runOnIdle {
            stack.open(AppPage.Settings)
            stack.open(AppPage.RemoteHosts)
        }
        compose.advanceUi(400)
        assertFalse(stack.topIsExiting)

        compose.runOnIdle { stack.pop() }
        compose.advanceUi(64)
        assertEquals(listOf<AppPage>(AppPage.Settings), stack.pages)
        assertTrue("栈顶 RemoteHosts 退场中 topIsExiting 必为真", stack.topIsExiting)
        assertTrue("退场期 Esc 必须被消费", stack.handleEscape())
        assertEquals(
            "退场期按 Esc 不得穿透弹出下层 Settings",
            listOf<AppPage>(AppPage.Settings),
            stack.pages,
        )

        // 2. 退场中途新开顶层页：旧页仍在退场但新页置顶，topIsExiting 立刻转假且 Esc 正常弹出新页
        val artifacts = AppPage.Artifacts("k")
        compose.runOnIdle { stack.open(artifacts) }
        assertTrue("旧退场页仍在 shownPages 中", stack.hasExitingPages)
        assertFalse("退场中途新开页后 topIsExiting 必须立即为假", stack.topIsExiting)
        compose.advanceUi(32)
        assertFalse("组合同步后新开页在顶，topIsExiting 仍为假", stack.topIsExiting)
        assertTrue("新开页在顶时 Esc 应被消费并关闭新页", stack.handleEscape())
        assertEquals(
            "Esc 应仅关闭退场中途新开的顶层页而不误吞",
            listOf<AppPage>(AppPage.Settings),
            stack.pages,
        )

        // 3. 等旧退场结束，再弹最后一层 Settings：最后一层退场期间 Esc 仍被吞，落定后交还底层
        compose.advanceUi(500)
        assertFalse(stack.topIsExiting)
        assertTrue(stack.handleEscape())
        compose.advanceUi(64)
        assertEquals(emptyList<AppPage>(), stack.pages)
        assertTrue("最后一层退场中 topIsExiting 必为真", stack.topIsExiting)
        assertTrue("最后一层退场中 hasVisiblePages 必为真", stack.hasVisiblePages)
        assertTrue("最后一层退场中 Esc 必须被吞掉以防穿透底层", stack.handleEscape())

        compose.advanceUi(500)
        assertFalse(stack.topIsExiting)
        assertFalse(stack.hasVisiblePages)
        assertFalse("退场彻底完成后 Esc 应交还底层工作区", stack.handleEscape())
    }

    @Test
    fun sameFrameDoubleBackAndCloseOrEscapeBeforeRecompositionDoNotPenetrateLowerPage() {
        val stack = PageStack()
        var underlyingBackHits = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize()) {
                    ProvidePageOcclusion(
                        occluded = { stack.occludesUnderlying },
                        isolateNavigation = { stack.hasVisiblePages },
                    ) {
                        BackHandler { underlyingBackHits++ }
                    }
                    BackHandler(enabled = stack.hasVisiblePages) { stack.popIfNotExiting() }
                    PageStackHost(stack) { Box(Modifier.fillMaxSize().background(Color.White)) }
                }
            }
        }
        compose.advanceUi(200)
        assertFalse("空栈 popIfNotExiting 应返回 false", stack.popIfNotExiting())

        // 场景 1：双页栈 [Settings, RemoteHosts] 同帧重组前连续两次系统返回，只关 RemoteHosts 不穿透关闭 Settings
        compose.runOnIdle {
            stack.open(AppPage.Settings)
            stack.open(AppPage.RemoteHosts)
        }
        compose.advanceUi(600)
        assertFalse(stack.topIsExiting)

        compose.runOnUiThread {
            compose.activity.onBackPressedDispatcher.onBackPressed()
            assertEquals(listOf<AppPage>(AppPage.Settings), stack.pages)
            assertTrue("首返后重组前 topIsExiting 必须同步变真", stack.topIsExiting)
            compose.activity.onBackPressedDispatcher.onBackPressed()
        }
        assertEquals(
            "同帧连续两次系统返回不得穿透关闭下层 Settings",
            listOf<AppPage>(AppPage.Settings),
            stack.pages,
        )
        compose.advanceUi(64)
        assertEquals(listOf<AppPage>(AppPage.Settings), stack.pages)
        assertEquals(0, underlyingBackHits)
        compose.advanceUi(600)
        assertFalse(stack.topIsExiting)

        // 场景 2：pages.close(RemoteHosts) 后下帧重组前立即按系统返回，只关 RemoteHosts 不穿透关闭 Settings
        compose.runOnIdle { stack.open(AppPage.RemoteHosts) }
        compose.advanceUi(600)
        assertFalse(stack.topIsExiting)

        compose.runOnUiThread {
            stack.close(AppPage.RemoteHosts)
            assertEquals(listOf<AppPage>(AppPage.Settings), stack.pages)
            assertTrue("close(B) 后重组前 topIsExiting 必须同步变真", stack.topIsExiting)
            compose.activity.onBackPressedDispatcher.onBackPressed()
        }
        assertEquals(
            "close(B) 后同帧重组前系统返回不得穿透关闭下层 Settings",
            listOf<AppPage>(AppPage.Settings),
            stack.pages,
        )
        compose.advanceUi(64)
        assertEquals(listOf<AppPage>(AppPage.Settings), stack.pages)
        assertEquals(0, underlyingBackHits)
        compose.advanceUi(600)
        assertFalse(stack.topIsExiting)

        // 场景 3：pages.handleEscape() 后下帧重组前立即按系统返回，只关 RemoteHosts 不穿透关闭 Settings
        compose.runOnIdle { stack.open(AppPage.RemoteHosts) }
        compose.advanceUi(600)
        assertFalse(stack.topIsExiting)

        compose.runOnUiThread {
            assertTrue("稳定栈顶 handleEscape 应消费按键", stack.handleEscape())
            assertEquals(listOf<AppPage>(AppPage.Settings), stack.pages)
            assertTrue("handleEscape() 后重组前 topIsExiting 必须同步变真", stack.topIsExiting)
            compose.activity.onBackPressedDispatcher.onBackPressed()
        }
        assertEquals(
            "handleEscape() 后同帧重组前系统返回不得穿透关闭下层 Settings",
            listOf<AppPage>(AppPage.Settings),
            stack.pages,
        )
        compose.advanceUi(64)
        assertEquals(listOf<AppPage>(AppPage.Settings), stack.pages)
        assertEquals(0, underlyingBackHits)
        compose.advanceUi(600)
        assertFalse(stack.topIsExiting)

        // 场景 4：关闭非顶页不影响栈顶 popIfNotExiting；随后栈顶退场中 popIfNotExiting 返回 false
        compose.runOnIdle { stack.open(AppPage.RemoteHosts) }
        compose.advanceUi(600)
        compose.runOnUiThread {
            stack.close(AppPage.Settings)
            assertFalse("关闭非顶页时栈顶仍活跃，topIsExiting 应为 false", stack.topIsExiting)
            assertTrue("非顶页关闭后栈顶应可正常 popIfNotExiting", stack.popIfNotExiting())
            assertEquals(emptyList<AppPage>(), stack.pages)
            assertTrue(stack.topIsExiting)
            assertFalse("栈顶退场中 popIfNotExiting 必须返回 false", stack.popIfNotExiting())
            compose.activity.onBackPressedDispatcher.onBackPressed()
        }
        compose.advanceUi(64)
        assertEquals("最后一层退场同帧连返不得穿透到底层", 0, underlyingBackHits)
        compose.advanceUi(600)
        assertFalse(stack.hasVisiblePages)

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.advanceUi(64)
        assertEquals("退场彻底完成后返回键应归还底层", 1, underlyingBackHits)
    }

    @Test
    fun slideInPageStackPropagatesNavigationIsolationAndResetsLowerScrubOnPush() {
        val (owner, input) = createTestNavInput()
        var parentIsolated by mutableStateOf(false)
        val stack = PageStack()
        val isolatedByPage = mutableMapOf<AppPage, Boolean>()
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(
                    LocalNavigationEventDispatcherOwner provides owner,
                    LocalPageNavigationIsolated provides parentIsolated,
                ) {
                    BackHandler(enabled = stack.hasVisiblePages) { stack.popIfNotExiting() }
                    PageStackHost(stack) { page ->
                        isolatedByPage[page] = LocalPageNavigationIsolated.current
                        val tag = if (page == AppPage.Settings) "page-settings" else "page-remote"
                        Box(Modifier.fillMaxSize().background(Color.White).testTag(tag))
                    }
                }
            }
        }
        compose.advanceUi(200)

        compose.runOnIdle { stack.open(AppPage.Settings) }
        compose.advanceUi(600)
        assertEquals(
            "单页栈顶条目的 LocalPageNavigationIsolated 应为 false",
            false,
            isolatedByPage[AppPage.Settings],
        )
        assertTrue("单页落定后应标记遮挡底层", stack.occludesUnderlying)
        val idleBounds = compose.onNodeWithTag("page-settings").getUnclippedBoundsInRoot()

        // 父级导航隔离须单调下传至栈顶条目，不得被 !backDispatcherEnabled 冲回 false
        compose.runOnUiThread { parentIsolated = true }
        compose.advanceUi(16)
        assertEquals(
            "父级 LocalPageNavigationIsolated=true 时栈顶条目也必须保持 true",
            true,
            isolatedByPage[AppPage.Settings],
        )
        compose.runOnUiThread { parentIsolated = false }
        compose.advanceUi(16)
        assertEquals(
            "父级解除导航隔离后栈顶条目应恢复 false",
            false,
            isolatedByPage[AppPage.Settings],
        )

        // 右缘跟手预测性返回至 0.6f：下层页进入缩卡态并提前解除底层遮挡
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.6f),
            )
        }
        compose.advanceUi(16)
        val scrubBounds = compose.onNodeWithTag("page-settings").getUnclippedBoundsInRoot()
        assertTrue(
            "拖曳至 0.6f 后应进入缩卡态：top=${scrubBounds.top} idle.top=${idleBounds.top}",
            scrubBounds.top > idleBounds.top + 5.dp,
        )
        assertFalse("拖曳缩卡中应解除底层遮挡", stack.occludesUnderlying)

        // 手势拖曳中途压入新页：首帧（RemoteHosts 尚未落定遮挡前）下层 LocalPageNavigationIsolated 立即同步变真
        compose.runOnUiThread { stack.open(AppPage.RemoteHosts) }
        compose.advanceUi(16)
        assertEquals(
            "压入新页首帧下层条目的 LocalPageNavigationIsolated 必须同步变为 true",
            true,
            isolatedByPage[AppPage.Settings],
        )
        assertEquals(
            "新压入栈顶页的 LocalPageNavigationIsolated 必须保持 false",
            false,
            isolatedByPage[AppPage.RemoteHosts],
        )

        // 系统随后取消该被中断手势（因下层已隔离，BackHandler 不派发 onCancel），下层仍须靠导航隔离复位缩卡
        compose.runOnUiThread { input.backCancelled() }
        compose.advanceUi(600)

        // 弹出顶页 RemoteHosts：退场期间下层与退场顶页均保持隔离，退场彻底结束后下层恢复 false 且不卡死缩卡
        compose.runOnUiThread { stack.pop() }
        compose.advanceUi(32)
        assertTrue(stack.topIsExiting)
        assertEquals(
            "顶页退场动画期间下层条目必须保持 LocalPageNavigationIsolated=true",
            true,
            isolatedByPage[AppPage.Settings],
        )
        assertEquals(
            "退场中的顶页条目也必须保持 LocalPageNavigationIsolated=true",
            true,
            isolatedByPage[AppPage.RemoteHosts],
        )

        compose.advanceUi(600)
        assertFalse(stack.topIsExiting)
        assertEquals(listOf<AppPage>(AppPage.Settings), stack.pages)
        assertEquals(
            "顶页弹回退场完成后下层条目的 LocalPageNavigationIsolated 必须恢复 false",
            false,
            isolatedByPage[AppPage.Settings],
        )
        val restoredBounds = compose.onNodeWithTag("page-settings").getUnclippedBoundsInRoot()
        assertEquals(
            "手势拖曳中压栈再弹回后下层不得卡死在缩卡态",
            idleBounds.top.value,
            restoredBounds.top.value,
            0.5f,
        )
        assertTrue("弹回恢复满屏后下层 scrubbing 应已清零并恢复遮挡标记", stack.occludesUnderlying)

        // 随后普通关闭下层页：应向右滑出而非残留中断右缘手势的左滑方向
        compose.runOnUiThread { stack.close(AppPage.Settings) }
        compose.advanceUi(64)
        val exitingBounds = compose.onNodeWithTag("page-settings").getUnclippedBoundsInRoot()
        assertTrue(
            "复位后普通关闭应向右滑出：idle.left=${idleBounds.left} exiting.left=${exitingBounds.left}",
            exitingBounds.left > idleBounds.left,
        )
        compose.advanceUi(600)
    }

    @Test
    fun occludedLayerClearsUnderlyingSemanticsAndRestoresOnUnocclude() {
        val stack = PageStack()
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize()) {
                    ProvidePageOcclusion(
                        occluded = { stack.occludesUnderlying },
                        isolateNavigation = { stack.hasVisiblePages },
                    ) {
                        Box(
                            Modifier.fillMaxSize().testTag("underlying-action").clickable {},
                        )
                    }
                    Host(stack) {
                        Box(
                            Modifier.fillMaxSize()
                                .background(Color.White)
                                .testTag("foreground-page"),
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        assertEquals(
            "未遮挡时底层可交互节点应出现在无障碍语义树中",
            1,
            compose.onAllNodesWithTag("underlying-action").fetchSemanticsNodes().size,
        )

        compose.runOnIdle { stack.open(AppPage.Settings) }
        compose.waitForIdle()
        assertTrue(stack.occludesUnderlying)
        assertEquals(
            "前景全屏页静止遮挡后，底层节点不得再泄漏到无障碍语义树",
            0,
            compose.onAllNodesWithTag("underlying-action").fetchSemanticsNodes().size,
        )
        assertEquals(
            1,
            compose.onAllNodesWithTag("foreground-page").fetchSemanticsNodes().size,
        )

        back()
        assertFalse(stack.occludesUnderlying)
        assertEquals(
            "前景页退出解除遮挡后，底层节点语义应同步恢复",
            1,
            compose.onAllNodesWithTag("underlying-action").fetchSemanticsNodes().size,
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
