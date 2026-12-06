package com.dzshzx.zeta.core.diag

import android.content.Context
import android.net.Uri
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.EnvController
import com.dzshzx.zeta.core.LinuxEnv
import com.dzshzx.zeta.core.PermissionHealthCore
import com.dzshzx.zeta.core.PermissionSnapshot
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.exitsWithin
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.Strings
import java.io.OutputStream
import java.time.ZoneId
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope

/** 诊断报告里的一行键值。 */
data class DiagLine(val label: String, val value: String)

/** 诊断采集与打包的核心编排：本机 Debian 探测、核心日志拉取、logcat 采集、报告拼装与 zip 打包。 */
object DiagnosticsCore {
    /** 进手机本机 Debian 环境查程序版本号；环境不可用时返回 null。 */
    fun probe(settings: Settings, environment: EnvController): LinuxProbe? {
        val config = settings.env ?: return null
        if (environment.setup != SetupState.Ready) return null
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
    fun logBackends(deviceSettings: DeviceSettingsStore): List<String> =
        listOf(Backends.LOCAL) + deviceSettings.remoteHosts.map { it.id }

    /** 诊断页默认选中哪台设备看日志：优先当前在用且可用的设备，否则第一台可用设备，否则当前设备。 */
    fun defaultLogBackend(deviceSettings: DeviceSettingsStore): String {
        if (deviceSettings.usable(deviceSettings.backend)) return deviceSettings.backend
        return logBackends(deviceSettings).firstOrNull { deviceSettings.usable(it) }
            ?: deviceSettings.backend
    }

    /** 经核心 `diag.files` 列出设备 [backend] 的可看日志文件。 */
    fun files(
        deviceSettings: DeviceSettingsStore,
        bridge: HubBridge?,
        backend: String,
    ): Result<List<LogFile>> {
        if (!deviceSettings.usable(backend) || bridge == null) {
            return Result.failure(
                IllegalStateException(
                    deviceSettings.unavailable(backend) ?: Strings.diagLinuxUnavailable(),
                ),
            )
        }
        return runCatching { DiagCore.files(bridge, backend) }
    }

    /** 经核心 `diag.tail` 读取设备 [backend] 上日志文件的最后 [DiagScripts.TAIL_BYTES] 字节（已脱敏）。 */
    fun tail(bridge: HubBridge?, backend: String, file: LogFile): String? = runCatching {
        bridge?.let { DiagCore.tail(it, backend, file.path, redact = true)?.text }
    }
        .getOrNull()

    /** 经核心 `diag.tail` 批量取回这些文件的尾部（由 `zeta-hub` 复用长连接转发）。 */
    fun tails(
        deviceSettings: DeviceSettingsStore,
        bridge: HubBridge?,
        backend: String,
        files: List<LogFile>,
    ): Map<LogFile, String> {
        if (!deviceSettings.usable(backend) || bridge == null) return emptyMap()
        return files.mapNotNull { file -> tail(bridge, backend, file)?.let { file to it } }.toMap()
    }

    /** 本进程的 logcat：`logcat -d` 按本进程的 pid 过滤，外加 crash 缓冲区（应用只读得到自己的）。 */
    fun logcat(): String {
        val pid = android.os.Process.myPid()
        return "===== logcat -d --pid=$pid =====\n" +
            dumpLogcat("-d", "-v", "threadtime", "--pid=$pid", "-t", "5000") +
            "\n===== logcat -d -b crash =====\n" +
            dumpLogcat("-d", "-v", "threadtime", "-b", "crash", "-t", "500")
    }

    private fun dumpLogcat(vararg args: String): String = runCatching {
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

    /** 组装诊断包内的 `info.txt` 正文（纯 JVM 可测）。 */
    fun buildExportInfo(
        backendName: String,
        envLines: List<DiagLine>,
        remoteHosts: List<RemoteHost>,
        permLines: List<DiagLine>,
        hasRemoteLogs: Boolean,
        zone: ZoneId,
        now: ZonedDateTime = ZonedDateTime.now(zone),
    ): String = buildString {
        append("Zeta 诊断包\n导出时间：")
            .append(DateTimeFormatter.ISO_OFFSET_DATE_TIME.format(now))
            .append("\n日志设备：")
            .append(backendName)
            .append("\n\n[环境]\n")
        envLines.forEach { append(it.label).append("：").append(it.value).append('\n') }
        if (remoteHosts.isNotEmpty()) {
            append("\n[远程设备]\n")
            remoteHosts.forEach { host ->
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
        permLines.forEach { append(it.label).append("：").append(it.value).append('\n') }
        if (!hasRemoteLogs) {
            append("\n（无法读取设备「").append(backendName).append("」上的核心日志）\n")
        }
    }

    /** 把脱敏后的诊断文件映射写成 zip 到 [output]，返回包内文件数。 */
    fun writeZip(output: OutputStream, files: Map<String, String>): Int {
        ZipOutputStream(output.buffered()).use { zip ->
            for ((name, text) in files) {
                zip.putNextEntry(ZipEntry(name))
                zip.write(text.toByteArray(Charsets.UTF_8))
                zip.closeEntry()
            }
        }
        return files.size
    }

    /**
     * 导出诊断包：环境与权限、运行日志、`zeta-hub` 子进程退出记录、本应用的 logcat、所选设备通过核心 `diag.*` 取回的日志文件（各取最后 64 KB），
     * 脱敏后打成一个 zip 写进 [uri]。返回包里的文件数；失败抛异常。
     */
    suspend fun export(
        context: Context,
        settings: Settings,
        deviceSettings: DeviceSettingsStore,
        environment: EnvController,
        bridge: HubBridge?,
        uri: Uri,
        backend: String = defaultLogBackend(deviceSettings),
        knownProbe: LinuxProbe? = null,
        knownFiles: List<LogFile>? = null,
        envLines: (LinuxProbe?) -> List<DiagLine>,
        permLines: (PermissionSnapshot?) -> List<DiagLine>,
    ): Int = coroutineScope {
        val logcat = async(Dispatchers.IO) { logcat() }
        val zone = ZoneId.systemDefault()
        val probe = knownProbe ?: probe(settings, environment)
        val logFiles = knownFiles ?: files(deviceSettings, bridge, backend).getOrNull()
        val snapshot = runCatching {
            PermissionHealthCore.snapshot(context.applicationContext)
        }
            .getOrNull()
        val info =
            buildExportInfo(
                backendName = deviceSettings.backendName(backend),
                envLines = envLines(probe),
                remoteHosts = deviceSettings.remoteHosts,
                permLines = permLines(snapshot),
                hasRemoteLogs = logFiles != null,
                zone = zone,
            )
        val log = DiagLog.entries().joinToString("\n") { DiagEntries.format(it, zone) }
        val tails = logFiles?.let { tails(deviceSettings, bridge, backend, it) }.orEmpty()
        val exitText =
            HubExits.exportText(HubExitLog.shared.snapshot(), zone, HubExitLog.shared.running())
        val files = DiagBundle.files(info, log, logcat.await(), tails, exitText)
        val stream =
            context.contentResolver.openOutputStream(uri, "wt")
                ?: error(Strings.diagExportOpenFailed())
        writeZip(stream, files)
    }
}
