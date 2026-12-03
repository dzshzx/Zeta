package com.dzshzx.zeta.ui.overlay

import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.snapshots.Snapshot
import java.util.concurrent.atomic.AtomicBoolean

/**
 * 悬浮层（[OverlayHost]、[EdgeGlowHost]、[ResultCardHost]）用 snapshotFlow 盯 hub 的状态，要有人发快照变更通知才收得到。 平时由
 * Compose 的 GlobalSnapshotManager 发，但它要等进程里第一个 ComposeView 组合时才启动；无障碍服务可能比任何界面 都先起来（Zeta
 * 被杀后由定时任务、通知触发在后台跑一轮），所以服务连上时在这里补一个。 和 GlobalSnapshotManager 一样只挂一次、进程活多久挂多久：有界面以后两边都发，多发一次无妨。
 */
internal object SnapshotNotifier {
    private val started = AtomicBoolean(false)

    /** 无障碍服务连上时调用；已经挂上就什么都不做。 */
    fun ensureStarted() {
        if (!started.compareAndSet(false, true)) return
        val main = Handler(Looper.getMainLooper())
        val send = Runnable { Snapshot.sendApplyNotifications() }
        Snapshot.registerGlobalWriteObserver {
            // 一阵写入只排一次：通知还在主线程队列里等着时，之后的写入都由它带上。直接问队列，不另记一个「已排上」的标记：
            // 那条通知被丢掉时（Robolectric 每个用例结束清空主线程队列）标记会一直留着，之后再也排不上通知。
            // 两个线程同时写可能都排上一次，多发一次无妨
            if (!main.hasCallbacks(send)) main.post(send)
        }
    }
}
