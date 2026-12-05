package com.dzshzx.zeta.core.diag

import com.dzshzx.zeta.core.RemoteHost
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.time.ZoneOffset
import java.time.ZonedDateTime
import java.util.zip.ZipInputStream
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 纯 JVM 单元测试：验证 `DiagnosticsCore` 的诊断报告组装与 zip 打包。 */
class DiagnosticsCoreTest {
    @Test
    fun buildExportInfoFormatsEnvironmentRemoteHostsPermissionsAndMissingLogsNotice() {
        val fixedNow = ZonedDateTime.of(2026, 12, 5, 10, 0, 0, 0, ZoneOffset.ofHours(8))
        val text =
            DiagnosticsCore.buildExportInfo(
                backendName = "本机",
                envLines = listOf(DiagLine("Zeta 版本", "0.5.0")),
                remoteHosts =
                    listOf(
                        RemoteHost(
                            id = "h1",
                            customName = "工作站",
                            target = "dev@host",
                            home = "/home/dev",
                            defaultCwd = "/home/dev",
                            via = RemoteHost.Via.Direct,
                            connected = true,
                        ),
                    ),
                permLines = listOf(DiagLine("Root", "已授予")),
                hasRemoteLogs = false,
                zone = ZoneOffset.ofHours(8),
                now = fixedNow,
            )
        assertTrue(text.contains("2026-12-05T10:00:00+08:00"))
        assertTrue(text.contains("Zeta 版本：0.5.0"))
        assertTrue(text.contains("工作站：dev@host · direct · 已连接"))
        assertTrue(text.contains("Root：已授予"))
        assertTrue(text.contains("无法读取设备「本机」上的核心日志"))
    }

    @Test
    fun writeZipPackagesAllEntriesAndReturnsCount() {
        val out = ByteArrayOutputStream()
        val count =
            DiagnosticsCore.writeZip(
                out,
                linkedMapOf("info.txt" to "hello", "log.txt" to "world"),
            )
        assertEquals(2, count)
        val entries = LinkedHashMap<String, String>()
        ZipInputStream(ByteArrayInputStream(out.toByteArray())).use { zip ->
            var entry = zip.nextEntry
            while (entry != null) {
                entries[entry.name] = zip.readBytes().toString(Charsets.UTF_8)
                entry = zip.nextEntry
            }
        }
        assertEquals(mapOf("info.txt" to "hello", "log.txt" to "world"), entries)
    }
}
