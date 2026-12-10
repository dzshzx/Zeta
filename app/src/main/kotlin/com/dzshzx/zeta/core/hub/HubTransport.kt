package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.hub.wire.AwayParamsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import java.util.concurrent.CompletableFuture
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

/**
 * Android 端与 Go 共用中枢 `zeta-hub` 之间的唯一窄传输接缝。
 *
 * 生产环境由 [ZetaHubClient] 驱动 `libzeta_hub.so` 子进程；测试环境由内存实现 `InMemoryHubTransport` 承接，供各桥接与领域逻辑在纯 JVM
 * 上确定性验证协议解码、增量合并与事件分发。
 */
interface HubTransport {
    /** 观察中枢传输层的启动就绪与启动失败事件。 */
    interface LifecycleObserver {
        fun onStarted(pid: Long) {}

        /** 启动即失败；[exit] 是记录进退出日志的那一条，[failures] 是记完后的连续启动失败次数。 */
        fun onStartFailed(exit: HubExit, failures: Int) {}
    }

    /** 当前已同步到的最新状态序号。 */
    val stateSeq: Long

    /** 当前是否有就绪的传输实例在运行。 */
    val isRunning: Boolean

    /** 当前运行实例的标识（生产环境为子进程 PID）；未启动或已退出时为 null。 */
    fun currentPid(): Long?

    /** 显式启动传输层并完成初始化握手，返回运行标识。 */
    fun start(): Long

    /** 同步调用 `hub/mobile` 方法。 若传入 [onResult]，会在收到成功应答时、继续处理后续推送之前同步回调（不可阻塞等待中枢）。 */
    fun call(
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
        timeoutMs: Long = ZetaHubClient.DEFAULT_CALL_TIMEOUT_MS,
        onResult: ((JsonElement) -> Unit)? = null,
    ): JsonElement

    /** 异步调用 `hub/mobile` 方法，返回应答结果对应的 [CompletableFuture]。 */
    fun callAsync(
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
        timeoutMs: Long = ZetaHubClient.DEFAULT_CALL_TIMEOUT_MS,
    ): CompletableFuture<JsonElement>

    /** 请求在统一推送通道拉取一次整份状态快照（`state.delta(since=0)`）。 */
    fun requestSnapshot()

    /** 按当前运行生命周期去重触发一次初始全量快照；失败时允许后续重试。 */
    fun ensureInitialSnapshot()

    /** 通知中枢界面是否在后台、是否有后台观察者、屏幕是否息屏静默及是否处于锁屏宽限期。 */
    fun setAway(
        away: Boolean,
        watching: Boolean = false,
        silent: Boolean? = null,
        grace: Boolean? = null,
    ) {
        call(
            "away",
            HubWireJson.encodeObject(
                AwayParamsWire.serializer(),
                AwayParamsWire(away, watching, silent, grace),
            ),
        )
    }

    fun addObserver(observer: LifecycleObserver)

    fun removeObserver(observer: LifecycleObserver)

    fun addDeltaListener(listener: (HubDelta) -> Unit)

    fun removeDeltaListener(listener: (HubDelta) -> Unit)

    fun addEventListener(listener: (HubEvent) -> Unit)

    fun removeEventListener(listener: (HubEvent) -> Unit)

    /** 优雅关闭传输层并释放资源。 */
    fun shutdown()
}
