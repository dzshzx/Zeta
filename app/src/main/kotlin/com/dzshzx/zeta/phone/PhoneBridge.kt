package com.dzshzx.zeta.phone

import android.net.LocalServerSocket
import android.net.LocalSocket
import android.os.Handler
import android.os.Looper
import android.util.Log
import com.dzshzx.zeta.core.PhoneCallKind
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import java.io.BufferedReader
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.io.Writer
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.FutureTask
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject

/**
 * 手机工具的外部入口：Zeta 之外的 MCP 客户端经它用手机工具，和手机上的对话用的是同一套（[PhoneTools.handle]）。
 *
 * 抽象 Unix 套接字 [socketName]。连上后先发一行 `ZETA-BRIDGE <客户端标识>`，之后一行一条 MCP（JSON-RPC）消息。只认 root 连进来：
 * Android 侧以 root 运行 `zeta-helper phone-mcp <包名> <标识>` 把标准输入输出接到这里（见
 * helper/internal/phonemcp/phonemcp.go）。 root 本来就能操作整台手机，开这个口子不多给权限；别的身份（包括非 root
 * shell、其他应用）连上来马上断开。
 *
 * 每个客户端标识一份 [PhoneTools]，有自己的后台屏幕，和手机上的对话互不干扰。客户端一次调用连一次，同一个标识重连时接着用原来那份
 * （打开的应用、上次读屏的控件编号都还在）。连着时前台服务保活，进程不被冻结（[connected]，经 PhoneHost 触发
 * ConversationStore.onActivityChanged）。几个调用一起来时并行处理，应答按完成的先后写回，客户端按 id 对上。
 */
internal class PhoneBridge(
    private val socketName: String,
    /** 客户端 key 连上了，要它的手机工具（在主线程上调用；同一个 key 给同一份）。[busy] 是这个客户端有没有调用正在处理。 */
    private val open: (key: String, busy: () -> Boolean) -> PhoneTools,
    /** 客户端 key 的一条连接断了（在主线程上调用）。 */
    private val closed: (key: String) -> Unit,
    /** 客户端 key 的一个工具调用（tools/call）开始了（[started] 为 true）或结束了，携带 [callKind] 供顶部胶囊仅响应 GUI 交互工具。 */
    private val calling: (key: String, started: Boolean, callKind: PhoneCallKind) -> Unit,
) {
    private val main = Handler(Looper.getMainLooper())
    private val clients = AtomicInteger()

    private val inFlight = ConcurrentHashMap<String, AtomicInteger>()

    /** 现在连着的客户端数。任何线程上都能读。 */
    val connected: Int
        get() = clients.get()

    /** 开始在套接字上等连接（另起线程）。名字被占（另一个进程开着同一个包）时记一笔就算了。 */
    fun start() {
        thread(name = "zeta-phone-bridge", isDaemon = true) {
            val server =
                runCatching { LocalServerSocket(socketName) }
                    .onFailure { Log.w(TAG, "开不了 $socketName：$it") }
                    .getOrNull() ?: return@thread
            while (true) {
                val socket = runCatching { server.accept() }.getOrNull() ?: continue
                thread(name = "zeta-phone-bridge-client", isDaemon = true) { accept(socket) }
            }
        }
    }

    private fun accept(socket: LocalSocket) {
        socket.use {
            val uid = runCatching { it.peerCredentials.uid }.getOrDefault(-1)
            if (uid != ROOT_UID) {
                Log.w(TAG, "拒绝 uid $uid 的连接")
                return
            }
            val input = it.inputStream
            val key = clientKey(readLine(input))
            if (key == null) {
                Log.w(TAG, "开头不是 ZETA-BRIDGE <标识>，断开")
                return
            }
            val calls = inFlight.getOrPut(key) { AtomicInteger() }
            clients.incrementAndGet()
            try {
                val phone = onMain { open(key) { calls.get() > 0 } }
                val connectionScope = Any()
                serveWithKind(
                    input,
                    it.outputStream,
                    calls,
                    onCall = { started, callKind ->
                        main.post { calling(key, started, callKind) }
                    },
                    onCancel = { requestId, reason ->
                        phone.cancelRequest(requestId, reason, cancelScope = connectionScope)
                    },
                ) { message ->
                    phone.handleScoped(message, connectionScope)
                }
            } catch (e: Exception) {
                Log.w(TAG, "客户端 $key：$e")
            } finally {
                clients.decrementAndGet()
                main.post { closed(key) }
            }
        }
    }

    private fun <T> onMain(block: () -> T): T {
        val task = FutureTask(block)
        main.post(task)
        return task.get()
    }

    companion object {
        private const val TAG = "ZetaPhoneBridge"
        private const val ROOT_UID = 0
        private val json = Json { ignoreUnknownKeys = true }

        private val KEY = Regex("[A-Za-z0-9_.-]{1,64}")

        /** 开头那一行 `ZETA-BRIDGE <标识>` 里的标识；不是这个样子返回 null。 */
        fun clientKey(header: String?): String? =
            header?.removePrefix("ZETA-BRIDGE ")?.takeIf { it != header && KEY.matches(it) }

        /** 按字节读一行，最多 200 字节（不经缓冲：后面的 MCP 消息留给 [serve] 读）。 */
        private fun readLine(input: InputStream): String? {
            val bytes = ByteArrayOutputStream()
            while (bytes.size() <= 200) {
                when (val b = input.read()) {
                    -1 -> return null
                    '\n'.code -> return bytes.toString(Charsets.UTF_8.name())
                    else -> bytes.write(b)
                }
            }
            return null
        }

        /** 包 [packageName] 的入口名字（抽象命名空间，不带开头的 @）。 */
        fun socketName(packageName: String): String = "$packageName.phone"

        /**
         * 读 [input] 里一行一条的 MCP 消息，交给 [handle]，应答一行一条写到 [output]，直到对方关掉。 有 id 的请求各在一个线程里处理（读屏、等待要时间，
         * 不挡后面的调用），[inFlight] 记着正在处理的个数；通知（没有 id）不用应答，读不懂的行跳过。 工具调用（tools/call）开始、结束时各调一次
         * [onCall]（读消息、处理消息的线程上）。
         */
        fun serve(
            input: InputStream,
            output: OutputStream,
            inFlight: AtomicInteger,
            onCall: (started: Boolean) -> Unit = {},
            handle: (JsonObject) -> JsonObject,
        ) =
            serveWithKind(
                input,
                output,
                inFlight,
                { started, _ -> onCall(started) },
                handle = handle,
            )

        private class ActiveCall {
            val cancelled = AtomicBoolean(false)
            @Volatile var reason: String? = null
            @Volatile var worker: Thread? = null
        }

        private val currentBridgeCall = ThreadLocal<ActiveCall?>()

        /** 当前桥接工作线程若刚收到 `notifications/cancelled`，返回其原始取消原因（弥补进入 `PhoneTools.handle` 前的窄窗口）。 */
        internal fun currentCancelReason(): String? = currentBridgeCall.get()?.reason

        /**
         * 同 [serve]，细粒度传递 [PhoneCallKind]（区分 GUI 交互 / `release_gui` / 非 GUI 工具，杜绝纯数据工具抢占浮窗）， 并支持标准
         * MCP `notifications/cancelled` 请求级取消通知（触发 [onCancel] 并中断对应在途工作线程，忽略已完成或未知
         * `requestId`；取消后的请求按 MCP 规范不再写回过时响应）。
         */
        fun serveWithKind(
            input: InputStream,
            output: OutputStream,
            inFlight: AtomicInteger,
            onCall: (started: Boolean, callKind: PhoneCallKind) -> Unit,
            onCancel: (requestId: JsonElement, reason: String?) -> Unit = { _, _ -> },
            handle: (JsonObject) -> JsonObject,
        ) {
            val writer = output.bufferedWriter(Charsets.UTF_8)
            val workers = mutableListOf<Thread>()
            val activeCalls = ConcurrentHashMap<JsonElement, ActiveCall>()
            input.bufferedReader(Charsets.UTF_8).use { reader ->
                for (message in messages(reader)) {
                    val id = message["id"]
                    if (id == null) {
                        if (message.str("method") == "notifications/cancelled") {
                            val params = message.obj("params")
                            val requestId = params?.get("requestId")
                            if (requestId != null) {
                                val reason = params.str("reason")
                                val active = activeCalls[requestId]
                                if (active != null && active.cancelled.compareAndSet(false, true)) {
                                    active.reason = reason?.takeIf { it.isNotBlank() }
                                    try {
                                        onCancel(requestId, reason)
                                    } catch (_: Throwable) {}
                                    active.worker?.interrupt()
                                }
                            }
                        }
                        continue
                    }
                    val tool = message.str("method") == "tools/call"
                    val callKind =
                        if (tool) PhoneCallKind.classify(message.obj("params")?.str("name"))
                        else PhoneCallKind.NON_GUI
                    val active = ActiveCall()
                    activeCalls[id] = active
                    inFlight.incrementAndGet()
                    if (tool) onCall(true, callKind)
                    workers.removeAll { !it.isAlive }
                    workers +=
                        thread(name = "zeta-phone-bridge-call", isDaemon = true) {
                            active.worker = Thread.currentThread()
                            currentBridgeCall.set(active)
                            try {
                                if (active.cancelled.get()) {
                                    Thread.currentThread().interrupt()
                                } else {
                                    val reply = runCatching {
                                        handle(message)
                                    }
                                        .getOrElse { failed(message, it) }
                                    if (!active.cancelled.get()) {
                                        write(writer, reply)
                                    }
                                }
                            } finally {
                                currentBridgeCall.remove()
                                activeCalls.remove(id, active)
                                Thread.interrupted()
                                inFlight.decrementAndGet()
                                if (tool) onCall(false, callKind)
                            }
                        }
                }
            }
            workers.forEach(Thread::join)
        }

        private fun messages(reader: BufferedReader): Sequence<JsonObject> = generateSequence {
            runCatching { reader.readLine() }.getOrNull()
        }
            .mapNotNull { line ->
                runCatching { json.parseToJsonElement(line).jsonObject }.getOrNull()
            }

        private fun write(writer: Writer, reply: JsonObject) {
            if (reply.isEmpty()) return
            synchronized(writer) {
                try {
                    writer.write(reply.toString())
                    writer.write("\n")
                    writer.flush()
                } catch (_: IOException) {}
            }
        }

        private fun failed(message: JsonObject, error: Throwable): JsonObject = buildJsonObject {
            put("jsonrpc", "2.0")
            message["id"]?.let { put("id", it) }
            putJsonObject("error") {
                put("code", -32603)
                put("message", error.message ?: error.javaClass.simpleName)
            }
        }
    }
}
