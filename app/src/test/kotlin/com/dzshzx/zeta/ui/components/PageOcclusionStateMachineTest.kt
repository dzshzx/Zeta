package com.dzshzx.zeta.ui.components

import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import com.dzshzx.zeta.ui.AppPage
import com.dzshzx.zeta.ui.PageStackEntryState
import com.dzshzx.zeta.ui.PageStackLayerPlan
import com.dzshzx.zeta.ui.chat.ImeFocusLayoutKey
import com.dzshzx.zeta.ui.chat.ImeHideFocusGuard
import com.dzshzx.zeta.ui.chat.isImeEffectivelyVisible
import com.dzshzx.zeta.ui.chat.scaledImeBottomPx
import com.dzshzx.zeta.ui.components.miuix.LongPressMicroJitterGuardDelayMs
import com.dzshzx.zeta.ui.components.miuix.LongPressMoveDecision
import com.dzshzx.zeta.ui.components.miuix.classifyLongPressMove
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 纯 JVM 状态机不变量测试： 覆盖返回栈与遮挡层状态机、OccludedLifecycleOwner 生命周期收敛、 抽屉连续 IME 缩放、左缘返回让渡、长按微抖判定及 IME
 * 隐藏焦点守卫。
 */
class PageOcclusionStateMachineTest {
    @Test
    fun pageLayerStateEnforcesOcclusionAndMonotonicInheritance() {
        val visible =
            PageLayerState.resolve(
                occluded = false,
                isolateNavigation = false,
                parentOccluded = false,
                parentNavigationIsolated = false,
                parentIndicatorsActive = true,
            )
        assertFalse(visible.occluded)
        assertFalse(visible.navigationIsolated)
        assertTrue(visible.indicatorsActive)

        val navOnly =
            PageLayerState.resolve(
                occluded = false,
                isolateNavigation = true,
                parentOccluded = false,
                parentNavigationIsolated = false,
                parentIndicatorsActive = true,
            )
        assertFalse(navOnly.occluded)
        assertTrue(navOnly.navigationIsolated)
        assertTrue(navOnly.indicatorsActive)

        val occluded =
            PageLayerState.resolve(
                occluded = true,
                isolateNavigation = false,
                parentOccluded = false,
                parentNavigationIsolated = false,
                parentIndicatorsActive = true,
            )
        assertTrue(occluded.occluded)
        assertTrue(occluded.navigationIsolated)
        assertFalse(occluded.indicatorsActive)

        val inheritedFromParent =
            PageLayerState.resolve(
                occluded = false,
                isolateNavigation = false,
                parentOccluded = true,
                parentNavigationIsolated = false,
                parentIndicatorsActive = true,
            )
        assertTrue(inheritedFromParent.occluded)
        assertTrue(inheritedFromParent.navigationIsolated)
        assertFalse(inheritedFromParent.indicatorsActive)

        assertThrows(IllegalArgumentException::class.java) {
            PageLayerState(occluded = true, navigationIsolated = false, indicatorsActive = false)
        }
        assertThrows(IllegalArgumentException::class.java) {
            PageLayerState(occluded = true, navigationIsolated = true, indicatorsActive = true)
        }
    }

    @Test
    fun pageStackLayerPlanEnforcesSingleActiveBackAndExitGuardInvariants() {
        val empty =
            PageStackLayerPlan.resolve(
                pages = emptyList<AppPage>(),
                shown = emptyList(),
                settledOpaque = emptySet(),
            )
        assertFalse(empty.blocksUnderlyingNavigation)
        assertFalse(empty.exitingBackGuardEnabled)
        assertTrue(empty.entries.isEmpty())

        // 进场中：尚未静止不透明，但必须立刻阻断底层导航并仅启用栈顶返回
        val entering =
            PageStackLayerPlan.resolve(
                pages = listOf(AppPage.Settings),
                shown = listOf(AppPage.Settings),
                settledOpaque = emptySet(),
            )
        assertTrue(entering.blocksUnderlyingNavigation)
        assertFalse(entering.exitingBackGuardEnabled)
        assertEquals(1, entering.entries.size)
        assertTrue(entering.entries[0].backDispatcherEnabled)
        assertFalse(entering.entries[0].occluded)

        // 双页静止：仅栈顶 RemoteHosts 获返回权，下层 Settings 遮挡且断电
        val twoSettled =
            PageStackLayerPlan.resolve(
                pages = listOf(AppPage.Settings, AppPage.RemoteHosts),
                shown = listOf(AppPage.Settings, AppPage.RemoteHosts),
                settledOpaque = setOf(AppPage.Settings, AppPage.RemoteHosts),
            )
        assertTrue(twoSettled.blocksUnderlyingNavigation)
        assertFalse(twoSettled.exitingBackGuardEnabled)
        assertTrue(twoSettled.entries[0].occluded)
        assertFalse(twoSettled.entries[0].backDispatcherEnabled)
        assertFalse(twoSettled.entries[1].occluded)
        assertTrue(twoSettled.entries[1].backDispatcherEnabled)

        // SC-02 单页退场：pages 已空但 shown 仍在播退场，守门启动且底层保持隔离
        val exitingLast =
            PageStackLayerPlan.resolve(
                pages = emptyList(),
                shown = listOf(AppPage.Settings),
                settledOpaque = emptySet(),
            )
        assertTrue(exitingLast.topIsExiting)
        assertTrue(exitingLast.exitingBackGuardEnabled)
        assertTrue(exitingLast.blocksUnderlyingNavigation)
        assertFalse(exitingLast.entries[0].backDispatcherEnabled)

        // SC-02 双页退顶：RemoteHosts 退场期间守门拦截连按，避免穿透关闭 Settings
        val exitingTopOfTwo =
            PageStackLayerPlan.resolve(
                pages = listOf(AppPage.Settings),
                shown = listOf(AppPage.Settings, AppPage.RemoteHosts),
                settledOpaque = setOf(AppPage.Settings),
            )
        assertTrue(exitingTopOfTwo.topIsExiting)
        assertTrue(exitingTopOfTwo.exitingBackGuardEnabled)
        assertTrue(exitingTopOfTwo.entries.none { it.backDispatcherEnabled })

        // 退场途中新开页面：新页压在 order 顶端，立即切回正常返回分发
        val reopenedOverExiting =
            PageStackLayerPlan.resolve(
                pages = listOf(AppPage.RemoteHosts),
                shown = listOf(AppPage.Settings),
                settledOpaque = emptySet(),
            )
        assertFalse(reopenedOverExiting.topIsExiting)
        assertFalse(reopenedOverExiting.exitingBackGuardEnabled)
        assertEquals(listOf(AppPage.Settings, AppPage.RemoteHosts), reopenedOverExiting.order)
        assertFalse(reopenedOverExiting.entries[0].backDispatcherEnabled)
        assertTrue(reopenedOverExiting.entries[1].backDispatcherEnabled)

        // 非法状态组合直接被构造期断言拒绝
        assertThrows(IllegalArgumentException::class.java) {
            PageStackEntryState(
                entry = AppPage.Settings,
                active = false,
                occluded = false,
                backDispatcherEnabled = true,
                indicatorsActive = false,
            )
        }
        assertThrows(IllegalArgumentException::class.java) {
            PageStackEntryState(
                entry = AppPage.Settings,
                active = true,
                occluded = true,
                backDispatcherEnabled = true,
                indicatorsActive = false,
            )
        }
    }

    @Test
    fun occludedLifecycleOwnerClampsWhenOccludedAndDestroysOnDetach() {
        val parentOwner =
            object : LifecycleOwner {
                val reg = LifecycleRegistry.createUnsafe(this)
                override val lifecycle: Lifecycle
                    get() = reg
            }
        parentOwner.reg.currentState = Lifecycle.State.RESUMED

        val child =
            OccludedLifecycleOwner(
                parentOwner.lifecycle,
                initialOccluded = false,
                enforceMainThread = false,
            )
        val events = mutableListOf<Lifecycle.Event>()
        child.lifecycle.addObserver(LifecycleEventObserver { _, event -> events += event })
        child.attach()
        assertEquals(Lifecycle.State.RESUMED, child.lifecycle.currentState)

        child.setOccludedSync(true)
        assertEquals(Lifecycle.State.CREATED, child.lifecycle.currentState)

        child.setOccludedSync(false)
        assertEquals(Lifecycle.State.RESUMED, child.lifecycle.currentState)

        child.detach()
        assertEquals(Lifecycle.State.DESTROYED, child.lifecycle.currentState)
        assertTrue("detach 应派发 ON_DESTROY", Lifecycle.Event.ON_DESTROY in events)

        // 脱离后父生命周期或遮挡状态变化不得复活已销毁的子生命周期
        parentOwner.reg.currentState = Lifecycle.State.STARTED
        child.setOccludedSync(false)
        assertEquals(Lifecycle.State.DESTROYED, child.lifecycle.currentState)
    }

    @Test
    fun drawerScaledImeBottomInterpolatesContinuously() {
        assertEquals(
            900,
            scaledImeBottomPx(baseBottomPx = 100, withImeBottomPx = 900, drawerProgress = 0f),
        )
        assertEquals(
            700,
            scaledImeBottomPx(baseBottomPx = 100, withImeBottomPx = 900, drawerProgress = 0.25f),
        )
        assertEquals(
            500,
            scaledImeBottomPx(baseBottomPx = 100, withImeBottomPx = 900, drawerProgress = 0.5f),
        )
        assertEquals(
            300,
            scaledImeBottomPx(baseBottomPx = 100, withImeBottomPx = 900, drawerProgress = 0.75f),
        )
        assertEquals(
            100,
            scaledImeBottomPx(baseBottomPx = 100, withImeBottomPx = 900, drawerProgress = 1f),
        )
        assertEquals(
            100,
            scaledImeBottomPx(baseBottomPx = 100, withImeBottomPx = 80, drawerProgress = 0.5f),
        )
        assertEquals(
            900,
            scaledImeBottomPx(
                baseBottomPx = 100,
                withImeBottomPx = 900,
                drawerProgress = Float.NaN,
            ),
        )
    }

    @Test
    fun gestureClassificationHelpersCoverLeftEdgeOverflowAndLongPressMicroJitter() {
        assertTrue(
            shouldYieldLeftEdgeToSystemBack(
                downX = 12f,
                leftEdgeYieldPx = 78f,
                drawerRevealed = false,
            ),
        )
        assertFalse(
            shouldYieldLeftEdgeToSystemBack(
                downX = 80f,
                leftEdgeYieldPx = 78f,
                drawerRevealed = false,
            ),
        )
        assertFalse(
            shouldYieldLeftEdgeToSystemBack(
                downX = 12f,
                leftEdgeYieldPx = 78f,
                drawerRevealed = true,
            ),
        )

        assertEquals(
            HorizontalDragDecision.Undecided,
            classifyHorizontalDrag(totalX = 10f, totalY = 4f, touchSlop = 24f),
        )
        assertEquals(
            HorizontalDragDecision.LockHorizontal,
            classifyHorizontalDrag(totalX = 24f, totalY = 8f, touchSlop = 24f),
        )
        assertEquals(
            HorizontalDragDecision.YieldVertical,
            classifyHorizontalDrag(totalX = 12f, totalY = 26f, touchSlop = 24f),
        )

        // 初期立即滑动：超 slop 立刻放行
        assertEquals(
            LongPressMoveDecision.Abort,
            classifyLongPressMove(
                elapsedMs = 40L,
                totalDx = 26f,
                totalDy = 0f,
                stepDx = 12f,
                stepDy = 0f,
                touchSlop = 24f,
            ),
        )
        // 蓄力保护期内微小点击抖动（< 0.75×slop）：不消费，避免打断子控件慢速点击
        assertEquals(
            LongPressMoveDecision.Continue,
            classifyLongPressMove(
                elapsedMs = LongPressMicroJitterGuardDelayMs + 30L,
                totalDx = 6f,
                totalDy = 1f,
                stepDx = 6f,
                stepDy = 1f,
                touchSlop = 24f,
            ),
        )
        // 蓄力保护期内水平微抖逼近 touchSlop（[0.75×, 1.35×]）：消费防抽屉劫持
        assertEquals(
            LongPressMoveDecision.ConsumeMicroJitter,
            classifyLongPressMove(
                elapsedMs = LongPressMicroJitterGuardDelayMs + 30L,
                totalDx = 20f,
                totalDy = 2f,
                stepDx = 8f,
                stepDy = 1f,
                touchSlop = 24f,
            ),
        )
        // 蓄力保护期内纵向明显移动：立即放行给垂直滚动
        assertEquals(
            LongPressMoveDecision.Abort,
            classifyLongPressMove(
                elapsedMs = LongPressMicroJitterGuardDelayMs + 50L,
                totalDx = 2f,
                totalDy = 28f,
                stepDx = 0f,
                stepDy = 10f,
                touchSlop = 24f,
            ),
        )
        // 蓄力保护期内大幅故意横滑（超 1.35×slop）：放行给抽屉
        assertEquals(
            LongPressMoveDecision.Abort,
            classifyLongPressMove(
                elapsedMs = LongPressMicroJitterGuardDelayMs + 50L,
                totalDx = 40f,
                totalDy = 0f,
                stepDx = 16f,
                stepDy = 0f,
                touchSlop = 24f,
            ),
        )
    }

    @Test
    fun imeHideFocusGuardPreservesFocusOnRotationOverlayAndPause() {
        var now = 1_000L
        val portrait = ImeFocusLayoutKey(orientation = 1, screenWidthDp = 375, screenHeightDp = 817)
        val landscape =
            ImeFocusLayoutKey(orientation = 2, screenWidthDp = 817, screenHeightDp = 375)
        val guard =
            ImeHideFocusGuard(
                initialImeVisible = false,
                initialLayoutKey = portrait,
                clockMs = { now },
                graceMs = 800L,
            )

        // 正常用户主动收起键盘：应清焦点
        assertFalse(guard.onImeVisibilityChanged(true, true, true, true, false))
        assertTrue(guard.onImeVisibilityChanged(false, true, true, true, false))

        // 权限窗/浮窗夺走窗口焦点（windowFocused = false）导致的 IME 隐藏：保留焦点
        assertFalse(guard.onImeVisibilityChanged(true, true, true, true, false))
        assertFalse(guard.onImeVisibilityChanged(false, true, false, true, false))

        // 透明 Activity 导致 ON_PAUSE（lifecycleResumed = false）：保留焦点
        assertFalse(guard.onImeVisibilityChanged(true, true, true, true, false))
        assertFalse(guard.onImeVisibilityChanged(false, true, true, false, false))

        // 底层被上层页面遮挡（pageOccluded = true）：保留焦点
        assertFalse(guard.onImeVisibilityChanged(true, true, true, true, false))
        assertFalse(guard.onImeVisibilityChanged(false, true, true, true, true))

        // 转屏触发的瞬时 IME 隐藏（宽限期内）：保留焦点
        assertFalse(guard.onImeVisibilityChanged(true, true, true, true, false))
        now = 2_000L
        guard.onLayoutKeyChanged(landscape)
        now = 2_150L
        assertFalse(guard.onImeVisibilityChanged(false, true, true, true, false))

        // 转屏后键盘重新显形，后续用户主动收起：正常清焦点
        now = 2_300L
        assertFalse(guard.onImeVisibilityChanged(true, true, true, true, false))
        now = 2_400L
        assertTrue(guard.onImeVisibilityChanged(false, true, true, true, false))

        // 转屏期间若键盘未隐藏，超过宽限期后用户主动收起仍应正常清焦点
        assertFalse(guard.onImeVisibilityChanged(true, true, true, true, false))
        now = 5_000L
        guard.onLayoutKeyChanged(portrait)
        now = 6_500L
        assertTrue(guard.onImeVisibilityChanged(false, true, true, true, false))
    }

    @Test
    fun imeEffectiveVisibilityIgnoresTransientFalseWhileInsetOrTargetRemainsPositive() {
        // 交互跟手拖曳中或推回展开 onEnd 瞬间 isImeVisible 闪假但键盘高度仍 > 0：必须视为仍可见，绝不得误清焦点
        assertTrue(
            isImeEffectivelyVisible(imeVisible = false, imeBottomPx = 540, imeTargetBottomPx = 0),
        )
        assertTrue(
            isImeEffectivelyVisible(imeVisible = false, imeBottomPx = 0, imeTargetBottomPx = 959),
        )
        assertTrue(
            isImeEffectivelyVisible(imeVisible = true, imeBottomPx = 0, imeTargetBottomPx = 0),
        )
        assertFalse(
            isImeEffectivelyVisible(imeVisible = false, imeBottomPx = 0, imeTargetBottomPx = 0),
        )
    }
}
