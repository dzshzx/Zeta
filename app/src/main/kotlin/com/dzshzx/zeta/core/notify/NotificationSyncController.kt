package com.dzshzx.zeta.core.notify

import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.HubPhoneBridge
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.concurrent.thread
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.longOrNull

/**
 * 零轮询远程通知增量同步控制器（U2）：
 * - 新通知入库且存在已连线主机时 15 秒防抖合批推送；
 * - 主机完成 `syncPhoneProvider`（收到 `phone.provider_ready`）时立即补传；
 * - 本地无 backlog 时零唤醒、零 RPC，绝不阻塞 `zeta-helper core` 空闲退出。
 */
internal class NotificationSyncController(
    private val archive: NotificationArchive,
    private val deviceName: () -> String,
    private val deviceId: () -> String,
    private val sendBatch: (backend: String, params: JsonObject) -> JsonObject?,
    private val main: MainHandler = MainHandler(),
    private val runAsync: (() -> Unit) -> Unit = { task ->
        thread(name = "zeta-notify-sync", isDaemon = true, block = task)
    },
    private val debounceMs: Long = DEBOUNCE_MS,
) {
    private val readyBackends = ConcurrentHashMap.newKeySet<String>()
    private val inFlight = ConcurrentHashMap.newKeySet<String>()
    private val debounceScheduled = AtomicBoolean(false)
    private val closed = AtomicBoolean(false)

    private val archiveListener: () -> Unit = { onNotificationArchived() }
    private val flushTask = Runnable {
        debounceScheduled.set(false)
        if (closed.get()) return@Runnable
        val targets = readyBackends.toList()
        if (targets.isEmpty()) return@Runnable
        runAsync {
            for (backend in targets) {
                if (closed.get()) break
                syncBackend(backend)
            }
        }
    }

    fun attach() {
        archive.addOnInsertedListener(archiveListener)
    }

    fun close() {
        if (!closed.compareAndSet(false, true)) return
        archive.removeOnInsertedListener(archiveListener)
        main.removeCallbacks(flushTask)
        readyBackends.clear()
    }

    /** 某台主机刚完成 `phone.register`（`syncPhoneProvider`）：登记为在线，有积压才立即异步补传。 */
    fun onProviderReady(backend: String) {
        if (closed.get() || backend.isBlank()) return
        readyBackends += backend
        runAsync {
            if (!closed.get()) syncBackend(backend)
        }
    }

    /** 中枢桥关闭或重启：清空就绪主机集合，等下次 `phone.provider_ready` 再补传。 */
    fun onDisconnected() {
        readyBackends.clear()
        main.removeCallbacks(flushTask)
        debounceScheduled.set(false)
    }

    /** 新通知落盘后触发：仅在有就绪主机时按 15 秒防抖合批，避免每条通知单独发 RPC。 */
    fun onNotificationArchived() {
        if (closed.get() || readyBackends.isEmpty()) return
        if (debounceScheduled.compareAndSet(false, true)) {
            main.postDelayed(flushTask, debounceMs)
        }
    }

    /** 对单台主机执行按水位增量补传（可被测试直接同步调用）。 */
    fun syncBackend(backend: String) {
        if (closed.get() || backend.isBlank()) return
        if (!inFlight.add(backend)) return
        try {
            var batches = 0
            while (!closed.get() && batches < MAX_BATCHES_PER_FLUSH) {
                val items = archive.pendingBatch(backend)
                if (items.isEmpty()) break
                val params =
                    HubPhoneBridge.buildSyncNotificationsParams(
                        backend = backend,
                        deviceId = deviceId(),
                        device = deviceName(),
                        archiveId = archive.archiveId(),
                        items = items.map { it.toWireJson() },
                    )
                val reply =
                    runCatching { sendBatch(backend, params) }
                        .onFailure { err ->
                            DiagLog.warn(
                                DiagTopic.App,
                                "同步通知到 $backend 失败：${err.message ?: err.javaClass.simpleName}",
                            )
                        }
                        .getOrNull() ?: break
                val acked = (reply["acked_max_seq"] as? JsonPrimitive)?.longOrNull ?: break
                val safeAcked = minOf(acked, items.last().seq)
                if (safeAcked > 0L) {
                    archive.ackWatermark(backend, safeAcked)
                }
                if (safeAcked < items.last().seq) break
                batches++
            }
            if (!closed.get() && batches >= MAX_BATCHES_PER_FLUSH && archive.hasPending(backend)) {
                onNotificationArchived()
            }
        } finally {
            inFlight.remove(backend)
        }
    }

    companion object {
        const val DEBOUNCE_MS = 15_000L
        private const val MAX_BATCHES_PER_FLUSH = 20
    }
}
