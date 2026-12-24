package com.dzshzx.zeta.phone.tools

import android.app.KeyguardManager
import android.content.Context
import com.dzshzx.zeta.core.RootExec
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.PrivilegedActions
import com.dzshzx.zeta.phone.PrivilegedDaemonClient
import com.dzshzx.zeta.phone.RpcResult
import java.util.Base64
import kotlinx.serialization.json.JsonObject

/**
 * 剪贴板读写后端抽象：默认经 [DaemonFirstClipboardBackend] 复用懒加载的 `uid=2000` 伴生守护， 失败时优雅回落一次性 [ClipboardHelper]
 * 进程。
 */
internal interface ClipboardBackend {
    sealed interface ReadOutcome {
        data object Empty : ReadOutcome

        data class Text(val value: String) : ReadOutcome

        data class Other(val description: String) : ReadOutcome

        data class Error(val message: String) : ReadOutcome
    }

    sealed interface WriteOutcome {
        data object Done : WriteOutcome

        data class Error(val message: String) : WriteOutcome
    }

    fun get(): ReadOutcome

    fun set(text: String, sensitive: Boolean = false): WriteOutcome
}

/** 经一次性 [ClipboardHelper] 进程读写的兜底后端。 */
internal class ClipboardHelperBackend(
    private val runner: (mode: String, stdin: String?) -> String,
) : ClipboardBackend {
    override fun get(): ClipboardBackend.ReadOutcome {
        val out = runner("get", null)
        val line =
            lastClipLine(out)
                ?: return ClipboardBackend.ReadOutcome.Error(
                    "剪贴板辅助进程没有回应：" + out.trim().takeLast(300).ifBlank { "没有输出" },
                )
        return when {
            line == ClipboardHelper.EMPTY -> ClipboardBackend.ReadOutcome.Empty
            line.startsWith(ClipboardHelper.OTHER) ->
                ClipboardBackend.ReadOutcome.Other(line.removePrefix(ClipboardHelper.OTHER))
            line.startsWith(ClipboardHelper.TEXT) -> {
                val value = runCatching {
                    String(
                        Base64.getDecoder().decode(line.removePrefix(ClipboardHelper.TEXT)),
                        Charsets.UTF_8,
                    )
                }
                    .getOrElse {
                        return ClipboardBackend.ReadOutcome.Error("剪贴板内容解不开：${it.message}")
                    }
                ClipboardBackend.ReadOutcome.Text(value)
            }
            else ->
                ClipboardBackend.ReadOutcome.Error(
                    "读写剪贴板失败：" + line.removePrefix(ClipboardHelper.ERROR),
                )
        }
    }

    override fun set(text: String, sensitive: Boolean): ClipboardBackend.WriteOutcome {
        val out = runner(if (sensitive && text.isNotEmpty()) "set-sensitive" else "set", text)
        val line =
            lastClipLine(out)
                ?: return ClipboardBackend.WriteOutcome.Error(
                    "剪贴板辅助进程没有回应：" + out.trim().takeLast(300).ifBlank { "没有输出" },
                )
        return if (line == ClipboardHelper.DONE) ClipboardBackend.WriteOutcome.Done
        else
            ClipboardBackend.WriteOutcome.Error(
                "读写剪贴板失败：" + line.removePrefix(ClipboardHelper.ERROR),
            )
    }

    private fun lastClipLine(out: String): String? =
        out.lineSequence().map { it.trim() }.lastOrNull { it.startsWith("CLIP_") }
}

/**
 * 守护优先的剪贴板后端：
 * - 优先走 [PrivilegedDaemonClient.clipboardGet] / [PrivilegedDaemonClient.clipboardSet]（Root 下懒起
 *   `uid=2000` 伴生守护，Shizuku 单实例模式下复用主守护）；
 * - 遇 `ERR_PERM` 记录单会话降级标志避免每次重复失败，后续直接走 [fallback]；
 * - 遇 `Unavailable`、`Uncertain`、`ERR_NO_SERVICE`、`ERR_RUNTIME`、`ERR_UNSUPPORTED` 或无法解析的响应时无缝回落
 *   [fallback]。
 */
internal class DaemonFirstClipboardBackend(
    private val daemon: PrivilegedDaemonClient,
    private val fallback: ClipboardBackend,
) : ClipboardBackend {
    @Volatile private var permDegraded = false

    override fun get(): ClipboardBackend.ReadOutcome {
        if (permDegraded) return fallback.get()
        return when (val res = daemon.clipboardGet()) {
            is RpcResult.Ok ->
                when (val parsed = PrivilegedDaemonClient.parseClipboardOk(res.payload)) {
                    PrivilegedActions.ClipboardReadResult.Empty ->
                        ClipboardBackend.ReadOutcome.Empty
                    is PrivilegedActions.ClipboardReadResult.Text ->
                        ClipboardBackend.ReadOutcome.Text(parsed.text)
                    is PrivilegedActions.ClipboardReadResult.Other ->
                        ClipboardBackend.ReadOutcome.Other(parsed.description)
                    null -> fallback.get()
                }
            is RpcResult.Err ->
                when (res.code) {
                    PrivilegedActions.ERR_PERM -> {
                        permDegraded = true
                        fallback.get()
                    }
                    PrivilegedActions.ERR_NO_SERVICE,
                    PrivilegedActions.ERR_RUNTIME,
                    PrivilegedActions.ERR_UNSUPPORTED -> fallback.get()
                    else ->
                        ClipboardBackend.ReadOutcome.Error(
                            "读写剪贴板失败：${formatRpcError(res.code, res.detail)}",
                        )
                }
            RpcResult.Unavailable,
            RpcResult.Uncertain -> fallback.get()
        }
    }

    override fun set(text: String, sensitive: Boolean): ClipboardBackend.WriteOutcome {
        if (permDegraded) return fallback.set(text, sensitive)
        return when (val res = daemon.clipboardSet(text, sensitive)) {
            is RpcResult.Ok -> ClipboardBackend.WriteOutcome.Done
            is RpcResult.Err ->
                when (res.code) {
                    PrivilegedActions.ERR_PERM -> {
                        permDegraded = true
                        fallback.set(text, sensitive)
                    }
                    PrivilegedActions.ERR_NO_SERVICE,
                    PrivilegedActions.ERR_RUNTIME,
                    PrivilegedActions.ERR_UNSUPPORTED -> fallback.set(text, sensitive)
                    else ->
                        ClipboardBackend.WriteOutcome.Error(
                            "读写剪贴板失败：${formatRpcError(res.code, res.detail)}",
                        )
                }
            RpcResult.Unavailable,
            RpcResult.Uncertain -> fallback.set(text, sensitive)
        }
    }

    private fun formatRpcError(code: String, detail: String): String =
        if (detail.isBlank()) code else "$code $detail"
}

/** 剪贴板：读，或者换成给定的文字。优先经懒加载的 `uid=2000` 特权守护完成，失败时回落 [ClipboardHelper] 一次性进程。 */
internal object ClipboardTools : PhoneToolGroup {
    override val tools: List<PhoneTool> =
        listOf(
            tool(
                "clipboard",
                { Strings.phoneToolClipboard() },
                "Read the phone's clipboard, or replace it with text. Works while Zeta and the apps are in the background, but Android refuses reads while the phone is locked. " +
                    "To paste into a field afterwards use press_key paste; for plain typing type_text is simpler.",
            ) {
                schema {
                    prop(
                        "text",
                        "string",
                        "New clipboard text (empty string clears it). Omit to read the clipboard.",
                    )
                }
            },
        )

    override fun call(call: CallContext, name: String, input: JsonObject): JsonObject {
        val context = call.context
        return callWith(input.str("text"), backendFor(context)) {
            context.getSystemService(KeyguardManager::class.java)?.isDeviceLocked == true
        }
    }

    internal fun callWith(
        text: String?,
        backend: ClipboardBackend,
        isDeviceLocked: () -> Boolean,
    ): JsonObject {
        if (text != null && text.length > MAX_WRITE) return toolFailure("最多写入 $MAX_WRITE 个字符")
        if (text != null) {
            return when (val res = backend.set(text)) {
                ClipboardBackend.WriteOutcome.Done ->
                    toolText(if (text.isEmpty()) "已清空剪贴板" else "已把 ${text.length} 个字符写入剪贴板")
                is ClipboardBackend.WriteOutcome.Error -> toolFailure(res.message)
            }
        }
        return when (val res = backend.get()) {
            // 锁屏时系统读剪贴板一律返回空
            ClipboardBackend.ReadOutcome.Empty ->
                if (isDeviceLocked()) {
                    toolFailure("手机锁着屏，系统不让读剪贴板（读出来总是空的）；解锁以后再读")
                } else {
                    toolText("剪贴板是空的")
                }
            is ClipboardBackend.ReadOutcome.Other -> toolText("剪贴板里不是文字：${res.description}")
            is ClipboardBackend.ReadOutcome.Text -> {
                val value = res.value
                if (value.length <= MAX_READ) toolText(value)
                else
                    toolText(
                        value.clipChars(MAX_READ) +
                            "\n…（剪贴板共 ${value.length} 个字符，只给了前 $MAX_READ 个）",
                    )
            }
            is ClipboardBackend.ReadOutcome.Error -> toolFailure(res.message)
        }
    }

    override fun title(name: String, input: JsonObject): String =
        when (val text = input.str("text")) {
            null -> Strings.phoneTitleReadClipboard()
            "" -> Strings.phoneTitleClearClipboard()
            else ->
                text
                    .lineSequence()
                    .firstOrNull { it.isNotBlank() }
                    ?.trim()
                    ?.let { Strings.phoneTitleWriteClipboardText(it.clipChars(16, "…")) }
                    ?: Strings.phoneTitleWriteClipboard()
        }

    /** 供 `type_text` 在无障碍无法直接写入中文（如 Compose/WebView/自定义框）时写入剪贴板并配合粘贴键输入。 */
    internal fun writeText(
        context: Context,
        text: String,
        sensitive: Boolean = false,
    ): Boolean = writeTextWith(text, backendFor(context), sensitive)

    internal fun writeTextWith(
        text: String,
        backend: ClipboardBackend,
        sensitive: Boolean = false,
    ): Boolean {
        if (text.length > MAX_WRITE) return false
        return backend.set(text, sensitive) is ClipboardBackend.WriteOutcome.Done
    }

    @Volatile private var cachedBackend: ClipboardBackend? = null

    private fun backendFor(context: Context): ClipboardBackend =
        cachedBackend
            ?: synchronized(this) {
                cachedBackend
                    ?: run {
                        val appCtx = context.applicationContext ?: context
                        DaemonFirstClipboardBackend(
                                daemon = PrivilegedDaemonClient.forContext(appCtx),
                                fallback =
                                    ClipboardHelperBackend { mode, stdin ->
                                        val result =
                                            RootExec.run(
                                                appProcess(
                                                    appCtx.applicationInfo.sourceDir,
                                                    HELPER,
                                                    listOf(mode),
                                                ),
                                                15_000,
                                                stdin ?: "",
                                            )
                                        result.stdout + result.stderr
                                    },
                            )
                            .also { cachedBackend = it }
                    }
            }

    private val HELPER = ClipboardHelper::class.java.name
    internal const val MAX_READ = 20_000
    internal const val MAX_WRITE = 100_000
}
