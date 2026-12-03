package com.dzshzx.zeta.devicetest.kit

import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import org.json.JSONObject

/**
 * 外部入口（app 的 phone/PhoneBridge.kt）的客户端：像工作站上的 `phone ui` 那样，以 root 跑 `zeta-helper phone-mcp <包名>
 * <客户端标识>`， 一次连接发 initialize 和几个工具调用，收齐应答再断开。zeta-helper 取自设备上装着的测试版 APK 的 assets（和这棵树一起构建的那一份）。
 */
object BridgeClient {
    /** [install] 解出来的 zeta-helper。要换个身份连入口的测试把它拷到别处，再经 [talkWith] 跑。 */
    const val BIN = "/data/local/tmp/zeta-devicetest-bridge-helper"
    private const val INIT =
        """{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"devicetest","version":"1"}}}"""
    private const val INITIALIZED = """{"jsonrpc":"2.0","method":"notifications/initialized"}"""

    /** 把测试版 APK 里本机架构的 zeta-helper 解到 [BIN]；已经解过、比 APK 新就不再解。 */
    fun install() {
        Device.sh(
            """
            case ${'$'}(uname -m) in aarch64) a=arm64 ;; x86_64) a=amd64 ;; *) echo "不认识的架构 ${'$'}(uname -m)" >&2; exit 1 ;; esac
            apk=${Zeta.APK}
            [ -n "${'$'}apk" ] || { echo "测试版没装" >&2; exit 1; }
            [ $BIN -nt "${'$'}apk" ] && exit 0
            unzip -p "${'$'}apk" assets/zeta-helper/linux-${'$'}a > $BIN.tmp && chmod 755 $BIN.tmp && mv $BIN.tmp $BIN
            """
                .trimIndent(),
        )
    }

    /** 一个 tools/call 请求：调手机工具 [name]，参数 [arguments]。[id] 从 2 起（1 是 initialize）。 */
    fun call(id: Int, name: String, vararg arguments: Pair<String, Any>): JSONObject =
        JSONObject()
            .put("jsonrpc", "2.0")
            .put("id", id)
            .put("method", "tools/call")
            .put(
                "params",
                JSONObject().put("name", name).put("arguments", JSONObject(arguments.toMap())),
            )

    /** 一个 tools/list 请求：列出手机工具。[id] 从 2 起（1 是 initialize）。 */
    fun listTools(id: Int): JSONObject =
        JSONObject().put("jsonrpc", "2.0").put("id", id).put("method", "tools/list")

    /** 以客户端 [client] 连一次外部入口，发 initialize 和 [calls]，收齐全部应答（最多 90 秒）再断开，返回各个应答。 */
    fun talk(client: String, vararg calls: JSONObject): Replies = start(client, *calls).await()

    /**
     * 和 [talk] 一样，只是连入口的命令换成 [command]：它从标准输入读请求、往标准输出写应答（比如在 Debian 里以普通用户跑拷过去的 [BIN]）。
     * [Replies.helper] 里有它的退出码和错误输出。
     */
    fun talkWith(command: String, vararg calls: JSONObject): Replies = open(command, calls).await()

    /** 和 [talk] 一样，只是放在另一个线程里连：马上返回，测试在调用进行中接着查设备，再 [Talk.await] 取应答。 */
    fun start(client: String, vararg calls: JSONObject): Talk =
        open("$BIN phone-mcp ${Zeta.PKG} $client", calls)

    private fun open(command: String, calls: Array<out JSONObject>): Talk {
        val files = "$BIN.${count.incrementAndGet()}"
        val lines = listOf(INIT, INITIALIZED) + calls.map { it.toString() }
        // 应答文件先清掉再返回：[Talk.answered] 不会把上次运行留下的当成这次的
        Device.sh("rm -f $files.out $files.exit")
        Device.writeFile("$files.req", lines.joinToString("") { "$it\n" }.toByteArray())
        return Talk(files, thread { replies(files, command, calls.size + 1) })
    }

    private val count = AtomicInteger()
    private val results = ConcurrentHashMap<String, Replies>()

    // 收齐应答前不关输入：helper 读到输入结束就断开，还没答的调用会被丢下。helper 自己先退出了（被入口断开）就不再等
    private fun replies(files: String, command: String, want: Int) {
        val r =
            Device.run(
                """
                : > $files.out
                (cat $files.req; i=0; while [ ${'$'}(wc -l < $files.out) -lt $want ] && [ ! -e $files.exit ] && [ ${'$'}i -lt 900 ]; do sleep 0.1; i=${'$'}((i+1)); done) |
                  { timeout 90 $command > $files.out 2> $files.err; echo ${'$'}? > $files.exit; }
                cat $files.out; cat $files.err >&2; rc=${'$'}(cat $files.exit)
                rm -f $files.req $files.out $files.err $files.exit
                exit ${'$'}rc
                """
                    .trimIndent(),
                timeoutSec = 100,
            )
        val byId =
            r.out
                .lines()
                .filter { it.isNotBlank() }
                .mapNotNull { runCatching { JSONObject(it) }.getOrNull() }
                .filter { it.has("id") }
                .associateBy { it.getInt("id") }
        results[files] = Replies(byId, r)
    }

    /** 一次进行中的连接（[start]）。 */
    class Talk internal constructor(private val files: String, private val worker: Thread) {
        /** 还没收齐应答、断开。 */
        val running: Boolean
            get() = worker.isAlive

        /** 已经答了 initialize（请求是一起发出的，之后的调用随即开始处理）。 */
        fun answered(): Boolean = !running || Device.run("[ -s $files.out ]").ok

        /** 等连接收齐应答、断开，返回各个应答。 */
        fun await(): Replies {
            worker.join()
            return results.remove(files) ?: throw AssertionError("外部入口的连接没跑完（$files）")
        }
    }

    /** 一次连接收到的应答；[helper] 是连入口的那条命令的退出码、标准输出（应答原文）和错误输出。 */
    class Replies internal constructor(val byId: Map<Int, JSONObject>, val helper: Device.Result) {
        /** id 为 [id] 的调用成功了：有 result，而且不是工具出错。 */
        fun ok(id: Int): Boolean =
            byId[id]?.optJSONObject("result")?.let { !it.optBoolean("isError") } == true

        override fun toString() = "应答 ${byId.values}；helper：$helper"
    }
}
