package com.dzshzx.zeta.xposed

import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import android.hardware.display.VirtualDisplayConfig
import android.os.IBinder
import android.os.SystemClock
import android.view.Display
import android.view.Surface
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.WmsExcludeConfig
import io.github.libxposed.api.XposedInterface
import io.github.libxposed.api.XposedModule
import java.lang.reflect.Field
import java.lang.reflect.InvocationTargetException
import java.lang.reflect.Method
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger

/**
 * 后台虚拟屏注册项：仅记录由本包（[AppVariant.virtualDisplayName]）创建的虚拟屏，绝不触碰系统或其他应用虚拟屏。 [hasSurface]
 * 区分「活跃运行（true）」与「Zeta 主动调用 `VdHelper.sleep` 摘除 Surface 的休眠态（false）」。
 */
internal data class ManagedVirtualDisplay(
    val displayId: Int,
    val name: String,
    val appToken: Any?,
    val hasSurface: Boolean,
    val createdAtMs: Long,
)

/**
 * 线程安全的本包虚拟屏注册表（纯 JVM 可测）。 只认严格匹配 [managedName] 的虚拟屏（正式版 `zeta-background`，测试版
 * `zeta-background-dev`），确保双包并存互不干扰。
 */
internal class ManagedDisplayRegistry(val managedName: String) {
    private val byId = ConcurrentHashMap<Int, ManagedVirtualDisplay>()
    private val tokenToId = ConcurrentHashMap<Any, Int>()

    fun matchesManagedName(name: String?): Boolean = name == managedName

    fun register(
        displayId: Int,
        name: String?,
        appToken: Any?,
        hasSurface: Boolean,
        ownerUid: Int = VirtualDisplayPolicy.SYSTEM_UID,
        moduleUid: Int = VirtualDisplayPolicy.SYSTEM_UID,
        nowMs: Long = 0L,
    ): Boolean {
        if (displayId <= Display.DEFAULT_DISPLAY) return false
        if (!matchesManagedName(name)) return false
        if (!VirtualDisplayPolicy.isTrustedCreatorUid(ownerUid, moduleUid)) return false
        val entry =
            ManagedVirtualDisplay(
                displayId = displayId,
                name = name!!,
                appToken = appToken,
                hasSurface = hasSurface,
                createdAtMs = nowMs,
            )
        byId[displayId] = entry
        if (appToken != null) tokenToId[appToken] = displayId
        return true
    }

    fun updateSurfaceByToken(appToken: Any?, hasSurface: Boolean): Boolean {
        if (appToken == null) return false
        val id = tokenToId[appToken] ?: return false
        return byId.computeIfPresent(id) { _, cur -> cur.copy(hasSurface = hasSurface) } != null
    }

    fun unregisterByToken(appToken: Any?): ManagedVirtualDisplay? {
        if (appToken == null) return null
        val id = tokenToId.remove(appToken) ?: return null
        return byId.remove(id)
    }

    fun unregisterById(displayId: Int): ManagedVirtualDisplay? {
        val removed = byId.remove(displayId) ?: return null
        removed.appToken?.let { tokenToId.remove(it, displayId) }
        return removed
    }

    fun get(displayId: Int): ManagedVirtualDisplay? = byId[displayId]

    fun getByToken(appToken: Any?): ManagedVirtualDisplay? =
        appToken?.let { tokenToId[it] }?.let { byId[it] }

    fun isManaged(displayId: Int): Boolean =
        displayId > Display.DEFAULT_DISPLAY && byId.containsKey(displayId)

    fun isManagedToken(appToken: Any?): Boolean =
        appToken != null && tokenToId.containsKey(appToken)

    fun hasActiveSurface(displayId: Int): Boolean = byId[displayId]?.hasSurface == true

    fun hasActiveSurfaceByToken(appToken: Any?): Boolean = getByToken(appToken)?.hasSurface == true

    fun isEmpty(): Boolean = byId.isEmpty()

    fun size(): Int = byId.size

    fun clear() {
        byId.clear()
        tokenToId.clear()
    }
}

/**
 * 虚拟屏五项系统增强的纯裁决策略（纯 JVM 单测覆盖，无 Android 运行时依赖）：
 * 1. FocusIsolation：独立焦点且禁止抢占主屏焦点；
 * 2. ImeBlock：始终强制 `DISPLAY_IME_POLICY_HIDE(2)`，阻断输入法窗口回落主屏；
 * 3. ScreenOffVisibility：仅对「Surface 仍挂载（活跃态）」的本包虚拟屏保持息屏保活与亮屏可见； Zeta 主动 `VdHelper.sleep` 摘除 Surface
 *    后自动恢复系统正常休眠省电；
 * 4. SmoothHandoff：任务栈从本包虚拟屏迁回主屏后主动唤醒焦点顶层 Activity；
 * 5. VirtualDisplayNoAnim：托管虚拟屏跨 Activity 跳转去动画，仅在 `ActivityStarter.computeLaunchingTaskFlags` 后置按
 *    4 级优先级判定目标屏并注入 `FLAG_ACTIVITY_NO_ANIMATION` 与 `mNoAnimation = true`。
 */
internal object VirtualDisplayPolicy {
    const val IME_POLICY_HIDE = 2
    const val DISPLAY_STATE_OFF = 1
    const val DISPLAY_STATE_ON = 2
    const val ROOT_UID = 0
    const val SYSTEM_UID = 1000

    /**
     * 双重身份认证（名称 + 创建者 UID）： 只放行 `VdHelper`（`ROOT_UID`/`SYSTEM_UID`）或经核验的本包同 `appId`（`>= 10_000`）
     * 进程创建的虚拟屏，防止第三方应用伪造同名虚拟屏越权套用焦点隔离、IME 阻断或息屏保活； 同时严防 LSPosed API 102 `onSystemServerStarting` 传
     * `moduleUid == 0` 误匹配非应用 UID。
     */
    fun isTrustedCreatorUid(ownerUid: Int, moduleUid: Int): Boolean {
        if (ownerUid == SYSTEM_UID || ownerUid == ROOT_UID) return true
        if (
            !PackageIntegrityVerifier.isValidAppUid(ownerUid) ||
                !PackageIntegrityVerifier.isValidAppUid(moduleUid)
        ) {
            return false
        }
        return PackageIntegrityVerifier.appIdOf(ownerUid) ==
            PackageIntegrityVerifier.appIdOf(moduleUid)
    }

    fun shouldResumeAfterHandoff(
        sourceDisplayId: Int,
        targetDisplayId: Int,
        registry: ManagedDisplayRegistry,
        mainDisplayId: Int = Display.DEFAULT_DISPLAY,
    ): Boolean =
        shouldResumeAfterHandoff(
            sourceIsManaged = registry.isManaged(sourceDisplayId),
            targetDisplayId = targetDisplayId,
            mainDisplayId = mainDisplayId,
        )

    fun canStealTopFocus(isManaged: Boolean, original: Boolean): Boolean =
        if (isManaged) false else original

    fun hasOwnFocus(isManaged: Boolean, original: Boolean): Boolean =
        if (isManaged) true else original

    fun effectiveImePolicy(isManaged: Boolean, originalPolicy: Int): Int =
        if (isManaged) IME_POLICY_HIDE else originalPolicy

    fun effectiveImeTargetDisplay(isManagedTarget: Boolean, originalTargetDisplay: Int): Int =
        if (isManagedTarget) Display.INVALID_DISPLAY else originalTargetDisplay

    /**
     * 物理息屏时保持本包活跃虚拟屏不进入 `STATE_OFF`； 若 `hasSurface == false`（Zeta 主动 `VdHelper.sleep` 摘除
     * Surface）或开关关闭，则放行 `STATE_OFF`。
     */
    fun effectiveDisplayState(
        isManaged: Boolean,
        hasSurface: Boolean,
        screenOffKeepAlive: Boolean,
        requestedState: Int,
    ): Int =
        if (isManaged && hasSurface && screenOffKeepAlive && requestedState == DISPLAY_STATE_OFF) {
            DISPLAY_STATE_ON
        } else {
            requestedState
        }

    /** 仅在本包活跃虚拟屏仍有任务栈且开启息屏保活时阻止 `DisplayContent.shouldSleep()`。 */
    fun effectiveShouldSleep(
        isManaged: Boolean,
        hasSurface: Boolean,
        screenOffKeepAlive: Boolean,
        hasRootTasks: Boolean,
        originalShouldSleep: Boolean,
    ): Boolean =
        if (isManaged && hasSurface && screenOffKeepAlive && hasRootTasks) {
            false
        } else {
            originalShouldSleep
        }

    fun shouldResumeAfterHandoff(
        sourceIsManaged: Boolean,
        targetDisplayId: Int,
        mainDisplayId: Int = Display.DEFAULT_DISPLAY,
    ): Boolean = sourceIsManaged && targetDisplayId == mainDisplayId

    /**
     * 按严格优先级解析 `ActivityStarter` 启动目标屏 ID： `mOptions?.launchDisplayId` →
     * `mPreferredTaskDisplayArea?.displayId` → `mSourceRecord?.displayId` → `mInTask?.displayId`。
     * 任一级给出有效屏 ID（`>= Display.DEFAULT_DISPLAY`，含主屏 0）即停止回落， 防止「虚拟屏内显式向主屏发起启动」误回落至源虚拟屏。
     */
    fun resolveLaunchTargetDisplayId(
        optionsLaunchDisplayId: Int,
        preferredTdaDisplayId: Int,
        sourceRecordDisplayId: Int,
        inTaskDisplayId: Int,
    ): Int =
        when {
            optionsLaunchDisplayId >= Display.DEFAULT_DISPLAY -> optionsLaunchDisplayId
            preferredTdaDisplayId >= Display.DEFAULT_DISPLAY -> preferredTdaDisplayId
            sourceRecordDisplayId >= Display.DEFAULT_DISPLAY -> sourceRecordDisplayId
            inTaskDisplayId >= Display.DEFAULT_DISPLAY -> inTaskDisplayId
            else -> Display.INVALID_DISPLAY
        }

    /** 仅当去动画热开关开启且目标屏命中本包托管虚拟屏注册表时才注入无动画标志；主屏与第三方虚拟屏恒返回 false。 */
    fun shouldSuppressLaunchAnimation(
        targetDisplayId: Int,
        registry: ManagedDisplayRegistry,
        noAnimEnabled: Boolean,
    ): Boolean = noAnimEnabled && registry.isManaged(targetDisplayId)
}

/** 子系统结构化签名探测结果（用于 HyperOS 4 / Android 17 dry-run 自检与诊断日志）。 */
internal data class SubsystemProbe(
    val subsystem: String,
    val matched: Boolean,
    val detail: String,
)

/**
 * 面向 AOSP Android 15-17 与 HyperOS 4 `services.jar` 的结构化签名表。 所有查询仅依赖公开 AOSP 框架类名与结构化前缀匹配，容忍 OEM
 * 在尾部追加参数。
 */
internal object VirtualDisplaySignature {
    const val DMS_CLASS = "com.android.server.display.DisplayManagerService"
    const val VDA_CLASS = "com.android.server.display.VirtualDisplayAdapter"
    const val VDD_CLASS = "com.android.server.display.VirtualDisplayAdapter\$VirtualDisplayDevice"
    const val DISPLAY_CONTENT_CLASS = "com.android.server.wm.DisplayContent"
    const val WMS_CLASS = "com.android.server.wm.WindowManagerService"
    const val IMMS_CLASS = "com.android.server.inputmethod.InputMethodManagerService"
    const val ATMS_CLASS = "com.android.server.wm.ActivityTaskManagerService"
    const val RWC_CLASS = "com.android.server.wm.RootWindowContainer"
    const val ACTIVITY_STARTER_CLASS = "com.android.server.wm.ActivityStarter"

    fun contextFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mContext"),
            fieldType = Context::class.java,
        )

    fun createVirtualDisplayQuery(configClass: Class<*>?): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("createVirtualDisplayInternal"),
            returnType = Int::class.javaPrimitiveType,
            paramTypePrefix = listOf(configClass),
            minParams = 3,
        )

    fun setSurfaceQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("setVirtualDisplaySurfaceLocked"),
            returnType = Void.TYPE,
            paramTypePrefix = listOf(IBinder::class.java, Surface::class.java),
            minParams = 2,
        )

    fun removeDeviceQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("removeVirtualDisplayDeviceLocked"),
            paramTypePrefix = listOf(IBinder::class.java),
            minParams = 1,
        )

    fun canStealTopFocusQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("canStealTopFocus"),
            returnType = Boolean::class.javaPrimitiveType,
            exactParamTypes = emptyList(),
        )

    fun hasOwnFocusQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("hasOwnFocus"),
            returnType = Boolean::class.javaPrimitiveType,
            exactParamTypes = emptyList(),
        )

    fun displayContentImePolicyQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getImePolicy"),
            returnType = Int::class.javaPrimitiveType,
            exactParamTypes = emptyList(),
        )

    fun wmsGetDisplayImePolicyQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getDisplayImePolicy"),
            returnType = Int::class.javaPrimitiveType,
            paramTypePrefix = listOf(Int::class.javaPrimitiveType),
            minParams = 1,
            maxParams = 2,
        )

    fun immsComputeImeDisplayQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("computeImeDisplayIdForTarget", "computeImeDisplayIdForTargetInner"),
            returnType = Int::class.javaPrimitiveType,
            paramTypePrefix = listOf(Int::class.javaPrimitiveType),
            minParams = 2,
            maxParams = 4,
        )

    fun shouldSleepQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("shouldSleep"),
            returnType = Boolean::class.javaPrimitiveType,
            exactParamTypes = emptyList(),
        )

    fun getRootTaskCountQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getRootTaskCount"),
            returnType = Int::class.javaPrimitiveType,
            exactParamTypes = emptyList(),
        )

    fun requestDisplayStateQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("requestDisplayStateLocked"),
            paramTypePrefix = listOf(Int::class.javaPrimitiveType),
            minParams = 3,
            maxParams = 5,
        )

    fun moveRootTaskToDisplayQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("moveRootTaskToDisplay", "moveRootTaskToDisplayOnTopOrBottom"),
            returnType = Void.TYPE,
            paramTypePrefix = listOf(Int::class.javaPrimitiveType, Int::class.javaPrimitiveType),
            minParams = 2,
            maxParams = 4,
        )

    fun resumeFocusedTasksQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("resumeFocusedTasksTopActivities"),
            returnType = Boolean::class.javaPrimitiveType,
            exactParamTypes = emptyList(),
        )

    fun taskLookupQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getRootTask", "anyTaskForId"),
            exactParamTypes = listOf(Int::class.javaPrimitiveType),
        )

    fun getDisplayContentQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getDisplayContent"),
            exactParamTypes = emptyList(),
        )

    /**
     * 定位 `createVirtualDisplayInternal` 的 `callingUid`/`ownerUid` 参数下标（优先取紧跟 `String` 包名之后的 `int`
     * 参数）。
     */
    fun ownerUidArgIndex(method: Method): Int {
        val types = method.parameterTypes
        for (i in 1 until types.size) {
            if (types[i] == Int::class.javaPrimitiveType && types[i - 1] == String::class.java) {
                return i
            }
        }
        return -1
    }

    fun displayIdFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mDisplayId"),
            fieldType = Int::class.javaPrimitiveType,
            assignable = false,
        )

    fun appTokenFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mAppToken"),
            fieldType = IBinder::class.java,
            assignable = true,
        )

    fun surfaceFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mSurface"),
            fieldType = Surface::class.java,
            assignable = true,
        )

    fun rootWindowContainerFieldQuery(rwcClass: Class<*>?): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mRootWindowContainer"),
            fieldType = rwcClass,
            assignable = true,
        )

    fun globalLockFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mGlobalLock"),
            fieldType = Any::class.java,
            assignable = true,
        )

    fun computeLaunchingTaskFlagsQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("computeLaunchingTaskFlags"),
            returnType = Void.TYPE,
            minParams = 0,
            maxParams = 3,
        )

    fun launchFlagsFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mLaunchFlags"),
            fieldType = Int::class.javaPrimitiveType,
            assignable = false,
        )

    fun noAnimationFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mNoAnimation"),
            fieldType = Boolean::class.javaPrimitiveType,
            assignable = false,
        )

    fun optionsFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mOptions"),
            fieldType = Any::class.java,
            assignable = true,
        )

    fun preferredTaskDisplayAreaFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mPreferredTaskDisplayArea"),
            fieldType = Any::class.java,
            assignable = true,
        )

    fun sourceRecordFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mSourceRecord"),
            fieldType = Any::class.java,
            assignable = true,
        )

    fun inTaskFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mInTask"),
            fieldType = Any::class.java,
            assignable = true,
        )

    fun optionsLaunchDisplayIdMethodQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getLaunchDisplayId"),
            returnType = Int::class.javaPrimitiveType,
            exactParamTypes = emptyList(),
        )

    fun optionsLaunchDisplayIdFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mLaunchDisplayId"),
            fieldType = Int::class.javaPrimitiveType,
            assignable = false,
        )

    fun getDisplayIdMethodQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getDisplayId"),
            returnType = Int::class.javaPrimitiveType,
            exactParamTypes = emptyList(),
        )

    fun displayContentFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mDisplayContent"),
            fieldType = Any::class.java,
            assignable = true,
        )

    /** 在不挂任何 Hook 的前提下探测全部子系统签名，供安装前校验与诊断日志输出。 */
    fun probe(loader: ClassLoader?): List<SubsystemProbe> {
        val dms = StructuralMatcher.loadClassOrNull(DMS_CLASS, loader)
        val vda = StructuralMatcher.loadClassOrNull(VDA_CLASS, loader)
        val vdd = StructuralMatcher.loadClassOrNull(VDD_CLASS, loader)
        val dc = StructuralMatcher.loadClassOrNull(DISPLAY_CONTENT_CLASS, loader)
        val wms = StructuralMatcher.loadClassOrNull(WMS_CLASS, loader)
        val imms = StructuralMatcher.loadClassOrNull(IMMS_CLASS, loader)
        val atms = StructuralMatcher.loadClassOrNull(ATMS_CLASS, loader)
        val rwc = StructuralMatcher.loadClassOrNull(RWC_CLASS, loader)
        val starter = StructuralMatcher.loadClassOrNull(ACTIVITY_STARTER_CLASS, loader)
        val vdcClass =
            StructuralMatcher.loadClassOrNull(
                "android.hardware.display.VirtualDisplayConfig",
                loader,
            )

        val trackCreate = dms?.let {
            StructuralMatcher.findMethod(it, createVirtualDisplayQuery(vdcClass))
        }
        val trackSetSurf = vda?.let { StructuralMatcher.findMethod(it, setSurfaceQuery()) }
        val trackRemove = vda?.let { StructuralMatcher.findMethod(it, removeDeviceQuery()) }

        val dcDisplayId = dc?.let { StructuralMatcher.findField(it, displayIdFieldQuery()) }
        val steal = dc?.let { StructuralMatcher.findMethod(it, canStealTopFocusQuery()) }
        val ownFocus = dc?.let { StructuralMatcher.findMethod(it, hasOwnFocusQuery()) }

        val dcIme = dc?.let { StructuralMatcher.findMethod(it, displayContentImePolicyQuery()) }
        val wmsIme = wms?.let { StructuralMatcher.findMethod(it, wmsGetDisplayImePolicyQuery()) }
        val immsCompute =
            imms?.let { StructuralMatcher.findMethods(it, immsComputeImeDisplayQuery()) }.orEmpty()

        val shouldSleep = dc?.let { StructuralMatcher.findMethod(it, shouldSleepQuery()) }
        val vddState = vdd?.let { StructuralMatcher.findMethod(it, requestDisplayStateQuery()) }

        val atmsMove =
            atms?.let { StructuralMatcher.findMethods(it, moveRootTaskToDisplayQuery()) }.orEmpty()
        val rwcResume = rwc?.let { StructuralMatcher.findMethod(it, resumeFocusedTasksQuery()) }

        val starterCompute =
            starter
                ?.let { StructuralMatcher.findMethods(it, computeLaunchingTaskFlagsQuery()) }
                .orEmpty()
        val starterLaunchFlags = starter?.let {
            StructuralMatcher.findField(it, launchFlagsFieldQuery())
        }
        val starterNoAnim = starter?.let {
            StructuralMatcher.findField(it, noAnimationFieldQuery())
        }
        val starterHasDisplaySrc =
            starter != null &&
                (StructuralMatcher.findField(starter, optionsFieldQuery()) != null ||
                    StructuralMatcher.findField(starter, preferredTaskDisplayAreaFieldQuery()) !=
                        null ||
                    StructuralMatcher.findField(starter, sourceRecordFieldQuery()) != null ||
                    StructuralMatcher.findField(starter, inTaskFieldQuery()) != null)

        return listOf(
            SubsystemProbe(
                "DisplayTracking",
                trackCreate != null && trackRemove != null,
                "create=${trackCreate?.describe() ?: "缺失"}, setSurface=${trackSetSurf?.describe() ?: "缺失"}, remove=${trackRemove?.describe() ?: "缺失"}",
            ),
            SubsystemProbe(
                "FocusIsolation",
                dcDisplayId != null && (steal != null || ownFocus != null),
                "mDisplayId=${dcDisplayId != null}, canSteal=${steal != null}, hasOwnFocus=${ownFocus != null}",
            ),
            SubsystemProbe(
                "ImeBlock",
                (dcDisplayId != null && dcIme != null) ||
                    wmsIme != null ||
                    immsCompute.isNotEmpty(),
                "dcIme=${dcIme != null}, wmsIme=${wmsIme != null}, imms=${immsCompute.size}",
            ),
            SubsystemProbe(
                "ScreenOffVisibility",
                (dcDisplayId != null && shouldSleep != null) || vddState != null,
                "shouldSleep=${shouldSleep != null}, requestState=${vddState != null}",
            ),
            SubsystemProbe(
                "SmoothHandoff",
                atmsMove.isNotEmpty() && rwcResume != null,
                "move=${atmsMove.size}, resume=${rwcResume != null}",
            ),
            SubsystemProbe(
                "VirtualDisplayNoAnim",
                starterCompute.isNotEmpty() &&
                    starterLaunchFlags != null &&
                    starterNoAnim != null &&
                    starterHasDisplaySrc,
                "compute=${starterCompute.size}, launchFlags=${starterLaunchFlags != null}, noAnim=${starterNoAnim != null}, displaySrc=$starterHasDisplaySrc",
            ),
        )
    }
}

/**
 * 面向 `ActivityStarter.computeLaunchingTaskFlags()` 后置回调的托管虚拟屏去动画子模块（纯 JVM 可测）：
 * - 严禁 Hook `Transition.collect` / `collectExistenceChange`（`!isCollecting()` 时 `setNoAnimation` 必抛
 *   `IllegalStateException`）；
 * - 仅当目标屏命中本包 [ManagedDisplayRegistry] 且 `vd_no_anim_enabled` 热开关开启时， 设置 `mLaunchFlags |=
 *   Intent.FLAG_ACTIVITY_NO_ANIMATION` 与 `mNoAnimation = true`；
 * - 主屏与非托管屏零触碰，兼容 AOSP Android 15–17 与 HyperOS 4 继承/扩展签名。
 */
internal class VirtualDisplayNoAnim
private constructor(
    val computeMethods: List<Method>,
    private val launchFlagsField: Field,
    private val noAnimationField: Field,
    private val optionsField: Field?,
    private val preferredTdaField: Field?,
    private val sourceRecordField: Field?,
    private val inTaskField: Field?,
    private val optionsAccessor: CachedDisplayIdAccessor?,
    private val preferredTdaAccessor: CachedDisplayIdAccessor?,
    private val sourceRecordAccessor: CachedDisplayIdAccessor?,
    private val inTaskAccessor: CachedDisplayIdAccessor?,
) {
    /**
     * 按优先级解析目标屏 ID：`mOptions?.launchDisplayId` → `mPreferredTaskDisplayArea?.displayId` →
     * `mSourceRecord?.displayId` → `mInTask?.displayId`。任一级返回有效屏 ID（含主屏 0）即短路返回。
     */
    fun resolveTargetDisplayId(starter: Any): Int {
        val fromOptions = readDisplayIdFromField(starter, optionsField, optionsAccessor)
        if (fromOptions >= Display.DEFAULT_DISPLAY) return fromOptions

        val fromTda = readDisplayIdFromField(starter, preferredTdaField, preferredTdaAccessor)
        if (fromTda >= Display.DEFAULT_DISPLAY) return fromTda

        val fromSource = readDisplayIdFromField(starter, sourceRecordField, sourceRecordAccessor)
        if (fromSource >= Display.DEFAULT_DISPLAY) return fromSource

        val fromInTask = readDisplayIdFromField(starter, inTaskField, inTaskAccessor)
        if (fromInTask >= Display.DEFAULT_DISPLAY) return fromInTask

        return Display.INVALID_DISPLAY
    }

    /** `computeLaunchingTaskFlags()` 后置处理入口： 返回 `true` 表示命中托管虚拟屏并写入了无动画标志；其余情况零修改并返回 `false`。 */
    fun onAfterComputeLaunchingTaskFlags(
        starter: Any?,
        registry: ManagedDisplayRegistry,
        hookEnabled: Boolean,
        noAnimEnabled: Boolean,
        breaker: HookCircuitBreaker,
    ): Boolean {
        if (
            starter == null ||
                !hookEnabled ||
                !noAnimEnabled ||
                breaker.isTripped ||
                registry.isEmpty()
        ) {
            return false
        }
        return breaker.runGuarded(fallback = { false }) {
            val targetDisplayId = resolveTargetDisplayId(starter)
            if (
                !VirtualDisplayPolicy.shouldSuppressLaunchAnimation(
                    targetDisplayId = targetDisplayId,
                    registry = registry,
                    noAnimEnabled = noAnimEnabled,
                )
            ) {
                return@runGuarded false
            }
            val currentFlags = launchFlagsField.getInt(starter)
            launchFlagsField.setInt(starter, currentFlags or Intent.FLAG_ACTIVITY_NO_ANIMATION)
            noAnimationField.setBoolean(starter, true)
            true
        }
    }

    private fun readDisplayIdFromField(
        starter: Any,
        field: Field?,
        accessor: CachedDisplayIdAccessor?,
    ): Int {
        if (field == null || accessor == null) return Display.INVALID_DISPLAY
        val value = field.get(starter) ?: return Display.INVALID_DISPLAY
        return accessor.read(value)
    }

    companion object {
        const val SUBSYSTEM = "VirtualDisplayNoAnim"

        fun reflectiveCaller(method: Method): OriginCaller = OriginCaller { receiver, args ->
            try {
                method.invoke(receiver, *args)
            } catch (e: InvocationTargetException) {
                throw e.targetException ?: e
            }
        }

        fun bind(
            starterClass: Class<*>,
            methodCaller: (Method) -> OriginCaller = ::reflectiveCaller,
        ): VirtualDisplayNoAnim? {
            val computeMethods =
                StructuralMatcher.findMethods(
                    starterClass,
                    VirtualDisplaySignature.computeLaunchingTaskFlagsQuery(),
                )
            val launchFlagsField =
                StructuralMatcher.findField(
                    starterClass,
                    VirtualDisplaySignature.launchFlagsFieldQuery(),
                )
            val noAnimationField =
                StructuralMatcher.findField(
                    starterClass,
                    VirtualDisplaySignature.noAnimationFieldQuery(),
                )
            if (computeMethods.isEmpty() || launchFlagsField == null || noAnimationField == null) {
                return null
            }

            val optionsField =
                StructuralMatcher.findField(
                    starterClass,
                    VirtualDisplaySignature.optionsFieldQuery(),
                )
            val preferredTdaField =
                StructuralMatcher.findField(
                    starterClass,
                    VirtualDisplaySignature.preferredTaskDisplayAreaFieldQuery(),
                )
            val sourceRecordField =
                StructuralMatcher.findField(
                    starterClass,
                    VirtualDisplaySignature.sourceRecordFieldQuery(),
                )
            val inTaskField =
                StructuralMatcher.findField(
                    starterClass,
                    VirtualDisplaySignature.inTaskFieldQuery(),
                )
            if (
                optionsField == null &&
                    preferredTdaField == null &&
                    sourceRecordField == null &&
                    inTaskField == null
            ) {
                return null
            }

            return VirtualDisplayNoAnim(
                computeMethods = computeMethods,
                launchFlagsField = launchFlagsField,
                noAnimationField = noAnimationField,
                optionsField = optionsField,
                preferredTdaField = preferredTdaField,
                sourceRecordField = sourceRecordField,
                inTaskField = inTaskField,
                optionsAccessor =
                    optionsField?.let {
                        CachedDisplayIdAccessor(
                            declaredType = it.type,
                            isOptions = true,
                            methodCaller = methodCaller,
                        )
                    },
                preferredTdaAccessor =
                    preferredTdaField?.let {
                        CachedDisplayIdAccessor(
                            declaredType = it.type,
                            isOptions = false,
                            methodCaller = methodCaller,
                        )
                    },
                sourceRecordAccessor =
                    sourceRecordField?.let {
                        CachedDisplayIdAccessor(
                            declaredType = it.type,
                            isOptions = false,
                            methodCaller = methodCaller,
                        )
                    },
                inTaskAccessor =
                    inTaskField?.let {
                        CachedDisplayIdAccessor(
                            declaredType = it.type,
                            isOptions = false,
                            methodCaller = methodCaller,
                        )
                    },
            )
        }
    }
}

/** 缓存的 displayId 读取器：绑定期优先按声明类型解析方法/字段，声明类型为 `Object` 或缺失时按运行时类型惰性缓存。 */
internal class CachedDisplayIdAccessor(
    private val declaredType: Class<*>,
    private val isOptions: Boolean,
    private val methodCaller: (Method) -> OriginCaller,
    private val allowDisplayContentFallback: Boolean = true,
) {
    private sealed interface Strategy {
        fun read(target: Any): Int

        data object Missing : Strategy {
            override fun read(target: Any): Int = Display.INVALID_DISPLAY
        }

        class ByMethod(private val caller: OriginCaller) : Strategy {
            override fun read(target: Any): Int {
                val result =
                    try {
                        caller.invoke(target)
                    } catch (e: InvocationTargetException) {
                        throw e.targetException ?: e
                    }
                return (result as? Int) ?: Display.INVALID_DISPLAY
            }
        }

        class ByIntField(private val field: Field) : Strategy {
            override fun read(target: Any): Int = field.getInt(target)
        }

        class ByDisplayContentField(
            private val dcField: Field,
            private val nested: CachedDisplayIdAccessor,
        ) : Strategy {
            override fun read(target: Any): Int {
                val dc = dcField.get(target) ?: return Display.INVALID_DISPLAY
                return nested.read(dc)
            }
        }
    }

    private val declaredStrategy: Strategy = resolveStrategy(declaredType)
    private val runtimeCache = ConcurrentHashMap<Class<*>, Strategy>()

    fun read(target: Any): Int {
        if (declaredStrategy !== Strategy.Missing) return declaredStrategy.read(target)
        val runtimeType = target.javaClass
        if (runtimeType == declaredType) return Display.INVALID_DISPLAY
        val strategy = runtimeCache.computeIfAbsent(runtimeType) { resolveStrategy(it) }
        return strategy.read(target)
    }

    private fun resolveStrategy(type: Class<*>): Strategy {
        if (type == Any::class.java) return Strategy.Missing
        if (isOptions) {
            StructuralMatcher.findMethod(
                    type,
                    VirtualDisplaySignature.optionsLaunchDisplayIdMethodQuery(),
                )
                ?.let {
                    return Strategy.ByMethod(methodCaller(it))
                }
            StructuralMatcher.findField(
                    type,
                    VirtualDisplaySignature.optionsLaunchDisplayIdFieldQuery(),
                )
                ?.let {
                    return Strategy.ByIntField(it)
                }
            return Strategy.Missing
        }
        StructuralMatcher.findMethod(type, VirtualDisplaySignature.getDisplayIdMethodQuery())?.let {
            return Strategy.ByMethod(methodCaller(it))
        }
        StructuralMatcher.findField(type, VirtualDisplaySignature.displayIdFieldQuery())?.let {
            return Strategy.ByIntField(it)
        }
        if (allowDisplayContentFallback) {
            StructuralMatcher.findField(type, VirtualDisplaySignature.displayContentFieldQuery())
                ?.let { dcField ->
                    if (dcField.type != type) {
                        return Strategy.ByDisplayContentField(
                            dcField = dcField,
                            nested =
                                CachedDisplayIdAccessor(
                                    declaredType = dcField.type,
                                    isOptions = false,
                                    methodCaller = methodCaller,
                                    allowDisplayContentFallback = false,
                                ),
                        )
                    }
                }
        }
        return Strategy.Missing
    }
}

/** 虚拟屏增强模块的配置键定义（RemotePreferences 组 `zeta_xposed`）。 */
internal object VirtualDisplayHookConfig {
    const val PREFS_GROUP = WmsExcludeConfig.PREFS_GROUP
    const val KEY_ENABLED = "vd_hook_enabled"
    const val KEY_SCREEN_OFF_KEEP_ALIVE = "vd_screen_off_keep_alive"
    const val KEY_NO_ANIM_ENABLED = WmsExcludeConfig.KEY_VD_NO_ANIM_ENABLED
    const val DEFAULT_ENABLED = true
    const val DEFAULT_SCREEN_OFF_KEEP_ALIVE = true
    const val DEFAULT_NO_ANIM_ENABLED = WmsExcludeConfig.DEFAULT_VD_NO_ANIM_ENABLED
}

/**
 * 后台虚拟屏 system_server 增强模块（libxposed API 102，`system` 作用域，100% 净室实现）：
 * - 默认开启；支持 RemotePreferences 热开关即时卸载；
 * - 全部 Hook 启用 `ExceptionMode.PROTECTIVE` + 连续 3 次异常自动熔断解绑并静默回落至 `VdHelper`；
 * - 全部框架内部回调走 `Invoker.Type.ORIGIN` + [ReentrancyGuard] 杜绝递归重入；
 * - 严格仅作用于 [AppVariant.virtualDisplayName] 名下的本包虚拟屏，绝不干扰系统或第三方虚拟屏。
 */
internal object VirtualDisplayHook {
    private val enabled = AtomicBoolean(VirtualDisplayHookConfig.DEFAULT_ENABLED)
    private val screenOffKeepAlive =
        AtomicBoolean(VirtualDisplayHookConfig.DEFAULT_SCREEN_OFF_KEEP_ALIVE)
    private val noAnimEnabled = AtomicBoolean(VirtualDisplayHookConfig.DEFAULT_NO_ANIM_ENABLED)
    private val reentrancy = ReentrancyGuard()
    private val allBreakers = ArrayList<HookCircuitBreaker>()
    @Volatile private var prefListener: SharedPreferences.OnSharedPreferenceChangeListener? = null

    fun install(module: XposedModule, loader: ClassLoader, variant: AppVariant) {
        val log = ModuleLog(module, variant.virtualDisplayTag)
        try {
            val prefs = runCatching {
                module.getRemotePreferences(VirtualDisplayHookConfig.PREFS_GROUP)
            }
                .getOrNull()
            enabled.set(
                prefs?.getBoolean(
                    VirtualDisplayHookConfig.KEY_ENABLED,
                    VirtualDisplayHookConfig.DEFAULT_ENABLED,
                ) ?: VirtualDisplayHookConfig.DEFAULT_ENABLED,
            )
            screenOffKeepAlive.set(
                prefs?.getBoolean(
                    VirtualDisplayHookConfig.KEY_SCREEN_OFF_KEEP_ALIVE,
                    VirtualDisplayHookConfig.DEFAULT_SCREEN_OFF_KEEP_ALIVE,
                ) ?: VirtualDisplayHookConfig.DEFAULT_SCREEN_OFF_KEEP_ALIVE,
            )
            noAnimEnabled.set(
                prefs?.getBoolean(
                    VirtualDisplayHookConfig.KEY_NO_ANIM_ENABLED,
                    VirtualDisplayHookConfig.DEFAULT_NO_ANIM_ENABLED,
                ) ?: VirtualDisplayHookConfig.DEFAULT_NO_ANIM_ENABLED,
            )

            val registry = ManagedDisplayRegistry(variant.virtualDisplayName)
            attachPrefsListener(prefs, registry, log)

            if (!enabled.get()) {
                log.info("未装：RemotePreferences 已关闭虚拟屏增强，静默沿用 VdHelper 路径")
                return
            }

            val probes = VirtualDisplaySignature.probe(loader)
            log.info(
                "签名探测：${probes.joinToString("；") { "${it.subsystem}=${if (it.matched) "OK" else "SKIP"}(${it.detail})" }}",
            )

            val onTripped: (String, Throwable) -> Unit = { sub, err ->
                log.info(
                    "熔断已解绑[$sub]：连续异常触发静默降级至 VdHelper（${err.javaClass.simpleName}: ${err.message}）",
                )
            }

            val onTrackingTripped: (String, Throwable) -> Unit = { sub, err ->
                uninstallAll()
                registry.clear()
                log.info(
                    "熔断已全部解绑[$sub]：连续异常触发静默降级至 VdHelper（${err.javaClass.simpleName}: ${err.message}）",
                )
            }

            val trackingBreaker =
                HookCircuitBreaker("DisplayTracking", onTripped = onTrackingTripped)
            if (!installDisplayTracking(module, loader, variant, registry, trackingBreaker, log)) {
                trackingBreaker.unhookAll()
                log.info("没装：DisplayTracking 核心签名不匹配，静默降级至 VdHelper")
                return
            }
            synchronized(allBreakers) { allBreakers += trackingBreaker }

            val focusBreaker = HookCircuitBreaker("FocusIsolation", onTripped = onTripped)
            val imeBreaker = HookCircuitBreaker("ImeBlock", onTripped = onTripped)
            val screenOffBreaker = HookCircuitBreaker("ScreenOffVisibility", onTripped = onTripped)
            val handoffBreaker = HookCircuitBreaker("SmoothHandoff", onTripped = onTripped)
            val noAnimBreaker =
                HookCircuitBreaker(VirtualDisplayNoAnim.SUBSYSTEM, onTripped = onTripped)

            val installedSubs = ArrayList<String>()
            installedSubs += "DisplayTracking"
            if (installFocusIsolation(module, loader, variant, registry, focusBreaker)) {
                synchronized(allBreakers) { allBreakers += focusBreaker }
                installedSubs += "FocusIsolation"
            }
            if (installImeBlock(module, loader, variant, registry, imeBreaker)) {
                synchronized(allBreakers) { allBreakers += imeBreaker }
                installedSubs += "ImeBlock"
            }
            if (installScreenOffVisibility(module, loader, variant, registry, screenOffBreaker)) {
                synchronized(allBreakers) { allBreakers += screenOffBreaker }
                installedSubs += "ScreenOffVisibility"
            }
            if (installSmoothHandoff(module, loader, variant, registry, handoffBreaker)) {
                synchronized(allBreakers) { allBreakers += handoffBreaker }
                installedSubs += "SmoothHandoff"
            }
            if (
                installVirtualDisplayNoAnim(
                    module,
                    loader,
                    variant,
                    registry,
                    noAnimBreaker,
                    log,
                )
            ) {
                synchronized(allBreakers) { allBreakers += noAnimBreaker }
                installedSubs += VirtualDisplayNoAnim.SUBSYSTEM
            }
            log.info("装上了(${variant.virtualDisplayName})：${installedSubs.joinToString(", ")}")
        } catch (t: Throwable) {
            uninstallAll()
            log.info("没装：安装异常已回滚至 VdHelper（${t.javaClass.simpleName}: ${t.message}）")
        }
    }

    private fun attachPrefsListener(
        prefs: SharedPreferences?,
        registry: ManagedDisplayRegistry,
        log: ModuleLog,
    ) {
        if (prefs == null) return
        val listener = SharedPreferences.OnSharedPreferenceChangeListener { sp, key ->
            when (key) {
                VirtualDisplayHookConfig.KEY_ENABLED -> {
                    val next = sp.getBoolean(key, VirtualDisplayHookConfig.DEFAULT_ENABLED)
                    enabled.set(next)
                    if (!next) {
                        registry.clear()
                        log.info("热关闭：已暂停虚拟屏增强并清空登记表，静默回落 VdHelper")
                    } else {
                        log.info("热开启：已恢复虚拟屏增强")
                    }
                }
                VirtualDisplayHookConfig.KEY_SCREEN_OFF_KEEP_ALIVE -> {
                    screenOffKeepAlive.set(
                        sp.getBoolean(key, VirtualDisplayHookConfig.DEFAULT_SCREEN_OFF_KEEP_ALIVE),
                    )
                }
                VirtualDisplayHookConfig.KEY_NO_ANIM_ENABLED -> {
                    val next = sp.getBoolean(key, VirtualDisplayHookConfig.DEFAULT_NO_ANIM_ENABLED)
                    noAnimEnabled.set(next)
                    log.info("热切换虚拟屏去动画：enabled=$next")
                }
            }
        }
        prefListener = listener
        runCatching { prefs.registerOnSharedPreferenceChangeListener(listener) }
    }

    private fun uninstallAll() {
        val snapshot =
            synchronized(allBreakers) { allBreakers.toList().also { allBreakers.clear() } }
        snapshot.forEach { it.unhookAll() }
    }

    private fun installDisplayTracking(
        module: XposedModule,
        loader: ClassLoader,
        variant: AppVariant,
        registry: ManagedDisplayRegistry,
        breaker: HookCircuitBreaker,
        log: ModuleLog,
    ): Boolean {
        val dms =
            StructuralMatcher.loadClassOrNull(VirtualDisplaySignature.DMS_CLASS, loader)
                ?: return false
        val vda =
            StructuralMatcher.loadClassOrNull(VirtualDisplaySignature.VDA_CLASS, loader)
                ?: return false
        val vdcClass =
            StructuralMatcher.loadClassOrNull(
                "android.hardware.display.VirtualDisplayConfig",
                loader,
            ) ?: VirtualDisplayConfig::class.java
        val createMethod =
            StructuralMatcher.findMethod(
                dms,
                VirtualDisplaySignature.createVirtualDisplayQuery(vdcClass),
            ) ?: return false
        val ownerUidIndex = VirtualDisplaySignature.ownerUidArgIndex(createMethod)
        val contextField =
            StructuralMatcher.findField(dms, VirtualDisplaySignature.contextFieldQuery())
        val rawModuleUid = module.moduleApplicationInfo.uid
        val rawModuleSourceDir = module.moduleApplicationInfo.sourceDir
        val resolvedModuleUid =
            AtomicInteger(
                if (PackageIntegrityVerifier.isValidAppUid(rawModuleUid)) rawModuleUid else -1,
            )
        val removeMethod =
            StructuralMatcher.findMethod(vda, VirtualDisplaySignature.removeDeviceQuery())
                ?: return false
        val setSurfaceMethod =
            StructuralMatcher.findMethod(vda, VirtualDisplaySignature.setSurfaceQuery())

        val hCreate =
            module
                .hook(createMethod)
                .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                .setId("${variant.packageName}.vd.track.create")
                .intercept { chain ->
                    val result = chain.proceed()
                    if (enabled.get() && !breaker.isTripped) {
                        breaker.runGuarded(fallback = {}) {
                            val displayId = (result as? Int) ?: Display.INVALID_DISPLAY
                            val config = chain.getArg(0) as? VirtualDisplayConfig
                            val name = config?.name
                            if (
                                displayId > Display.DEFAULT_DISPLAY &&
                                    registry.matchesManagedName(name)
                            ) {
                                if (ownerUidIndex < 0) {
                                    log.info(
                                        "忽略无法定位 ownerUid 参数的虚拟屏创建：displayId=$displayId name=$name",
                                    )
                                    return@runGuarded
                                }
                                val ownerUid =
                                    (chain.getArg(ownerUidIndex) as? Int)
                                        ?: run {
                                            log.info(
                                                "忽略缺少有效 ownerUid 的虚拟屏创建：displayId=$displayId name=$name",
                                            )
                                            return@runGuarded
                                        }
                                var effectiveModuleUid = resolvedModuleUid.get()
                                if (
                                    ownerUid != VirtualDisplayPolicy.SYSTEM_UID &&
                                        ownerUid != VirtualDisplayPolicy.ROOT_UID &&
                                        !PackageIntegrityVerifier.isValidAppUid(effectiveModuleUid)
                                ) {
                                    val pm = runCatching {
                                        (contextField?.get(chain.getThisObject()) as? Context)
                                            ?.packageManager
                                    }
                                        .getOrNull()
                                    when (
                                        val booted =
                                            PackageIntegrityVerifier.bootstrapInstalled(
                                                pm = pm,
                                                packageName = variant.packageName,
                                                moduleUid = rawModuleUid,
                                                moduleSourceDir = rawModuleSourceDir,
                                            )
                                    ) {
                                        is SelfIdentityResult.Anchored -> {
                                            resolvedModuleUid.compareAndSet(-1, booted.uid)
                                            effectiveModuleUid = resolvedModuleUid.get()
                                        }
                                        is SelfIdentityResult.Mismatch -> {
                                            log.info(
                                                "拒绝未通过身份核验的虚拟屏创建者：ownerUid=$ownerUid reason=${booted.reason}",
                                            )
                                            return@runGuarded
                                        }
                                        SelfIdentityResult.Unavailable -> Unit
                                    }
                                }
                                if (
                                    !VirtualDisplayPolicy.isTrustedCreatorUid(
                                        ownerUid,
                                        effectiveModuleUid,
                                    )
                                ) {
                                    log.info(
                                        "忽略非可信创建者的同名虚拟屏：displayId=$displayId name=$name ownerUid=$ownerUid",
                                    )
                                    return@runGuarded
                                }
                                val callback = chain.getArg(1)
                                val token = extractBinderToken(callback)
                                val hasSurface = config?.surface != null
                                registry.register(
                                    displayId = displayId,
                                    name = name,
                                    appToken = token,
                                    hasSurface = hasSurface,
                                    ownerUid = ownerUid,
                                    moduleUid = effectiveModuleUid,
                                    nowMs = SystemClock.uptimeMillis(),
                                )
                                log.info(
                                    "登记本包虚拟屏：displayId=$displayId name=$name ownerUid=$ownerUid surface=$hasSurface",
                                )
                            }
                        }
                    }
                    result
                }
        breaker.register(hCreate)

        if (setSurfaceMethod != null) {
            val hSurf =
                module
                    .hook(setSurfaceMethod)
                    .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                    .setId("${variant.packageName}.vd.track.surface")
                    .intercept { chain ->
                        val result = chain.proceed()
                        if (enabled.get() && !breaker.isTripped) {
                            breaker.runGuarded(fallback = {}) {
                                val token = chain.getArg(0)
                                val surface = chain.getArg(1) as? Surface
                                registry.updateSurfaceByToken(token, hasSurface = surface != null)
                            }
                        }
                        result
                    }
            breaker.register(hSurf)
        }

        val hRemove =
            module
                .hook(removeMethod)
                .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                .setId("${variant.packageName}.vd.track.remove")
                .intercept { chain ->
                    val result = chain.proceed()
                    if (!breaker.isTripped) {
                        breaker.runGuarded(fallback = {}) {
                            val token = chain.getArg(0)
                            val removed = registry.unregisterByToken(token)
                            if (removed != null) {
                                log.info("注销本包虚拟屏：displayId=${removed.displayId}")
                            }
                        }
                    }
                    result
                }
        breaker.register(hRemove)
        return true
    }

    private fun installFocusIsolation(
        module: XposedModule,
        loader: ClassLoader,
        variant: AppVariant,
        registry: ManagedDisplayRegistry,
        breaker: HookCircuitBreaker,
    ): Boolean {
        val dc =
            StructuralMatcher.loadClassOrNull(VirtualDisplaySignature.DISPLAY_CONTENT_CLASS, loader)
                ?: return false
        val displayIdField =
            StructuralMatcher.findField(dc, VirtualDisplaySignature.displayIdFieldQuery())
                ?: return false
        var installed = false

        StructuralMatcher.findMethod(dc, VirtualDisplaySignature.canStealTopFocusQuery())?.let {
            method ->
            breaker.register(
                module
                    .hook(method)
                    .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                    .setId("${variant.packageName}.vd.focus.no-steal")
                    .intercept { chain ->
                        val orig = chain.proceed()
                        if (!enabled.get() || breaker.isTripped || registry.isEmpty())
                            return@intercept orig
                        breaker.runGuarded(fallback = { orig }) {
                            val displayId = readDisplayId(displayIdField, chain.getThisObject())
                            VirtualDisplayPolicy.canStealTopFocus(
                                registry.isManaged(displayId),
                                (orig as? Boolean) == true,
                            )
                        }
                    },
            )
            installed = true
        }

        StructuralMatcher.findMethod(dc, VirtualDisplaySignature.hasOwnFocusQuery())?.let { method
            ->
            breaker.register(
                module
                    .hook(method)
                    .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                    .setId("${variant.packageName}.vd.focus.own")
                    .intercept { chain ->
                        val orig = chain.proceed()
                        if (!enabled.get() || breaker.isTripped || registry.isEmpty())
                            return@intercept orig
                        breaker.runGuarded(fallback = { orig }) {
                            val displayId = readDisplayId(displayIdField, chain.getThisObject())
                            VirtualDisplayPolicy.hasOwnFocus(
                                registry.isManaged(displayId),
                                (orig as? Boolean) == true,
                            )
                        }
                    },
            )
            installed = true
        }
        return installed
    }

    private fun installImeBlock(
        module: XposedModule,
        loader: ClassLoader,
        variant: AppVariant,
        registry: ManagedDisplayRegistry,
        breaker: HookCircuitBreaker,
    ): Boolean {
        var installed = false
        val dc =
            StructuralMatcher.loadClassOrNull(VirtualDisplaySignature.DISPLAY_CONTENT_CLASS, loader)
        val dcIdField = dc?.let {
            StructuralMatcher.findField(it, VirtualDisplaySignature.displayIdFieldQuery())
        }
        val dcImeMethod = dc?.let {
            StructuralMatcher.findMethod(it, VirtualDisplaySignature.displayContentImePolicyQuery())
        }
        if (dcIdField != null && dcImeMethod != null) {
            breaker.register(
                module
                    .hook(dcImeMethod)
                    .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                    .setId("${variant.packageName}.vd.ime.dc-policy")
                    .intercept { chain ->
                        val orig = chain.proceed()
                        if (!enabled.get() || breaker.isTripped || registry.isEmpty())
                            return@intercept orig
                        breaker.runGuarded(fallback = { orig }) {
                            val id = readDisplayId(dcIdField, chain.getThisObject())
                            VirtualDisplayPolicy.effectiveImePolicy(
                                registry.isManaged(id),
                                (orig as? Int) ?: 0,
                            )
                        }
                    },
            )
            installed = true
        }

        val wms = StructuralMatcher.loadClassOrNull(VirtualDisplaySignature.WMS_CLASS, loader)
        val wmsImeMethod = wms?.let {
            StructuralMatcher.findMethod(it, VirtualDisplaySignature.wmsGetDisplayImePolicyQuery())
        }
        if (wmsImeMethod != null) {
            breaker.register(
                module
                    .hook(wmsImeMethod)
                    .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                    .setId("${variant.packageName}.vd.ime.wms-policy")
                    .intercept { chain ->
                        // 先放行原方法，完整保留 WMS 自身的权限校验（checkCallingPermission）
                        val orig = chain.proceed()
                        if (!enabled.get() || breaker.isTripped || registry.isEmpty())
                            return@intercept orig
                        breaker.runGuarded(fallback = { orig }) {
                            val displayId = (chain.getArg(0) as? Int) ?: Display.INVALID_DISPLAY
                            VirtualDisplayPolicy.effectiveImePolicy(
                                registry.isManaged(displayId),
                                (orig as? Int) ?: 0,
                            )
                        }
                    },
            )
            installed = true
        }

        val imms = StructuralMatcher.loadClassOrNull(VirtualDisplaySignature.IMMS_CLASS, loader)
        val immsMethods =
            imms
                ?.let {
                    StructuralMatcher.findMethods(
                        it,
                        VirtualDisplaySignature.immsComputeImeDisplayQuery(),
                    )
                }
                .orEmpty()
        for ((idx, method) in immsMethods.withIndex()) {
            breaker.register(
                module
                    .hook(method)
                    .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                    .setId("${variant.packageName}.vd.ime.imms-$idx")
                    .intercept { chain ->
                        val orig = chain.proceed()
                        if (!enabled.get() || breaker.isTripped || registry.isEmpty())
                            return@intercept orig
                        breaker.runGuarded(fallback = { orig }) {
                            val targetDisplayId =
                                (chain.getArg(0) as? Int) ?: Display.INVALID_DISPLAY
                            VirtualDisplayPolicy.effectiveImeTargetDisplay(
                                registry.isManaged(targetDisplayId),
                                (orig as? Int) ?: Display.INVALID_DISPLAY,
                            )
                        }
                    },
            )
            installed = true
        }
        return installed
    }

    private fun installScreenOffVisibility(
        module: XposedModule,
        loader: ClassLoader,
        variant: AppVariant,
        registry: ManagedDisplayRegistry,
        breaker: HookCircuitBreaker,
    ): Boolean {
        var installed = false
        val dc =
            StructuralMatcher.loadClassOrNull(VirtualDisplaySignature.DISPLAY_CONTENT_CLASS, loader)
        val dcIdField = dc?.let {
            StructuralMatcher.findField(it, VirtualDisplaySignature.displayIdFieldQuery())
        }
        val shouldSleepMethod = dc?.let {
            StructuralMatcher.findMethod(it, VirtualDisplaySignature.shouldSleepQuery())
        }
        val rootTaskCountMethod = dc?.let {
            StructuralMatcher.findMethod(it, VirtualDisplaySignature.getRootTaskCountQuery())
        }
        val rootTaskCountOrigin = rootTaskCountMethod?.let { originCaller(module, it) }

        if (dcIdField != null && shouldSleepMethod != null) {
            breaker.register(
                module
                    .hook(shouldSleepMethod)
                    .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                    .setId("${variant.packageName}.vd.screenoff.should-sleep")
                    .intercept { chain ->
                        val orig = chain.proceed()
                        if (
                            !enabled.get() ||
                                !screenOffKeepAlive.get() ||
                                breaker.isTripped ||
                                reentrancy.isActive ||
                                registry.isEmpty()
                        ) {
                            return@intercept orig
                        }
                        breaker.runGuarded(fallback = { orig }) {
                            val self = chain.getThisObject()
                            val displayId = readDisplayId(dcIdField, self)
                            if (!registry.isManaged(displayId)) return@runGuarded orig
                            val hasSurface = registry.hasActiveSurface(displayId)
                            val hasTasks =
                                if (rootTaskCountOrigin != null && self != null) {
                                    reentrancy.guard {
                                        ((rootTaskCountOrigin.invoke(self) as? Int) ?: 0) > 0
                                    }
                                } else {
                                    true
                                }
                            VirtualDisplayPolicy.effectiveShouldSleep(
                                isManaged = true,
                                hasSurface = hasSurface,
                                screenOffKeepAlive = screenOffKeepAlive.get(),
                                hasRootTasks = hasTasks,
                                originalShouldSleep = (orig as? Boolean) == true,
                            )
                        }
                    },
            )
            installed = true
        }

        val vdd = StructuralMatcher.loadClassOrNull(VirtualDisplaySignature.VDD_CLASS, loader)
        val reqStateMethod = vdd?.let {
            StructuralMatcher.findMethod(it, VirtualDisplaySignature.requestDisplayStateQuery())
        }
        val appTokenField = vdd?.let {
            StructuralMatcher.findField(it, VirtualDisplaySignature.appTokenFieldQuery())
        }
        val surfaceField = vdd?.let {
            StructuralMatcher.findField(it, VirtualDisplaySignature.surfaceFieldQuery())
        }
        if (reqStateMethod != null && appTokenField != null) {
            breaker.register(
                module
                    .hook(reqStateMethod)
                    .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                    .setId("${variant.packageName}.vd.screenoff.state")
                    .intercept { chain ->
                        if (
                            !enabled.get() ||
                                !screenOffKeepAlive.get() ||
                                breaker.isTripped ||
                                registry.isEmpty()
                        ) {
                            return@intercept chain.proceed()
                        }
                        val nextArgs =
                            breaker.runGuarded(fallback = { null }) {
                                val self = chain.getThisObject() ?: return@runGuarded null
                                val token = appTokenField.get(self) ?: return@runGuarded null
                                if (!registry.isManagedToken(token)) return@runGuarded null
                                val hasSurface =
                                    if (surfaceField != null) surfaceField.get(self) != null
                                    else registry.hasActiveSurfaceByToken(token)
                                val requested = (chain.getArg(0) as? Int) ?: return@runGuarded null
                                val effective =
                                    VirtualDisplayPolicy.effectiveDisplayState(
                                        isManaged = true,
                                        hasSurface = hasSurface,
                                        screenOffKeepAlive = screenOffKeepAlive.get(),
                                        requestedState = requested,
                                    )
                                if (effective == requested) return@runGuarded null
                                chain.getArgs().toTypedArray().also { it[0] = effective }
                            }
                        if (nextArgs != null) chain.proceed(nextArgs) else chain.proceed()
                    },
            )
            installed = true
        }
        return installed
    }

    private fun installSmoothHandoff(
        module: XposedModule,
        loader: ClassLoader,
        variant: AppVariant,
        registry: ManagedDisplayRegistry,
        breaker: HookCircuitBreaker,
    ): Boolean {
        val atms =
            StructuralMatcher.loadClassOrNull(VirtualDisplaySignature.ATMS_CLASS, loader)
                ?: return false
        val rwc =
            StructuralMatcher.loadClassOrNull(VirtualDisplaySignature.RWC_CLASS, loader)
                ?: return false
        val dc =
            StructuralMatcher.loadClassOrNull(VirtualDisplaySignature.DISPLAY_CONTENT_CLASS, loader)
                ?: return false
        val moveMethods =
            StructuralMatcher.findMethods(
                atms,
                VirtualDisplaySignature.moveRootTaskToDisplayQuery(),
            )
        val rwcField =
            StructuralMatcher.findField(
                atms,
                VirtualDisplaySignature.rootWindowContainerFieldQuery(rwc),
            )
        val globalLockField =
            StructuralMatcher.findField(atms, VirtualDisplaySignature.globalLockFieldQuery())
        val resumeMethod =
            StructuralMatcher.findMethod(rwc, VirtualDisplaySignature.resumeFocusedTasksQuery())
        val taskLookupMethod =
            StructuralMatcher.findMethod(rwc, VirtualDisplaySignature.taskLookupQuery())
        val dcDisplayIdField =
            StructuralMatcher.findField(dc, VirtualDisplaySignature.displayIdFieldQuery())
        if (
            moveMethods.isEmpty() ||
                rwcField == null ||
                globalLockField == null ||
                resumeMethod == null ||
                taskLookupMethod == null ||
                dcDisplayIdField == null
        ) {
            return false
        }
        val taskDisplayContentMethod =
            StructuralMatcher.findMethod(
                taskLookupMethod.returnType,
                VirtualDisplaySignature.getDisplayContentQuery(),
            ) ?: return false
        val resumeOrigin = originCaller(module, resumeMethod)
        val taskLookupOrigin = originCaller(module, taskLookupMethod)
        val taskDisplayContentOrigin = originCaller(module, taskDisplayContentMethod)
        for ((idx, method) in moveMethods.withIndex()) {
            breaker.register(
                module
                    .hook(method)
                    .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                    .setId("${variant.packageName}.vd.handoff.move-$idx")
                    .intercept { chain ->
                        val active =
                            enabled.get() &&
                                !breaker.isTripped &&
                                !reentrancy.isActive &&
                                !registry.isEmpty()
                        val targetDisplayId =
                            if (active) (chain.getArg(1) as? Int) ?: Display.INVALID_DISPLAY
                            else Display.INVALID_DISPLAY
                        val sourceDisplayId =
                            if (active && targetDisplayId == Display.DEFAULT_DISPLAY) {
                                breaker.runGuarded(fallback = { Display.INVALID_DISPLAY }) {
                                    val taskId =
                                        (chain.getArg(0) as? Int)
                                            ?: return@runGuarded Display.INVALID_DISPLAY
                                    val self =
                                        chain.getThisObject()
                                            ?: return@runGuarded Display.INVALID_DISPLAY
                                    val globalLock =
                                        globalLockField.get(self)
                                            ?: return@runGuarded Display.INVALID_DISPLAY
                                    val container =
                                        rwcField.get(self)
                                            ?: return@runGuarded Display.INVALID_DISPLAY
                                    reentrancy.guard {
                                        synchronized(globalLock) {
                                            val task =
                                                taskLookupOrigin.invoke(container, taskId)
                                                    ?: return@synchronized Display.INVALID_DISPLAY
                                            val displayContent =
                                                taskDisplayContentOrigin.invoke(task)
                                                    ?: return@synchronized Display.INVALID_DISPLAY
                                            readDisplayId(dcDisplayIdField, displayContent)
                                        }
                                    }
                                }
                            } else {
                                Display.INVALID_DISPLAY
                            }

                        val result = chain.proceed()

                        if (
                            active &&
                                VirtualDisplayPolicy.shouldResumeAfterHandoff(
                                    sourceDisplayId = sourceDisplayId,
                                    targetDisplayId = targetDisplayId,
                                    registry = registry,
                                )
                        ) {
                            breaker.runGuarded(fallback = {}) {
                                val self = chain.getThisObject() ?: return@runGuarded
                                val globalLock = globalLockField.get(self) ?: return@runGuarded
                                val container = rwcField.get(self) ?: return@runGuarded
                                reentrancy.guard {
                                    synchronized(globalLock) { resumeOrigin.invoke(container) }
                                }
                            }
                        }
                        result
                    },
            )
        }
        return true
    }

    private fun installVirtualDisplayNoAnim(
        module: XposedModule,
        loader: ClassLoader,
        variant: AppVariant,
        registry: ManagedDisplayRegistry,
        breaker: HookCircuitBreaker,
        log: ModuleLog,
    ): Boolean {
        val starterClass =
            StructuralMatcher.loadClassOrNull(
                VirtualDisplaySignature.ACTIVITY_STARTER_CLASS,
                loader,
            ) ?: return false
        val noAnim =
            VirtualDisplayNoAnim.bind(starterClass) { method ->
                runCatching { originCaller(module, method) }
                    .getOrElse { VirtualDisplayNoAnim.reflectiveCaller(method) }
            } ?: return false
        return try {
            for ((idx, method) in noAnim.computeMethods.withIndex()) {
                breaker.register(
                    module
                        .hook(method)
                        .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                        .setId("${variant.packageName}.vd.noanim.flags-$idx")
                        .intercept { chain ->
                            val result = chain.proceed()
                            noAnim.onAfterComputeLaunchingTaskFlags(
                                starter = chain.getThisObject(),
                                registry = registry,
                                hookEnabled = enabled.get(),
                                noAnimEnabled = noAnimEnabled.get(),
                                breaker = breaker,
                            )
                            result
                        },
                )
            }
            true
        } catch (t: Throwable) {
            breaker.unhookAll()
            log.info(
                "跳过 ${VirtualDisplayNoAnim.SUBSYSTEM}：安装异常不影响既有子系统（${t.javaClass.simpleName}: ${t.message}）",
            )
            false
        }
    }

    private fun extractBinderToken(callback: Any?): Any? {
        if (callback == null) return null
        if (callback is IBinder) return callback
        return runCatching {
            val asBinder = callback.javaClass.getMethod("asBinder")
            asBinder.invoke(callback)
        }
            .getOrNull() ?: callback
    }

    private fun readDisplayId(field: Field, target: Any?): Int {
        if (target == null) return Display.INVALID_DISPLAY
        return runCatching { field.getInt(target) }.getOrDefault(Display.INVALID_DISPLAY)
    }
}
