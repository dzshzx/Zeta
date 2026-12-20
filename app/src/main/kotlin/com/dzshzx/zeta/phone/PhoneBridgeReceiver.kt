package com.dzshzx.zeta.phone

import android.app.Application
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import com.dzshzx.zeta.core.PhoneKeepAliveController
import com.dzshzx.zeta.core.ZetaRuntime

/**
 * 叫起 [PhoneBridge]：`zeta-helper phone-mcp` 连之前先以 root 发一条指名的广播到这里。应用没在跑时系统因此拉起进程，进程被冻结着时因此解冻；这里只要把
 * [ZetaRuntime] 建起来（它启动时开始等连接）。不导出：只有 root、system 和本应用发得进来。
 */
class PhoneBridgeReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val runtime = ZetaRuntime.get(context.applicationContext as Application)
        if (intent.action == ACTION_WAKE_PHONE_TOOLS) {
            val defaultSec = (PhoneKeepAliveController.DEFAULT_WAKE_LEASE_MS / 1_000L).toInt()
            val minSec = (PhoneKeepAliveController.MIN_WAKE_LEASE_MS / 1_000L).toInt()
            val maxSec = (PhoneKeepAliveController.MAX_WAKE_LEASE_MS / 1_000L).toInt()
            val durationSec =
                intent.getIntExtra(EXTRA_DURATION_SEC, defaultSec).coerceIn(minSec, maxSec)
            runtime.host.wakePhoneTools(durationSec * 1_000L)
        }
    }

    companion object {
        const val ACTION_WAKE_PHONE_TOOLS = "com.dzshzx.zeta.action.WAKE_PHONE_TOOLS"
        const val EXTRA_DURATION_SEC = "duration_sec"
    }
}
