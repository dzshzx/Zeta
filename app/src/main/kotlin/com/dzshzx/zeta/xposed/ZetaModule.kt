package com.dzshzx.zeta.xposed

import android.content.ContentResolver
import android.content.Context
import android.os.Binder
import android.os.Process
import android.provider.Settings
import android.util.Log
import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.XposedStatus
import io.github.libxposed.api.XposedModule
import io.github.libxposed.api.XposedModuleInterface.ModuleLoadedParam
import io.github.libxposed.api.XposedModuleInterface.PackageLoadedParam
import io.github.libxposed.api.XposedModuleInterface.SystemServerStartingParam
import java.lang.reflect.Method
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Zeta 自带的 LSPosed 模块（libxposed API 102，入口登记在 resources/META-INF/xposed/java_init.list），作用域是
 * system（system_server）和系统界面（scope.list）。做四件事，各自装不上时互不影响，也都只认本包：
 * - [AppToolBindHook]：放行本包绑定系统应用开给系统智能体的工具服务（签名级权限，Zeta 拿不到）。
 * - [VirtualDisplayHook]：本包后台虚拟屏独立焦点、阻断输入法回落主屏、息屏保活、平滑切回主屏与跳转去动画（失败自动熔断降级至 VdHelper）。
 * - [WmsCaptureExcludeHook]：本包特权守护调用 `captureDisplay` 时克隆排除本包可见无障碍浮层（对称释放、自动熔断，不干扰其他截屏方）。
 * - [FocusAuthHook]（系统界面）：放行本包的超级岛焦点通知，不用向小米申请权限。
 *
 * 正式版、测试版各带一个，在 LSPosed 里各自启用，互不干扰。本包是哪个取 LSPosed 给的模块信息（[variant]）。
 */
class ZetaModule : XposedModule() {
    private val variant by lazy { AppVariant(moduleApplicationInfo.packageName) }

    override fun onModuleLoaded(param: ModuleLoadedParam) {
        if (!param.isSystemServer && param.processName != FocusAuthHook.PROCESS) detach()
    }

    override fun onPackageLoaded(param: PackageLoadedParam) {
        if (param.packageName == FocusAuthHook.PROCESS && param.isFirstPackage)
            FocusAuthHook.install(this, param.defaultClassLoader, variant)
    }

    override fun onSystemServerStarting(param: SystemServerStartingParam) {
        AppToolBindHook.install(this, param.classLoader, variant)
        VirtualDisplayHook.install(this, param.classLoader, variant)
        WmsCaptureExcludeHook.install(this, param.classLoader, variant)
    }
}

internal class ModuleLog(private val module: XposedModule, private val tag: String) {
    fun info(message: String) {
        runCatching { module.log(Log.INFO, tag, message) }
        Log.i(tag, message)
    }
}

internal fun Method.describe(): String =
    name + parameterTypes.joinToString(", ", "(", ")") { it.simpleName }

internal fun available(type: Class<*>?, name: String): String =
    type
        ?.declaredMethods
        ?.filter { it.name == name }
        ?.joinToString("；") { it.returnType.simpleName + " " + it.describe() }
        .orEmpty()
        .ifEmpty { "没有" }

internal inline fun <T> withSystemIdentity(block: () -> T): T {
    val identity = Binder.clearCallingIdentity()
    return try {
        block()
    } finally {
        Binder.restoreCallingIdentity(identity)
    }
}

private val getCurrentUserMethod: Method? by lazy {
    runCatching { Class.forName("android.app.ActivityManager").getMethod("getCurrentUser") }
        .getOrNull()
}

private val getSecureStringForUserMethod: Method? by lazy {
    runCatching {
        Settings.Secure::class
            .java
            .getMethod(
                "getStringForUser",
                ContentResolver::class.java,
                String::class.java,
                Int::class.javaPrimitiveType,
            )
    }
        .getOrNull()
}

private val putSecureStringForUserMethod: Method? by lazy {
    runCatching {
        Settings.Secure::class
            .java
            .getMethod(
                "putStringForUser",
                ContentResolver::class.java,
                String::class.java,
                String::class.java,
                Int::class.javaPrimitiveType,
            )
    }
        .getOrNull()
}

/** 当前用户的 secure 设置。system_server 里用隐藏的 getStringForUser（缓存反射句柄），取不到时退回 getString。 */
internal fun readSecureString(resolver: ContentResolver, key: String): String? {
    val userMethod = getCurrentUserMethod
    val stringMethod = getSecureStringForUserMethod
    if (userMethod != null && stringMethod != null) {
        val result = runCatching {
            val user = userMethod.invoke(null) as Int
            stringMethod.invoke(null, resolver, key, user) as String?
        }
        if (result.isSuccess) return result.getOrNull()
    }
    return runCatching { Settings.Secure.getString(resolver, key) }.getOrNull()
}

/** 写入当前用户的 secure 设置（须在 system 身份下调用）。 */
internal fun writeSecureString(resolver: ContentResolver, key: String, value: String): Boolean {
    val userMethod = getCurrentUserMethod
    val putMethod = putSecureStringForUserMethod
    if (userMethod != null && putMethod != null) {
        val result = runCatching {
            val user = userMethod.invoke(null) as Int
            (putMethod.invoke(null, resolver, key, value, user) as? Boolean) == true
        }
        if (result.isSuccess) return result.getOrDefault(false)
    }
    return runCatching { Settings.Secure.putString(resolver, key, value) }.getOrDefault(false)
}

private val systemReceiptWritten = AtomicBoolean(false)

/** 读取当前系统启动计数（`Settings.Global.BOOT_COUNT`）；取不到时回退 0。 */
internal fun readBootCount(resolver: ContentResolver): Int = runCatching {
    Settings.Global.getInt(resolver, Settings.Global.BOOT_COUNT, 0)
}
    .getOrDefault(0)

/** 向 `Settings.Secure` 写入 `<bootCount>:<pid>:<xposedRev>` 运行回执。 */
internal fun writeXposedReceipt(context: Context, key: String): Boolean = runCatching {
    val resolver = context.contentResolver
    val value =
        XposedStatus.formatReceipt(
            bootCount = readBootCount(resolver),
            pid = Process.myPid(),
            xposedRev = BuildConfig.XPOSED_REV,
        )
    writeSecureString(resolver, key, value)
}
    .getOrDefault(false)

/** 在 `system_server` 身份下幂等写入一次 `zeta_xposed_sys_<variant>` 回执。 */
internal fun writeSystemServerReceiptOnce(context: Context, variant: AppVariant) {
    if (!systemReceiptWritten.compareAndSet(false, true)) return
    val ok = withSystemIdentity {
        writeXposedReceipt(context, XposedStatus.systemServerReceiptKey(variant))
    }
    if (!ok) systemReceiptWritten.set(false)
}
