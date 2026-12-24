package com.dzshzx.zeta.phone

import android.content.Context
import android.graphics.Paint
import android.graphics.Rect
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaFormat
import android.media.MediaMuxer
import android.os.Process
import android.os.SystemClock
import android.view.Surface
import com.dzshzx.zeta.core.AndroidCache
import com.dzshzx.zeta.core.FileLimits
import com.dzshzx.zeta.core.PrivilegedProcessLauncher
import com.dzshzx.zeta.core.RootExec
import com.dzshzx.zeta.core.ShizukuState
import com.dzshzx.zeta.core.hub.HubComposerOps
import com.dzshzx.zeta.phone.tools.RootShell
import com.dzshzx.zeta.phone.tools.Shell
import com.dzshzx.zeta.phone.tools.ToolError
import com.dzshzx.zeta.phone.tools.out
import com.dzshzx.zeta.phone.tools.toolCall
import com.dzshzx.zeta.phone.tools.toolText
import java.io.File
import java.time.LocalDateTime
import java.time.format.DateTimeFormatter
import java.util.Locale
import java.util.UUID
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread
import kotlin.math.max
import kotlin.math.roundToInt
import kotlinx.serialization.json.JsonObject

internal sealed interface RecordTarget {
    /** 这个对话的后台屏幕：画面本来就进 Zeta 的进程，Zeta 自己编码。 */
    class Background(val screen: VirtualScreen) : RecordTarget

    /** 主屏（[displayId] 是逻辑屏号）：以 root 用系统的 screenrecord 录。 */
    class Main(val displayId: Int) : RecordTarget
}

internal sealed interface RecordDelivery {
    /** 远端对话与反向通道：以发起时锁定的 [backend] 经 `composer.upload` 交付 MP4，无论成败都清理本地暂存文件。 */
    class Remote(
        val backend: String,
        val upload:
            (backend: String, file: File, name: String) -> HubComposerOps.StagedUploadResult,
    ) : RecordDelivery

    /** 本机 root 客户端（无远程主机）：保留应用私有缓存内仅本机授权可读的临时文件并到期清理，禁止向当前选中远程主机转发。 */
    data object Local : RecordDelivery
}

/**
 * screen_record 的录屏，每个会话一份（[PhoneTools] 持有），同一时间最多录一段。
 *
 * 主屏与后台屏统一先落 Android 应用私有缓存（`cache/screen-record/<随机>/screen-<时刻>.mp4`）：
 * - 远端对话/反向通道在显式 `stop` 完成编码收尾后，在锁外经 `composer.upload` 直接上传暂存文件，上传成功才返回远端路径， 失败/超限/断连明确报错并清理暂存文件。
 * - 本机 root 客户端（无远程主机）保留仅本机授权可读的临时文件并返回本机路径，到期自动清理。
 *
 * 系统的 screenrecord（Android 15 上是 v1.3）只认物理屏（`--display-id` 是 SurfaceFlinger 的物理屏号），录不了虚拟屏， 所以后台屏幕由
 * Zeta 自己录：登记看实时画面（[VirtualScreen.watch]，期间不休眠），每来一帧画到 H.264 编码器的输入 Surface 上，
 * 画面不变时编码器自己重复上一帧，MediaMuxer 写成 mp4；主屏用 screenrecord，SIGINT 停下，mp4 才写得完整。
 */
internal enum class MainRecordPrivilege {
    /** 已具备 Root（`uid=0`）权限，可运行系统 `screenrecord` 并 `chown` 归属应用缓存目录。 */
    ROOT,

    /** 仅具备 Shizuku 非 Root（如 `uid=2000` Shell）权限，无法 `chown` 归属应用缓存目录。 */
    SHIZUKU_NON_ROOT,

    /** 既无 Root 也无 Shizuku 提权后端。 */
    NONE,
}

internal fun resolveMainRecordPrivilege(
    backend: PrivilegedProcessLauncher.Backend,
    uid: Int?,
): MainRecordPrivilege =
    when (backend) {
        PrivilegedProcessLauncher.Backend.ROOT -> MainRecordPrivilege.ROOT
        PrivilegedProcessLauncher.Backend.SHIZUKU ->
            if (uid == ShizukuState.ROOT_UID) MainRecordPrivilege.ROOT
            else MainRecordPrivilege.SHIZUKU_NON_ROOT
        PrivilegedProcessLauncher.Backend.NONE -> MainRecordPrivilege.NONE
    }

private fun queryMainRecordPrivilege(context: Context? = null): MainRecordPrivilege {
    val backend = PrivilegedProcessLauncher.activeBackend(context)
    val uid =
        if (backend == PrivilegedProcessLauncher.Backend.SHIZUKU) {
            PrivilegedProcessLauncher.activeUid(context)
        } else {
            null
        }
    return resolveMainRecordPrivilege(backend, uid)
}

internal class ScreenRecorder
internal constructor(
    private val stagingRoot: File,
    internal val delivery: RecordDelivery = RecordDelivery.Local,
    private val sh: Shell = RootShell,
    private val appUid: Int = Process.myUid(),
    private val nowMs: () -> Long = System::currentTimeMillis,
    private val localRetentionMs: Long = ScreenRecording.LOCAL_RETENTION_MS,
    private val mainRecordPrivilege: () -> MainRecordPrivilege = { queryMainRecordPrivilege() },
    private val createRecording: (RecordTarget, RecordStaging, Int, Shell, Int) -> Recording =
        { target, staging, seconds, shell, uid ->
            defaultCreateRecording(target, staging, seconds, shell, uid, mainRecordPrivilege)
        },
) {
    constructor(
        context: Context,
        delivery: RecordDelivery = RecordDelivery.Local,
        sh: Shell = RootShell,
    ) : this(
        stagingRoot = File(context.cacheDir, ScreenRecording.STAGING_DIR_NAME),
        delivery = delivery,
        sh = sh,
        mainRecordPrivilege = { queryMainRecordPrivilege(context.applicationContext) },
    )

    private val stateLock = Any()
    private var current: Recording? = null
    private var starting: Boolean = false
    private var stopping: Boolean = false
    private var closed: Boolean = false

    /** 开始录 [target]，最长 [limitSeconds] 秒（到点自己停，文件留着等 stop 取）。 */
    fun start(target: RecordTarget, limitSeconds: Int?): JsonObject = toolCall {
        synchronized(stateLock) {
            if (closed) throw ToolError(CLOSED)
            current?.let { throw ToolError("已经在录（${it.where}）：先用 screen_record action=stop 停下") }
            if (stopping) throw ToolError("上一段录屏正在收尾，请稍后再开始新录屏")
            if (starting) throw ToolError("录屏正在启动，请稍候")
            starting = true
        }
        val seconds = ScreenRecording.limit(limitSeconds)
        val staging = ScreenRecording.staging(stagingRoot, LocalDateTime.now())
        val recording =
            try {
                ScreenRecording.cleanupExpired(stagingRoot, nowMs(), localRetentionMs)
                createRecording(target, staging, seconds, sh, appUid)
            } catch (t: Throwable) {
                runCatching { staging.cleanup(sh) }
                synchronized(stateLock) { starting = false }
                throw t
            }
        val orphaned =
            synchronized(stateLock) {
                starting = false
                if (!closed) current = recording
                closed
            }
        if (orphaned) {
            runCatching { recording.abort(sh) }
            throw ToolError(CLOSED)
        }
        toolText(
            "开始录屏：${recording.where}，最长 $seconds 秒（到点自己停）。做完要录的操作后用 screen_record action=stop 取视频。",
        )
    }

    /** 停下正在录的（[action] 不是 stop 时说明用法），编码收尾后在锁外交付并交出 mp4 的路径。 */
    fun stop(action: String?): JsonObject = toolCall {
        if (action != "stop") throw ToolError("action 只能是 start 或 stop")
        val recording =
            synchronized(stateLock) {
                if (stopping) throw ToolError("录屏正在收尾，请稍候")
                if (starting) throw ToolError("录屏正在启动，请稍候")
                val active = current ?: throw ToolError("现在没有在录屏：先用 screen_record action=start")
                current = null
                stopping = true
                active
            }
        val finished =
            try {
                recording.finish(sh)
            } catch (t: Throwable) {
                runCatching { recording.cleanup(sh) }
                throw t
            } finally {
                synchronized(stateLock) { stopping = false }
            }
        deliver(finished)
    }

    /** 会话销毁时的静默收尾：仅停下录制并清理暂存文件，不上传也不保留，之后不再录；正在启动的那一次由 [start] 自己停下。 */
    fun stopQuietly() {
        val recording =
            synchronized(stateLock) {
                closed = true
                val active = current ?: return
                current = null
                stopping = true
                active
            }
        thread(name = "zeta-screen-record-stop", isDaemon = true) {
            try {
                runCatching { recording.abort(sh) }
            } finally {
                synchronized(stateLock) { stopping = false }
            }
        }
    }

    private fun deliver(finished: FinishedRecording): JsonObject =
        when (delivery) {
            is RecordDelivery.Remote -> {
                val outcome =
                    try {
                        delivery.upload(
                            delivery.backend,
                            finished.staging.file,
                            finished.staging.file.name,
                        )
                    } finally {
                        runCatching { finished.staging.cleanup(sh) }
                    }
                when (outcome) {
                    is HubComposerOps.StagedUploadResult.Uploaded ->
                        toolText(finished.summary(outcome.path, localTemp = false))
                    HubComposerOps.StagedUploadResult.TooLarge ->
                        throw ToolError(
                            "录屏文件超过上传上限（${ScreenRecording.size(finished.bytes)}，上限 ${ScreenRecording.size(FileLimits.MAX_BYTES)}），已清理临时文件",
                        )
                    HubComposerOps.StagedUploadResult.Unavailable ->
                        throw ToolError("远端主机（${delivery.backend}）未连接，无法上传录屏，已清理临时文件")
                    is HubComposerOps.StagedUploadResult.Failed ->
                        throw ToolError(
                            "上传录屏到远端主机（${delivery.backend}）失败（${outcome.reason}），已清理临时文件",
                        )
                }
            }
            RecordDelivery.Local -> {
                ScreenRecording.cleanupExpired(
                    stagingRoot,
                    nowMs(),
                    localRetentionMs,
                    excludeDir = finished.staging.dir,
                )
                toolText(finished.summary(finished.staging.file.path, localTemp = true))
            }
        }
}

private const val CLOSED = "这个会话已经结束，不能录屏"

internal class RecordStaging(
    val id: String,
    val dir: File,
    val file: File,
    val log: File,
) {
    fun cleanup(sh: Shell) {
        runCatching { dir.deleteRecursively() }
        if (dir.exists()) {
            runCatching { sh.run("rm -rf ${RootExec.quote(dir.path)}", 5_000) }
            runCatching { dir.deleteRecursively() }
        }
    }
}

internal class FinishedRecording(
    val staging: RecordStaging,
    val bytes: Long,
    val ms: Long,
    val byLimit: Boolean,
) {
    fun summary(path: String, localTemp: Boolean): String =
        "录屏已结束" +
            (if (byLimit) "（到了时限自己停的）" else "") +
            "：$path（${ScreenRecording.seconds(ms)}，${ScreenRecording.size(bytes)}，mp4" +
            (if (localTemp) "，本机临时文件，到期自动清理" else "") +
            "）"
}

internal object ScreenRecording {
    const val MAX_SECONDS = 180
    const val DEFAULT_SECONDS = 60

    /** 编码的长边不超过它：够看清界面，文件也不大。 */
    const val MAX_EDGE = 1280

    /** Android 应用私有缓存下暂存录屏的子目录名。 */
    const val STAGING_DIR_NAME = "screen-record"

    /** 本机 root 客户端保留的临时录屏过期时间（24 小时）。 */
    const val LOCAL_RETENTION_MS = 24L * 60 * 60 * 1000

    fun limit(seconds: Int?): Int = (seconds ?: DEFAULT_SECONDS).coerceIn(1, MAX_SECONDS)

    /** 统一在 Android 应用私有缓存下生成本次录屏的暂存目录与文件路径。 */
    fun staging(
        rootDir: File,
        now: LocalDateTime,
        id: String = UUID.randomUUID().toString().take(8),
    ): RecordStaging {
        val dir = File(rootDir, id)
        val file = File(dir, "screen-" + now.format(STAMP) + ".mp4")
        val log = File(dir, "screenrecord.log")
        return RecordStaging(id, dir, file, log)
    }

    /**
     * 在后台起 screenrecord 录 [displayId]（只认 0，即默认的物理屏）到 [file]，打出它的进程号；它的报错写进 [log]。 [bitRate] 每秒比特数。
     */
    fun screenrecordCommand(
        file: String,
        seconds: Int,
        log: String,
        bitRate: Int = 6_000_000,
    ): String =
        "screenrecord --time-limit $seconds --bit-rate $bitRate ${RootExec.quote(file)} " +
            "</dev/null >/dev/null 2>${RootExec.quote(log)} & echo \$!"

    /** 让 [pid]（还是 screenrecord 时）照 Ctrl-C 那样收尾，最多等 5 秒；还不退就杀掉。 */
    fun stopCommand(pid: Int): String =
        "p=$pid; is() { [ -d /proc/\$p ] && grep -q screenrecord /proc/\$p/cmdline 2>/dev/null; }; " +
            "if is; then kill -INT \$p; i=0; while is && [ \$i -lt 50 ]; do sleep 0.1; i=\$((i+1)); done; " +
            "if is; then kill -9 \$p; echo killed; fi; fi; true"

    /** [pid] 还是不是在跑的 screenrecord：是就打出 yes。 */
    fun aliveCommand(pid: Int): String =
        "grep -q screenrecord /proc/$pid/cmdline 2>/dev/null && echo yes || true"

    /** 把主屏 root 写出的 [file] 归还给本应用 UID（仅本应用与 root 可读），并校验非空、打出大小（字节）。 */
    fun finalizeRootFileCommand(file: String, ownerUid: Int): String {
        val f = RootExec.quote(file)
        return "[ -s $f ] && chown $ownerUid:$ownerUid $f && chmod 600 $f && stat -c %s $f"
    }

    internal fun isPermissionDenied(stderr: String): Boolean {
        val lower = stderr.lowercase(Locale.ROOT)
        return "operation not permitted" in lower || "permission denied" in lower
    }

    /** 进程启动时清一次过期的录屏：只在录屏时清的话，最后那几段会一直留着。 */
    fun cleanupExpiredAsync(context: Context) {
        val root = File(context.cacheDir, STAGING_DIR_NAME)
        thread(name = "zeta-record-clean", isDaemon = true) {
            cleanupExpired(root, System.currentTimeMillis(), LOCAL_RETENTION_MS)
        }
    }

    /** 清理 [rootDir] 下已过期的录屏暂存目录，跳过 [excludeDir]。 */
    fun cleanupExpired(
        rootDir: File,
        nowMs: Long,
        retentionMs: Long,
        excludeDir: File? = null,
    ) {
        val children = rootDir.listFiles() ?: return
        val cutoff = nowMs - retentionMs
        for (child in children) {
            if (excludeDir != null && child == excludeDir) continue
            if (AndroidCache.measure(child.toPath()).newest <= cutoff)
                runCatching { child.deleteRecursively() }
        }
    }

    /** 编码尺寸：等比缩到长边不超过 [maxEdge]，两边都取 16 的倍数（编码器按 16×16 的块编码）。 */
    fun encodeSize(width: Int, height: Int, maxEdge: Int = MAX_EDGE): Pair<Int, Int> {
        val scale = minOf(1f, maxEdge / max(width, height).toFloat())
        fun fit(v: Int) = max(16, (v * scale).roundToInt() / 16 * 16)
        return fit(width) to fit(height)
    }

    /** 录了多长，「12.3 秒」。 */
    fun seconds(ms: Long): String = String.format(Locale.ROOT, "%.1f 秒", ms / 1000.0)

    /** 文件多大，「1.2 MB」。 */
    fun size(bytes: Long): String =
        if (bytes < 1_000_000) "${max(1, bytes / 1000)} KB"
        else String.format(Locale.ROOT, "%.1f MB", bytes / 1_000_000.0)

    private val STAMP = DateTimeFormatter.ofPattern("yyyyMMdd-HHmmss", Locale.ROOT)
}

internal abstract class Recording(val where: String, val staging: RecordStaging) {
    protected val startedAt = SystemClock.elapsedRealtime()

    /** 停下并完成编码收尾，确认本地暂存文件可读且非空；失败抛 [ToolError]。 */
    abstract fun finish(sh: Shell): FinishedRecording

    /** 静默中止录制并清理全部暂存文件。 */
    abstract fun abort(sh: Shell)

    fun cleanup(sh: Shell) = staging.cleanup(sh)
}

private fun defaultCreateRecording(
    target: RecordTarget,
    staging: RecordStaging,
    seconds: Int,
    sh: Shell,
    appUid: Int,
    mainRecordPrivilege: () -> MainRecordPrivilege,
): Recording =
    when (target) {
        is RecordTarget.Background -> FrameRecording.start(target.screen, staging, seconds)
        is RecordTarget.Main ->
            RootRecording.start(sh, target.displayId, staging, seconds, appUid, mainRecordPrivilege)
    }

private class RootRecording(
    staging: RecordStaging,
    private val pid: Int,
    private val limitMs: Long,
    private val appUid: Int,
) : Recording("主屏", staging) {
    override fun finish(sh: Shell): FinishedRecording {
        val byLimit = sh.out(ScreenRecording.aliveCommand(pid)).trim() != "yes"
        sh.run(ScreenRecording.stopCommand(pid), 15_000)
        val ms = minOf(SystemClock.elapsedRealtime() - startedAt, limitMs)
        val result =
            sh.run(ScreenRecording.finalizeRootFileCommand(staging.file.path, appUid), 30_000)
        val stderr = result.stderr.trim()
        val bytes =
            result.stdout.trim().lines().lastOrNull()?.trim()?.toLongOrNull()?.takeIf {
                result.exitCode == 0 && it > 0L
            }
                ?: throw ToolError(
                    if (ScreenRecording.isPermissionDenied(stderr)) {
                        "主屏录屏归属应用目录（chown）需要 Root 权限，当前权限不足（${stderr.take(200)}）"
                    } else {
                        "录屏没有留下视频文件（${stderr.take(200).ifEmpty { "文件是空的" }}）"
                    },
                )
        runCatching { staging.log.delete() }
        return FinishedRecording(staging, bytes, ms, byLimit)
    }

    override fun abort(sh: Shell) {
        runCatching { sh.run(ScreenRecording.stopCommand(pid), 15_000) }
        cleanup(sh)
    }

    companion object {
        fun start(
            sh: Shell,
            displayId: Int,
            staging: RecordStaging,
            seconds: Int,
            appUid: Int,
            mainRecordPrivilege: () -> MainRecordPrivilege,
        ): RootRecording {
            if (displayId != 0)
                throw ToolError("主屏现在指到了 display $displayId（调试用的设置），系统的 screenrecord 只录得了真正的屏幕")
            when (mainRecordPrivilege()) {
                MainRecordPrivilege.ROOT -> Unit
                MainRecordPrivilege.SHIZUKU_NON_ROOT ->
                    throw ToolError(
                        "主屏录屏需要 Root 权限（将系统 screenrecord 产物归属回应用目录需要 chown）；" +
                            "当前仅启用了 Shizuku（Shell 权限），不支持主屏录屏。请改用截图查看主屏，或在已授予 Root 权限的设备上录屏。",
                    )
                MainRecordPrivilege.NONE ->
                    throw ToolError(
                        "主屏录屏需要 Root 权限（系统 screenrecord 与 chown 归属应用目录均依赖 Root）；" +
                            "当前未授予 Root 权限，不支持主屏录屏。请先授予 Root 权限，或改用截图查看主屏。",
                    )
            }
            if (!staging.dir.mkdirs() && !staging.dir.isDirectory) {
                throw ToolError("建不了录屏暂存目录：${staging.dir.path}")
            }
            runCatching { staging.file.createNewFile() }
            runCatching { staging.log.createNewFile() }
            val pid =
                sh.out(
                        ScreenRecording.screenrecordCommand(
                            staging.file.path,
                            seconds,
                            staging.log.path,
                        ),
                    )
                    .trim()
                    .lines()
                    .lastOrNull()
                    ?.trim()
                    ?.toIntOrNull() ?: throw ToolError("screenrecord 没有起来")
            // 参数不对、编码器不可用时它马上退出：等一下看它还在不在
            Thread.sleep(400)
            if (sh.out(ScreenRecording.aliveCommand(pid)).trim() != "yes") {
                val why =
                    sh.run("cat ${RootExec.quote(staging.log.path)}", 5_000).stdout.trim().take(300)
                throw ToolError("screenrecord 一起来就退出了" + if (why.isEmpty()) "" else "：$why")
            }
            return RootRecording(staging, pid, seconds * 1000L, appUid)
        }
    }
}

private class FrameRecording
private constructor(
    staging: RecordStaging,
    private val screen: VirtualScreen,
    private val limitMs: Long,
    private val codec: MediaCodec,
    private val input: Surface,
    private val muxer: MediaMuxer,
    private val size: Pair<Int, Int>,
) : Recording("后台屏幕（display ${screen.displayId}）", staging) {
    @Volatile private var stopping = false
    @Volatile private var failure: Throwable? = null
    @Volatile private var byLimit = false
    private val ended = CountDownLatch(1)
    private var track = -1
    private var samples = 0
    private val unwatch =
        screen.watch(VirtualScreen.WatchSpec(FRAME_MS, maxHeight = 0), keepAwake = true)
    private val paint = Paint(Paint.FILTER_BITMAP_FLAG)

    init {
        thread(name = "zeta-screen-record", isDaemon = true) { run() }
    }

    override fun finish(sh: Shell): FinishedRecording {
        stopping = true
        ended.await(10, TimeUnit.SECONDS)
        val ms = minOf(SystemClock.elapsedRealtime() - startedAt, limitMs)
        failure?.let { throw ToolError("录屏出错：" + (it.message ?: it.javaClass.simpleName)) }
        if (samples == 0) throw ToolError("没有录到画面")
        val bytes = staging.file.length()
        if (!staging.file.isFile || bytes <= 0L) throw ToolError("录屏没有留下视频文件（文件是空的）")
        runCatching {
            staging.file.setReadable(false, false)
            staging.file.setReadable(true, true)
        }
        return FinishedRecording(staging, bytes, ms, byLimit)
    }

    override fun abort(sh: Shell) {
        stopping = true
        ended.await(10, TimeUnit.SECONDS)
        cleanup(sh)
    }

    private fun run() {
        val info = MediaCodec.BufferInfo()
        val deadline = SystemClock.uptimeMillis() + limitMs
        var last = -1L
        try {
            while (!stopping && SystemClock.uptimeMillis() < deadline) {
                val frame = screen.acquireFrameSnapshot(last)
                if (frame != null) {
                    last = frame.sequence
                    try {
                        draw(frame)
                    } finally {
                        if (!frame.bitmap.isRecycled) frame.bitmap.recycle()
                    }
                }
                drain(info, untilEnd = false)
                Thread.sleep(FRAME_MS / 2)
            }
            byLimit = !stopping
            codec.signalEndOfInputStream()
            drain(info, untilEnd = true)
        } catch (e: Exception) {
            failure = e
        } finally {
            release()
            ended.countDown()
        }
    }

    private fun draw(frame: VirtualScreen.Frame) {
        val canvas = input.lockHardwareCanvas()
        try {
            canvas.drawBitmap(
                frame.bitmap,
                Rect(0, 0, frame.width, frame.height),
                Rect(0, 0, size.first, size.second),
                paint,
            )
        } finally {
            input.unlockCanvasAndPost(canvas)
        }
    }

    private fun drain(info: MediaCodec.BufferInfo, untilEnd: Boolean) {
        val giveUp = SystemClock.uptimeMillis() + END_WAIT_MS
        while (true) {
            val index = codec.dequeueOutputBuffer(info, if (untilEnd) 10_000L else 0L)
            when {
                index == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED -> {
                    track = muxer.addTrack(codec.outputFormat)
                    muxer.start()
                }
                index >= 0 -> if (write(index, info)) return
                !untilEnd || SystemClock.uptimeMillis() > giveUp -> return
            }
        }
    }

    private fun write(index: Int, info: MediaCodec.BufferInfo): Boolean {
        val buffer = codec.getOutputBuffer(index)
        val config = info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG != 0
        if (buffer != null && !config && info.size > 0 && track >= 0) {
            buffer.position(info.offset)
            buffer.limit(info.offset + info.size)
            muxer.writeSampleData(track, buffer, info)
            samples++
        }
        codec.releaseOutputBuffer(index, false)
        return info.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM != 0
    }

    private fun release() {
        unwatch()
        runCatching { codec.stop() }
        runCatching { codec.release() }
        runCatching { input.release() }
        // 一帧都没写时 stop 会抛异常，文件也不完整：照样放掉，finish 报没录到
        if (track >= 0) runCatching { muxer.stop() }
        runCatching { muxer.release() }
    }

    companion object {
        private const val FRAME_MS = 66L
        private const val END_WAIT_MS = 3_000L
        private const val BIT_RATE = 4_000_000
        private const val MIME = MediaFormat.MIMETYPE_VIDEO_AVC

        fun start(
            screen: VirtualScreen,
            staging: RecordStaging,
            seconds: Int,
        ): FrameRecording {
            val size = ScreenRecording.encodeSize(screen.width, screen.height)
            if (!staging.dir.mkdirs() && !staging.dir.isDirectory) {
                throw ToolError("建不了录屏暂存目录：${staging.dir.path}")
            }
            val codec = MediaCodec.createEncoderByType(MIME)
            var input: Surface? = null
            try {
                codec.configure(format(size), null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
                input = codec.createInputSurface()
                codec.start()
                val muxer =
                    MediaMuxer(staging.file.path, MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4)
                return FrameRecording(
                    staging,
                    screen,
                    seconds * 1000L,
                    codec,
                    input,
                    muxer,
                    size,
                )
            } catch (e: Exception) {
                runCatching { codec.release() }
                input?.release()
                staging.dir.deleteRecursively()
                throw ToolError("没能开始录屏：" + (e.message ?: e.javaClass.simpleName))
            }
        }

        private fun format(size: Pair<Int, Int>): MediaFormat =
            MediaFormat.createVideoFormat(MIME, size.first, size.second).apply {
                setInteger(
                    MediaFormat.KEY_COLOR_FORMAT,
                    MediaCodecInfo.CodecCapabilities.COLOR_FormatSurface,
                )
                setInteger(MediaFormat.KEY_BIT_RATE, BIT_RATE)
                setInteger(MediaFormat.KEY_FRAME_RATE, 30)
                setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 1)
                // 画面不变时没有新帧：编码器每 100 毫秒重复上一帧，片子的时长才对
                setLong(MediaFormat.KEY_REPEAT_PREVIOUS_FRAME_AFTER, 100_000L)
            }
    }
}
