package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.net.Uri
import android.os.Build
import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.diag.DiagBundle
import com.dzshzx.zeta.core.diag.DiagCore
import com.dzshzx.zeta.core.diag.DiagEntries
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagScripts
import com.dzshzx.zeta.core.diag.LinuxProbe
import com.dzshzx.zeta.core.diag.LogFile
import com.dzshzx.zeta.core.environment
import com.dzshzx.zeta.core.exitsWithin
import com.dzshzx.zeta.core.openCore
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.AccessibilityGuard
import java.time.ZoneId
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope

/** 诊断页上的一行：名字和值。 */
internal data class InfoLine(val label: String, val value: String)

/** 诊断页和诊断包要的数据：环境信息、权限状态、所选设备的核心日志（`diag.*`）、本应用的 logcat。在后台线程调用。 */
internal object Diagnostics {
    /** 进手机本机 Debian 环境查程序版本号；环境不可用时返回 null。 */
    fun probe(hub: ConversationHub): LinuxProbe? {
        val config = hub.settings.env ?: return null
        if (hub.environment.setup != SetupState.Ready) return null
        val result = runCatching {
            LinuxEnv.run(
                config,
                "bash -c " + LinuxEnv.quote(DiagScripts.PROBE) + " zeta-diag",
                timeoutMs = 45_000,
            )
        }
            .getOrNull()
        if (result == null || result.exitCode != 0) return null
        return DiagScripts.parseProbe(result.stdout)
    }

    /** 诊断页可供切换查看日志的设备列表（本机 + 全部已配置的远程主机）。 */
    fun logBackends(hub: ConversationHub): List<String> =
        listOf(Backends.LOCAL) + hub.settings.remoteHosts.map { it.id }

    /** 诊断页默认选中哪台设备看日志：优先当前在用且可用的设备，否则第一台可用设备，否则当前设备。 */
    fun defaultLogBackend(hub: ConversationHub): String {
        if (hub.usable(hub.backend)) return hub.backend
        return logBackends(hub).firstOrNull { hub.usable(it) } ?: hub.backend
    }

    /** 经核心 `diag.files` 列出设备 [backend] 的可看日志文件。 */
    fun files(hub: ConversationHub, backend: String): Result<List<LogFile>> {
        if (!hub.usable(backend)) {
            return Result.failure(
                IllegalStateException(hub.unavailable(backend) ?: Strings.diagLinuxUnavailable()),
            )
        }
        return runCatching { DiagCore.files(hub, backend) }
    }

    /** 经核心 `diag.tail` 读取设备 [backend] 上日志文件的最后 [DiagScripts.TAIL_BYTES] 字节（已脱敏）。 */
    fun tail(hub: ConversationHub, backend: String, file: LogFile): String? = runCatching {
        DiagCore.tail(hub, backend, file.path, redact = true)?.text
    }
        .getOrNull()

    /** 本进程的 logcat：`logcat -d` 按本进程的 pid 过滤，外加 crash 缓冲区（应用只读得到自己的）。 不用 `logcat -c`，不清别人的日志。 */
    fun logcat(): String {
        val pid = android.os.Process.myPid()
        fun dump(vararg args: String): String = runCatching {
            val process = ProcessBuilder(listOf("logcat") + args).redirectErrorStream(true).start()
            process.outputStream.close()
            val text = StringBuilder()
            val reader = Thread {
                runCatching { text.append(process.inputStream.bufferedReader().readText()) }
            }
                .apply { start() }
            if (!process.exitsWithin(15_000)) process.destroy()
            reader.join(2_000)
            text.toString()
        }
            .getOrElse { "（读不出来：${it.message}）" }
        return "===== logcat -d --pid=$pid =====\n" +
            dump("-d", "-v", "threadtime", "--pid=$pid", "-t", "5000") +
            "\n===== logcat -d -b crash =====\n" +
            dump("-d", "-v", "threadtime", "-b", "crash", "-t", "500")
    }

    /** 环境信息。[probe] 还没查完时是 null，[probing] 表示正在查。 */
    fun environment(
        context: Context,
        hub: ConversationHub,
        probe: LinuxProbe?,
        probing: Boolean,
    ): List<InfoLine> {
        val env = hub.settings.env
        val pending = if (probing) Strings.commonQuerying() else Strings.commonUnknown()
        return listOf(
            InfoLine(
                Strings.diagEnvZetaVersion(),
                Strings.diagEnvVersionValue(
                    BuildConfig.VERSION_NAME,
                    BuildConfig.VERSION_CODE.toString(),
                ),
            ),
            InfoLine(
                Strings.diagEnvPackage(),
                if (AppVariant.current.isDev) Strings.diagEnvDevBuild(context.packageName)
                else context.packageName,
            ),
            InfoLine(
                "Android",
                Strings.diagEnvAndroidValue(
                    Build.VERSION.RELEASE,
                    Build.VERSION.SDK_INT.toString(),
                    Build.MANUFACTURER,
                    Build.MODEL,
                ),
            ),
            InfoLine(Strings.diagEnvSystemVersion(), Build.DISPLAY),
            InfoLine(
                "Root",
                when (hub.environment.setup) {
                    SetupState.Checking -> Strings.commonChecking()
                    SetupState.NoRoot -> Strings.diagEnvRootDenied()
                    else -> Strings.settingsPermGranted()
                },
            ),
            InfoLine(Strings.diagEnvDebianPath(), env?.rootfs ?: Strings.diagEnvNotConfigured()),
            InfoLine(
                Strings.diagEnvLinuxUser(),
                env?.let { Strings.diagEnvLinuxUserValue(it.user, it.uid.toString(), it.home) }
                    ?: Strings.diagEnvNotConfigured(),
            ),
            InfoLine(
                Strings.diagEnvDebianVersion(),
                probe?.debian?.ifEmpty { Strings.commonUnknown() } ?: pending,
            ),
            InfoLine(
                "Claude Code",
                probe?.claude?.ifEmpty { Strings.diagEnvNotInstalled() } ?: pending,
            ),
            InfoLine(
                "Antigravity CLI",
                probe?.agy?.ifEmpty { Strings.diagEnvNotInstalled() } ?: pending,
            ),
            InfoLine("Node", probe?.node?.ifEmpty { Strings.diagEnvNotInstalled() } ?: pending),
            // 不自动打开：服务被系统拿掉时只记一笔。在守：服务开过；没在守：服务没开过，或在 Zeta 里关了
            InfoLine(
                Strings.diagEnvA11yGuard(),
                (if (AccessibilityGuard.autoRestore(context)) Strings.diagEnvA11yAutoOn()
                else Strings.diagEnvA11yAutoOff()) +
                    " · " +
                    if (AccessibilityGuard.armed(context)) Strings.diagEnvA11yArmed()
                    else Strings.diagEnvA11yUnarmed(),
            ),
        )
    }

    /** 权限健康页那几项的当前状态。 */
    fun permissions(
        context: Context,
        hub: ConversationHub,
        snapshot: PermissionSnapshot?,
    ): List<PermissionItem> = PermissionHealth.items(snapshot, hub)

    /**
     * 导出诊断包：环境与权限、运行日志、本应用的 logcat、所选设备通过核心 `diag.*` 取回的日志文件（各取最后 64 KB）， 脱敏后打成一个 zip 写进
     * [uri]。返回包里的文件数；失败抛异常。
     */
    suspend fun export(
        context: Context,
        hub: ConversationHub,
        uri: Uri,
        backend: String = defaultLogBackend(hub),
        knownProbe: LinuxProbe? = null,
        knownFiles: List<LogFile>? = null,
    ): Int = coroutineScope {
        val logcat = async(Dispatchers.IO) { logcat() }
        val zone = ZoneId.systemDefault()
        val probe = knownProbe ?: probe(hub)
        val logFiles = knownFiles ?: files(hub, backend).getOrNull()
        val snapshot = runCatching {
            PermissionHealth.snapshot(context.applicationContext)
        }
            .getOrNull()
        val info = buildExportInfo(context, hub, backend, probe, logFiles != null, snapshot, zone)
        val log = DiagLog.entries().joinToString("\n") { DiagEntries.format(it, zone) }
        val tails = logFiles?.let { tails(hub, backend, it) }.orEmpty()
        val files = DiagBundle.files(info, log, logcat.await(), tails)
        val stream =
            context.contentResolver.openOutputStream(uri, "wt")
                ?: error(Strings.diagExportOpenFailed())
        ZipOutputStream(stream.buffered()).use { zip ->
            for ((name, text) in files) {
                zip.putNextEntry(ZipEntry(name))
                zip.write(text.toByteArray(Charsets.UTF_8))
                zip.closeEntry()
            }
        }
        files.size
    }

    private fun buildExportInfo(
        context: Context,
        hub: ConversationHub,
        backend: String,
        probe: LinuxProbe?,
        hasRemoteLogs: Boolean,
        snapshot: PermissionSnapshot?,
        zone: ZoneId,
    ): String = buildString {
        append("Zeta 诊断包\n导出时间：")
            .append(DateTimeFormatter.ISO_OFFSET_DATE_TIME.format(ZonedDateTime.now(zone)))
            .append("\n日志设备：")
            .append(hub.backendName(backend))
            .append("\n\n[环境]\n")
        environment(context, hub, probe, probing = false).forEach {
            append(it.label).append("：").append(it.value).append('\n')
        }
        if (hub.settings.remoteHosts.isNotEmpty()) {
            append("\n[远程设备]\n")
            hub.settings.remoteHosts.forEach { host ->
                val state = if (host.connected) "已连接" else "已断开"
                append(host.name)
                    .append("：")
                    .append(host.target)
                    .append(" · ")
                    .append(host.via.key)
                    .append(" · ")
                    .append(state)
                    .append('\n')
            }
        }
        append("\n[权限]\n")
        // 只写状态，不写说明：说明里有账号邮箱之类不必带出去的东西
        permissions(context, hub, snapshot).forEach { item ->
            append(item.title).append("：").append(item.value).append('\n')
        }
        if (!hasRemoteLogs) {
            append("\n（无法读取设备「").append(hub.backendName(backend)).append("」上的核心日志）\n")
        }
    }

    /** 经核心 `diag.tail` 批量取回这些文件的尾部：有现成 serve 连接就复用，否则只建一条临时连接依次读完再关。 */
    private fun tails(
        hub: ConversationHub,
        backend: String,
        files: List<LogFile>,
    ): Map<LogFile, String> {
        if (files.isEmpty() || !hub.usable(backend)) return emptyMap()
        val existing = hub.sessionList.connection(backend)
        if (existing != null) return readTailsWith(existing, files)
        val serve = runCatching { hub.openCore(backend) }.getOrNull() ?: return emptyMap()
        return try {
            readTailsWith(serve, files)
        } finally {
            serve.close()
        }
    }

    private fun readTailsWith(
        serve: com.dzshzx.zeta.core.HelperServe,
        files: List<LogFile>,
    ): Map<LogFile, String> {
        val out = LinkedHashMap<LogFile, String>(files.size)
        for (file in files) {
            val text =
                runCatching { DiagCore.tail(serve, file.path, redact = true)?.text }.getOrNull()
                    ?: continue
            out[file] = text
        }
        return out
    }
}
