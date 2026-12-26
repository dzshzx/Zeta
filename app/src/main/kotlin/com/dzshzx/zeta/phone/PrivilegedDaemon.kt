package com.dzshzx.zeta.phone

import android.content.Context
import android.hardware.display.VirtualDisplay
import android.os.Handler
import android.os.Looper
import android.os.Process
import android.system.Os
import android.view.Surface
import java.io.BufferedReader
import java.io.InputStream
import java.io.InputStreamReader
import java.io.OutputStream
import java.util.Base64
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledExecutorService
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import kotlin.concurrent.thread
import kotlin.system.exitProcess

/**
 * Zeta 进程外常驻特权守护进程（通过 `app_process` 启动，支持 Root `uid=1000` 主守护、Root 懒起 `uid=2000` 剪贴板伴生实例与 Shizuku
 * `uid=2000` 单实例）。
 *
 * 帧协议（UTF-8 单行 `\n` 分隔）：
 * - 请求：`<seq> <I|R> <op>[ <args...>]`
 *     - `I` 通道（`daemon-inject` 单线程串行）：触摸/连点/滑动/按键/ASCII 输入，保证手势严格保序不交错；
 *     - `R` 通道（`daemon-rpc` 固定 2
 *       线程并发）：`list_tasks`/`start_activity`/`resolve_activity`/`move_task`/
 *       `appops_get`/`appops_set`/`clip_get`/`clip_set`/`statusbar`/`display_size`/`capture_display`/`ping`/`shutdown`
 *       等，绝不被长滑动阻塞。
 * - 响应：`<seq> OK[ <payload>]` 或 `<seq> ERR <code>[ <detail>]`；所有序列化/编码在锁外完成，仅最终 `write + flush` 持单一
 *   `stdoutLock` 原子落管。
 */
object PrivilegedDaemon {
    const val READY_PREFIX = "PD_READY "
    const val ERR_PREFIX = "PD_ERR "
    const val LANE_INJECT = "I"
    const val LANE_RPC = "R"
    const val ARG_UID_PREFIX = "--uid="
    const val ARG_IDLE_TIMEOUT_PREFIX = "--idle-timeout-ms="

    internal sealed interface CommandResultFrame {
        data class Ok(val payload: String = "") : CommandResultFrame

        data class Err(val code: String, val detail: String = "") : CommandResultFrame
    }

    internal fun interface CommandHandler {
        fun handle(lane: String, op: String, args: List<String>): CommandResultFrame
    }

    /** 纯 JVM 可测的双通道帧分发服务内核：[PrivilegedDaemon.main] 与协议单元测试共用。 */
    internal class Server(
        private val input: InputStream,
        private val output: OutputStream,
        private val handler: CommandHandler,
        private val pid: Int,
        private val uid: Int,
        private val idleTimeoutMs: Long = 0L,
        private val onCleanup: () -> Unit = {},
    ) {
        private val stdoutLock = Any()
        private val stopped = AtomicBoolean(false)
        private val lastActivityMs = AtomicLong(System.nanoTime() / 1_000_000L)

        private val injectExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
            Thread(r, "daemon-inject").apply { isDaemon = true }
        }
        private val rpcExecutor: ExecutorService =
            Executors.newFixedThreadPool(RPC_THREADS) { r ->
                Thread(r, "daemon-rpc").apply { isDaemon = true }
            }
        private var idleWatchdog: ScheduledExecutorService? = null

        fun run() {
            writeLine("$READY_PREFIX$pid $uid")
            if (idleTimeoutMs > 0L) {
                val periodMs = (idleTimeoutMs / 4L).coerceIn(50L, 15_000L)
                idleWatchdog =
                    Executors.newSingleThreadScheduledExecutor { r ->
                            Thread(r, "daemon-idle").apply { isDaemon = true }
                        }
                        .also { exec ->
                            exec.scheduleWithFixedDelay(
                                {
                                    val elapsed =
                                        System.nanoTime() / 1_000_000L - lastActivityMs.get()
                                    if (
                                        elapsed >= idleTimeoutMs &&
                                            stopped.compareAndSet(false, true)
                                    ) {
                                        try {
                                            input.close()
                                        } catch (_: Throwable) {}
                                    }
                                },
                                periodMs,
                                periodMs,
                                TimeUnit.MILLISECONDS,
                            )
                        }
            }
            try {
                val reader = BufferedReader(InputStreamReader(input, Charsets.UTF_8))
                while (!stopped.get()) {
                    val raw =
                        try {
                            reader.readLine()
                        } catch (_: Throwable) {
                            null
                        } ?: break
                    lastActivityMs.set(System.nanoTime() / 1_000_000L)
                    val trimmed = raw.trim()
                    if (trimmed.isEmpty()) continue
                    val parts = splitCommand(trimmed)
                    if (parts == null) {
                        writeLine("0 ERR ${PrivilegedActions.ERR_BAD_ARGS} malformed frame")
                        continue
                    }
                    val (seq, lane, op, args) = parts
                    if (op == "shutdown") {
                        stopped.set(true)
                        writeReply(seq, CommandResultFrame.Ok("bye"))
                        break
                    }
                    val target =
                        when (lane) {
                            LANE_INJECT -> injectExecutor
                            LANE_RPC -> rpcExecutor
                            else -> {
                                writeReply(
                                    seq,
                                    CommandResultFrame.Err(
                                        PrivilegedActions.ERR_BAD_ARGS,
                                        "unknown lane $lane",
                                    ),
                                )
                                continue
                            }
                        }
                    try {
                        target.execute {
                            if (stopped.get()) return@execute
                            val res =
                                try {
                                    handler.handle(lane, op, args)
                                } catch (ae: PrivilegedActions.ActionException) {
                                    CommandResultFrame.Err(ae.code, ae.message.orEmpty())
                                } catch (_: InterruptedException) {
                                    Thread.currentThread().interrupt()
                                    return@execute
                                } catch (t: Throwable) {
                                    CommandResultFrame.Err(
                                        PrivilegedActions.ERR_RUNTIME,
                                        "${t.javaClass.simpleName}: ${t.message.orEmpty()}",
                                    )
                                }
                            writeReply(seq, res)
                        }
                    } catch (_: Throwable) {}
                }
            } finally {
                stopped.set(true)
                idleWatchdog?.shutdownNow()
                injectExecutor.shutdownNow()
                rpcExecutor.shutdownNow()
                try {
                    injectExecutor.awaitTermination(500L, TimeUnit.MILLISECONDS)
                } catch (_: Throwable) {}
                try {
                    rpcExecutor.awaitTermination(500L, TimeUnit.MILLISECONDS)
                } catch (_: Throwable) {}
                try {
                    onCleanup()
                } catch (_: Throwable) {}
            }
        }

        private fun writeReply(seq: Long, frame: CommandResultFrame) {
            val line =
                when (frame) {
                    is CommandResultFrame.Ok ->
                        if (frame.payload.isEmpty()) "$seq OK"
                        else "$seq OK ${sanitizeLine(frame.payload)}"
                    is CommandResultFrame.Err -> {
                        val cleanDetail = sanitizeLine(frame.detail)
                        if (cleanDetail.isEmpty()) "$seq ERR ${frame.code}"
                        else "$seq ERR ${frame.code} $cleanDetail"
                    }
                }
            writeLine(line)
        }

        private fun writeLine(line: String) {
            // 全部字符串拼接与 UTF-8 编码在锁外完成，仅在最终落管时持 stdoutLock
            val bytes = (line + "\n").toByteArray(Charsets.UTF_8)
            synchronized(stdoutLock) {
                try {
                    output.write(bytes)
                    output.flush()
                } catch (_: Throwable) {}
            }
        }
    }

    private data class ParsedCommand(
        val seq: Long,
        val lane: String,
        val op: String,
        val args: List<String>,
    )

    private fun splitCommand(line: String): ParsedCommand? {
        val tokens = line.split(' ').filter { it.isNotEmpty() }
        if (tokens.size < 3) return null
        val seq = tokens[0].toLongOrNull() ?: return null
        return ParsedCommand(
            seq = seq,
            lane = tokens[1],
            op = tokens[2],
            args = if (tokens.size > 3) tokens.subList(3, tokens.size) else emptyList(),
        )
    }

    internal interface VirtualDisplayController {
        fun createDisplay(
            authority: String,
            token: String,
            width: Int,
            height: Int,
            dpi: Int,
            displayName: String,
        ): Int

        fun sleepDisplay(displayId: Int)

        fun wakeDisplay(displayId: Int)

        fun releaseDisplay(displayId: Int)

        fun removeTasksOnDisplay(displayId: Int): Int

        fun releaseAll()
    }

    /** 守护进程主 Looper 上的多虚拟屏托管器：每块屏独立 `appToken` 与 `Surface`，复用 [VdSurfaceProvider] 与 [VdHelper]。 */
    internal class DaemonVirtualDisplayHost(
        private val mainHandler: Handler,
        private val systemContextProvider: () -> Context?,
        private val actions: PrivilegedActions,
    ) : VirtualDisplayController {
        private class Entry(val display: VirtualDisplay, val surface: Surface)

        private val displays = ConcurrentHashMap<Int, Entry>()

        private fun <T> onMain(timeoutMs: Long = VD_OP_TIMEOUT_MS, block: () -> T): T {
            if (Looper.myLooper() == mainHandler.looper) return block()
            val future = CompletableFuture<T>()
            if (
                !mainHandler.post {
                    try {
                        future.complete(block())
                    } catch (t: Throwable) {
                        future.completeExceptionally(t)
                    }
                }
            ) {
                throw PrivilegedActions.ActionException(
                    PrivilegedActions.ERR_RUNTIME,
                    "main looper unavailable",
                )
            }
            return try {
                future.get(timeoutMs, TimeUnit.MILLISECONDS)
            } catch (e: java.util.concurrent.ExecutionException) {
                val cause = e.cause
                if (cause is PrivilegedActions.ActionException) throw cause
                throw PrivilegedActions.ActionException(
                    PrivilegedActions.ERR_RUNTIME,
                    "${cause?.javaClass?.simpleName}: ${cause?.message.orEmpty()}",
                    cause,
                )
            } catch (e: java.util.concurrent.TimeoutException) {
                throw PrivilegedActions.ActionException(
                    PrivilegedActions.ERR_RUNTIME,
                    "virtual display op timed out",
                    e,
                )
            }
        }

        override fun createDisplay(
            authority: String,
            token: String,
            width: Int,
            height: Int,
            dpi: Int,
            displayName: String,
        ): Int {
            if (actions.currentUid() != PrivilegedActions.SYSTEM_UID) {
                throw PrivilegedActions.ActionException(
                    PrivilegedActions.ERR_PERM,
                    "create_vd requires system uid",
                )
            }
            val w = width.coerceIn(320, 4096)
            val h = height.coerceIn(320, 4096)
            val d = dpi.coerceIn(120, 960)
            val name = displayName.trim().ifEmpty { VdHelper.NAME }
            return onMain(VD_CREATE_TIMEOUT_MS) {
                val surface =
                    VdHelper.acquireSurface(authority, token)
                        ?: throw PrivilegedActions.ActionException(
                            PrivilegedActions.ERR_NO_SERVICE,
                            "surface unavailable",
                        )
                var created: VirtualDisplay? = null
                try {
                    created =
                        VdHelper.create(
                            surface = surface,
                            width = w,
                            height = h,
                            dpi = d,
                            displayName = name,
                            systemContext = systemContextProvider(),
                        )
                    val id = created.display.displayId
                    val flags = created.display.flags
                    if (
                        id <= 0 ||
                            (flags and VdHelper.REQUIRED_DISPLAY_FLAGS) !=
                                VdHelper.REQUIRED_DISPLAY_FLAGS
                    ) {
                        throw PrivilegedActions.ActionException(
                            PrivilegedActions.ERR_RUNTIME,
                            "display $id flags=0x${Integer.toHexString(flags)} lacks trusted/own-focus/no-steal",
                        )
                    }
                    VdHelper.hideIme(id)?.let { problem ->
                        throw PrivilegedActions.ActionException(
                            PrivilegedActions.ERR_RUNTIME,
                            problem,
                        )
                    }
                    VdHelper.lockPortrait(id, name)
                    displays[id] = Entry(created, surface)
                    id
                } catch (t: Throwable) {
                    runCatching { created?.release() }
                    runCatching { surface.release() }
                    throw t
                }
            }
        }

        override fun sleepDisplay(displayId: Int) {
            if (displayId <= 0) {
                throw PrivilegedActions.ActionException(
                    PrivilegedActions.ERR_BAD_ARGS,
                    "bad displayId $displayId",
                )
            }
            onMain {
                val entry =
                    displays[displayId]
                        ?: throw PrivilegedActions.ActionException(
                            PrivilegedActions.ERR_NO_DISPLAY,
                            "display $displayId not hosted",
                        )
                entry.display.setSurface(null)
            }
        }

        override fun wakeDisplay(displayId: Int) {
            if (displayId <= 0) {
                throw PrivilegedActions.ActionException(
                    PrivilegedActions.ERR_BAD_ARGS,
                    "bad displayId $displayId",
                )
            }
            onMain {
                val entry =
                    displays[displayId]
                        ?: throw PrivilegedActions.ActionException(
                            PrivilegedActions.ERR_NO_DISPLAY,
                            "display $displayId not hosted",
                        )
                entry.display.setSurface(entry.surface)
            }
        }

        override fun releaseDisplay(displayId: Int) {
            if (displayId <= 0) return
            onMain {
                val entry = displays.remove(displayId) ?: return@onMain
                runCatching { entry.display.release() }
                runCatching { entry.surface.release() }
            }
        }

        override fun removeTasksOnDisplay(displayId: Int): Int {
            if (displayId <= 0) {
                throw PrivilegedActions.ActionException(
                    PrivilegedActions.ERR_BAD_ARGS,
                    "refusing to remove tasks on display $displayId",
                )
            }
            return actions.removeTasksOnDisplay(displayId)
        }

        override fun releaseAll() {
            val entries = displays.values.toList()
            displays.clear()
            if (entries.isEmpty()) return
            val releaseWork = {
                for (entry in entries) {
                    runCatching { entry.display.release() }
                    runCatching { entry.surface.release() }
                }
            }
            if (Looper.myLooper() == mainHandler.looper) {
                releaseWork()
            } else {
                runCatching { onMain { releaseWork() } }.onFailure { releaseWork() }
            }
        }
    }

    internal class ActionsCommandHandler(
        private val actions: PrivilegedActions,
        private val vdController: VirtualDisplayController? = null,
    ) : CommandHandler {
        override fun handle(lane: String, op: String, args: List<String>): CommandResultFrame =
            when (op) {
                "ping" -> CommandResultFrame.Ok("pong")
                "tap" -> {
                    val displayId = reqInt(args, 0, op)
                    val x = reqFloat(args, 1, op)
                    val y = reqFloat(args, 2, op)
                    val dur = reqLong(args, 3, op, default = 25L).coerceIn(5L, 5_000L)
                    actions.injectTap(displayId, x, y, dur)
                    CommandResultFrame.Ok()
                }
                "multi_tap" -> {
                    val displayId = reqInt(args, 0, op)
                    val x = reqFloat(args, 1, op)
                    val y = reqFloat(args, 2, op)
                    val count = reqInt(args, 3, op).coerceIn(1, 10)
                    val gapMs = reqLong(args, 4, op, default = MultiTap.GAP_MS).coerceIn(10L, 500L)
                    val tapMs = reqLong(args, 5, op, default = MultiTap.TAP_MS).coerceIn(5L, 500L)
                    actions.injectMultiTap(displayId, x, y, count, gapMs, tapMs)
                    CommandResultFrame.Ok()
                }
                "swipe" -> {
                    val displayId = reqInt(args, 0, op)
                    val x1 = reqFloat(args, 1, op)
                    val y1 = reqFloat(args, 2, op)
                    val x2 = reqFloat(args, 3, op)
                    val y2 = reqFloat(args, 4, op)
                    val dur = reqLong(args, 5, op, default = 220L).coerceIn(30L, 5_000L)
                    val press = reqLong(args, 6, op, default = 0L).coerceIn(0L, 5_000L)
                    val hold = reqLong(args, 7, op, default = 0L).coerceIn(0L, 5_000L)
                    actions.injectSwipe(displayId, x1, y1, x2, y2, dur, press, hold)
                    CommandResultFrame.Ok()
                }
                "key" -> {
                    val displayId = reqInt(args, 0, op)
                    val keyCode = reqInt(args, 1, op)
                    actions.injectKey(displayId, keyCode)
                    CommandResultFrame.Ok()
                }
                "text_ascii" -> {
                    val displayId = reqInt(args, 0, op)
                    val text = decodeB64Required(args, 1, op)
                    actions.injectTextAscii(displayId, text)
                    CommandResultFrame.Ok()
                }
                "list_tasks" -> {
                    val tasks = actions.listTasks()
                    CommandResultFrame.Ok(PrivilegedActions.encodeTasksTsv(tasks))
                }
                "move_task" -> {
                    val taskId = reqInt(args, 0, op)
                    val targetDisplay = reqInt(args, 1, op)
                    actions.moveTask(taskId, targetDisplay)
                    CommandResultFrame.Ok()
                }
                "start_activity" -> {
                    val displayId = reqInt(args, 0, op)
                    val userId = reqInt(args, 1, op)
                    val flags = reqInt(args, 2, op)
                    val noAnim = reqInt(args, 3, op) != 0
                    val action = decodeB64Opt(args, 4)
                    val category = decodeB64Opt(args, 5)
                    val uri = decodeB64Opt(args, 6)
                    val pkg = decodeB64Opt(args, 7)
                    val comp = decodeB64Opt(args, 8)
                    val code =
                        actions.startActivity(
                            displayId = displayId,
                            userId = userId,
                            flags = flags,
                            noAnim = noAnim,
                            action = action,
                            category = category,
                            uri = uri,
                            pkg = pkg,
                            component = comp,
                        )
                    CommandResultFrame.Ok(code.toString())
                }
                "resolve_activity" -> {
                    val userId = reqInt(args, 0, op)
                    val action = decodeB64Opt(args, 1)
                    val uri = decodeB64Opt(args, 2)
                    val pkg = decodeB64Opt(args, 3)
                    val resolved = actions.resolveActivity(userId, action, uri, pkg)
                    CommandResultFrame.Ok(resolved ?: "NONE")
                }
                "appops_get" -> {
                    val userId = reqInt(args, 0, op)
                    val pkg =
                        args.getOrNull(1)?.takeIf { it.isNotEmpty() }
                            ?: throw PrivilegedActions.ActionException(
                                PrivilegedActions.ERR_BAD_ARGS,
                                "appops_get missing pkg",
                            )
                    val opCode = reqInt(args, 2, op)
                    val res = actions.appOpsGet(userId, pkg, opCode)
                    CommandResultFrame.Ok(
                        "${res.packageMode ?: "-"} ${res.uidMode ?: "-"} ${res.defaultMode ?: "-"}",
                    )
                }
                "appops_set" -> {
                    val userId = reqInt(args, 0, op)
                    val pkg =
                        args.getOrNull(1)?.takeIf { it.isNotEmpty() }
                            ?: throw PrivilegedActions.ActionException(
                                PrivilegedActions.ERR_BAD_ARGS,
                                "appops_set missing pkg",
                            )
                    val opCode = reqInt(args, 2, op)
                    val mode =
                        args.getOrNull(3)?.takeIf { it.isNotEmpty() }
                            ?: throw PrivilegedActions.ActionException(
                                PrivilegedActions.ERR_BAD_ARGS,
                                "appops_set missing mode",
                            )
                    actions.appOpsSet(userId, pkg, opCode, mode)
                    CommandResultFrame.Ok()
                }
                "clip_get" -> {
                    when (val res = actions.clipboardGet()) {
                        PrivilegedActions.ClipboardReadResult.Empty ->
                            CommandResultFrame.Ok("EMPTY")
                        is PrivilegedActions.ClipboardReadResult.Text ->
                            CommandResultFrame.Ok("TEXT ${encodeB64(res.text)}")
                        is PrivilegedActions.ClipboardReadResult.Other ->
                            CommandResultFrame.Ok("OTHER ${encodeB64(res.description)}")
                    }
                }
                "clip_set" -> {
                    val text = decodeB64Opt(args, 0)
                    val sensitive =
                        when (val flag = args.getOrNull(1)) {
                            null,
                            "0" -> false
                            "1" -> true
                            else ->
                                throw PrivilegedActions.ActionException(
                                    PrivilegedActions.ERR_BAD_ARGS,
                                    "clip_set invalid sensitive flag: $flag",
                                )
                        }
                    actions.clipboardSet(text, sensitive)
                    CommandResultFrame.Ok()
                }
                "statusbar" -> {
                    val sub =
                        args.getOrNull(0)?.takeIf { it.isNotEmpty() }
                            ?: throw PrivilegedActions.ActionException(
                                PrivilegedActions.ERR_BAD_ARGS,
                                "statusbar missing action",
                            )
                    actions.statusBar(sub)
                    CommandResultFrame.Ok()
                }
                "display_size" -> {
                    val displayId = reqInt(args, 0, op)
                    val size =
                        actions.displaySize(displayId)
                            ?: throw PrivilegedActions.ActionException(
                                PrivilegedActions.ERR_NO_DISPLAY,
                                "display $displayId unavailable",
                            )
                    CommandResultFrame.Ok("${size.first} ${size.second}")
                }
                "capture_display" -> {
                    val displayId = reqInt(args, 0, op)
                    val maxEdge = reqInt(args, 1, op)
                    if (maxEdge < 0) {
                        throw PrivilegedActions.ActionException(
                            PrivilegedActions.ERR_BAD_ARGS,
                            "$op bad maxEdge $maxEdge",
                        )
                    }
                    val quality = reqInt(args, 2, op)
                    val rejectSecure = reqBool01(args, 3, op)
                    val computeGrid = reqBool01(args, 4, op)
                    val captured =
                        actions.captureDisplay(
                            displayId = displayId,
                            maxEdge = maxEdge,
                            quality = quality,
                            rejectSecure = rejectSecure,
                            computeGrid = computeGrid,
                        )
                    // 缩放、luma 与 JPEG/Base64 均已在 daemon-rpc 线程锁外完成，此处直接回载荷
                    CommandResultFrame.Ok(formatCaptureDisplayPayload(captured))
                }
                "create_vd" -> {
                    val controller =
                        vdController
                            ?: throw PrivilegedActions.ActionException(
                                PrivilegedActions.ERR_UNSUPPORTED,
                                "virtual displays unavailable in this daemon",
                            )
                    val authority =
                        args.getOrNull(0)?.takeIf { it.isNotEmpty() }
                            ?: throw PrivilegedActions.ActionException(
                                PrivilegedActions.ERR_BAD_ARGS,
                                "create_vd missing authority",
                            )
                    val token =
                        args.getOrNull(1)?.takeIf { it.isNotEmpty() }
                            ?: throw PrivilegedActions.ActionException(
                                PrivilegedActions.ERR_BAD_ARGS,
                                "create_vd missing token",
                            )
                    val width = reqInt(args, 2, op)
                    val height = reqInt(args, 3, op)
                    val dpi = reqInt(args, 4, op)
                    val displayName = decodeB64Opt(args, 5) ?: VdHelper.NAME
                    val id =
                        controller.createDisplay(authority, token, width, height, dpi, displayName)
                    CommandResultFrame.Ok(id.toString())
                }
                "sleep_vd" -> {
                    val controller =
                        vdController
                            ?: throw PrivilegedActions.ActionException(
                                PrivilegedActions.ERR_UNSUPPORTED,
                                "virtual displays unavailable in this daemon",
                            )
                    val displayId = reqInt(args, 0, op)
                    controller.sleepDisplay(displayId)
                    CommandResultFrame.Ok()
                }
                "wake_vd" -> {
                    val controller =
                        vdController
                            ?: throw PrivilegedActions.ActionException(
                                PrivilegedActions.ERR_UNSUPPORTED,
                                "virtual displays unavailable in this daemon",
                            )
                    val displayId = reqInt(args, 0, op)
                    controller.wakeDisplay(displayId)
                    CommandResultFrame.Ok()
                }
                "release_vd" -> {
                    val controller =
                        vdController
                            ?: throw PrivilegedActions.ActionException(
                                PrivilegedActions.ERR_UNSUPPORTED,
                                "virtual displays unavailable in this daemon",
                            )
                    val displayId = reqInt(args, 0, op)
                    controller.releaseDisplay(displayId)
                    CommandResultFrame.Ok()
                }
                "remove_tasks_on_display" -> {
                    val displayId = reqInt(args, 0, op)
                    if (displayId <= 0) {
                        throw PrivilegedActions.ActionException(
                            PrivilegedActions.ERR_BAD_ARGS,
                            "refusing to remove tasks on display $displayId",
                        )
                    }
                    val removed =
                        if (vdController != null) {
                            vdController.removeTasksOnDisplay(displayId)
                        } else {
                            actions.removeTasksOnDisplay(displayId)
                        }
                    CommandResultFrame.Ok(removed.toString())
                }
                else -> CommandResultFrame.Err(PrivilegedActions.ERR_UNSUPPORTED, "unknown op: $op")
            }
    }

    @Suppress("DEPRECATION")
    @JvmStatic
    fun main(args: Array<String>) {
        try {
            var requestedUid: Int? = null
            var idleTimeoutMs = 0L
            for (arg in args) {
                when {
                    arg.startsWith(ARG_UID_PREFIX) ->
                        requestedUid = arg.removePrefix(ARG_UID_PREFIX).toIntOrNull()
                    arg.startsWith(ARG_IDLE_TIMEOUT_PREFIX) ->
                        idleTimeoutMs =
                            arg.removePrefix(ARG_IDLE_TIMEOUT_PREFIX)
                                .toLongOrNull()
                                ?.coerceAtLeast(0L) ?: 0L
                }
            }
            if (Process.myUid() == Process.ROOT_UID) {
                val targetUid =
                    when (requestedUid) {
                        PrivilegedActions.SHELL_UID -> PrivilegedActions.SHELL_UID
                        else -> PrivilegedActions.SYSTEM_UID
                    }
                try {
                    Os.setgid(targetUid)
                } catch (_: Throwable) {}
                Os.setuid(targetUid)
            }
            val uid = Process.myUid()
            if (uid != PrivilegedActions.SYSTEM_UID && uid != PrivilegedActions.SHELL_UID) {
                println("${ERR_PREFIX}unsupported uid=$uid")
                System.out.flush()
                exitProcess(1)
            }
            if (Looper.getMainLooper() == null) Looper.prepareMainLooper()
            val mainHandler = Handler(Looper.getMainLooper())
            var systemContext: Context? = null
            if (uid == PrivilegedActions.SYSTEM_UID) {
                systemContext =
                    runCatching {
                        val activityThread = Class.forName("android.app.ActivityThread")
                        val thread = activityThread.getMethod("systemMain").invoke(null)
                        activityThread.getMethod("getSystemContext").invoke(thread) as Context
                    }
                        .getOrNull()
            }
            val actions = PrivilegedActions()
            val vdHost =
                if (uid == PrivilegedActions.SYSTEM_UID) {
                    DaemonVirtualDisplayHost(
                        mainHandler = mainHandler,
                        systemContextProvider = { systemContext },
                        actions = actions,
                    )
                } else {
                    null
                }
            val server =
                Server(
                    input = System.`in`,
                    output = System.out,
                    handler = ActionsCommandHandler(actions, vdHost),
                    pid = Process.myPid(),
                    uid = uid,
                    idleTimeoutMs = idleTimeoutMs,
                    onCleanup = {
                        actions.cancelActiveDown()
                        vdHost?.releaseAll()
                    },
                )
            thread(name = "daemon-server", isDaemon = true) {
                try {
                    server.run()
                } finally {
                    exitProcess(0)
                }
            }
            Looper.loop()
            exitProcess(0)
        } catch (t: Throwable) {
            val cause = (t as? java.lang.reflect.InvocationTargetException)?.cause ?: t
            println("$ERR_PREFIX${sanitizeLine(cause.toString())}")
            System.out.flush()
            exitProcess(1)
        }
    }

    internal fun encodeB64(text: String): String =
        Base64.getEncoder().encodeToString(text.toByteArray(Charsets.UTF_8))

    internal fun encodeB64Opt(text: String?): String =
        if (text.isNullOrEmpty()) "-" else encodeB64(text)

    private fun decodeB64Opt(args: List<String>, index: Int): String? {
        val raw = args.getOrNull(index) ?: return null
        if (raw == "-") return null
        return try {
            String(Base64.getDecoder().decode(raw), Charsets.UTF_8)
        } catch (e: IllegalArgumentException) {
            throw PrivilegedActions.ActionException(
                PrivilegedActions.ERR_BAD_ARGS,
                "invalid base64 at arg $index",
                e,
            )
        }
    }

    private fun decodeB64Required(args: List<String>, index: Int, op: String): String =
        decodeB64Opt(args, index)
            ?: throw PrivilegedActions.ActionException(
                PrivilegedActions.ERR_BAD_ARGS,
                "$op missing arg $index",
            )

    private fun reqInt(args: List<String>, index: Int, op: String): Int =
        args.getOrNull(index)?.toIntOrNull()
            ?: throw PrivilegedActions.ActionException(
                PrivilegedActions.ERR_BAD_ARGS,
                "$op bad int arg $index",
            )

    private fun reqFloat(args: List<String>, index: Int, op: String): Float =
        args.getOrNull(index)?.toFloatOrNull()
            ?: throw PrivilegedActions.ActionException(
                PrivilegedActions.ERR_BAD_ARGS,
                "$op bad float arg $index",
            )

    private fun reqLong(args: List<String>, index: Int, op: String, default: Long): Long =
        args.getOrNull(index)?.toLongOrNull() ?: default

    private fun reqBool01(args: List<String>, index: Int, op: String): Boolean =
        when (args.getOrNull(index)) {
            "0" -> false
            "1" -> true
            else ->
                throw PrivilegedActions.ActionException(
                    PrivilegedActions.ERR_BAD_ARGS,
                    "$op bad flag arg $index",
                )
        }

    private fun sanitizeLine(raw: String): String = raw.replace('\r', ' ').replace('\n', ' ').trim()

    private const val RPC_THREADS = 2
    private const val VD_OP_TIMEOUT_MS = 5_000L
    private const val VD_CREATE_TIMEOUT_MS = 10_000L
}
