package com.dzshzx.zeta.core.shizuku

import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Binder
import android.os.Bundle
import android.os.DeadObjectException
import android.os.IBinder
import android.os.Looper
import android.os.Parcel
import android.os.ParcelFileDescriptor
import android.os.RemoteException
import com.dzshzx.zeta.core.AppPackage
import com.dzshzx.zeta.core.BytesResult
import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.io.OutputStream
import java.util.concurrent.CopyOnWriteArraySet
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import moe.shizuku.server.IRemoteProcess
import moe.shizuku.server.IShizukuApplication
import moe.shizuku.server.IShizukuService

/** Shizuku 客户端连接与授权态不可变快照（由 `oneway IShizukuApplication.bindApplication` 异步填充）。 */
data class ShizukuBinderSnapshot(
    val binderAlive: Boolean = false,
    val attached: Boolean = false,
    val serverUid: Int = -1,
    val serverVersion: Int = -1,
    val serverPatchVersion: Int = -1,
    val serverSeContext: String? = null,
    val permissionGranted: Boolean = false,
    val shouldShowRequestPermissionRationale: Boolean = false,
) {
    /** 服务端存活、已完成 `attachApplication -> bindApplication` 握手且本应用已获授 Shizuku 权限。 */
    val isReady: Boolean
        get() = binderAlive && attached && permissionGranted
}

/** `bindApplication(Bundle)` 解包后的结构化载荷（供纯 JVM 单测可注入编解码）。 */
internal data class BindApplicationPayload(
    val serverUid: Int = -1,
    val serverVersion: Int = -1,
    val serverPatchVersion: Int = -1,
    val serverSeContext: String? = null,
    val permissionGranted: Boolean = false,
    val shouldShowRequestPermissionRationale: Boolean = false,
)

/** 协议 `Bundle` 编解码接缝：真机直接读写 Android `Bundle`，纯 JVM 单测可注入内存表绕过 `android.jar` 空桩。 */
internal interface ShizukuBundleCodec {
    fun buildAttachArgs(packageName: String, apiVersion: Int): Bundle

    fun readBindApplication(data: Bundle?): BindApplicationPayload

    fun readPermissionResult(data: Bundle?): Boolean
}

internal object DefaultShizukuBundleCodec : ShizukuBundleCodec {
    override fun buildAttachArgs(packageName: String, apiVersion: Int): Bundle =
        Bundle().apply {
            putString(ShizukuBridge.ATTACH_APPLICATION_PACKAGE_NAME, packageName)
            putInt(ShizukuBridge.ATTACH_APPLICATION_API_VERSION, apiVersion)
        }

    override fun readBindApplication(data: Bundle?): BindApplicationPayload {
        if (data == null) return BindApplicationPayload()
        return BindApplicationPayload(
            serverUid = data.getInt(ShizukuBridge.BIND_APPLICATION_SERVER_UID, -1),
            serverVersion = data.getInt(ShizukuBridge.BIND_APPLICATION_SERVER_VERSION, -1),
            serverPatchVersion =
                data.getInt(ShizukuBridge.BIND_APPLICATION_SERVER_PATCH_VERSION, -1),
            serverSeContext = data.getString(ShizukuBridge.BIND_APPLICATION_SERVER_SECONTEXT),
            permissionGranted =
                data.getBoolean(ShizukuBridge.BIND_APPLICATION_PERMISSION_GRANTED, false),
            shouldShowRequestPermissionRationale =
                data.getBoolean(
                    ShizukuBridge.BIND_APPLICATION_SHOULD_SHOW_REQUEST_PERMISSION_RATIONALE,
                    false,
                ),
        )
    }

    override fun readPermissionResult(data: Bundle?): Boolean =
        data?.getBoolean(ShizukuBridge.REQUEST_PERMISSION_REPLY_ALLOWED, false) == true
}

/** 三路管道流句柄与统一清理函数（保证三路 `ParcelFileDescriptor` 只取一次且必关闭）。 */
internal data class RemoteProcessStreams(
    val stdin: OutputStream,
    val stdout: InputStream,
    val stderr: InputStream,
    val closeAll: () -> Unit,
)

internal fun interface RemoteProcessStreamOpener {
    fun open(remote: IRemoteProcess): RemoteProcessStreams
}

internal object DefaultRemoteProcessStreamOpener : RemoteProcessStreamOpener {
    override fun open(remote: IRemoteProcess): RemoteProcessStreams {
        var outPfd: ParcelFileDescriptor? = null
        var inPfd: ParcelFileDescriptor? = null
        var errPfd: ParcelFileDescriptor? = null
        var stdinStream: OutputStream? = null
        var stdoutStream: InputStream? = null
        var stderrStream: InputStream? = null
        try {
            outPfd = remote.outputStream
            inPfd = remote.inputStream
            // RemoteProcessHolder.getErrorStream() 服务端不缓存，每次调用都会另建管道线程，必须只取一次
            errPfd = remote.errorStream
            stdinStream =
                outPfd?.let { ParcelFileDescriptor.AutoCloseOutputStream(it) }
                    ?: OutputStream.nullOutputStream()
            stdoutStream =
                inPfd?.let { ParcelFileDescriptor.AutoCloseInputStream(it) }
                    ?: InputStream.nullInputStream()
            stderrStream =
                errPfd?.let { ParcelFileDescriptor.AutoCloseInputStream(it) }
                    ?: InputStream.nullInputStream()
            return RemoteProcessStreams(
                stdin = stdinStream,
                stdout = stdoutStream,
                stderr = stderrStream,
                closeAll = {
                    closeQuietly(stdinStream)
                    closeQuietly(stdoutStream)
                    closeQuietly(stderrStream)
                    closeQuietly(outPfd)
                    closeQuietly(inPfd)
                    closeQuietly(errPfd)
                },
            )
        } catch (t: Throwable) {
            closeQuietly(stdinStream)
            closeQuietly(stdoutStream)
            closeQuietly(stderrStream)
            closeQuietly(outPfd)
            closeQuietly(inPfd)
            closeQuietly(errPfd)
            throw t
        }
    }
}

private fun closeQuietly(closeable: AutoCloseable?) {
    try {
        closeable?.close()
    } catch (_: Throwable) {}
}

private inline fun quietly(block: () -> Unit) {
    try {
        block()
    } catch (_: Throwable) {}
}

/**
 * Shizuku 官方 AIDL 协议桥接层：
 * - 不手写原始 Binder 交易号，全部经 `aidl` 编译生成的 [IShizukuService] / [IShizukuApplication] / [IRemoteProcess]
 *   通信；
 * - 支持双路获取 Binder：服务端经 [ZetaShizukuProvider] 主动推送 `sendBinder`，以及向 `moe.shizuku.privileged.api`
 *   发送显式广播 `rikka.shizuku.intent.action.REQUEST_BINDER` 唤醒回传；
 * - 严格遵循 Shizuku v13 异步握手：`attachApplication(appStub, args)` 后通过 `oneway bindApplication(Bundle)`
 *   获取 `serverUid`、`serverVersion`、`permissionGranted` 与
 *   `shouldShowRequestPermissionRationale`，未授权前绝不调用 `getVersion()`/`getUid()`；
 * - 完整管理 `DeathRecipient` 断连清理、`requestPermission` 异步结果分发，以及 [runProcess] 三路流并发排空防 64KB 管道死锁。
 */
object ShizukuBridge {
    const val MANAGER_PACKAGE = "moe.shizuku.privileged.api"
    const val PERMISSION_API_V23 = "moe.shizuku.manager.permission.API_V23"
    const val ACTION_REQUEST_BINDER = "rikka.shizuku.intent.action.REQUEST_BINDER"
    const val CLIENT_API_VERSION = 13

    const val ATTACH_APPLICATION_PACKAGE_NAME = "shizuku:attach-package-name"
    const val ATTACH_APPLICATION_API_VERSION = "shizuku:attach-api-version"

    const val BIND_APPLICATION_SERVER_VERSION = "shizuku:attach-reply-version"
    const val BIND_APPLICATION_SERVER_PATCH_VERSION = "shizuku:attach-reply-patch-version"
    const val BIND_APPLICATION_SERVER_UID = "shizuku:attach-reply-uid"
    const val BIND_APPLICATION_SERVER_SECONTEXT = "shizuku:attach-reply-secontext"
    const val BIND_APPLICATION_PERMISSION_GRANTED = "shizuku:attach-reply-permission-granted"
    const val BIND_APPLICATION_SHOULD_SHOW_REQUEST_PERMISSION_RATIONALE =
        "shizuku:attach-reply-should-show-request-permission-rationale"

    const val REQUEST_PERMISSION_REPLY_ALLOWED = "shizuku:request-permission-reply-allowed"
    const val REQUEST_PERMISSION_REPLY_IS_ONETIME = "shizuku:request-permission-reply-is-onetime"

    const val DEFAULT_REQUEST_BINDER_TIMEOUT_MS = 1_500L

    private const val EXTRA_REQUEST_DATA = "data"
    private const val EXTRA_REQUEST_CALLBACK_BINDER = "binder"
    private const val CALLBACK_TRANSACT_BINDER = 1

    fun interface OnPermissionResultListener {
        fun onPermissionResult(requestCode: Int, granted: Boolean)
    }

    fun interface OnStateChangedListener {
        fun onStateChanged(snapshot: ShizukuBinderSnapshot)
    }

    private val lock = Any()
    private var currentBinder: IBinder? = null
    private var currentService: IShizukuService? = null
    private var currentDeathRecipient: IBinder.DeathRecipient? = null
    private var attachLatch: CountDownLatch? = null

    private val _stateFlow = MutableStateFlow(ShizukuBinderSnapshot())
    val stateFlow: StateFlow<ShizukuBinderSnapshot> = _stateFlow.asStateFlow()

    private val permissionListeners = CopyOnWriteArraySet<OnPermissionResultListener>()
    private val stateListeners = CopyOnWriteArraySet<OnStateChangedListener>()
    private val pendingAttachWaiters = CopyOnWriteArraySet<CountDownLatch>()

    @Volatile private var bundleCodec: ShizukuBundleCodec = DefaultShizukuBundleCodec
    @Volatile private var streamOpener: RemoteProcessStreamOpener = DefaultRemoteProcessStreamOpener
    @Volatile
    private var broadcastSender: (Context, Intent) -> Unit = { ctx, intent ->
        ctx.applicationContext.sendBroadcast(intent)
    }
    @Volatile
    private var isMainThreadCheck: () -> Boolean = {
        runCatching { Looper.myLooper() == Looper.getMainLooper() }.getOrDefault(false)
    }

    internal val applicationStub: IShizukuApplication =
        object : IShizukuApplication.Stub() {
            override fun bindApplication(data: Bundle?) {
                val payload = bundleCodec.readBindApplication(data)
                val updated: ShizukuBinderSnapshot?
                val latchToRelease: CountDownLatch?
                synchronized(lock) {
                    if (currentBinder == null) return
                    val next =
                        ShizukuBinderSnapshot(
                            binderAlive = true,
                            attached = true,
                            serverUid = payload.serverUid,
                            serverVersion = payload.serverVersion,
                            serverPatchVersion = payload.serverPatchVersion,
                            serverSeContext = payload.serverSeContext,
                            permissionGranted = payload.permissionGranted,
                            shouldShowRequestPermissionRationale =
                                payload.shouldShowRequestPermissionRationale,
                        )
                    _stateFlow.value = next
                    updated = next
                    latchToRelease = attachLatch
                }
                latchToRelease?.countDown()
                releasePendingWaiters()
                if (updated != null) {
                    DiagLog.info(
                        DiagTopic.App,
                        "Shizuku 握手完成：v${updated.serverVersion} uid=${updated.serverUid} granted=${updated.permissionGranted}",
                    )
                    notifyStateChanged(updated)
                }
            }

            override fun dispatchRequestPermissionResult(requestCode: Int, data: Bundle?) {
                val granted = bundleCodec.readPermissionResult(data)
                val updated: ShizukuBinderSnapshot?
                synchronized(lock) {
                    if (currentBinder == null) {
                        updated = null
                    } else {
                        val next =
                            _stateFlow.value.copy(
                                permissionGranted = granted,
                                shouldShowRequestPermissionRationale =
                                    if (granted) false
                                    else _stateFlow.value.shouldShowRequestPermissionRationale,
                            )
                        _stateFlow.value = next
                        updated = next
                    }
                }
                DiagLog.info(
                    DiagTopic.App,
                    "Shizuku 授权回调：requestCode=$requestCode granted=$granted",
                )
                if (updated != null) notifyStateChanged(updated)
                for (listener in permissionListeners) {
                    quietly { listener.onPermissionResult(requestCode, granted) }
                }
            }

            override fun showPermissionConfirmation(
                requestUid: Int,
                requestPid: Int,
                requestPackageName: String?,
                requestCode: Int,
            ) {
                // Sui 专用入口，普通 Shizuku 客户端不处理
            }
        }

    fun addPermissionResultListener(listener: OnPermissionResultListener) {
        permissionListeners.add(listener)
    }

    fun removePermissionResultListener(listener: OnPermissionResultListener) {
        permissionListeners.remove(listener)
    }

    fun addStateChangedListener(listener: OnStateChangedListener) {
        stateListeners.add(listener)
    }

    fun removeStateChangedListener(listener: OnStateChangedListener) {
        stateListeners.remove(listener)
    }

    /** 当前已持有的原始 Binder（未收到或已断连时为 null）。 */
    fun getBinder(): IBinder? = synchronized(lock) { currentBinder }

    /** 检测已持有的 Shizuku 服务端 Binder 是否仍存活；若已失活则立即清理断连态。 */
    fun pingBinder(): Boolean {
        val target = synchronized(lock) { currentBinder } ?: return false
        val alive = runCatching { target.pingBinder() }.getOrDefault(false)
        if (!alive) onBinderDied(target)
        return alive
    }

    /** 读取当前 Shizuku 连接与授权快照；若底层 Binder 已失活则同步清理为断开态。 */
    fun snapshot(): ShizukuBinderSnapshot {
        val target = synchronized(lock) { currentBinder }
        if (target != null && !runCatching { target.pingBinder() }.getOrDefault(false)) {
            onBinderDied(target)
        }
        return _stateFlow.value
    }

    /**
     * 接收 Shizuku 服务端传入的 [newBinder]（来自 [ZetaShizukuProvider] 或 `REQUEST_BINDER` 回调）。
     *
     * 同一存活 Binder 不会重复调用 `attachApplication`（避免 Shizuku 服务端重复登记同一 pid 时触发空指针）； 新 Binder 会先挂接
     * [IBinder.DeathRecipient]，再经官方 AIDL 发起 `attachApplication`，等待服务端异步回传 `oneway
     * bindApplication(Bundle)`。
     */
    fun onBinderReceived(newBinder: IBinder?, packageName: String = AppPackage.packageName) {
        if (newBinder == null) {
            clearCurrentBinder()
            return
        }
        val resolved = asShizukuService(newBinder)
        if (resolved == null) {
            clearCurrentBinder()
            return
        }
        val attachLatchLocal: CountDownLatch
        synchronized(lock) {
            if (currentBinder === newBinder && _stateFlow.value.binderAlive) return
            unlinkCurrentLocked()
            val recipient = IBinder.DeathRecipient { onBinderDied(newBinder) }
            val linked = runCatching { newBinder.linkToDeath(recipient, 0) }.isSuccess
            if (!linked) {
                clearCurrentLocked()
                releasePendingWaiters()
                return
            }
            currentBinder = newBinder
            currentService = resolved
            currentDeathRecipient = recipient
            attachLatchLocal = CountDownLatch(1)
            attachLatch = attachLatchLocal
            _stateFlow.value = ShizukuBinderSnapshot(binderAlive = true, attached = false)
        }
        notifyStateChanged(_stateFlow.value)

        // 在锁外发 attachApplication：既避免 IPC 持锁，也兼容纯 JVM 内存 Stub 同步回呼 bindApplication
        val attachError = runCatching {
            val args = bundleCodec.buildAttachArgs(packageName, CLIENT_API_VERSION)
            resolved.attachApplication(applicationStub, args)
        }
            .exceptionOrNull()
        if (attachError != null) {
            DiagLog.warn(DiagTopic.App, "Shizuku attachApplication 失败：${attachError.message}")
            attachLatchLocal.countDown()
            clearIfCurrent(newBinder, logDeath = attachError is DeadObjectException)
        }
    }

    /**
     * 向 `moe.shizuku.privileged.api` 发送显式广播 `rikka.shizuku.intent.action.REQUEST_BINDER` 唤醒并请求
     * Binder。
     *
     * 若当前已持有存活且完成握手的 Binder，直接返回 `true`（零额外广播）；主线程调用时仅发异步广播不阻塞等待。 返回当前是否已成功完成握手（`binderAlive &&
     * attached`）。
     */
    fun requestBinder(
        context: Context,
        waitTimeoutMs: Long = DEFAULT_REQUEST_BINDER_TIMEOUT_MS,
    ): Boolean {
        val current = snapshot()
        if (current.binderAlive && current.attached) return true

        val existingLatch = synchronized(lock) { if (currentBinder != null) attachLatch else null }
        if (existingLatch != null && waitTimeoutMs > 0L && !isMainThreadCheck()) {
            val completed = awaitUninterruptibleAware(existingLatch, waitTimeoutMs)
            val after = snapshot()
            if (completed && after.binderAlive && after.attached) return true
        }

        val packageName =
            runCatching { context.packageName }.getOrNull()?.takeIf { it.isNotEmpty() }
                ?: AppPackage.packageName
        val waitLatch = CountDownLatch(1)
        pendingAttachWaiters.add(waitLatch)
        try {
            val callback =
                object : Binder() {
                    override fun onTransact(
                        code: Int,
                        data: Parcel,
                        reply: Parcel?,
                        flags: Int,
                    ): Boolean {
                        if (code == CALLBACK_TRANSACT_BINDER) {
                            val received = runCatching { data.readStrongBinder() }.getOrNull()
                            quietly { data.readString() }
                            if (received != null) {
                                onBinderReceived(received, packageName)
                            } else {
                                // Shizuku 管理器明确回复服务未运行：立即结束等待
                                waitLatch.countDown()
                            }
                            return true
                        }
                        return super.onTransact(code, data, reply, flags)
                    }
                }
            val intent = buildRequestBinderIntent(callback)
            runCatching { broadcastSender(context, intent) }
                .onFailure {
                    DiagLog.warn(DiagTopic.App, "发送 Shizuku REQUEST_BINDER 广播失败：${it.message}")
                    return false
                }
            if (waitTimeoutMs <= 0L || isMainThreadCheck()) {
                return snapshot().let { it.binderAlive && it.attached }
            }
            if (snapshot().let { it.binderAlive && it.attached }) return true
            awaitUninterruptibleAware(waitLatch, waitTimeoutMs)
            // 若在广播回复瞬间刚收到 binder 但异步 bindApplication 仍在途，再给一次剩余短等待
            val snap = snapshot()
            if (snap.binderAlive && !snap.attached) {
                val pending = synchronized(lock) { attachLatch }
                if (pending != null) {
                    awaitUninterruptibleAware(pending, minOf(waitTimeoutMs, 500L))
                }
            }
            return snapshot().let { it.binderAlive && it.attached }
        } finally {
            pendingAttachWaiters.remove(waitLatch)
        }
    }

    /** 构造发往 `moe.shizuku.privileged.api` 的 `REQUEST_BINDER` 显式广播（含回调 Binder）。 */
    internal fun buildRequestBinderIntent(callbackBinder: IBinder): Intent {
        val data = Bundle().apply { putBinder(EXTRA_REQUEST_CALLBACK_BINDER, callbackBinder) }
        return Intent(ACTION_REQUEST_BINDER).apply {
            setPackage(MANAGER_PACKAGE)
            addFlags(Intent.FLAG_INCLUDE_STOPPED_PACKAGES)
            putExtra(EXTRA_REQUEST_DATA, data)
        }
    }

    /**
     * 检查本应用是否已获 Shizuku 授权。
     *
     * 若尚未授权但已完成 `attachApplication`，会通过 `IShizukuService.checkSelfPermission()`（服务端不要求已授权）
     * 刷新一次状态，以感知用户在 Shizuku 管理器内手动打开授权开关的变化；绝不调用 `getVersion()`/`getUid()`。
     */
    fun isPermissionGranted(): Boolean {
        val snap = snapshot()
        if (!snap.binderAlive || !snap.attached) return false
        if (snap.permissionGranted) return true
        val svc = synchronized(lock) { currentService } ?: return false
        val granted =
            try {
                svc.checkSelfPermission()
            } catch (_: DeadObjectException) {
                synchronized(lock) { currentBinder }?.let(::onBinderDied)
                return false
            } catch (_: Throwable) {
                return false
            }
        if (granted) {
            val updated =
                synchronized(lock) {
                    if (currentBinder == null) return false
                    val next =
                        _stateFlow.value.copy(
                            permissionGranted = true,
                            shouldShowRequestPermissionRationale = false,
                        )
                    _stateFlow.value = next
                    next
                }
            notifyStateChanged(updated)
        }
        return granted
    }

    /**
     * 是否应向用户解释为什么需要 Shizuku 权限（仅在已握手且未授权时实时查询服务端）。
     *
     * 上游 `ShizukuService` 在 `bindApplication` 中恒回 `false`，且用户在 Shizuku 管理器内切换授权或曾拒绝时
     * `entry.isDenied()` 会动态变化，因此每次调用都向服务端查询实时值并同步回写 [stateFlow]。
     */
    fun shouldShowRequestPermissionRationale(): Boolean {
        val snap = snapshot()
        if (!snap.binderAlive || !snap.attached || snap.permissionGranted) return false
        val svc = synchronized(lock) { currentService } ?: return false
        val shouldShow =
            try {
                svc.shouldShowRequestPermissionRationale()
            } catch (_: DeadObjectException) {
                synchronized(lock) { currentBinder }?.let(::onBinderDied)
                return false
            } catch (_: Throwable) {
                return false
            }
        val updated =
            synchronized(lock) {
                val cur = _stateFlow.value
                if (
                    currentBinder != null &&
                        !cur.permissionGranted &&
                        cur.shouldShowRequestPermissionRationale != shouldShow
                ) {
                    val next = cur.copy(shouldShowRequestPermissionRationale = shouldShow)
                    _stateFlow.value = next
                    next
                } else {
                    null
                }
            }
        if (updated != null) notifyStateChanged(updated)
        return shouldShow
    }

    /** 发起 Shizuku 授权弹窗请求；结果经 `dispatchRequestPermissionResult` 异步回调到监听器与 [stateFlow]。 */
    fun requestPermission(requestCode: Int): Boolean {
        val snap = snapshot()
        if (!snap.binderAlive || !snap.attached) return false
        val svc = synchronized(lock) { currentService } ?: return false
        return try {
            svc.requestPermission(requestCode)
            true
        } catch (e: DeadObjectException) {
            synchronized(lock) { currentBinder }?.let(::onBinderDied)
            DiagLog.warn(DiagTopic.App, "Shizuku requestPermission 失败（服务端已断开）：${e.message}")
            false
        } catch (t: Throwable) {
            DiagLog.warn(DiagTopic.App, "Shizuku requestPermission 失败：${t.message}")
            false
        }
    }

    /** 若尚未握手则先发送 `REQUEST_BINDER` 唤醒，再发起授权请求（在后台线程调用）。 */
    fun requestPermission(
        context: Context,
        requestCode: Int,
        waitTimeoutMs: Long = DEFAULT_REQUEST_BINDER_TIMEOUT_MS,
    ): Boolean {
        if (!requestBinder(context, waitTimeoutMs)) return false
        return requestPermission(requestCode)
    }

    /** 查询 Shizuku 服务端进程是否具备指定 Android 权限（仅在已授权时可用）。 */
    fun checkRemotePermission(permission: String): Int {
        val snap = snapshot()
        if (!snap.isReady) return PackageManager.PERMISSION_DENIED
        if (snap.serverUid == 0) return PackageManager.PERMISSION_GRANTED
        val svc = synchronized(lock) { currentService } ?: return PackageManager.PERMISSION_DENIED
        return try {
            svc.checkPermission(permission)
        } catch (_: DeadObjectException) {
            synchronized(lock) { currentBinder }?.let(::onBinderDied)
            PackageManager.PERMISSION_DENIED
        } catch (_: Throwable) {
            PackageManager.PERMISSION_DENIED
        }
    }

    /** 经已授权的 Shizuku 服务端直接读取系统属性（例如 HyperOS 的 `persist.security.adbinput`），免起子进程。 */
    fun getSystemProperty(name: String, defaultValue: String = ""): String? {
        if (!isPermissionGranted()) return null
        val svc = synchronized(lock) { currentService } ?: return null
        return try {
            svc.getSystemProperty(name, defaultValue)
        } catch (_: DeadObjectException) {
            synchronized(lock) { currentBinder }?.let(::onBinderDied)
            null
        } catch (_: Throwable) {
            null
        }
    }

    /** 经已授权的 [IShizukuService.newProcess] 拉起远端进程；未授权或未连上时抛出 [IllegalStateException]。 */
    fun newProcess(
        cmd: Array<String>,
        env: Array<String>? = null,
        dir: String? = null,
    ): IRemoteProcess {
        if (!isPermissionGranted()) {
            throw IllegalStateException("Shizuku service is not ready")
        }
        val svc =
            synchronized(lock) { currentService }
                ?: throw IllegalStateException("Shizuku service is not ready")
        return try {
            svc.newProcess(cmd, env, dir)
                ?: throw IllegalStateException("Shizuku newProcess returned null")
        } catch (e: DeadObjectException) {
            synchronized(lock) { currentBinder }?.let(::onBinderDied)
            throw IllegalStateException("Shizuku service died during newProcess", e)
        } catch (e: RemoteException) {
            throw IllegalStateException("Shizuku newProcess IPC failed", e)
        }
    }

    /** 将 [newProcess] 包装为标准 [Process]，供长驻守护进程（如 `PrivilegedDaemonClient`）读写管道与回收。 */
    fun startRemoteProcess(
        cmd: Array<String>,
        env: Array<String>? = null,
        dir: String? = null,
    ): Process = ShizukuRemoteProcessAdapter(newProcess(cmd, env, dir), streamOpener)

    /**
     * 经 Shizuku 同步执行短命令并收齐 stdout/stderr（UTF-8）。
     *
     * 完整排空并关闭三路 `ParcelFileDescriptor`（stdout/stderr 并行抽干，防 64KB 管道死锁），超时即 `destroy()`。
     */
    fun runProcess(
        cmd: Array<String>,
        env: Array<String>? = null,
        dir: String? = null,
        timeoutMs: Long = 15_000L,
        stdin: ByteArray? = null,
        drainMs: Long = 2_000L,
    ): CommandResult =
        runProcessBytes(cmd, env, dir, timeoutMs, stdin, drainMs).let {
            CommandResult(it.exitCode, it.stdout.toString(Charsets.UTF_8), it.stderr)
        }

    /** 同 [runProcess]，标准输出保留原始字节。 */
    fun runProcessBytes(
        cmd: Array<String>,
        env: Array<String>? = null,
        dir: String? = null,
        timeoutMs: Long = 15_000L,
        stdin: ByteArray? = null,
        drainMs: Long = 2_000L,
    ): BytesResult {
        val remote = newProcess(cmd, env, dir)
        val streams =
            try {
                streamOpener.open(remote)
            } catch (t: Throwable) {
                quietly { remote.destroy() }
                throw t
            }
        val out = ByteArrayOutputStream()
        val err = ByteArrayOutputStream()
        val outThread =
            thread(name = "zeta-shizuku-out", isDaemon = true) {
                quietly { streams.stdout.use { it.copyTo(out) } }
            }
        val errThread =
            thread(name = "zeta-shizuku-err", isDaemon = true) {
                quietly { streams.stderr.use { it.copyTo(err) } }
            }
        val inThread =
            if (stdin != null && stdin.isNotEmpty()) {
                thread(name = "zeta-shizuku-in", isDaemon = true) {
                    quietly { streams.stdin.use { it.write(stdin) } }
                }
            } else {
                closeQuietly(streams.stdin)
                null
            }
        val exitCode = AtomicInteger(-1)
        val waitError = AtomicReference<Throwable?>(null)
        val exited = CountDownLatch(1)
        thread(name = "zeta-shizuku-wait", isDaemon = true) {
            try {
                exitCode.set(remote.waitFor())
            } catch (t: Throwable) {
                waitError.set(t)
            } finally {
                exited.countDown()
            }
        }
        try {
            val finished =
                try {
                    exited.await(timeoutMs.coerceAtLeast(0L), TimeUnit.MILLISECONDS)
                } catch (e: InterruptedException) {
                    quietly { remote.destroy() }
                    streams.closeAll()
                    Thread.currentThread().interrupt()
                    throw e
                }
            if (!finished) {
                quietly { remote.destroy() }
                streams.closeAll()
                quietly { outThread.join(200L) }
                quietly { errThread.join(200L) }
                return BytesResult(-1, out.toByteArray(), CommandResult.TIMEOUT)
            }
            closeQuietly(streams.stdin)
            val drainUntil = System.nanoTime() + drainMs * 1_000_000L
            try {
                outThread.join(remainingMs(drainUntil))
                errThread.join(remainingMs(drainUntil))
                inThread?.join(minOf(remainingMs(drainUntil), 200L))
            } catch (e: InterruptedException) {
                Thread.currentThread().interrupt()
                throw e
            }
            waitError.get()?.let { errThrowable ->
                if (errThrowable is DeadObjectException) {
                    synchronized(lock) { currentBinder }?.let(::onBinderDied)
                }
                val errText =
                    err.toString(Charsets.UTF_8).ifBlank {
                        errThrowable.message ?: errThrowable.javaClass.simpleName
                    }
                return BytesResult(-1, out.toByteArray(), errText)
            }
            return BytesResult(exitCode.get(), out.toByteArray(), err.toString(Charsets.UTF_8))
        } finally {
            streams.closeAll()
        }
    }

    internal fun asShizukuService(binder: IBinder): IShizukuService? =
        (binder as? IShizukuService) ?: IShizukuService.Stub.asInterface(binder)

    /** 纯 JVM 单测注入与状态重置入口。 */
    internal fun resetForTest(
        codec: ShizukuBundleCodec = DefaultShizukuBundleCodec,
        opener: RemoteProcessStreamOpener = DefaultRemoteProcessStreamOpener,
        sender: (Context, Intent) -> Unit = { ctx, intent ->
            ctx.applicationContext.sendBroadcast(intent)
        },
        mainThreadCheck: () -> Boolean = {
            runCatching { Looper.myLooper() == Looper.getMainLooper() }.getOrDefault(false)
        },
    ) {
        synchronized(lock) { clearCurrentLocked() }
        permissionListeners.clear()
        stateListeners.clear()
        releasePendingWaiters()
        bundleCodec = codec
        streamOpener = opener
        broadcastSender = sender
        isMainThreadCheck = mainThreadCheck
    }

    private fun onBinderDied(deadBinder: IBinder) {
        clearIfCurrent(deadBinder, logDeath = true)
    }

    private fun clearIfCurrent(targetBinder: IBinder, logDeath: Boolean) {
        val cleared: ShizukuBinderSnapshot
        synchronized(lock) {
            if (currentBinder !== targetBinder) return
            cleared = clearCurrentLocked()
        }
        releasePendingWaiters()
        if (logDeath) DiagLog.warn(DiagTopic.App, "Shizuku 服务端 Binder 已断开")
        notifyStateChanged(cleared)
    }

    private fun clearCurrentBinder() {
        val cleared = synchronized(lock) { clearCurrentLocked() }
        releasePendingWaiters()
        notifyStateChanged(cleared)
    }

    private fun unlinkCurrentLocked() {
        val prev = currentBinder
        val recipient = currentDeathRecipient
        if (prev != null && recipient != null) {
            quietly { prev.unlinkToDeath(recipient, 0) }
        }
        currentDeathRecipient = null
    }

    private fun clearCurrentLocked(): ShizukuBinderSnapshot {
        unlinkCurrentLocked()
        currentBinder = null
        currentService = null
        attachLatch?.countDown()
        attachLatch = null
        val empty = ShizukuBinderSnapshot()
        _stateFlow.value = empty
        return empty
    }

    private fun releasePendingWaiters() {
        for (latch in pendingAttachWaiters) {
            latch.countDown()
        }
    }

    private fun notifyStateChanged(snapshot: ShizukuBinderSnapshot) {
        for (listener in stateListeners) {
            quietly { listener.onStateChanged(snapshot) }
        }
    }

    private fun awaitUninterruptibleAware(latch: CountDownLatch, timeoutMs: Long): Boolean =
        try {
            latch.await(timeoutMs, TimeUnit.MILLISECONDS)
        } catch (_: InterruptedException) {
            Thread.currentThread().interrupt()
            false
        }

    private fun remainingMs(deadlineNs: Long): Long =
        ((deadlineNs - System.nanoTime()) / 1_000_000L).coerceAtLeast(1L)
}

/** 将 Shizuku [IRemoteProcess] 适配为标准 [Process]，缓存并统一释放三路流。 */
private class ShizukuRemoteProcessAdapter(
    private val remote: IRemoteProcess,
    opener: RemoteProcessStreamOpener,
) : Process() {
    private val streams: RemoteProcessStreams =
        try {
            opener.open(remote)
        } catch (t: Throwable) {
            quietly { remote.destroy() }
            throw t
        }

    override fun getOutputStream(): OutputStream = streams.stdin

    override fun getInputStream(): InputStream = streams.stdout

    override fun getErrorStream(): InputStream = streams.stderr

    override fun waitFor(): Int =
        try {
            remote.waitFor()
        } catch (e: RemoteException) {
            throw RuntimeException(e)
        }

    override fun exitValue(): Int =
        try {
            remote.exitValue()
        } catch (e: RemoteException) {
            throw IllegalThreadStateException(e.message)
        }

    override fun isAlive(): Boolean = runCatching { remote.alive() }.getOrDefault(false)

    override fun destroy() {
        quietly { remote.destroy() }
        streams.closeAll()
    }

    override fun destroyForcibly(): Process {
        destroy()
        return this
    }
}
