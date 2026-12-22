package com.dzshzx.zeta.xposed

import android.content.ComponentName
import android.content.ContentResolver
import android.content.Context
import android.content.SharedPreferences
import android.content.pm.PackageInfo
import android.content.pm.PackageManager
import android.database.ContentObserver
import android.os.Binder
import android.os.Handler
import android.os.IBinder
import android.os.SystemClock
import android.provider.Settings
import android.util.SparseArray
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.phone.AccessibilityGuard
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import io.github.libxposed.api.XposedInterface
import io.github.libxposed.api.XposedModule
import java.io.File
import java.lang.reflect.Field
import java.security.MessageDigest
import java.util.Locale
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import kotlin.math.roundToLong

/** 启用的无障碍服务集合纯守护函数： 强不变量——无论何时补回本包组件，**100% 原样保留全部其他已启用服务**，绝不覆写、删减或篡改他包条目。 */
internal object ComponentSetGuard {
    fun canonical(component: String): String {
        val slash = component.indexOf('/')
        if (slash <= 0) return component
        val pkg = component.substring(0, slash)
        val cls = component.substring(slash + 1)
        return if (cls.startsWith('.')) "$pkg/$pkg$cls" else component
    }

    fun contains(components: Collection<String>, target: String): Boolean {
        val want = canonical(target)
        return components.any { canonical(it) == want }
    }

    /** 若 [components] 缺失 [target]，返回一个新列表（保留原有顺序与全部其他服务，仅追加 [target]）； 若已包含则原样返回（不改动）。 */
    fun ensurePresent(components: Collection<String>, target: String): List<String> {
        if (contains(components, target)) return components.toList()
        return ArrayList<String>(components.size + 1).apply {
            addAll(components)
            add(target)
        }
    }

    /** 校验 [after] 相对 [before] 是否意外丢失了除 [target] 之外的任何其他服务。 */
    fun lostOtherServices(
        before: Collection<String>,
        after: Collection<String>,
        target: String,
    ): List<String> {
        val targetCanon = canonical(target)
        val afterSet = after.mapTo(HashSet()) { canonical(it) }
        return before.filter {
            val c = canonical(it)
            c != targetCanon && c !in afterSet
        }
    }
}

/** `onPackagesForceStoppedLocked(String[] packages, ...)` 过滤裁决（纯 JVM 可测）。 */
internal sealed interface ForceStopDecision {
    /** 不拦截，原样执行。 */
    data object PassThrough : ForceStopDecision

    /** 强停名单仅包含本包，跳过此次强停对无障碍启用表的清除。 */
    data object SkipAll : ForceStopDecision

    /** 强停名单含本包与其他包：仅剔除本包，其余包原样交由系统处理。 */
    data class FilterOut(val remainingPackages: List<String>) : ForceStopDecision
}

internal object ForceStopFilter {
    fun decide(
        packages: Array<String>?,
        targetPackage: String,
        guardActive: Boolean,
    ): ForceStopDecision {
        if (!guardActive || packages == null || packages.isEmpty())
            return ForceStopDecision.PassThrough
        if (targetPackage !in packages) return ForceStopDecision.PassThrough
        val remaining = packages.filterNot { it == targetPackage }
        return if (remaining.isEmpty()) ForceStopDecision.SkipAll
        else ForceStopDecision.FilterOut(remaining)
    }
}

/** 事件驱动定向重绑的退避/冷却状态机（零轮询，纯 JVM 可测）。 */
internal sealed interface RebindDecision {
    /** 调度一次延时定向重绑（单飞）。 */
    data class Schedule(val delayMs: Long, val attemptNumber: Int) : RebindDecision

    /** 已有在途重绑任务，合并跳过。 */
    data object AlreadyPending : RebindDecision

    /** 10 分钟内重绑次数已达上限，进入冷却期，停止与系统拉锯。 */
    data class Cooldown(val remainingMs: Long) : RebindDecision
}

internal class RebindBackoffPolicy(
    private val backoffMs: LongArray = DEFAULT_BACKOFF_MS,
    private val windowMs: Long = DEFAULT_WINDOW_MS,
    private val maxAttemptsInWindow: Int = DEFAULT_MAX_ATTEMPTS,
    private val cooldownMs: Long = DEFAULT_COOLDOWN_MS,
    private val jitterProvider: () -> Double = { 0.0 },
) {
    private val attempts = ArrayList<Long>()
    private var cooldownUntilMs: Long = 0L
    private var pending: Boolean = false

    @Synchronized
    fun requestRebind(nowMs: Long): RebindDecision {
        if (pending) return RebindDecision.AlreadyPending
        if (nowMs < cooldownUntilMs) {
            return RebindDecision.Cooldown(cooldownUntilMs - nowMs)
        }
        attempts.removeAll { nowMs - it !in 0 until windowMs }
        if (attempts.size >= maxAttemptsInWindow) {
            cooldownUntilMs = nowMs + cooldownMs
            return RebindDecision.Cooldown(cooldownMs)
        }
        val attemptIndex = attempts.size
        attempts += nowMs
        pending = true
        val base = backoffMs[attemptIndex.coerceAtMost(backoffMs.lastIndex)]
        val delay = applyJitter(base, jitterProvider())
        return RebindDecision.Schedule(delayMs = delay, attemptNumber = attemptIndex + 1)
    }

    @Synchronized
    fun onAttemptExecuted() {
        pending = false
    }

    @Synchronized
    fun onConnected() {
        pending = false
        attempts.clear()
        cooldownUntilMs = 0L
    }

    @Synchronized
    fun reset() {
        pending = false
        attempts.clear()
        cooldownUntilMs = 0L
    }

    companion object {
        val DEFAULT_BACKOFF_MS = longArrayOf(1_500L, 5_000L, 15_000L, 60_000L)
        const val DEFAULT_WINDOW_MS = 10 * 60_000L
        const val DEFAULT_MAX_ATTEMPTS = 4
        const val DEFAULT_COOLDOWN_MS = 10 * 60_000L
        const val JITTER_FRACTION = 0.15

        fun applyJitter(baseMs: Long, ratio: Double): Long {
            val clamped = ratio.coerceIn(-1.0, 1.0)
            return (baseMs * (1.0 + clamped * JITTER_FRACTION)).roundToLong().coerceAtLeast(100L)
        }
    }
}

/** 包完整性核验结果：区分真实不匹配（须永久撤防）与瞬态不可达（仅跳过本次，不自毁）。 */
internal enum class IntegrityCheckResult {
    VERIFIED,
    MISMATCH,
    UNAVAILABLE,
}

/** 定向重绑准入纯裁决：仅在启用列表内且既未绑定也未处于正在绑定中时触发重绑。 */
internal object AccessibilityRebindGuard {
    fun shouldInvokeRebind(
        targetInEnabled: Boolean,
        alreadyBound: Boolean,
        alreadyBinding: Boolean,
    ): Boolean = targetInEnabled && !alreadyBound && !alreadyBinding
}

/**
 * 完整性核验短 TTL 缓存（纯 JVM 可测）： 消除 `AMS.mLock` 热路径上的同步 `PackageManagerService` Binder/锁序调用；
 * - [IntegrityCheckResult.MISMATCH] 具粘性（一旦失败永久拒绝）；
 * - [IntegrityCheckResult.VERIFIED] 在 [ttlMs] 内直接放行，超期时异步刷新（在 [maxStaleMs] 宽限期内暂沿用上次校验结果，超宽限则
 *   fail-closed）；
 * - [IntegrityCheckResult.UNAVAILABLE] 不触发永久撤防，仅本次跳过。
 */
internal class IntegrityVerificationCache(
    val ttlMs: Long = DEFAULT_TTL_MS,
    val maxStaleMs: Long = DEFAULT_MAX_STALE_MS,
) {
    enum class CacheDecision {
        ALLOW_FRESH,
        ALLOW_REFRESH_ASYNC,
        DENY_NEEDS_REFRESH,
        DENY_PERMANENT,
    }

    @Volatile private var failed: Boolean = false
    @Volatile private var verifiedAtMs: Long = -1L
    private val refreshInFlight = AtomicBoolean(false)

    val isPermanentlyFailed: Boolean
        get() = failed

    fun evaluateForHotPath(nowMs: Long): CacheDecision {
        if (failed) return CacheDecision.DENY_PERMANENT
        val last = verifiedAtMs
        if (last < 0L) return CacheDecision.DENY_NEEDS_REFRESH
        val age = nowMs - last
        return when {
            age in 0 until ttlMs -> CacheDecision.ALLOW_FRESH
            age in ttlMs until maxStaleMs -> CacheDecision.ALLOW_REFRESH_ASYNC
            else -> CacheDecision.DENY_NEEDS_REFRESH
        }
    }

    fun tryStartRefresh(): Boolean = !failed && refreshInFlight.compareAndSet(false, true)

    fun finishRefresh(result: IntegrityCheckResult, nowMs: Long) {
        when (result) {
            IntegrityCheckResult.VERIFIED -> verifiedAtMs = nowMs
            IntegrityCheckResult.MISMATCH -> {
                failed = true
                verifiedAtMs = -1L
            }
            IntegrityCheckResult.UNAVAILABLE -> Unit
        }
        refreshInFlight.set(false)
    }

    fun markPermanentFailure() {
        failed = true
        verifiedAtMs = -1L
    }

    companion object {
        const val DEFAULT_TTL_MS = 30_000L
        const val DEFAULT_MAX_STALE_MS = 5 * 60_000L
    }
}

/**
 * 首次锚定模块身份的纯裁决结果（兼容 LSPosed API 102 `onSystemServerStarting` 时 `moduleApplicationInfo.uid == 0`）。
 */
internal sealed interface BootstrapIdentityResult {
    data class Anchored(val uid: Int, val certDigests: Set<String>) : BootstrapIdentityResult

    data class Mismatch(val reason: String) : BootstrapIdentityResult
}

/** `PackageManager` 首次锚定本包真实 UID、路径与证书指纹的结果（区分真实不匹配与瞬态不可达）。 */
internal sealed interface SelfIdentityResult {
    data class Anchored(
        val uid: Int,
        val sourceDir: String?,
        val certDigests: Set<String>,
    ) : SelfIdentityResult

    data class Mismatch(val reason: String) : SelfIdentityResult

    data object Unavailable : SelfIdentityResult
}

/**
 * 包完整性核验器（纯 JVM 可测）： 核对目标包名、UID appId（`uid % 100_000`）、APK 路径与签名证书 SHA-256 指纹，
 * 防止包被篡改、重签或覆盖安装后仍享受无障碍守护或虚拟屏增强。
 */
internal object PackageIntegrityVerifier {
    const val PER_USER_RANGE = 100_000
    const val FIRST_APPLICATION_UID = 10_000

    fun appIdOf(uid: Int): Int = if (uid >= 0) uid % PER_USER_RANGE else -1

    fun isValidAppUid(uid: Int): Boolean = appIdOf(uid) >= FIRST_APPLICATION_UID

    fun sha256Hex(certBytes: ByteArray): String {
        val digest = MessageDigest.getInstance("SHA-256").digest(certBytes)
        return digest.joinToString("") { b -> String.format(Locale.ROOT, "%02x", b) }
    }

    fun verify(
        packageName: String,
        expectedPackage: String,
        installedUid: Int,
        expectedUid: Int,
        installedCertDigests: Set<String>,
        expectedCertDigests: Set<String>,
        installedSourceDir: String? = null,
        expectedSourceDir: String? = null,
    ): Boolean {
        if (packageName != expectedPackage) return false
        if (!isValidAppUid(expectedUid) || !isValidAppUid(installedUid)) return false
        if (appIdOf(installedUid) != appIdOf(expectedUid)) return false
        if (!expectedSourceDir.isNullOrBlank() && installedSourceDir != expectedSourceDir) {
            return false
        }
        if (expectedCertDigests.isEmpty() || installedCertDigests.isEmpty()) return false
        return installedCertDigests.any { it in expectedCertDigests }
    }

    /**
     * 首次核验锚定本包真实应用 UID 与签名指纹：
     * - 当 `expectedUid` 已为有效应用 UID（`appId >= 10_000`）时，直接比对 `appId`（及可选 `sourceDir`/离线证书）；
     * - 当 `expectedUid < 10_000`（LSPosed API 102 `onSystemServerStarting` 传 `uid == 0`）时， 严格核验已安装包
     *   `sourceDir == expectedSourceDir` 且离线模块 APK 证书集与已安装包证书集完全相等， 首次通过后锚定真实 `installedUid` 与
     *   `installedCertDigests`，后续任何换签/换路径/换 UID 均严格拒绝。
     */
    fun bootstrapIdentity(
        packageName: String?,
        expectedPackage: String,
        installedUid: Int,
        expectedUid: Int,
        installedSourceDir: String?,
        expectedSourceDir: String?,
        installedCertDigests: Set<String>,
        archiveCertDigests: Set<String>?,
    ): BootstrapIdentityResult {
        if (packageName != expectedPackage) {
            return BootstrapIdentityResult.Mismatch(
                "packageMismatch:$packageName!=$expectedPackage",
            )
        }
        if (!isValidAppUid(installedUid)) {
            return BootstrapIdentityResult.Mismatch("invalidInstalledUid:$installedUid")
        }
        if (installedCertDigests.isEmpty()) {
            return BootstrapIdentityResult.Mismatch("emptyInstalledCerts")
        }
        if (isValidAppUid(expectedUid)) {
            if (appIdOf(installedUid) != appIdOf(expectedUid)) {
                return BootstrapIdentityResult.Mismatch(
                    "uidMismatch:${appIdOf(installedUid)}!=${appIdOf(expectedUid)}",
                )
            }
            if (
                !expectedSourceDir.isNullOrBlank() &&
                    !installedSourceDir.isNullOrBlank() &&
                    installedSourceDir != expectedSourceDir
            ) {
                return BootstrapIdentityResult.Mismatch("sourceDirMismatch")
            }
            if (archiveCertDigests != null && archiveCertDigests != installedCertDigests) {
                return BootstrapIdentityResult.Mismatch("archiveCertMismatch")
            }
            return BootstrapIdentityResult.Anchored(installedUid, installedCertDigests)
        }
        if (expectedSourceDir.isNullOrBlank()) {
            return BootstrapIdentityResult.Mismatch("missingModuleSourceDir")
        }
        if (installedSourceDir != expectedSourceDir) {
            return BootstrapIdentityResult.Mismatch(
                "sourceDirMismatch:$installedSourceDir!=$expectedSourceDir",
            )
        }
        if (archiveCertDigests.isNullOrEmpty()) {
            return BootstrapIdentityResult.Mismatch("emptyArchiveCerts")
        }
        if (archiveCertDigests != installedCertDigests) {
            return BootstrapIdentityResult.Mismatch("archiveCertMismatch")
        }
        return BootstrapIdentityResult.Anchored(installedUid, installedCertDigests)
    }

    fun extractCertDigests(info: PackageInfo?): Set<String> {
        val signingInfo = info?.signingInfo ?: return emptySet()
        val signers =
            if (signingInfo.hasMultipleSigners()) signingInfo.apkContentsSigners
            else signingInfo.signingCertificateHistory
        return signers.orEmpty().mapTo(HashSet()) { sha256Hex(it.toByteArray()) }
    }

    /**
     * 在 `Binder.clearCallingIdentity()` 保护下完成首次身份锚定（支持 `moduleUid == 0` 经 `sourceDir` + 离线 APK
     * 证书双重核验）。
     */
    fun bootstrapInstalled(
        pm: PackageManager?,
        packageName: String,
        moduleUid: Int,
        moduleSourceDir: String?,
    ): SelfIdentityResult {
        if (pm == null) return SelfIdentityResult.Unavailable
        val identity = Binder.clearCallingIdentity()
        return try {
            val info =
                try {
                    pm.getPackageInfo(
                        packageName,
                        PackageManager.PackageInfoFlags.of(
                            PackageManager.GET_SIGNING_CERTIFICATES.toLong(),
                        ),
                    )
                } catch (_: PackageManager.NameNotFoundException) {
                    return SelfIdentityResult.Mismatch("packageNotFound:$packageName")
                } catch (_: Throwable) {
                    return SelfIdentityResult.Unavailable
                }
            val installedUid = info.applicationInfo?.uid ?: -1
            val installedSourceDir = info.applicationInfo?.sourceDir
            val installedDigests = extractCertDigests(info)
            val archiveDigests =
                if (!isValidAppUid(moduleUid)) {
                    if (moduleSourceDir.isNullOrBlank()) {
                        null
                    } else if (!File(moduleSourceDir).isFile) {
                        return SelfIdentityResult.Mismatch("archiveMissing:$moduleSourceDir")
                    } else {
                        val archiveInfo =
                            try {
                                pm.getPackageArchiveInfo(
                                    moduleSourceDir,
                                    PackageManager.PackageInfoFlags.of(
                                        PackageManager.GET_SIGNING_CERTIFICATES.toLong(),
                                    ),
                                )
                            } catch (_: Throwable) {
                                return SelfIdentityResult.Unavailable
                            }
                        extractCertDigests(archiveInfo)
                    }
                } else {
                    null
                }
            when (
                val res =
                    bootstrapIdentity(
                        packageName = info.packageName,
                        expectedPackage = packageName,
                        installedUid = installedUid,
                        expectedUid = moduleUid,
                        installedSourceDir = installedSourceDir,
                        expectedSourceDir = moduleSourceDir,
                        installedCertDigests = installedDigests,
                        archiveCertDigests = archiveDigests,
                    )
            ) {
                is BootstrapIdentityResult.Anchored ->
                    SelfIdentityResult.Anchored(
                        uid = res.uid,
                        sourceDir = installedSourceDir,
                        certDigests = res.certDigests,
                    )
                is BootstrapIdentityResult.Mismatch -> SelfIdentityResult.Mismatch(res.reason)
            }
        } finally {
            Binder.restoreCallingIdentity(identity)
        }
    }

    /** 在 `Binder.clearCallingIdentity()` 保护下核验目标包签名、路径与 UID，区分真实不匹配与瞬态不可达。 */
    fun verifyInstalled(
        pm: PackageManager?,
        packageName: String,
        expectedUid: Int,
        expectedCertDigests: Set<String>,
        expectedSourceDir: String? = null,
    ): IntegrityCheckResult {
        if (pm == null || expectedCertDigests.isEmpty()) return IntegrityCheckResult.UNAVAILABLE
        val identity = Binder.clearCallingIdentity()
        return try {
            val info =
                try {
                    pm.getPackageInfo(
                        packageName,
                        PackageManager.PackageInfoFlags.of(
                            PackageManager.GET_SIGNING_CERTIFICATES.toLong(),
                        ),
                    )
                } catch (_: PackageManager.NameNotFoundException) {
                    return IntegrityCheckResult.MISMATCH
                } catch (_: Throwable) {
                    return IntegrityCheckResult.UNAVAILABLE
                }
            val installedUid = info.applicationInfo?.uid ?: return IntegrityCheckResult.MISMATCH
            val installedSourceDir = info.applicationInfo?.sourceDir
            val installedDigests = extractCertDigests(info)
            val matched =
                verify(
                    packageName = info.packageName,
                    expectedPackage = packageName,
                    installedUid = installedUid,
                    expectedUid = expectedUid,
                    installedCertDigests = installedDigests,
                    expectedCertDigests = expectedCertDigests,
                    installedSourceDir = installedSourceDir,
                    expectedSourceDir = expectedSourceDir,
                )
            if (matched) IntegrityCheckResult.VERIFIED else IntegrityCheckResult.MISMATCH
        } finally {
            Binder.restoreCallingIdentity(identity)
        }
    }
}

/** 无障碍守护 Hook 的配置契约（强不变量：默认关闭，仅用户显式启用后才生效）。 */
internal object AccessibilityGuardConfig {
    const val PREFS_GROUP = "zeta_xposed"
    const val KEY_ENABLED = "a11y_guard_hook_enabled"
    const val KEY_ARMED = "a11y_guard_armed"
    const val DEFAULT_ENABLED = false
    const val DEFAULT_ARMED = false

    fun secureKey(variant: AppVariant): String = AccessibilityGuard.hookSecureKey(variant)

    fun isGuardActive(
        hookEnabled: Boolean,
        armed: Boolean,
        integrityVerified: Boolean,
    ): Boolean = hookEnabled && armed && integrityVerified
}

/** 面向 AOSP Android 15-17 `AccessibilityManagerService` 的结构化签名表。 */
internal object AccessibilityGuardSignature {
    const val AMS_CLASS = "com.android.server.accessibility.AccessibilityManagerService"
    const val USER_STATE_CLASS = "com.android.server.accessibility.AccessibilityUserState"
    const val SERVICE_CONN_CLASS = "com.android.server.accessibility.AccessibilityServiceConnection"

    fun onPackagesForceStoppedQuery(userStateClass: Class<*>?): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("onPackagesForceStoppedLocked"),
            returnType = Boolean::class.javaPrimitiveType,
            paramTypePrefix = listOf(Array<String>::class.java, userStateClass),
            minParams = 2,
            maxParams = 3,
        )

    fun persistComponentNamesQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("persistComponentNamesToSettingLocked"),
            returnType = Void.TYPE,
            paramTypePrefix =
                listOf(String::class.java, Set::class.java, Int::class.javaPrimitiveType),
            minParams = 3,
            maxParams = 4,
        )

    fun onUserStateChangedQuery(userStateClass: Class<*>?): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("onUserStateChangedLocked"),
            returnType = Void.TYPE,
            exactParamTypes = listOf(userStateClass),
        )

    fun onServiceDisconnectedQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("onServiceDisconnected"),
            returnType = Void.TYPE,
            paramTypePrefix = listOf(ComponentName::class.java),
            minParams = 1,
            maxParams = 2,
        )

    fun binderDiedQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("binderDied"),
            returnType = Void.TYPE,
            exactParamTypes = emptyList(),
        )

    fun onServiceConnectedQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("onServiceConnected"),
            returnType = Void.TYPE,
            paramTypePrefix = listOf(ComponentName::class.java, IBinder::class.java),
            minParams = 2,
            maxParams = 3,
        )

    fun contextFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mContext"),
            fieldType = Context::class.java,
            assignable = true,
        )

    fun lockFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mLock"),
            fieldType = Any::class.java,
            assignable = true,
        )

    fun packageManagerFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mPackageManager"),
            fieldType = PackageManager::class.java,
            assignable = true,
        )

    fun mainHandlerFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mMainHandler", "mHandler"),
            fieldType = Handler::class.java,
            assignable = true,
            allowTypeOnlyFallback = true,
        )

    fun enabledServicesFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mEnabledServices"),
            fieldType = Set::class.java,
            assignable = true,
        )

    fun boundServicesFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mBoundServices"),
            fieldType = List::class.java,
            assignable = true,
        )

    fun bindingServicesFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mBindingServices"),
            fieldType = Set::class.java,
            assignable = true,
        )

    fun getBindingServicesQuery(): StructuralMatcher.MethodQuery =
        StructuralMatcher.MethodQuery(
            names = setOf("getBindingServicesLocked"),
            returnType = Set::class.java,
            exactParamTypes = emptyList(),
        )

    fun userStatesFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mUserStates"),
            fieldType = SparseArray::class.java,
            assignable = true,
        )

    fun componentNameFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mComponentName"),
            fieldType = ComponentName::class.java,
            assignable = true,
        )

    fun userStateRefFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mUserStateWeakReference"),
            fieldType = java.lang.ref.WeakReference::class.java,
            assignable = true,
        )

    fun systemSupportFieldQuery(): StructuralMatcher.FieldQuery =
        StructuralMatcher.FieldQuery(
            preferredNames = listOf("mSystemSupport"),
            fieldType = null,
            assignable = true,
        )

    fun probe(loader: ClassLoader?): List<SubsystemProbe> {
        val ams = StructuralMatcher.loadClassOrNull(AMS_CLASS, loader)
        val userState = StructuralMatcher.loadClassOrNull(USER_STATE_CLASS, loader)
        val conn = StructuralMatcher.loadClassOrNull(SERVICE_CONN_CLASS, loader)

        val forceStop = ams?.let {
            StructuralMatcher.findMethod(it, onPackagesForceStoppedQuery(userState))
        }
        val persist = ams?.let { StructuralMatcher.findMethod(it, persistComponentNamesQuery()) }
        val stateChanged = ams?.let {
            StructuralMatcher.findMethod(it, onUserStateChangedQuery(userState))
        }
        val disconnect = conn?.let {
            StructuralMatcher.findMethod(it, onServiceDisconnectedQuery())
        }
        val died = conn?.let { StructuralMatcher.findMethod(it, binderDiedQuery()) }
        val connected = conn?.let { StructuralMatcher.findMethod(it, onServiceConnectedQuery()) }

        return listOf(
            SubsystemProbe(
                "A11yForceStop",
                forceStop != null,
                forceStop?.describe() ?: "缺失",
            ),
            SubsystemProbe(
                "A11yPersistGuard",
                persist != null,
                persist?.describe() ?: "缺失",
            ),
            SubsystemProbe(
                "A11yTargetedRebind",
                stateChanged != null && (disconnect != null || died != null),
                "stateChanged=${stateChanged != null}, disconnect=${disconnect != null}, binderDied=${died != null}, connected=${connected != null}",
            ),
        )
    }
}

/**
 * 无障碍服务 system_server 事件驱动守护模块（libxposed API 102，`system` 作用域，100% 净室实现）：
 * - **默认关闭**（`a11y_guard_hook_enabled = false`），必须经用户显式开启且处于 `armed` 状态才生效；
 * - 零轮询：状态变更全部由 RemotePreferences 回调与 `Settings.Secure` ContentObserver 驱动；
 * - 包签名 SHA-256 + UID 强核验：不通过立即自动解除武装并解绑 Hook；
 * - 100% 保留全部其他已启用的无障碍服务：只保护和补回本包组件，绝不删减或篡改他包条目；
 * - 断连事件（`onServiceDisconnected` / `binderDied`）走 `1.5s/5s/15s/60s` 退避与 10 分钟上限冷却单飞定向重绑。
 */
internal object AccessibilityGuardHook {
    private val hookEnabled = AtomicBoolean(AccessibilityGuardConfig.DEFAULT_ENABLED)
    private val armed = AtomicBoolean(AccessibilityGuardConfig.DEFAULT_ARMED)
    private val integrityCache = IntegrityVerificationCache()
    private val reentrancy = ReentrancyGuard()
    private val backoff = RebindBackoffPolicy()
    private val amsInstanceRef = AtomicReference<Any?>(null)
    private val anchoredIdentityRef = AtomicReference<SelfIdentityResult.Anchored?>(null)
    private val rebindGeneration = AtomicLong(0L)
    private val pendingRebindLock = Any()
    @Volatile private var pendingRebindHandler: Handler? = null
    @Volatile private var pendingRebindTask: Runnable? = null
    @Volatile private var rawModuleUid: Int = -1
    @Volatile private var rawModuleSourceDir: String? = null
    @Volatile private var lastMismatchReason: String? = null
    @Volatile private var prefListener: SharedPreferences.OnSharedPreferenceChangeListener? = null
    @Volatile private var secureObserverScheduled = false

    private inline fun <T> withSystemIdentity(block: () -> T): T {
        val token = Binder.clearCallingIdentity()
        return try {
            block()
        } finally {
            Binder.restoreCallingIdentity(token)
        }
    }

    private fun cancelPendingRebind(resetBackoff: Boolean, markConnected: Boolean = false) {
        rebindGeneration.incrementAndGet()
        val pair =
            synchronized(pendingRebindLock) {
                val h = pendingRebindHandler
                val r = pendingRebindTask
                pendingRebindHandler = null
                pendingRebindTask = null
                if (h != null && r != null) h to r else null
            }
        pair?.let { (h, r) -> runCatching { h.removeCallbacks(r) } }
        when {
            markConnected -> backoff.onConnected()
            resetBackoff -> backoff.reset()
        }
    }

    fun install(module: XposedModule, loader: ClassLoader, variant: AppVariant) {
        val log = ModuleLog(module, variant.a11yGuardTag)
        try {
            rawModuleUid = module.moduleApplicationInfo.uid
            rawModuleSourceDir = module.moduleApplicationInfo.sourceDir
            anchoredIdentityRef.set(null)
            lastMismatchReason = null
            val prefs = runCatching {
                module.getRemotePreferences(AccessibilityGuardConfig.PREFS_GROUP)
            }
                .getOrNull()
            hookEnabled.set(
                prefs?.getBoolean(
                    AccessibilityGuardConfig.KEY_ENABLED,
                    AccessibilityGuardConfig.DEFAULT_ENABLED,
                ) ?: AccessibilityGuardConfig.DEFAULT_ENABLED,
            )
            armed.set(
                prefs?.getBoolean(
                    AccessibilityGuardConfig.KEY_ARMED,
                    AccessibilityGuardConfig.DEFAULT_ARMED,
                ) ?: AccessibilityGuardConfig.DEFAULT_ARMED,
            )

            val probes = AccessibilityGuardSignature.probe(loader)
            log.info(
                "签名探测(默认关闭, enabled=${hookEnabled.get()}, armed=${armed.get()})：${
                    probes.joinToString("；") { "${it.subsystem}=${if (it.matched) "OK" else "SKIP"}" }
                }",
            )

            val amsClass =
                StructuralMatcher.loadClassOrNull(AccessibilityGuardSignature.AMS_CLASS, loader)
            val userStateClass =
                StructuralMatcher.loadClassOrNull(
                    AccessibilityGuardSignature.USER_STATE_CLASS,
                    loader,
                )
            val connClass =
                StructuralMatcher.loadClassOrNull(
                    AccessibilityGuardSignature.SERVICE_CONN_CLASS,
                    loader,
                )
            if (amsClass == null || userStateClass == null) {
                log.info("没装：系统里没有 AccessibilityManagerService 或 AccessibilityUserState")
                return
            }

            val contextField =
                StructuralMatcher.findField(
                    amsClass,
                    AccessibilityGuardSignature.contextFieldQuery(),
                )
            val lockField =
                StructuralMatcher.findField(amsClass, AccessibilityGuardSignature.lockFieldQuery())
            val pmField =
                StructuralMatcher.findField(
                    amsClass,
                    AccessibilityGuardSignature.packageManagerFieldQuery(),
                )
            val handlerField =
                StructuralMatcher.findField(
                    amsClass,
                    AccessibilityGuardSignature.mainHandlerFieldQuery(),
                )
            val enabledServicesField =
                StructuralMatcher.findField(
                    userStateClass,
                    AccessibilityGuardSignature.enabledServicesFieldQuery(),
                )
            val boundServicesField =
                StructuralMatcher.findField(
                    userStateClass,
                    AccessibilityGuardSignature.boundServicesFieldQuery(),
                )
            val bindingServicesField =
                StructuralMatcher.findField(
                    userStateClass,
                    AccessibilityGuardSignature.bindingServicesFieldQuery(),
                )
            val getBindingServicesMethod =
                StructuralMatcher.findMethod(
                    userStateClass,
                    AccessibilityGuardSignature.getBindingServicesQuery(),
                )
            val userStatesField =
                StructuralMatcher.findField(
                    amsClass,
                    AccessibilityGuardSignature.userStatesFieldQuery(),
                )

            val breaker =
                HookCircuitBreaker("AccessibilityGuard") { sub, err ->
                    cancelPendingRebind(resetBackoff = true)
                    log.info(
                        "熔断已解绑[$sub]：连续异常触发静默降级至用户态守卫（${err.javaClass.simpleName}: ${err.message}）",
                    )
                }

            val targetComponent =
                ComponentName(variant.packageName, ZetaAccessibilityService::class.java.name)
            val targetFlat = targetComponent.flattenToString()

            fun performIntegrityVerificationLockedFree(ams: Any): IntegrityCheckResult {
                val pm =
                    (runCatching { pmField?.get(ams) as? PackageManager }.getOrNull())
                        ?: (runCatching { (contextField?.get(ams) as? Context)?.packageManager }
                            .getOrNull())
                        ?: return IntegrityCheckResult.UNAVAILABLE
                var anchored = anchoredIdentityRef.get()
                if (anchored == null) {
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
                            if (anchoredIdentityRef.compareAndSet(null, booted)) {
                                log.info(
                                    "已锚定本包身份：uid=${booted.uid} certs=${booted.certDigests.size}",
                                )
                            }
                            anchored = anchoredIdentityRef.get() ?: booted
                        }
                        is SelfIdentityResult.Mismatch -> {
                            lastMismatchReason = booted.reason
                            return IntegrityCheckResult.MISMATCH
                        }
                        SelfIdentityResult.Unavailable -> return IntegrityCheckResult.UNAVAILABLE
                    }
                }
                val result =
                    PackageIntegrityVerifier.verifyInstalled(
                        pm = pm,
                        packageName = variant.packageName,
                        expectedUid = anchored.uid,
                        expectedCertDigests = anchored.certDigests,
                        expectedSourceDir = anchored.sourceDir,
                    )
                if (result == IntegrityCheckResult.MISMATCH) {
                    lastMismatchReason = "verifyMismatch:expectedUid=${anchored.uid}"
                }
                return result
            }

            fun applyIntegrityResult(result: IntegrityCheckResult, nowMs: Long): Boolean {
                integrityCache.finishRefresh(result, nowMs)
                if (result == IntegrityCheckResult.MISMATCH) {
                    armed.set(false)
                    cancelPendingRebind(resetBackoff = true)
                    breaker.unhookAll()
                    val reason = lastMismatchReason?.let { "($it)" }.orEmpty()
                    log.info("已解除武装：包签名或 UID 核验不通过$reason，立即解绑全部无障碍守护 Hook")
                    return false
                }
                return result == IntegrityCheckResult.VERIFIED
            }

            fun scheduleAsyncIntegrityRefresh(ams: Any) {
                if (!integrityCache.tryStartRefresh()) return
                val handler = runCatching { handlerField?.get(ams) as? Handler }.getOrNull()
                if (handler == null) {
                    integrityCache.finishRefresh(
                        IntegrityCheckResult.UNAVAILABLE,
                        SystemClock.uptimeMillis(),
                    )
                    return
                }
                val posted = runCatching {
                    handler.post {
                        val result = performIntegrityVerificationLockedFree(ams)
                        applyIntegrityResult(result, SystemClock.uptimeMillis())
                    }
                }
                    .getOrDefault(false)
                if (!posted) {
                    integrityCache.finishRefresh(
                        IntegrityCheckResult.UNAVAILABLE,
                        SystemClock.uptimeMillis(),
                    )
                }
            }

            attachPrefsListener(prefs, breaker, log) {
                amsInstanceRef.get()?.let { scheduleAsyncIntegrityRefresh(it) }
            }

            /**
             * 检查无障碍守护是否激活且通过包完整性核验：
             * - [underAmsLock] 为
             *   true（`onPackagesForceStoppedLocked`、`persistComponentNamesToSettingLocked`）时， 严禁在
             *   `AMS.mLock` 下做同步 `PackageManager` / `Settings.Secure` IPC，完全走短 TTL 缓存 + 异步
             *   `mMainHandler` 刷新；
             * - [underAmsLock] 为 false（`onServiceDisconnected` / `binderDied` / `mMainHandler`
             *   回调）时可直接带 `clearCallingIdentity` 刷新缓存。
             */
            fun verifyAndCheckActive(ams: Any?, underAmsLock: Boolean): Boolean {
                if (ams != null) {
                    amsInstanceRef.compareAndSet(null, ams)
                    ensureSecureObserverAsync(ams, contextField, handlerField, variant, log) {
                        scheduleAsyncIntegrityRefresh(ams)
                    }
                }
                if (
                    !hookEnabled.get() ||
                        !armed.get() ||
                        integrityCache.isPermanentlyFailed ||
                        breaker.isTripped
                ) {
                    return false
                }
                if (ams == null) return false
                val now = SystemClock.uptimeMillis()
                return when (integrityCache.evaluateForHotPath(now)) {
                    IntegrityVerificationCache.CacheDecision.ALLOW_FRESH ->
                        AccessibilityGuardConfig.isGuardActive(
                            hookEnabled.get(),
                            armed.get(),
                            true,
                        )
                    IntegrityVerificationCache.CacheDecision.ALLOW_REFRESH_ASYNC -> {
                        scheduleAsyncIntegrityRefresh(ams)
                        AccessibilityGuardConfig.isGuardActive(
                            hookEnabled.get(),
                            armed.get(),
                            true,
                        )
                    }
                    IntegrityVerificationCache.CacheDecision.DENY_PERMANENT -> false
                    IntegrityVerificationCache.CacheDecision.DENY_NEEDS_REFRESH -> {
                        if (underAmsLock) {
                            scheduleAsyncIntegrityRefresh(ams)
                            false
                        } else if (integrityCache.tryStartRefresh()) {
                            val verified =
                                applyIntegrityResult(
                                    performIntegrityVerificationLockedFree(ams),
                                    SystemClock.uptimeMillis(),
                                )
                            AccessibilityGuardConfig.isGuardActive(
                                hookEnabled.get(),
                                armed.get(),
                                verified,
                            )
                        } else {
                            false
                        }
                    }
                }
            }

            // 1. 强停隔离：仅在 guardActive 时从强停列表剔除本包，其余包原样放行（持 AMS.mLock，严禁同步跨服务 IPC）
            val forceStopMethod =
                StructuralMatcher.findMethod(
                    amsClass,
                    AccessibilityGuardSignature.onPackagesForceStoppedQuery(userStateClass),
                )
            if (forceStopMethod != null) {
                breaker.register(
                    module
                        .hook(forceStopMethod)
                        .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                        .setId("${variant.packageName}.a11y.force-stop")
                        .intercept { chain ->
                            val ams = chain.getThisObject()
                            if (!verifyAndCheckActive(ams, underAmsLock = true)) {
                                return@intercept chain.proceed()
                            }
                            val decision =
                                breaker.runGuarded(fallback = { ForceStopDecision.PassThrough }) {
                                    @Suppress("UNCHECKED_CAST")
                                    val packages = chain.getArg(0) as? Array<String>
                                    ForceStopFilter.decide(
                                        packages,
                                        variant.packageName,
                                        guardActive = true,
                                    )
                                }
                            when (decision) {
                                ForceStopDecision.PassThrough -> chain.proceed()
                                ForceStopDecision.SkipAll -> {
                                    log.info("已拦截强停清除本包无障碍启用项")
                                    false
                                }
                                is ForceStopDecision.FilterOut -> {
                                    val updated = chain.getArgs().toTypedArray()
                                    updated[0] = decision.remainingPackages.toTypedArray()
                                    chain.proceed(updated)
                                }
                            }
                        },
                )
            }

            // 2. 持久化写入防丢失：仅补回本包组件，同步维护内存 userState.mEnabledServices，100% 保留全部其他已启用服务，经 ORIGIN 直调写回
            val persistMethod =
                StructuralMatcher.findMethod(
                    amsClass,
                    AccessibilityGuardSignature.persistComponentNamesQuery(),
                )
            if (persistMethod != null) {
                val originPersist = originCaller(module, persistMethod)
                breaker.register(
                    module
                        .hook(persistMethod)
                        .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                        .setId("${variant.packageName}.a11y.persist")
                        .intercept { chain ->
                            if (reentrancy.isActive) return@intercept chain.proceed()
                            val settingName = chain.getArg(0) as? String
                            if (settingName != Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES) {
                                return@intercept chain.proceed()
                            }
                            val ams = chain.getThisObject()
                            if (!verifyAndCheckActive(ams, underAmsLock = true)) {
                                return@intercept chain.proceed()
                            }
                            val handled =
                                breaker.runGuarded(fallback = { false }) {
                                    @Suppress("UNCHECKED_CAST")
                                    val rawSet =
                                        chain.getArg(1) as? Set<ComponentName>
                                            ?: return@runGuarded false
                                    val flatBefore = rawSet.map { it.flattenToString() }
                                    if (ComponentSetGuard.contains(flatBefore, targetFlat)) {
                                        return@runGuarded false
                                    }
                                    val preserved = LinkedHashSet<ComponentName>(rawSet.size + 1)
                                    preserved.addAll(rawSet)
                                    preserved.add(targetComponent)
                                    if (
                                        ComponentSetGuard.lostOtherServices(
                                                flatBefore,
                                                preserved.map { it.flattenToString() },
                                                targetFlat,
                                            )
                                            .isNotEmpty()
                                    ) {
                                        return@runGuarded false
                                    }
                                    // 同步补回内存 userState.mEnabledServices，确保后续定向重绑看到一致状态
                                    val userId = (chain.getArg(2) as? Int)
                                    if (
                                        userId != null &&
                                            userStatesField != null &&
                                            enabledServicesField != null
                                    ) {
                                        runCatching {
                                            val states = userStatesField.get(ams) as? SparseArray<*>
                                            val userState = states?.get(userId)
                                            @Suppress("UNCHECKED_CAST")
                                            val memEnabled = userState?.let {
                                                enabledServicesField.get(it)
                                                    as? MutableSet<ComponentName>
                                            }
                                            if (
                                                memEnabled != null && targetComponent !in memEnabled
                                            ) {
                                                memEnabled.add(targetComponent)
                                            }
                                        }
                                    }
                                    val args = chain.getArgs().toTypedArray()
                                    args[1] = preserved
                                    reentrancy.guard { originPersist.invoke(ams, *args) }
                                    log.info(
                                        "已保护 enabled_accessibility_services 与内存启用集本包条目（其余 ${rawSet.size} 项原样保留）",
                                    )
                                    true
                                }
                            if (handled) null else chain.proceed()
                        },
                )
            }

            // 3. 事件驱动定向重绑（单飞 + 指数退避 + 10 分钟冷却，撤防/重连同步移除在途回调，绝不轮询）
            val onUserStateChangedMethod =
                StructuralMatcher.findMethod(
                    amsClass,
                    AccessibilityGuardSignature.onUserStateChangedQuery(userStateClass),
                )
            if (
                connClass != null &&
                    onUserStateChangedMethod != null &&
                    lockField != null &&
                    handlerField != null &&
                    enabledServicesField != null
            ) {
                val originUserStateChanged = originCaller(module, onUserStateChangedMethod)
                val compField =
                    StructuralMatcher.findField(
                        connClass,
                        AccessibilityGuardSignature.componentNameFieldQuery(),
                    )
                val userStateRefField =
                    StructuralMatcher.findField(
                        connClass,
                        AccessibilityGuardSignature.userStateRefFieldQuery(),
                    )
                val systemSupportField =
                    StructuralMatcher.findField(
                        connClass,
                        AccessibilityGuardSignature.systemSupportFieldQuery(),
                    )

                fun resolveAmsFromConnection(conn: Any?): Any? {
                    amsInstanceRef.get()?.let {
                        return it
                    }
                    val candidate = conn?.let {
                        runCatching { systemSupportField?.get(it) }.getOrNull()
                    }
                    if (candidate != null && amsClass.isInstance(candidate)) {
                        amsInstanceRef.compareAndSet(null, candidate)
                        return candidate
                    }
                    return amsInstanceRef.get()
                }

                fun scheduleTargetedRebind(conn: Any?, reason: String) {
                    val ams = resolveAmsFromConnection(conn) ?: return
                    if (!verifyAndCheckActive(ams, underAmsLock = false)) return
                    val comp = runCatching { compField?.get(conn) as? ComponentName }.getOrNull()
                    if (comp != targetComponent) return
                    val handler =
                        runCatching { handlerField.get(ams) as? Handler }.getOrNull() ?: return
                    val now = SystemClock.uptimeMillis()
                    when (val decision = backoff.requestRebind(now)) {
                        RebindDecision.AlreadyPending -> return
                        is RebindDecision.Cooldown -> {
                            log.info("定向重绑冷却中（$reason，剩余 ${decision.remainingMs / 1000}s）")
                            return
                        }
                        is RebindDecision.Schedule -> {
                            val myGen = rebindGeneration.incrementAndGet()
                            log.info("已排期定向重绑 #$decision（$reason，${decision.delayMs}ms 后执行）")
                            lateinit var task: Runnable
                            task = Runnable {
                                if (rebindGeneration.get() != myGen) return@Runnable
                                synchronized(pendingRebindLock) {
                                    if (pendingRebindTask === task) {
                                        pendingRebindHandler = null
                                        pendingRebindTask = null
                                    }
                                }
                                backoff.onAttemptExecuted()
                                if (!verifyAndCheckActive(ams, underAmsLock = false)) {
                                    return@Runnable
                                }
                                breaker.runGuarded(fallback = {}) {
                                    val lock = lockField.get(ams) ?: return@runGuarded
                                    val userState =
                                        (userStateRefField?.get(conn)
                                                as? java.lang.ref.WeakReference<*>)
                                            ?.get() ?: return@runGuarded
                                    reentrancy.guard {
                                        synchronized(lock) {
                                            @Suppress("UNCHECKED_CAST")
                                            val enabledSet =
                                                enabledServicesField.get(userState)
                                                    as? Set<ComponentName> ?: return@synchronized
                                            val boundList =
                                                boundServicesField?.get(userState) as? List<*>
                                            val alreadyBound =
                                                boundList?.any {
                                                    runCatching {
                                                            compField?.get(it) == targetComponent
                                                        }
                                                        .getOrDefault(false)
                                                } == true
                                            @Suppress("UNCHECKED_CAST")
                                            val bindingSet = runCatching {
                                                (bindingServicesField?.get(userState)
                                                    as? Set<ComponentName>)
                                                    ?: (getBindingServicesMethod?.invoke(
                                                        userState,
                                                    ) as? Set<ComponentName>)
                                            }
                                                .getOrNull()
                                            val alreadyBinding =
                                                bindingSet?.contains(targetComponent) == true
                                            if (
                                                AccessibilityRebindGuard.shouldInvokeRebind(
                                                    targetInEnabled = targetComponent in enabledSet,
                                                    alreadyBound = alreadyBound,
                                                    alreadyBinding = alreadyBinding,
                                                )
                                            ) {
                                                originUserStateChanged.invoke(ams, userState)
                                            }
                                        }
                                    }
                                }
                            }
                            synchronized(pendingRebindLock) {
                                pendingRebindHandler = handler
                                pendingRebindTask = task
                            }
                            if (!handler.postDelayed(task, decision.delayMs)) {
                                cancelPendingRebind(resetBackoff = false)
                                backoff.onAttemptExecuted()
                            }
                        }
                    }
                }

                StructuralMatcher.findMethod(
                        connClass,
                        AccessibilityGuardSignature.onServiceDisconnectedQuery(),
                    )
                    ?.let { method ->
                        breaker.register(
                            module
                                .hook(method)
                                .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                                .setId("${variant.packageName}.a11y.disconnect")
                                .intercept { chain ->
                                    val result = chain.proceed()
                                    breaker.runGuarded(fallback = {}) {
                                        scheduleTargetedRebind(
                                            chain.getThisObject(),
                                            "onServiceDisconnected",
                                        )
                                    }
                                    result
                                },
                        )
                    }

                StructuralMatcher.findMethod(
                        connClass,
                        AccessibilityGuardSignature.binderDiedQuery(),
                    )
                    ?.let { method ->
                        breaker.register(
                            module
                                .hook(method)
                                .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                                .setId("${variant.packageName}.a11y.binder-died")
                                .intercept { chain ->
                                    val result = chain.proceed()
                                    breaker.runGuarded(fallback = {}) {
                                        scheduleTargetedRebind(chain.getThisObject(), "binderDied")
                                    }
                                    result
                                },
                        )
                    }

                StructuralMatcher.findMethod(
                        connClass,
                        AccessibilityGuardSignature.onServiceConnectedQuery(),
                    )
                    ?.let { method ->
                        breaker.register(
                            module
                                .hook(method)
                                .setExceptionMode(XposedInterface.ExceptionMode.PROTECTIVE)
                                .setId("${variant.packageName}.a11y.connected")
                                .intercept { chain ->
                                    val result = chain.proceed()
                                    breaker.runGuarded(fallback = {}) {
                                        val ams = resolveAmsFromConnection(chain.getThisObject())
                                        val comp = chain.getArg(0) as? ComponentName
                                        if (comp == targetComponent) {
                                            cancelPendingRebind(
                                                resetBackoff = false,
                                                markConnected = true,
                                            )
                                            if (ams != null && hookEnabled.get() && armed.get()) {
                                                scheduleAsyncIntegrityRefresh(ams)
                                            }
                                        }
                                    }
                                    result
                                },
                        )
                    }
            }
            log.info(
                "已挂接事件驱动无障碍守护（当前激活=${hookEnabled.get() && armed.get()}，句柄=${breaker.handleCount}）",
            )
        } catch (t: Throwable) {
            log.info("没装：安装异常（${t.javaClass.simpleName}: ${t.message}）")
        }
    }

    private fun attachPrefsListener(
        prefs: SharedPreferences?,
        breaker: HookCircuitBreaker,
        log: ModuleLog,
        onActivated: () -> Unit,
    ) {
        if (prefs == null) return
        val listener = SharedPreferences.OnSharedPreferenceChangeListener { sp, key ->
            if (integrityCache.isPermanentlyFailed) return@OnSharedPreferenceChangeListener
            when (key) {
                AccessibilityGuardConfig.KEY_ENABLED -> {
                    val next = sp.getBoolean(key, AccessibilityGuardConfig.DEFAULT_ENABLED)
                    hookEnabled.set(next)
                    if (!next) cancelPendingRebind(resetBackoff = true)
                    else if (armed.get()) onActivated()
                    log.info("无障碍守护开关变更：enabled=$next（handles=${breaker.handleCount}）")
                }
                AccessibilityGuardConfig.KEY_ARMED -> {
                    val next = sp.getBoolean(key, AccessibilityGuardConfig.DEFAULT_ARMED)
                    armed.set(next)
                    if (!next) cancelPendingRebind(resetBackoff = true)
                    else if (hookEnabled.get()) onActivated()
                }
            }
        }
        prefListener = listener
        runCatching { prefs.registerOnSharedPreferenceChangeListener(listener) }
    }

    /**
     * 异步在 `mMainHandler` 上以 `clearCallingIdentity()` 挂接 `Settings.Secure` 镜像监听，严禁在 `AMS.mLock`
     * 下同步做跨进程调用。
     */
    private fun ensureSecureObserverAsync(
        ams: Any,
        contextField: Field?,
        handlerField: Field?,
        variant: AppVariant,
        log: ModuleLog,
        onActivated: () -> Unit,
    ) {
        if (secureObserverScheduled) return
        val context = runCatching { contextField?.get(ams) as? Context }.getOrNull() ?: return
        val handler = runCatching { handlerField?.get(ams) as? Handler }.getOrNull() ?: return
        synchronized(this) {
            if (secureObserverScheduled) return
            secureObserverScheduled = true
        }
        val key = AccessibilityGuardConfig.secureKey(variant)
        val syncFromSecure = {
            if (!integrityCache.isPermanentlyFailed) {
                val raw = readSecureInt(context.contentResolver, key)
                if (raw == 0) {
                    armed.set(false)
                    cancelPendingRebind(resetBackoff = true)
                } else if (raw == 1) {
                    hookEnabled.set(true)
                    armed.set(true)
                    onActivated()
                }
            }
        }
        handler.post {
            runCatching {
                withSystemIdentity {
                    syncFromSecure()
                    context.contentResolver.registerContentObserver(
                        Settings.Secure.getUriFor(key),
                        false,
                        object : ContentObserver(handler) {
                            override fun onChange(selfChange: Boolean) {
                                withSystemIdentity { syncFromSecure() }
                                log.info(
                                    "Secure 开关同步：enabled=${hookEnabled.get()} armed=${armed.get()}",
                                )
                            }
                        },
                    )
                }
            }
        }
    }

    private fun readSecureInt(resolver: ContentResolver, key: String): Int? = withSystemIdentity {
        runCatching {
            val user =
                Class.forName("android.app.ActivityManager")
                    .getMethod("getCurrentUser")
                    .invoke(null) as Int
            val value =
                Settings.Secure::class
                    .java
                    .getMethod(
                        "getStringForUser",
                        ContentResolver::class.java,
                        String::class.java,
                        Int::class.javaPrimitiveType,
                    )
                    .invoke(null, resolver, key, user) as String?
            value?.trim()?.toIntOrNull()
        }
            .getOrElse {
                runCatching { Settings.Secure.getString(resolver, key)?.trim()?.toIntOrNull() }
                    .getOrNull()
            }
    }
}
