package com.dzshzx.zeta.core

import java.io.BufferedWriter
import java.io.File
import java.io.OutputStreamWriter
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

/**
 * 单元测试里直接跑的随包程序：Gradle 的 GoProgramTask（zetaHelper、claudeSwitch、fakeClaudeHost 任务）编出的那几份 （目录由测试任务经
 * zeta.programs.<程序名> 传进来，见 app/build.gradle.kts）。 测试在临时 HOME 上跑它们，不碰任何人真实的 ~/.claude，也不依赖开发机上装了什么。
 */
object TestHelper {
    private val hostArch: String by lazy {
        checkNotNull(RemoteHosts.archOf(System.getProperty("os.arch"))) {
            "没有 ${System.getProperty("os.arch")} 的版本"
        }
    }

    /** zeta-helper 本机架构的那一份。 */
    val binary: File by lazy {
        File(dir("zeta-helper"), "linux-$hostArch").also {
            check(it.canExecute()) { "没有可执行的 $it" }
        }
    }

    /** claude-switch 本机架构的那一份。 */
    val claudeSwitchBinary: File by lazy {
        File(dir("claude-switch"), "linux-$hostArch").also {
            check(it.canExecute()) { "没有可执行的 $it" }
        }
    }

    val path: String
        get() = binary.path

    /** 假的 claude（helper/claudecfg/testdata/fakeclaude，Gradle 的 fakeClaudeHost 任务编的这台机器的一份）。 */
    val fakeClaude: File by lazy {
        File(
                checkNotNull(System.getProperty("zeta.programs.fakeclaude")) {
                    "测试任务没有传 zeta.programs.fakeclaude（见 app/build.gradle.kts）"
                },
            )
            .also { check(it.canExecute()) { "没有可执行的 $it" } }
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

/** 仅用于单元测试的轻量 `zeta-helper serve` JSON-RPC 进程包装。 */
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
        val builder = ProcessBuilder(TestHelper.binary.path, "serve").directory(home)
        builder.environment().apply {
            put("HOME", home.path)
            put("LANG", "C.UTF-8")
            put(AppVariant.LINUX_NAME_ENV, "zeta")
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

/** 在 [home] 上用本机 bash 跑命令、冒充手机 Debian 的 Linux；[broken] 时扮进不去 Debian（su 被拒）。 */
class BashShell(override val home: String, private val broken: Boolean = false) : LinuxShell {
    override fun start(command: String): Process =
        ProcessBuilder(
                "bash",
                "-c",
                if (broken) "echo 'su: permission denied' >&2; exit 1" else command,
            )
            .apply {
                environment()["HOME"] = home
                environment()["USER"] = System.getProperty("user.name") ?: "zeta"
            }
            .start()

    override fun kill(process: Process) {
        process.destroyForcibly()
    }
}
