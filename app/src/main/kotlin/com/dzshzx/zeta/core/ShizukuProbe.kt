package com.dzshzx.zeta.core

import android.content.Context
import android.content.pm.PackageManager
import com.dzshzx.zeta.core.shizuku.ShizukuBinderSnapshot
import com.dzshzx.zeta.core.shizuku.ShizukuBridge

/** 可选 Shizuku 服务状态（经官方 AIDL 桥接探测，无 Shizuku 时零开销）。 */
sealed interface ShizukuState {
    /** 未安装 Shizuku 管理器。 */
    data object NotInstalled : ShizukuState

    /** 已安装但 Shizuku 服务未运行（binder 不可达或尚未握手）。 */
    data object Stopped : ShizukuState

    /** 服务运行中但本应用尚未获授 Shizuku 权限。 */
    data class Unauthorized(val version: Int = 0) : ShizukuState

    /** 服务运行中且本应用已授权（[uid] 为 0 表示 root 模式，2000 表示 ADB shell 模式）。 */
    data class Ready(val version: Int = 0, val uid: Int = SHELL_UID) : ShizukuState

    companion object {
        const val ROOT_UID = 0
        const val SHELL_UID = 2000
    }
}

/** 提权执行后端优先级：有 Root 始终优先 Root，无 Root 时降级探测可选 Shizuku。 */
enum class PrivilegedBackend {
    ROOT,
    SHIZUKU,
    NONE,
}

/**
 * 可选 Shizuku 运行时探测器： 不再直调受 `INTERACT_ACROSS_USERS_FULL` 保护的 `moe.shizuku.privileged.api.shizuku`，
 * 统一经 [ShizukuBridge] 发送 `REQUEST_BINDER` 显式广播并读取 `oneway bindApplication` 异步握手状态。
 */
object ShizukuProbe {
    const val MANAGER_PACKAGE = ShizukuBridge.MANAGER_PACKAGE
    const val PROVIDER_AUTHORITY = "moe.shizuku.privileged.api.shizuku"
    const val PERMISSION_API_V23 = ShizukuBridge.PERMISSION_API_V23
    const val DEFAULT_PROBE_WAIT_MS = ShizukuBridge.DEFAULT_REQUEST_BINDER_TIMEOUT_MS

    /** 合并 root 与 Shizuku 探测结果，裁决当前可用提权后端。 */
    fun resolveBackend(hasRoot: Boolean?, shizuku: ShizukuState): PrivilegedBackend =
        when {
            hasRoot == true -> PrivilegedBackend.ROOT
            shizuku is ShizukuState.Ready -> PrivilegedBackend.SHIZUKU
            else -> PrivilegedBackend.NONE
        }

    /** 纯状态分类函数（JVM 单测覆盖）。 */
    fun classify(
        installed: Boolean,
        binderAlive: Boolean,
        permissionGranted: Boolean,
        version: Int = 0,
        serverUid: Int = ShizukuState.SHELL_UID,
    ): ShizukuState =
        when {
            !installed -> ShizukuState.NotInstalled
            !binderAlive -> ShizukuState.Stopped
            !permissionGranted -> ShizukuState.Unauthorized(version = version)
            else -> ShizukuState.Ready(version = version, uid = serverUid)
        }

    /** 将 [ShizukuBinderSnapshot] 映射为 [ShizukuState]（纯函数）。 */
    fun fromSnapshot(installed: Boolean, snapshot: ShizukuBinderSnapshot): ShizukuState =
        classify(
            installed = installed,
            binderAlive = snapshot.binderAlive && snapshot.attached,
            permissionGranted = snapshot.permissionGranted,
            version = snapshot.serverVersion.coerceAtLeast(0),
            serverUid = if (snapshot.serverUid >= 0) snapshot.serverUid else ShizukuState.SHELL_UID,
        )

    /** 本机是否安装了 Shizuku 管理器（`moe.shizuku.privileged.api`）。 */
    fun isManagerInstalled(context: Context): Boolean = runCatching {
        context.packageManager.getPackageInfo(
            MANAGER_PACKAGE,
            PackageManager.PackageInfoFlags.of(0L),
        )
        true
    }
        .getOrDefault(false)

    /**
     * 探测本机 Shizuku 状态：
     * - 未安装 Shizuku 管理器时零广播、直接返回 [ShizukuState.NotInstalled]；
     * - 已安装时经 [ShizukuBridge.requestBinder] 唤醒并等待异步 `bindApplication`，再按真实握手态分类；
     * - 任何系统或 IPC 异常均安全降级为 [ShizukuState.NotInstalled] 或 [ShizukuState.Stopped]。
     */
    fun probe(context: Context, waitTimeoutMs: Long = DEFAULT_PROBE_WAIT_MS): ShizukuState {
        if (!isManagerInstalled(context)) return ShizukuState.NotInstalled
        val attached = runCatching {
            ShizukuBridge.requestBinder(context, waitTimeoutMs)
        }
            .getOrDefault(false)
        if (!attached) {
            val cached = ShizukuBridge.snapshot()
            if (!cached.binderAlive || !cached.attached) return ShizukuState.Stopped
        }
        // 未授权时经 checkSelfPermission 刷新一次，感知用户在 Shizuku 管理器里刚授予的权限
        ShizukuBridge.isPermissionGranted()
        return fromSnapshot(installed = true, snapshot = ShizukuBridge.snapshot())
    }

    /** 读取内存中已缓存的 Shizuku 状态（不发广播、不阻塞，适合主线程快照读取）。 */
    fun cachedState(context: Context): ShizukuState {
        if (!isManagerInstalled(context)) return ShizukuState.NotInstalled
        return fromSnapshot(installed = true, snapshot = ShizukuBridge.snapshot())
    }

    /** 保留给既有兼容单测的异常判定辅助函数。 */
    internal fun isBinderContainerParcelError(error: Throwable): Boolean {
        var cur: Throwable? = error
        while (cur != null) {
            val msg = cur.message.orEmpty()
            if ("BinderContainer" in msg || "moe.shizuku" in msg) return true
            cur = cur.cause
        }
        return false
    }
}
