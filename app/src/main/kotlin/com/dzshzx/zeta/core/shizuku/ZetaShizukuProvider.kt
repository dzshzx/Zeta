package com.dzshzx.zeta.core.shizuku

import android.annotation.SuppressLint
import android.content.ContentProvider
import android.content.ContentValues
import android.content.Context
import android.content.pm.ProviderInfo
import android.database.Cursor
import android.net.Uri
import android.os.Bundle
import com.dzshzx.zeta.core.AppPackage
import com.dzshzx.zeta.core.PrivilegedProcessLauncher
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import moe.shizuku.api.BinderContainer

/**
 * 接收 Shizuku 服务端经 `sendBinder` 反向传入的 [moe.shizuku.server.IShizukuService] Binder。
 *
 * 清单中须声明 `authorities="${applicationId}.shizuku"`、`exported="true"`、`multiprocess="false"` 与
 * `permission="android.permission.INTERACT_ACROSS_USERS_FULL"`，确保仅持有该特权权限的 Shizuku
 * 服务端（root/shell）及本应用自身可调用。
 */
class ZetaShizukuProvider : ContentProvider() {
    override fun attachInfo(context: Context, info: ProviderInfo) {
        super.attachInfo(context, info)
        check(!info.multiprocess) { "android:multiprocess must be false" }
        check(info.exported) { "android:exported must be true" }
    }

    override fun onCreate(): Boolean {
        context?.let(PrivilegedProcessLauncher::bindAppContext)
        return true
    }

    @SuppressLint("RestrictedApi")
    override fun call(method: String, arg: String?, extras: Bundle?): Bundle? {
        if (extras == null) return null
        extras.classLoader = BinderContainer::class.java.classLoader
        return when (method) {
            METHOD_SEND_BINDER -> {
                handleSendBinder(extras)
                Bundle()
            }
            METHOD_GET_BINDER -> handleGetBinder()
            else -> null
        }
    }

    @SuppressLint("RestrictedApi")
    private fun handleSendBinder(extras: Bundle) {
        val container = extras.getParcelable(EXTRA_BINDER, BinderContainer::class.java)
        val binder = container?.binder ?: extras.getBinder(EXTRA_BINDER)
        if (binder == null) {
            DiagLog.warn(DiagTopic.App, "Shizuku sendBinder 未携带有效 Binder")
            return
        }
        val pkg = context?.packageName ?: AppPackage.packageName
        ShizukuBridge.onBinderReceived(binder, pkg)
    }

    @SuppressLint("RestrictedApi")
    private fun handleGetBinder(): Bundle? {
        val binder = ShizukuBridge.getBinder() ?: return null
        if (!runCatching { binder.pingBinder() }.getOrDefault(false)) return null
        return Bundle().apply { putParcelable(EXTRA_BINDER, BinderContainer(binder)) }
    }

    override fun query(
        uri: Uri,
        projection: Array<out String>?,
        selection: String?,
        selectionArgs: Array<out String>?,
        sortOrder: String?,
    ): Cursor? = null

    override fun getType(uri: Uri): String? = null

    override fun insert(uri: Uri, values: ContentValues?): Uri? = null

    override fun delete(uri: Uri, selection: String?, selectionArgs: Array<out String>?): Int = 0

    override fun update(
        uri: Uri,
        values: ContentValues?,
        selection: String?,
        selectionArgs: Array<out String>?,
    ): Int = 0

    companion object {
        const val METHOD_SEND_BINDER = "sendBinder"
        const val METHOD_GET_BINDER = "getBinder"
        const val EXTRA_BINDER = "moe.shizuku.privileged.api.intent.extra.BINDER"
    }
}
