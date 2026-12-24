package com.dzshzx.zeta.xposed

import android.content.Intent
import android.view.Display
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class VirtualDisplayNoAnimTest {
    @Suppress("unused")
    private open class FakeActivityOptions(
        private val displayId: Int = Display.INVALID_DISPLAY,
        private val throwOnRead: Boolean = false,
    ) {
        var readCount: Int = 0
            private set

        fun getLaunchDisplayId(): Int {
            readCount++
            if (throwOnRead) throw IllegalStateException("options-read-boom")
            return displayId
        }
    }

    @Suppress("unused") private class FieldOnlyOptions(private val mLaunchDisplayId: Int)

    @Suppress("unused") private class FakeDisplayContent(private val mDisplayId: Int)

    @Suppress("unused")
    private class FakeTaskDisplayArea(
        private val displayId: Int = Display.INVALID_DISPLAY,
        private val throwOnRead: Boolean = false,
    ) {
        var readCount: Int = 0
            private set

        fun getDisplayId(): Int {
            readCount++
            if (throwOnRead) throw IllegalStateException("tda-read-boom")
            return displayId
        }
    }

    @Suppress("unused")
    private class DisplayContentOnlyArea(private val mDisplayContent: FakeDisplayContent?)

    @Suppress("unused")
    private class FakeActivityRecord(
        private val displayId: Int = Display.INVALID_DISPLAY,
        private val throwOnRead: Boolean = false,
    ) {
        var readCount: Int = 0
            private set

        fun getDisplayId(): Int {
            readCount++
            if (throwOnRead) throw IllegalStateException("source-read-boom")
            return displayId
        }
    }

    /** 模拟 AOSP `Task` 继承自 `TaskFragment.getDisplayId()` 的层级结构。 */
    @Suppress("unused")
    private open class FakeTaskFragment(private val displayId: Int = Display.INVALID_DISPLAY) {
        var readCount: Int = 0
            private set

        protected fun getDisplayId(): Int {
            readCount++
            return displayId
        }
    }

    @Suppress("unused")
    private class FakeTask(displayId: Int = Display.INVALID_DISPLAY) : FakeTaskFragment(displayId)

    @Suppress("unused")
    private open class FakeActivityStarter(
        private var mOptions: FakeActivityOptions? = null,
        private var mPreferredTaskDisplayArea: FakeTaskDisplayArea? = null,
        private var mSourceRecord: FakeActivityRecord? = null,
        private var mInTask: FakeTask? = null,
        private var mLaunchFlags: Int = 0,
        private var mNoAnimation: Boolean = false,
    ) {
        private fun computeLaunchingTaskFlags() = Unit

        fun currentLaunchFlags(): Int = mLaunchFlags

        fun currentNoAnimation(): Boolean = mNoAnimation
    }

    /** 模拟 HyperOS 4 子类在尾部追加额外参数重载，同时父类持有 private 字段。 */
    @Suppress("unused")
    private class HyperOs4ExtendedStarter(
        options: FakeActivityOptions? = null,
        preferredTda: FakeTaskDisplayArea? = null,
        sourceRecord: FakeActivityRecord? = null,
        inTask: FakeTask? = null,
        launchFlags: Int = 0,
        noAnimation: Boolean = false,
    ) :
        FakeActivityStarter(
            mOptions = options,
            mPreferredTaskDisplayArea = preferredTda,
            mSourceRecord = sourceRecord,
            mInTask = inTask,
            mLaunchFlags = launchFlags,
            mNoAnimation = noAnimation,
        ) {
        private fun computeLaunchingTaskFlags(miuiExtraFlag: Boolean) = Unit
    }

    /** 模拟仅存在 `mDisplayContent` / `mLaunchDisplayId` 字段回退路径。 */
    @Suppress("unused")
    private class FallbackFieldStarter(
        private var mOptions: Any? = null,
        private var mPreferredTaskDisplayArea: Any? = null,
        private var mLaunchFlags: Int = 0,
        private var mNoAnimation: Boolean = false,
    ) {
        private fun computeLaunchingTaskFlags() = Unit

        fun currentLaunchFlags(): Int = mLaunchFlags

        fun currentNoAnimation(): Boolean = mNoAnimation
    }

    @Suppress("unused")
    private class IncompleteStarter(private var mLaunchFlags: Int = 0) {
        private fun computeLaunchingTaskFlags() = Unit
    }

    private fun managedRegistry(displayId: Int = 12): ManagedDisplayRegistry =
        ManagedDisplayRegistry("zeta-background").apply {
            assertTrue(
                register(
                    displayId = displayId,
                    name = "zeta-background",
                    appToken = Any(),
                    hasSurface = true,
                    ownerUid = VirtualDisplayPolicy.SYSTEM_UID,
                ),
            )
        }

    @Test
    fun targetDisplayResolutionFollowsStrictFourLevelPriority() {
        val noAnim = requireNotNull(VirtualDisplayNoAnim.bind(FakeActivityStarter::class.java))

        // 1. mOptions 优先级最高（压过 TDA / sourceRecord / inTask，且短路不再读取下级）
        val tda1 = FakeTaskDisplayArea(displayId = 20)
        val src1 = FakeActivityRecord(displayId = 21)
        val task1 = FakeTask(displayId = 22)
        val s1 =
            FakeActivityStarter(
                mOptions = FakeActivityOptions(displayId = 12),
                mPreferredTaskDisplayArea = tda1,
                mSourceRecord = src1,
                mInTask = task1,
            )
        assertEquals(12, noAnim.resolveTargetDisplayId(s1))
        assertEquals("命中 mOptions 后应短路不再读取下级 TDA", 0, tda1.readCount)
        assertEquals("命中 mOptions 后应短路不再读取下级 sourceRecord", 0, src1.readCount)
        assertEquals("命中 mOptions 后应短路不再读取下级 inTask", 0, task1.readCount)

        // 1b. mOptions 显式指定主屏 0 时同样短路，绝不回落至虚拟屏 sourceRecord
        val s1Main =
            FakeActivityStarter(
                mOptions = FakeActivityOptions(displayId = Display.DEFAULT_DISPLAY),
                mPreferredTaskDisplayArea = FakeTaskDisplayArea(displayId = 12),
                mSourceRecord = FakeActivityRecord(displayId = 12),
                mInTask = FakeTask(displayId = 12),
            )
        assertEquals(Display.DEFAULT_DISPLAY, noAnim.resolveTargetDisplayId(s1Main))

        // 2. mOptions 缺失或 INVALID_DISPLAY 时回落到 mPreferredTaskDisplayArea
        val src2 = FakeActivityRecord(displayId = 21)
        val s2 =
            FakeActivityStarter(
                mOptions = FakeActivityOptions(displayId = Display.INVALID_DISPLAY),
                mPreferredTaskDisplayArea = FakeTaskDisplayArea(displayId = 13),
                mSourceRecord = src2,
                mInTask = FakeTask(displayId = 22),
            )
        assertEquals(13, noAnim.resolveTargetDisplayId(s2))
        assertEquals(0, src2.readCount)

        // 2b. mPreferredTaskDisplayArea 为主屏 0 时停止回落，不误取虚拟屏 sourceRecord
        val s2Main =
            FakeActivityStarter(
                mOptions = null,
                mPreferredTaskDisplayArea =
                    FakeTaskDisplayArea(displayId = Display.DEFAULT_DISPLAY),
                mSourceRecord = FakeActivityRecord(displayId = 12),
                mInTask = FakeTask(displayId = 12),
            )
        assertEquals(Display.DEFAULT_DISPLAY, noAnim.resolveTargetDisplayId(s2Main))

        // 3. mOptions 与 mPreferredTaskDisplayArea 均不可用时回落到 mSourceRecord
        val task3 = FakeTask(displayId = 22)
        val s3 =
            FakeActivityStarter(
                mOptions = null,
                mPreferredTaskDisplayArea =
                    FakeTaskDisplayArea(displayId = Display.INVALID_DISPLAY),
                mSourceRecord = FakeActivityRecord(displayId = 14),
                mInTask = task3,
            )
        assertEquals(14, noAnim.resolveTargetDisplayId(s3))
        assertEquals(0, task3.readCount)

        // 3b. mSourceRecord 为主屏 0 时同样短路，不回落至虚拟屏 mInTask
        val s3Main =
            FakeActivityStarter(
                mOptions = null,
                mPreferredTaskDisplayArea = null,
                mSourceRecord = FakeActivityRecord(displayId = Display.DEFAULT_DISPLAY),
                mInTask = FakeTask(displayId = 12),
            )
        assertEquals(Display.DEFAULT_DISPLAY, noAnim.resolveTargetDisplayId(s3Main))

        // 4. 前三级均不可用时回落到 mInTask（继承自 TaskFragment.getDisplayId）
        val s4 =
            FakeActivityStarter(
                mOptions = null,
                mPreferredTaskDisplayArea = null,
                mSourceRecord = FakeActivityRecord(displayId = Display.INVALID_DISPLAY),
                mInTask = FakeTask(displayId = 15),
            )
        assertEquals(15, noAnim.resolveTargetDisplayId(s4))

        // 5. 四级均缺失或无效返回 INVALID_DISPLAY
        val sNone = FakeActivityStarter()
        assertEquals(Display.INVALID_DISPLAY, noAnim.resolveTargetDisplayId(sNone))

        // 纯策略函数与反射解析结果完全一致
        assertEquals(
            12,
            VirtualDisplayPolicy.resolveLaunchTargetDisplayId(12, 20, 21, 22),
        )
        assertEquals(
            Display.DEFAULT_DISPLAY,
            VirtualDisplayPolicy.resolveLaunchTargetDisplayId(Display.DEFAULT_DISPLAY, 12, 12, 12),
        )
        assertEquals(
            13,
            VirtualDisplayPolicy.resolveLaunchTargetDisplayId(Display.INVALID_DISPLAY, 13, 21, 22),
        )
        assertEquals(
            14,
            VirtualDisplayPolicy.resolveLaunchTargetDisplayId(
                Display.INVALID_DISPLAY,
                Display.INVALID_DISPLAY,
                14,
                22,
            ),
        )
        assertEquals(
            15,
            VirtualDisplayPolicy.resolveLaunchTargetDisplayId(
                Display.INVALID_DISPLAY,
                Display.INVALID_DISPLAY,
                Display.INVALID_DISPLAY,
                15,
            ),
        )
        assertEquals(
            Display.INVALID_DISPLAY,
            VirtualDisplayPolicy.resolveLaunchTargetDisplayId(
                Display.INVALID_DISPLAY,
                Display.INVALID_DISPLAY,
                Display.INVALID_DISPLAY,
                Display.INVALID_DISPLAY,
            ),
        )
    }

    @Test
    fun managedVirtualDisplaySetsNoAnimationFlagAndPreservesExistingFlags() {
        val registry = managedRegistry(displayId = 12)
        val breaker = HookCircuitBreaker(VirtualDisplayNoAnim.SUBSYSTEM)
        val noAnim = requireNotNull(VirtualDisplayNoAnim.bind(HyperOs4ExtendedStarter::class.java))
        assertEquals("应同时匹配基类 0 参与 HyperOS 4 扩展重载", 2, noAnim.computeMethods.size)

        val initialFlags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP
        val starter =
            HyperOs4ExtendedStarter(
                sourceRecord = FakeActivityRecord(displayId = 12),
                launchFlags = initialFlags,
                noAnimation = false,
            )

        val applied =
            noAnim.onAfterComputeLaunchingTaskFlags(
                starter = starter,
                registry = registry,
                hookEnabled = true,
                noAnimEnabled = true,
                breaker = breaker,
            )

        assertTrue(applied)
        assertEquals(
            initialFlags or Intent.FLAG_ACTIVITY_NO_ANIMATION,
            starter.currentLaunchFlags(),
        )
        assertTrue(starter.currentNoAnimation())
        assertEquals(0, breaker.consecutiveErrors)
        assertFalse(breaker.isTripped)
    }

    @Test
    fun mainDisplayAndThirdPartyVirtualDisplayAreCompletelyUntouched() {
        val registry = managedRegistry(displayId = 12)
        val breaker = HookCircuitBreaker(VirtualDisplayNoAnim.SUBSYSTEM)
        val noAnim = requireNotNull(VirtualDisplayNoAnim.bind(FakeActivityStarter::class.java))

        // 主屏 display 0（未设无动画）：零修改
        val mainFlags = Intent.FLAG_ACTIVITY_NEW_TASK
        val mainStarter =
            FakeActivityStarter(
                mPreferredTaskDisplayArea =
                    FakeTaskDisplayArea(displayId = Display.DEFAULT_DISPLAY),
                mSourceRecord = FakeActivityRecord(displayId = 12),
                mLaunchFlags = mainFlags,
                mNoAnimation = false,
            )
        assertFalse(
            noAnim.onAfterComputeLaunchingTaskFlags(
                starter = mainStarter,
                registry = registry,
                hookEnabled = true,
                noAnimEnabled = true,
                breaker = breaker,
            ),
        )
        assertEquals(mainFlags, mainStarter.currentLaunchFlags())
        assertFalse(mainStarter.currentNoAnimation())

        // 主屏 display 0（调用方自行携带 NO_ANIMATION）：同样零修改，不清除既有标志
        val callerNoAnimFlags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_NO_ANIMATION
        val mainCallerNoAnim =
            FakeActivityStarter(
                mOptions = FakeActivityOptions(displayId = Display.DEFAULT_DISPLAY),
                mLaunchFlags = callerNoAnimFlags,
                mNoAnimation = true,
            )
        assertFalse(
            noAnim.onAfterComputeLaunchingTaskFlags(
                starter = mainCallerNoAnim,
                registry = registry,
                hookEnabled = true,
                noAnimEnabled = true,
                breaker = breaker,
            ),
        )
        assertEquals(callerNoAnimFlags, mainCallerNoAnim.currentLaunchFlags())
        assertTrue(mainCallerNoAnim.currentNoAnimation())

        // 第三方虚拟屏（display 25，未登记在 ManagedDisplayRegistry）：零修改
        val thirdPartyFlags = Intent.FLAG_ACTIVITY_NEW_TASK
        val thirdPartyStarter =
            FakeActivityStarter(
                mOptions = FakeActivityOptions(displayId = 25),
                mLaunchFlags = thirdPartyFlags,
                mNoAnimation = false,
            )
        assertFalse(
            noAnim.onAfterComputeLaunchingTaskFlags(
                starter = thirdPartyStarter,
                registry = registry,
                hookEnabled = true,
                noAnimEnabled = true,
                breaker = breaker,
            ),
        )
        assertEquals(thirdPartyFlags, thirdPartyStarter.currentLaunchFlags())
        assertFalse(thirdPartyStarter.currentNoAnimation())
    }

    @Test
    fun disabledHotToggleLeavesManagedDisplayUntouchedWithoutReflection() {
        val registry = managedRegistry(displayId = 12)
        val breaker = HookCircuitBreaker(VirtualDisplayNoAnim.SUBSYSTEM)
        val noAnim = requireNotNull(VirtualDisplayNoAnim.bind(FakeActivityStarter::class.java))

        assertEquals("vd_no_anim_enabled", VirtualDisplayHookConfig.KEY_NO_ANIM_ENABLED)
        assertTrue(VirtualDisplayHookConfig.DEFAULT_NO_ANIM_ENABLED)

        val options = FakeActivityOptions(displayId = 12)
        val starter =
            FakeActivityStarter(
                mOptions = options,
                mLaunchFlags = Intent.FLAG_ACTIVITY_NEW_TASK,
                mNoAnimation = false,
            )

        val applied =
            noAnim.onAfterComputeLaunchingTaskFlags(
                starter = starter,
                registry = registry,
                hookEnabled = true,
                noAnimEnabled = false,
                breaker = breaker,
            )

        assertFalse(applied)
        assertEquals("关闭热开关后应短路跳过反射读取", 0, options.readCount)
        assertEquals(Intent.FLAG_ACTIVITY_NEW_TASK, starter.currentLaunchFlags())
        assertFalse(starter.currentNoAnimation())
    }

    @Test
    fun threeConsecutiveErrorsTripIndependentCircuitBreakerAndUnhookWithoutAffectingSiblings() {
        val registry = managedRegistry(displayId = 12)
        val noAnimUnhooked = ArrayList<String>()
        val focusUnhooked = ArrayList<String>()
        var trippedSub: String? = null
        var trippedError: Throwable? = null

        val noAnimBreaker =
            HookCircuitBreaker(VirtualDisplayNoAnim.SUBSYSTEM, maxConsecutiveErrors = 3) { sub, err
                ->
                trippedSub = sub
                trippedError = err
            }
        val focusBreaker = HookCircuitBreaker("FocusIsolation", maxConsecutiveErrors = 3)
        noAnimBreaker.register { noAnimUnhooked += "noanim-0" }
        focusBreaker.register { focusUnhooked += "focus-0" }

        val noAnim = requireNotNull(VirtualDisplayNoAnim.bind(FakeActivityStarter::class.java))

        fun failingStarter(): FakeActivityStarter =
            FakeActivityStarter(
                mOptions = FakeActivityOptions(throwOnRead = true),
                mLaunchFlags = Intent.FLAG_ACTIVITY_NEW_TASK,
                mNoAnimation = false,
            )

        // 前 2 次异常不熔断，随后 1 次成功清零计数
        assertFalse(
            noAnim.onAfterComputeLaunchingTaskFlags(
                starter = failingStarter(),
                registry = registry,
                hookEnabled = true,
                noAnimEnabled = true,
                breaker = noAnimBreaker,
            ),
        )
        assertFalse(
            noAnim.onAfterComputeLaunchingTaskFlags(
                starter = failingStarter(),
                registry = registry,
                hookEnabled = true,
                noAnimEnabled = true,
                breaker = noAnimBreaker,
            ),
        )
        assertEquals(2, noAnimBreaker.consecutiveErrors)
        assertFalse(noAnimBreaker.isTripped)

        val healthyStarter =
            FakeActivityStarter(
                mInTask = FakeTask(displayId = 12),
                mLaunchFlags = Intent.FLAG_ACTIVITY_NEW_TASK,
                mNoAnimation = false,
            )
        assertTrue(
            noAnim.onAfterComputeLaunchingTaskFlags(
                starter = healthyStarter,
                registry = registry,
                hookEnabled = true,
                noAnimEnabled = true,
                breaker = noAnimBreaker,
            ),
        )
        assertEquals("成功调用后连续异常计数必须归零", 0, noAnimBreaker.consecutiveErrors)
        assertTrue(healthyStarter.currentNoAnimation())

        // 连续 3 次异常触发独立熔断并自动解绑，绝不影响既有子系统熔断器
        repeat(3) { idx ->
            val bad = failingStarter()
            assertFalse(
                noAnim.onAfterComputeLaunchingTaskFlags(
                    starter = bad,
                    registry = registry,
                    hookEnabled = true,
                    noAnimEnabled = true,
                    breaker = noAnimBreaker,
                ),
            )
            assertEquals(Intent.FLAG_ACTIVITY_NEW_TASK, bad.currentLaunchFlags())
            assertFalse(bad.currentNoAnimation())
            if (idx < 2) {
                assertFalse(noAnimBreaker.isTripped)
                assertTrue(noAnimUnhooked.isEmpty())
            }
        }

        assertTrue(noAnimBreaker.isTripped)
        assertEquals(VirtualDisplayNoAnim.SUBSYSTEM, trippedSub)
        assertTrue(
            "应透出真实底层异常而非 InvocationTargetException",
            trippedError is IllegalStateException,
        )
        assertEquals(listOf("noanim-0"), noAnimUnhooked)
        assertEquals(0, noAnimBreaker.handleCount)

        // 既有子系统熔断器完全隔离、丝毫不受影响
        assertFalse(focusBreaker.isTripped)
        assertEquals(1, focusBreaker.handleCount)
        assertTrue(focusUnhooked.isEmpty())

        // 熔断后即使收到合法托管虚拟屏请求也不再触碰 starter
        val postTripOptions = FakeActivityOptions(displayId = 12)
        val postTripStarter =
            FakeActivityStarter(
                mOptions = postTripOptions,
                mLaunchFlags = Intent.FLAG_ACTIVITY_NEW_TASK,
                mNoAnimation = false,
            )
        assertFalse(
            noAnim.onAfterComputeLaunchingTaskFlags(
                starter = postTripStarter,
                registry = registry,
                hookEnabled = true,
                noAnimEnabled = true,
                breaker = noAnimBreaker,
            ),
        )
        assertEquals(0, postTripOptions.readCount)
        assertEquals(Intent.FLAG_ACTIVITY_NEW_TASK, postTripStarter.currentLaunchFlags())
        assertFalse(postTripStarter.currentNoAnimation())
    }

    @Test
    fun fallbackFieldResolutionAndIncompleteStarterSafety() {
        assertNull(
            "缺少 mNoAnimation 的不完整类必须安全拒绝绑定",
            VirtualDisplayNoAnim.bind(IncompleteStarter::class.java),
        )

        val noAnim = requireNotNull(VirtualDisplayNoAnim.bind(FallbackFieldStarter::class.java))
        assertNotNull(noAnim)
        val registry = managedRegistry(displayId = 18)
        val breaker = HookCircuitBreaker(VirtualDisplayNoAnim.SUBSYSTEM)

        // mOptions 字段回退（mLaunchDisplayId）
        val byOptionsField =
            FallbackFieldStarter(
                mOptions = FieldOnlyOptions(mLaunchDisplayId = 18),
                mPreferredTaskDisplayArea = DisplayContentOnlyArea(FakeDisplayContent(0)),
            )
        assertEquals(18, noAnim.resolveTargetDisplayId(byOptionsField))
        assertTrue(
            noAnim.onAfterComputeLaunchingTaskFlags(
                starter = byOptionsField,
                registry = registry,
                hookEnabled = true,
                noAnimEnabled = true,
                breaker = breaker,
            ),
        )
        assertEquals(Intent.FLAG_ACTIVITY_NO_ANIMATION, byOptionsField.currentLaunchFlags())
        assertTrue(byOptionsField.currentNoAnimation())

        // mPreferredTaskDisplayArea 回退至 mDisplayContent.mDisplayId
        val byDcField =
            FallbackFieldStarter(
                mOptions = FieldOnlyOptions(mLaunchDisplayId = Display.INVALID_DISPLAY),
                mPreferredTaskDisplayArea = DisplayContentOnlyArea(FakeDisplayContent(18)),
            )
        assertEquals(18, noAnim.resolveTargetDisplayId(byDcField))

        // 签名探测包含 VirtualDisplayNoAnim 且不触碰任何 Transition.collect / collectExistenceChange
        val probes = VirtualDisplaySignature.probe(FakeActivityStarter::class.java.classLoader)
        assertTrue(
            "VirtualDisplaySignature.probe 必须暴露 VirtualDisplayNoAnim 探测项",
            probes.any { it.subsystem == VirtualDisplayNoAnim.SUBSYSTEM },
        )
        assertEquals(
            setOf("computeLaunchingTaskFlags"),
            VirtualDisplaySignature.computeLaunchingTaskFlagsQuery().names,
        )
    }
}
