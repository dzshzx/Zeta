package com.dzshzx.zeta.phone

import android.app.Application
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.os.Handler
import android.os.Looper
import android.service.quicksettings.TileService
import android.util.Log
import androidx.compose.ui.graphics.asImageBitmap
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.Attachments
import com.dzshzx.zeta.core.Images
import com.dzshzx.zeta.core.Intake
import com.dzshzx.zeta.core.IntakeSource
import com.dzshzx.zeta.core.RootExec
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.fromBitmap
import com.dzshzx.zeta.core.offerIntake
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.MainActivity
import com.dzshzx.zeta.ui.overlay.OverlayCaptureRegistry
import java.util.Base64
import java.util.UUID
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.concurrent.thread

/** 守护 `capture_display` 返回的缩放 JPEG 帧（`OK <w> <h> <grid> <jpegB64>`）。 */
internal data class DaemonJpegFrame(val width: Int, val height: Int, val jpegB64: String)

/** 磁贴截屏编排结果：优先直传守护 JPEG 帧零二次编码，回落路径返回 [Bitmap]。 */
internal sealed interface TileCaptureResult {
    data class Jpeg(val frame: DaemonJpegFrame) : TileCaptureResult

    data class Bmp(val bitmap: Bitmap) : TileCaptureResult
}

/** 磁贴截屏与拉起后端抽象，隔离守护/Root/无障碍以便纯 JVM 单测验证时序与回落。 */
internal interface TileCaptureBackend {
    fun hideOverlays(displayId: Int): AutoCloseable

    fun daemonStatusBarCollapse(): Boolean

    fun shellCollapsePanels(settleMs: Long)

    fun sleepMs(ms: Long)

    fun daemonCaptureDisplay(
        displayId: Int,
        maxEdge: Int,
        quality: Int,
        rejectSecure: Boolean,
    ): DaemonJpegFrame?

    fun fallbackAccessibilityScreenshot(displayId: Int): Bitmap?

    fun fallbackRootScreencap(): Bitmap?

    fun withOverlaysHidden(displayId: Int, block: () -> Bitmap?): Bitmap? =
        hideOverlays(displayId).use { block() }

    fun daemonStartActivity(targetDisplay: Int, component: String): Boolean

    fun shellStartActivity(targetDisplay: Int, component: String)
}

/**
 * 截屏发给代理：在收起状态栏前同步置浮层 `alpha = 0f`（与 350ms 收起动画等待完全重叠）， 优先经特权守护 `statusbar collapse` 与
 * `capture_display`（`rejectSecure=false`）直截 JPEG， 守护不可用时无缝回落无障碍 `displayShot` 与 root
 * `screencap`，`finally` 必还原浮层 `alpha = 1f`； 做成图片附件交给「放进哪个对话」（[offerIntake]），再优先经守护 `startActivity`
 * 把 Zeta 打开到那一步。不自动发送，用户补一句话再发。
 *
 * 入口：快速设置磁贴 [CaptureTileService]，和运行状态通知上的「截屏」。 主屏平时是 0 号屏；调试时是设置里的 phoneDisplay（测试用的虚拟屏），screencap
 * 截不到它，改用无障碍截图。
 */
object ScreenCapture {
    private const val TAG = "ZetaCapture"

    /** 收起通知栏、控制中心的等待时长（毫秒），与浮层 `alpha = 0f` 隐身重叠。 */
    internal const val PANEL_SETTLE_MS = 350L

    internal const val TILE_MAX_EDGE = Attachments.MAX_EDGE
    internal const val TILE_JPEG_QUALITY = 85
    internal const val CAPTURE_DISPLAY_TIMEOUT_MS = 4_000L

    private val running = AtomicBoolean(false)
    private val main = Handler(Looper.getMainLooper())

    /** 截一次。可以在任意线程上调用；上一次还没截完时忽略。 */
    fun start(context: Context) {
        if (!running.compareAndSet(false, true)) return
        val app = context.applicationContext as Application
        thread(name = "zeta-capture", isDaemon = true) {
            try {
                val runtime = ZetaRuntime.get(app)
                val display = runtime.settings.phoneDisplay
                val backend = realBackend(app)
                val shot = captureForTile(display, backend)
                val (dims, attachment) = buildAttachment(display, shot, backend)
                Log.i(TAG, "display=$display shot=$dims attached=${attachment != null}")
                if (attachment == null) {
                    main.post { app.showToast(Strings.phoneScreenshotFailed(), long = true) }
                    return@thread
                }
                // 先挂上，再打开界面：主线程上这一条排在界面启动之前
                main.post {
                    runtime.conversations.offerIntake(
                        Intake(IntakeSource.Screenshot, images = listOf(attachment)),
                    )
                }
                val target = MainActivity.liveDisplay ?: display
                val component = AppVariant.current.component(MainActivity::class.java.name)
                openForTile(target, component, backend)
            } finally {
                running.set(false)
            }
        }
    }

    /** 解析守护 `capture_display` 响应载荷 `<w> <h> <grid> <jpegB64>`（`RpcResult.Ok.payload`）。 */
    internal fun parseCaptureDisplayPayload(payload: String): DaemonJpegFrame? {
        val sp1 = payload.indexOf(' ')
        if (sp1 <= 0) return null
        val sp2 = payload.indexOf(' ', sp1 + 1)
        if (sp2 <= sp1 + 1) return null
        val sp3 = payload.indexOf(' ', sp2 + 1)
        if (sp3 <= sp2 + 1) return null
        val w = payload.substring(0, sp1).toIntOrNull()?.takeIf { it > 0 } ?: return null
        val h = payload.substring(sp1 + 1, sp2).toIntOrNull()?.takeIf { it > 0 } ?: return null
        val jpegStart = sp3 + 1
        if (jpegStart >= payload.length) return null
        for (i in jpegStart until payload.length) {
            if (payload[i] <= ' ') return null
        }
        return DaemonJpegFrame(
            width = w,
            height = h,
            jpegB64 = payload.substring(jpegStart),
        )
    }

    /** 磁贴截屏核心编排：先置浮层 `alpha=0f` -> 收起通知栏（350ms 重叠等待）-> 守护直截 -> 失败回落 -> `finally` 还原浮层。 */
    internal fun captureForTile(display: Int, backend: TileCaptureBackend): TileCaptureResult? {
        val hidden = backend.hideOverlays(display)
        try {
            if (backend.daemonStatusBarCollapse()) {
                backend.sleepMs(PANEL_SETTLE_MS)
            } else {
                backend.shellCollapsePanels(PANEL_SETTLE_MS)
            }
            if (display == 0) {
                backend
                    .daemonCaptureDisplay(
                        displayId = 0,
                        maxEdge = TILE_MAX_EDGE,
                        quality = TILE_JPEG_QUALITY,
                        rejectSecure = false,
                    )
                    ?.let {
                        return TileCaptureResult.Jpeg(it)
                    }
            }
            backend.fallbackAccessibilityScreenshot(display)?.let {
                return TileCaptureResult.Bmp(it)
            }
            if (display == 0) {
                backend.fallbackRootScreencap()?.let {
                    return TileCaptureResult.Bmp(it)
                }
            }
            return null
        } finally {
            hidden.close()
        }
    }

    /** 优先走守护 `startActivity`，失败回落原 `am start`。 */
    internal fun openForTile(targetDisplay: Int, component: String, backend: TileCaptureBackend) {
        if (!backend.daemonStartActivity(targetDisplay, component)) {
            backend.shellStartActivity(targetDisplay, component)
        }
    }

    private fun buildAttachment(
        display: Int,
        shot: TileCaptureResult?,
        backend: TileCaptureBackend,
    ): Pair<String, Attachment?> {
        if (shot is TileCaptureResult.Jpeg) {
            attachmentFromJpegBase64(shot.frame)?.let {
                return "${shot.frame.width}x${shot.frame.height}" to it
            }
            Log.w(TAG, "daemon jpeg decode failed, falling back")
            val fallback =
                backend.withOverlaysHidden(display) {
                    backend.fallbackAccessibilityScreenshot(display)
                        ?: if (display == 0) backend.fallbackRootScreencap() else null
                }
            return "${fallback?.width}x${fallback?.height}" to
                fallback?.let(Attachments::fromBitmap)
        }
        val bmp = (shot as? TileCaptureResult.Bmp)?.bitmap
        return "${bmp?.width}x${bmp?.height}" to bmp?.let(Attachments::fromBitmap)
    }

    private fun attachmentFromJpegBase64(frame: DaemonJpegFrame): Attachment? = runCatching {
        val bytes = Base64.getDecoder().decode(frame.jpegB64)
        val preview = Images.decodeWithin(bytes, Attachments.PREVIEW_EDGE).bitmap.asImageBitmap()
        Attachment(
            id = UUID.randomUUID().toString(),
            preview = preview,
            mediaType = "image/jpeg",
            base64 = frame.jpegB64,
        )
    }
        .getOrNull()

    private fun realBackend(app: Application): TileCaptureBackend =
        object : TileCaptureBackend {
            override fun hideOverlays(displayId: Int): AutoCloseable =
                OverlayCaptureRegistry.hideOverlaysForPendingCapture(displayId)

            override fun daemonStatusBarCollapse(): Boolean = runCatching {
                PrivilegedDaemonClient.forContext(app).statusBar("collapse") is RpcResult.Ok
            }
                .getOrDefault(false)

            override fun shellCollapsePanels(settleMs: Long) {
                val cmd = "cmd statusbar collapse >/dev/null 2>&1; sleep ${settleMs / 1000.0}"
                try {
                    RootExec.run(cmd, 5_000)
                } catch (_: Throwable) {
                    // 忽略无 Root / 超时异常，交由后续截屏回落链处理
                }
            }

            override fun sleepMs(ms: Long) {
                Thread.sleep(ms)
            }

            override fun daemonCaptureDisplay(
                displayId: Int,
                maxEdge: Int,
                quality: Int,
                rejectSecure: Boolean,
            ): DaemonJpegFrame? {
                val flag = if (rejectSecure) 1 else 0
                val command = "capture_display $displayId $maxEdge $quality $flag 0"
                val result = runCatching {
                    PrivilegedDaemonClient.forContext(app)
                        .callRaw(
                            lane = PrivilegedDaemon.LANE_RPC,
                            command = command,
                            timeoutMs = CAPTURE_DISPLAY_TIMEOUT_MS,
                            idempotent = true,
                        )
                }
                    .getOrNull()
                return (result as? RpcResult.Ok)?.let { parseCaptureDisplayPayload(it.payload) }
            }

            override fun fallbackAccessibilityScreenshot(displayId: Int): Bitmap? =
                ZetaAccessibilityService.instance?.screenshot(displayId)

            override fun fallbackRootScreencap(): Bitmap? = rootScreencap()

            override fun withOverlaysHidden(displayId: Int, block: () -> Bitmap?): Bitmap? =
                OverlayCaptureRegistry.withOverlaysHiddenForCapture(displayId, block)

            override fun daemonStartActivity(targetDisplay: Int, component: String): Boolean =
                runCatching {
                    PrivilegedDaemonClient.forContext(app)
                        .startActivity(
                            displayId = targetDisplay,
                            userId = RootExec.androidUser,
                            flags =
                                Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP,
                            noAnim = false,
                            action = null,
                            category = null,
                            uri = null,
                            pkg = null,
                            component = component,
                        ) is RpcResult.Ok
                }
                .getOrDefault(false)

            override fun shellStartActivity(targetDisplay: Int, component: String) {
                val script =
                    "am start --activity-single-top -n \"\$2\"" +
                        (if (targetDisplay != 0) " --display $targetDisplay" else "") +
                        " >/dev/null 2>&1"
                try {
                    RootExec.run(RootExec.busyboxScript(script, component), 10_000)
                } catch (_: Throwable) {
                    // 忽略启动失败，不阻塞后台磁贴线程收尾
                }
            }
        }

    /**
     * 经 root `screencap -p` 截 0 号屏并解码；[before] 是在同一次 root 调用里先跑的命令。没有 root、没截到时为 null。
     * 手机工具在没有无障碍服务时也用它截主屏。
     */
    internal fun rootScreencap(before: String? = null): Bitmap? {
        val script = (before?.let { "$it; " } ?: "") + "exec screencap -p"
        val result =
            runCatching { RootExec.runBytes(script, timeoutMs = 10_000) }
                .onFailure { Log.w(TAG, "screencap failed", it) }
                .getOrNull() ?: return null
        if (result.timedOut) Log.w(TAG, "screencap timed out")
        return result.stdout
            .takeIf { !result.timedOut && it.isNotEmpty() }
            ?.let { BitmapFactory.decodeByteArray(it, 0, it.size) }
    }
}

/** 快速设置里的「截屏给代理」磁贴：点一下截下当前屏幕，放进 Zeta 对话的输入框。 */
class CaptureTileService : TileService() {
    override fun onClick() {
        if (isLocked) unlockAndRun { ScreenCapture.start(this) } else ScreenCapture.start(this)
    }
}
