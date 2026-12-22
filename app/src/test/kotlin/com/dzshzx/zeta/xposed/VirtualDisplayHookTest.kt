package com.dzshzx.zeta.xposed

import android.view.Display
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class VirtualDisplayHookTest {
    @Suppress("unused")
    private open class BaseFrameworkFake {
        private val mDisplayId: Int = 7
        private val mGlobalLock: Any = Any()

        fun canStealTopFocus(): Boolean = true

        fun hasOwnFocus(): Boolean = false

        fun getImePolicy(): Int = 1

        fun shouldSleep(): Boolean = true

        fun getRootTaskCount(): Int = 2
    }

    @Suppress("unused")
    private class HyperOs4ExtendedFake : BaseFrameworkFake() {
        // 模拟 HyperOS 4 在尾部追加额外参数的扩展重载
        fun moveRootTaskToDisplay(taskId: Int, displayId: Int, miuiExtraFlag: Boolean) = Unit

        fun requestDisplayStateLocked(
            state: Int,
            brightness: Float,
            sdrBrightness: Float,
            offload: Any?,
            hyperOsReason: Int,
        ): Runnable? = null

        fun getDisplayImePolicy(displayId: Int, extraContext: Any?): Int = 1

        fun computeImeDisplayIdForTarget(displayId: Int, validator: Any?, extra: Int): Int = 0

        fun createVirtualDisplayInternalNoOwnerUid(config: Any?, flags: Int): Int = 13

        fun createVirtualDisplayInternal(
            config: Any?,
            callback: Any?,
            projection: Any?,
            virtualDevice: Any?,
            policyController: Any?,
            packageName: String?,
            callingUid: Int,
            hyperOsExtraFlag: Int,
        ): Int = 12
    }

    @Test
    fun structuralMatcherFindsPrefixOverloadsAndSuperclassFields() {
        val fakeClass = HyperOs4ExtendedFake::class.java

        val idField =
            StructuralMatcher.findField(fakeClass, VirtualDisplaySignature.displayIdFieldQuery())
        assertNotNull("应能沿继承链找到父类 private mDisplayId", idField)
        assertEquals(7, idField!!.getInt(HyperOs4ExtendedFake()))

        val moveMethods =
            StructuralMatcher.findMethods(
                fakeClass,
                VirtualDisplaySignature.moveRootTaskToDisplayQuery(),
            )
        assertEquals("应兼容 HyperOS 4 尾部追加布尔参数", 1, moveMethods.size)
        assertEquals(3, moveMethods[0].parameterCount)

        val stateMethod =
            StructuralMatcher.findMethod(
                fakeClass,
                VirtualDisplaySignature.requestDisplayStateQuery(),
            )
        assertNotNull("应兼容 5 参数扩展的 requestDisplayStateLocked", stateMethod)
        assertEquals(5, stateMethod!!.parameterCount)

        val wmsIme =
            StructuralMatcher.findMethod(
                fakeClass,
                VirtualDisplaySignature.wmsGetDisplayImePolicyQuery(),
            )
        assertNotNull("应兼容 2 参数扩展的 getDisplayImePolicy", wmsIme)

        val immsCompute =
            StructuralMatcher.findMethods(
                fakeClass,
                VirtualDisplaySignature.immsComputeImeDisplayQuery(),
            )
        assertEquals(1, immsCompute.size)

        val createMethod =
            fakeClass.declaredMethods.single { it.name == "createVirtualDisplayInternal" }
        assertEquals(
            "即使 HyperOS 4 尾部追加 int 参数，也必须定位紧跟 String 包名之后的 callingUid 参数",
            6,
            VirtualDisplaySignature.ownerUidArgIndex(createMethod),
        )
        val noOwnerUidMethod =
            fakeClass.declaredMethods.single { it.name == "createVirtualDisplayInternalNoOwnerUid" }
        assertEquals(
            "缺少 String 包名上下文的单 int 参数绝不得误判为 ownerUid（防 flags=0 误认 ROOT_UID）",
            -1,
            VirtualDisplaySignature.ownerUidArgIndex(noOwnerUidMethod),
        )

        assertNull(
            StructuralMatcher.loadClassOrNull(
                "com.example.nonexistent.NeverExistsClass",
                fakeClass.classLoader,
            ),
        )
    }

    @Test
    fun reentrancyGuardTracksNestedDepthAndRecoversOnException() {
        val guard = ReentrancyGuard()
        assertFalse(guard.isActive)
        var innerActive = false
        guard.guard {
            assertTrue(guard.isActive)
            guard.guard { innerActive = guard.isActive }
            assertTrue("内层退出后外层仍应处于保护态", guard.isActive)
        }
        assertTrue(innerActive)
        assertFalse("全部退出后应归零", guard.isActive)

        runCatching {
            guard.guard { throw IllegalStateException("boom") }
        }
        assertFalse("抛出异常后必须释放线程局部计数", guard.isActive)
    }

    @Test
    fun circuitBreakerResetsOnSuccessTripsAtThreeAndUnhooksAllHandles() {
        val unhooked = ArrayList<String>()
        var trippedSub: String? = null
        val breaker =
            HookCircuitBreaker("FocusIsolation", maxConsecutiveErrors = 3) { sub, _ ->
                trippedSub = sub
            }
        breaker.register { unhooked += "h1" }
        breaker.register { unhooked += "h2" }
        assertEquals(2, breaker.handleCount)

        assertFalse(breaker.recordFailure(RuntimeException("e1")))
        assertFalse(breaker.recordFailure(RuntimeException("e2")))
        assertEquals(2, breaker.consecutiveErrors)
        breaker.recordSuccess()
        assertEquals("成功后连续异常计数必须清零", 0, breaker.consecutiveErrors)
        assertFalse(breaker.isTripped)

        // 连续 3 次失败触发熔断并自动解绑全部句柄
        val fallback1 = breaker.runGuarded(fallback = { "fb1" }) { error("boom-1") }
        val fallback2 = breaker.runGuarded(fallback = { "fb2" }) { error("boom-2") }
        val fallback3 = breaker.runGuarded(fallback = { "fb3" }) { error("boom-3") }
        assertEquals("fb1", fallback1)
        assertEquals("fb2", fallback2)
        assertEquals("fb3", fallback3)
        assertTrue(breaker.isTripped)
        assertEquals("FocusIsolation", trippedSub)
        assertEquals(listOf("h1", "h2"), unhooked)
        assertEquals(0, breaker.handleCount)

        // 熔断后再注册的新句柄立即解绑，且 runGuarded 直接走 fallback 不再执行 block
        breaker.register { unhooked += "late" }
        assertEquals(listOf("h1", "h2", "late"), unhooked)
        var blockExecuted = false
        val postTrip =
            breaker.runGuarded(fallback = { "safe-vdhelper" }) {
                blockExecuted = true
                "should-not-run"
            }
        assertEquals("safe-vdhelper", postTrip)
        assertFalse(blockExecuted)
    }

    @Test
    fun managedDisplayRegistryIsolatesVariantNameAndTracksSurfaceState() {
        val releaseReg = ManagedDisplayRegistry("zeta-background")
        val devReg = ManagedDisplayRegistry("zeta-background-dev")
        val tokenRelease = Any()
        val tokenDev = Any()
        val tokenThirdParty = Any()

        assertFalse(
            "第三方虚拟屏绝不纳入接管",
            releaseReg.register(10, "scrcpy-virtual", tokenThirdParty, hasSurface = true),
        )
        assertFalse(
            "主屏 displayId=0 绝不纳入接管",
            releaseReg.register(0, "zeta-background", Any(), hasSurface = true),
        )
        assertFalse(
            "正式版注册表绝不接管测试版虚拟屏",
            releaseReg.register(11, "zeta-background-dev", tokenDev, hasSurface = true),
        )
        assertFalse(
            "第三方 UID 即使伪造同名虚拟屏也必须被拒绝",
            releaseReg.register(
                displayId = 13,
                name = "zeta-background",
                appToken = Any(),
                hasSurface = true,
                ownerUid = 10_999,
                moduleUid = 10_234,
            ),
        )
        assertTrue(
            "VdHelper (SYSTEM_UID) 创建的本包虚拟屏允许登记",
            releaseReg.register(
                displayId = 12,
                name = "zeta-background",
                appToken = tokenRelease,
                hasSurface = true,
                ownerUid = VirtualDisplayPolicy.SYSTEM_UID,
                moduleUid = 10_234,
            ),
        )
        assertTrue(
            "本包多用户同 appId 创建的虚拟屏允许登记",
            devReg.register(
                displayId = 11,
                name = "zeta-background-dev",
                appToken = tokenDev,
                hasSurface = true,
                ownerUid = 1_010_234,
                moduleUid = 10_234,
            ),
        )

        assertTrue(releaseReg.isManaged(12))
        assertFalse(releaseReg.isManaged(11))
        assertTrue(releaseReg.hasActiveSurface(12))

        // VdHelper.sleep -> setSurface(null)
        assertTrue(releaseReg.updateSurfaceByToken(tokenRelease, hasSurface = false))
        assertFalse("休眠摘除 Surface 后应标记非活跃", releaseReg.hasActiveSurface(12))
        assertTrue("休眠期仍属于本包虚拟屏（保留焦点/IME 策略）", releaseReg.isManaged(12))

        // VdHelper.wake -> setSurface(surface)
        assertTrue(releaseReg.updateSurfaceByToken(tokenRelease, hasSurface = true))
        assertTrue(releaseReg.hasActiveSurface(12))

        // removeVirtualDisplayDeviceLocked
        assertNotNull(releaseReg.unregisterByToken(tokenRelease))
        assertFalse(releaseReg.isManaged(12))
        assertEquals(0, releaseReg.size())
    }

    @Test
    fun policyEnforcesFocusImeActiveScreenOffKeepAliveAndPreservesIdleSleep() {
        // 焦点隔离：仅作用于本包虚拟屏
        assertFalse(VirtualDisplayPolicy.canStealTopFocus(isManaged = true, original = true))
        assertTrue(VirtualDisplayPolicy.canStealTopFocus(isManaged = false, original = true))
        assertTrue(VirtualDisplayPolicy.hasOwnFocus(isManaged = true, original = false))
        assertFalse(VirtualDisplayPolicy.hasOwnFocus(isManaged = false, original = false))

        // IME 阻断：禁止回落主屏
        assertEquals(
            VirtualDisplayPolicy.IME_POLICY_HIDE,
            VirtualDisplayPolicy.effectiveImePolicy(isManaged = true, originalPolicy = 1),
        )
        assertEquals(
            1,
            VirtualDisplayPolicy.effectiveImePolicy(isManaged = false, originalPolicy = 1),
        )
        assertEquals(
            Display.INVALID_DISPLAY,
            VirtualDisplayPolicy.effectiveImeTargetDisplay(
                isManagedTarget = true,
                originalTargetDisplay = Display.DEFAULT_DISPLAY,
            ),
        )
        assertEquals(
            Display.DEFAULT_DISPLAY,
            VirtualDisplayPolicy.effectiveImeTargetDisplay(
                isManagedTarget = false,
                originalTargetDisplay = Display.DEFAULT_DISPLAY,
            ),
        )

        // 物理息屏保活：活跃态（hasSurface=true）保持 ON 且不 sleep；主动休眠（hasSurface=false）放行 OFF 与 sleep！
        assertEquals(
            VirtualDisplayPolicy.DISPLAY_STATE_ON,
            VirtualDisplayPolicy.effectiveDisplayState(
                isManaged = true,
                hasSurface = true,
                screenOffKeepAlive = true,
                requestedState = VirtualDisplayPolicy.DISPLAY_STATE_OFF,
            ),
        )
        assertEquals(
            "VdHelper.sleep 摘除 Surface 后必须放行 STATE_OFF 以保省电",
            VirtualDisplayPolicy.DISPLAY_STATE_OFF,
            VirtualDisplayPolicy.effectiveDisplayState(
                isManaged = true,
                hasSurface = false,
                screenOffKeepAlive = true,
                requestedState = VirtualDisplayPolicy.DISPLAY_STATE_OFF,
            ),
        )
        assertEquals(
            "非本包虚拟屏绝不篡改显示状态",
            VirtualDisplayPolicy.DISPLAY_STATE_OFF,
            VirtualDisplayPolicy.effectiveDisplayState(
                isManaged = false,
                hasSurface = true,
                screenOffKeepAlive = true,
                requestedState = VirtualDisplayPolicy.DISPLAY_STATE_OFF,
            ),
        )
        assertFalse(
            VirtualDisplayPolicy.effectiveShouldSleep(
                isManaged = true,
                hasSurface = true,
                screenOffKeepAlive = true,
                hasRootTasks = true,
                originalShouldSleep = true,
            ),
        )
        assertTrue(
            "没有任务栈的空虚拟屏不强行阻止休眠",
            VirtualDisplayPolicy.effectiveShouldSleep(
                isManaged = true,
                hasSurface = true,
                screenOffKeepAlive = true,
                hasRootTasks = false,
                originalShouldSleep = true,
            ),
        )
        assertTrue(
            "关闭息屏保活开关后原样返回",
            VirtualDisplayPolicy.effectiveShouldSleep(
                isManaged = true,
                hasSurface = true,
                screenOffKeepAlive = false,
                hasRootTasks = true,
                originalShouldSleep = true,
            ),
        )

        // 平滑切回主屏：必须按源任务所属 displayId 判定，绝不误介入外接屏/CarWith/小窗任务
        val reg = ManagedDisplayRegistry("zeta-background")
        assertTrue(reg.register(14, "zeta-background", Any(), hasSurface = true))
        assertTrue(
            VirtualDisplayPolicy.shouldResumeAfterHandoff(
                sourceDisplayId = 14,
                targetDisplayId = Display.DEFAULT_DISPLAY,
                registry = reg,
            ),
        )
        assertFalse(
            "即使本包存在活跃虚拟屏，外接屏/CarWith（display 99）移回主屏也不得误介入",
            VirtualDisplayPolicy.shouldResumeAfterHandoff(
                sourceDisplayId = 99,
                targetDisplayId = Display.DEFAULT_DISPLAY,
                registry = reg,
            ),
        )
        assertFalse(
            "目标非主屏时绝不介入",
            VirtualDisplayPolicy.shouldResumeAfterHandoff(
                sourceDisplayId = 14,
                targetDisplayId = 9,
                registry = reg,
            ),
        )
        assertFalse(
            "未知源屏（INVALID_DISPLAY）不得介入",
            VirtualDisplayPolicy.shouldResumeAfterHandoff(
                sourceDisplayId = Display.INVALID_DISPLAY,
                targetDisplayId = Display.DEFAULT_DISPLAY,
                registry = reg,
            ),
        )
    }

    @Test
    fun trustedCreatorUidRejectsZeroModuleUidForAppsAndAcceptsAnchoredAppUid() {
        // VdHelper（SYSTEM_UID / ROOT_UID）无论 moduleUid 是否已锚定均放行
        assertTrue(
            VirtualDisplayPolicy.isTrustedCreatorUid(
                ownerUid = VirtualDisplayPolicy.SYSTEM_UID,
                moduleUid = 0,
            ),
        )
        assertTrue(
            VirtualDisplayPolicy.isTrustedCreatorUid(
                ownerUid = VirtualDisplayPolicy.ROOT_UID,
                moduleUid = -1,
            ),
        )

        // LSPosed onSystemServerStarting 传 moduleUid == 0 未锚定前，绝不误放行应用 UID 或非系统 UID（如 shell 2000）
        assertFalse(VirtualDisplayPolicy.isTrustedCreatorUid(ownerUid = 10_240, moduleUid = 0))
        assertFalse(VirtualDisplayPolicy.isTrustedCreatorUid(ownerUid = 2_000, moduleUid = 2_000))

        // 锚定真实本包 UID（10240）后，放行同 appId（含多用户 1010240），拒绝其他第三方应用（10999）
        assertTrue(VirtualDisplayPolicy.isTrustedCreatorUid(ownerUid = 10_240, moduleUid = 10_240))
        assertTrue(
            VirtualDisplayPolicy.isTrustedCreatorUid(ownerUid = 1_010_240, moduleUid = 10_240),
        )
        assertFalse(VirtualDisplayPolicy.isTrustedCreatorUid(ownerUid = 10_999, moduleUid = 10_240))
    }
}
