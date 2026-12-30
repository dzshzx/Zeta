package com.dzshzx.zeta.core

import java.io.BufferedWriter
import java.io.File
import java.io.OutputStreamWriter
import java.util.Base64
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

/** 主机公钥存进设置的写法（base64）。 */
fun encodeKey(blob: ByteArray): String = Base64.getEncoder().encodeToString(blob)

object TestHelper {
    private val hostArch: String by lazy {
        when (val arch = System.getProperty("os.arch")) {
            "aarch64",
            "arm64" -> "arm64"
            "x86_64",
            "amd64" -> "amd64"
            else -> error("没有 $arch 的版本")
        }
    }

    val binary: File by lazy {
        File(dir("zeta-helper"), "linux-$hostArch").also {
            check(it.canExecute()) { "没有可执行的 $it" }
        }
    }

    /** 与 helper/core/server.go 中的 const Protocol 保持一致，避免协议升级时同步改测试字面量。 */
    internal val protocol: Int by lazy {
        val source = File("../helper/core/server.go").readText()
        Regex("""(?m)^const\s+Protocol\s*=\s*(\d+)\b""").find(source)?.groupValues?.get(1)?.toInt()
            ?: error("helper/core/server.go 中找不到整数常量 Protocol")
    }

    /** 在临时 [home] 上起一个测试用 `zeta-helper serve` 子进程，直接走 JSON-RPC。 */
    fun serve(
        home: File,
        extraEnv: Map<String, String> = emptyMap(),
        onMessage: (JsonObject) -> Unit = {},
    ): TestHelperServe = TestHelperServe(home, extraEnv, onMessage)

    private fun dir(name: String): File =
        File(
            checkNotNull(System.getProperty("zeta.programs.$name")) {
                "测试任务没有传 zeta.programs.$name（见 app/build.gradle.kts）"
            },
        )
}

class TestHelperServe(
    home: File,
    extraEnv: Map<String, String> = emptyMap(),
    private val onMessage: (JsonObject) -> Unit = {},
) : AutoCloseable {
    private val json = Json { ignoreUnknownKeys = true }
    private val nextId = AtomicInteger(1)
    private val pending = ConcurrentHashMap<Int, CompletableFuture<JsonObject>>()
    private val process: Process
    private val writer: BufferedWriter

    init {
        val bin = TestHelper.binary.copyTo(File(home, ".cache/zeta-dev/bin/zeta-helper"))
        check(bin.setExecutable(true))
        val builder = ProcessBuilder(bin.path, "serve").directory(home)
        builder.environment().apply {
            put("HOME", home.path)
            put("LANG", "C.UTF-8")
            remove("ZETA_CORE_DIR")
            remove("ZETA_HOST")
            put(AppVariant.LINUX_NAME_ENV, "zeta-dev")
            putAll(extraEnv)
        }
        process = builder.start()
        writer = BufferedWriter(OutputStreamWriter(process.outputStream, Charsets.UTF_8))
        val ready = CompletableFuture<Unit>()
        thread(name = "test-helper-serve-stdout", isDaemon = true) {
            process.inputStream.bufferedReader(Charsets.UTF_8).use { reader ->
                reader.lineSequence().forEach { line ->
                    val obj =
                        runCatching { json.parseToJsonElement(line).jsonObject }.getOrNull()
                            ?: return@forEach
                    if (!ready.isDone && obj["type"]?.jsonPrimitive?.content == "zeta_hello") {
                        ready.complete(Unit)
                        return@forEach
                    }
                    val id = (obj["id"] as? JsonPrimitive)?.intOrNull
                    if (id != null) {
                        pending.remove(id)?.complete(obj)
                    } else {
                        onMessage(obj)
                    }
                }
            }
            if (!ready.isDone) ready.completeExceptionally(IllegalStateException("serve exited"))
            pending.values.forEach {
                it.completeExceptionally(ServeError("disconnected", "serve closed"))
            }
            pending.clear()
        }
        thread(name = "test-helper-serve-stderr", isDaemon = true) {
            runCatching { process.errorStream.bufferedReader().readText() }
        }
        ready.get(15, TimeUnit.SECONDS)
        call("core.client", buildJsonObject { put("protocol", TestHelper.protocol) })
    }

    fun call(
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
        timeoutMs: Long = DEFAULT_CORE_TIMEOUT_MS,
    ): JsonElement? {
        val id = nextId.getAndIncrement()
        val future = CompletableFuture<JsonObject>()
        pending[id] = future
        val line = buildJsonObject {
            put("id", id)
            put("method", method)
            params.forEach { (k, v) -> put(k, v) }
        }
            .toString()
        synchronized(writer) {
            writer.write(line)
            writer.newLine()
            writer.flush()
        }
        val reply = future.get(timeoutMs, TimeUnit.MILLISECONDS)
        if (reply.bool("ok") != true) {
            throw ServeError(
                message = reply.str("error").orEmpty(),
                code = reply.str("code"),
            )
        }
        return reply["result"]
    }

    override fun close() {
        runCatching { writer.close() }
        process.destroyForcibly()
        process.waitFor(5, TimeUnit.SECONDS)
    }
}
