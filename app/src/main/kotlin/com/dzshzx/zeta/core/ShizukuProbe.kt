package com.dzshzx.zeta.core

import android.content.Context
import android.content.pm.PackageManager
import android.os.Bundle
import android.os.IBinder

/** 可选 Shizuku 服务状态（纯只读探测，绝不强依赖 Shizuku SDK，无 Shizuku 时零开销）。 */
sealed interface ShizukuState {
    /** 未安装 Shizuku 管理器。 */
    data object NotInstalled : ShizukuState

    /** 已安装但 Shizuku 服务未运行（binder 不可达）。 */
    data object Stopped : ShizukuState

    /** 服务运行中但本应用尚未获授 `API_V23` 权限。 */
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

/** 可选 Shizuku 运行时探测器（零第三方运行时依赖，纯标准 Android ContentProvider + PackageManager 只读探测）。 */
object ShizukuProbe {
    const val MANAGER_PACKAGE = "moe.shizuku.privileged.api"
    const val PROVIDER_AUTHORITY = "moe.shizuku.privileged.api.shizuku"
    const val PERMISSION_API_V23 = "moe.shizuku.manager.permission.API_V23"
    private const val METHOD_SEND_BINDER = "sendBinder"
    private const val EXTRA_BINDER = "moe.shizuku.privileged.api.intent.extra.BINDER"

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

    /** 只读探测本机 Shizuku 状态；任何权限或系统异常均安全降级为 [ShizukuState.NotInstalled] 或 [ShizukuState.Stopped]。 */
    fun probe(context: Context): ShizukuState {
        val installed = runCatching {
            context.packageManager.getPackageInfo(
                MANAGER_PACKAGE,
                PackageManager.PackageInfoFlags.of(0L),
            )
            true
        }
            .getOrDefault(false)
        if (!installed) return ShizukuState.NotInstalled

        val binderAlive = probeBinderAlive(context)
        if (!binderAlive) return ShizukuState.Stopped

        val granted = runCatching {
            context.checkSelfPermission(PERMISSION_API_V23) == PackageManager.PERMISSION_GRANTED
        }
            .getOrDefault(false)
        return classify(
            installed = true,
            binderAlive = true,
            permissionGranted = granted,
        )
    }

    /**
     * 未链接 Shizuku SDK 的进程反序列化 `moe.shizuku.api.BinderContainer` 时，Android 会抛出
     * `BadParcelableException` / `ClassNotFoundException`；因为 ShizukuProvider 仅在服务存活且 `pingBinder()`
     * 成功时才写入 `BinderContainer`（停服时返回 `null`），捕获该类名错误即可在不引入 SDK 的前提下确认服务存活。
     */
    internal fun isBinderContainerParcelError(error: Throwable): Boolean {
        var cur: Throwable? = error
        while (cur != null) {
            val msg = cur.message.orEmpty()
            if ("BinderContainer" in msg || "moe.shizuku" in msg) return true
            cur = cur.cause
        }
        return false
    }

    private fun probeBinderAlive(context: Context): Boolean = runCatching {
        val client =
            context.contentResolver.acquireUnstableContentProviderClient(PROVIDER_AUTHORITY)
                ?: return@runCatching false
        try {
            val reply = client.call(METHOD_SEND_BINDER, null, Bundle()) ?: return@runCatching false
            val direct = runCatching { reply.getBinder(EXTRA_BINDER) }
            val rawBinder = direct.getOrNull()
            if (rawBinder != null) return@runCatching rawBinder.pingBinder()
            direct.exceptionOrNull()?.let { err ->
                if (isBinderContainerParcelError(err)) return@runCatching true
            }
            @Suppress("DEPRECATION")
            val containerResult = runCatching {
                reply.getParcelable<android.os.Parcelable>(EXTRA_BINDER)
            }
            containerResult.exceptionOrNull()?.let { err ->
                if (isBinderContainerParcelError(err)) return@runCatching true
            }
            val container = containerResult.getOrNull()
            val binder = container?.let { obj ->
                runCatching {
                    obj.javaClass.getField("binder").get(obj) as? IBinder
                }
                    .getOrNull()
            }
            binder?.pingBinder() == true
        } finally {
            runCatching { client.close() }
        }
    }
        .getOrDefault(false)
}
