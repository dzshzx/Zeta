package com.dzshzx.zeta.core.diag

import com.dzshzx.zeta.core.TestDeps
import com.dzshzx.zeta.core.withTestDir
import java.io.File
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class DiagScriptsTest {
    private val home = "/home/someone"

    @Test
    fun probeOutputIsParsed() {
        val out =
            """
            claude=2.1.330 (Claude Code)
            agy=0.4.2 (Antigravity CLI)
            node=v22.11.0
            debian=13.1
            noise
            """
                .trimIndent()
        val probe = DiagScripts.parseProbe(out)
        assertEquals("2.1.330", probe.claude)
        assertEquals("0.4.2", probe.agy)
        assertEquals("22.11.0", probe.node)
        assertEquals("13.1", probe.debian)
    }

    @Test
    fun emptyProbe() {
        val probe = DiagScripts.parseProbe("claude=\nagy=\nnode=\ndebian=\n")
        assertEquals("", probe.claude)
        assertEquals("", probe.agy)
        assertEquals("", probe.node)
        assertEquals("", probe.debian)
    }

    @Test
    fun coreDiagFilesAreParsedAndSorted() {
        val json =
            Json.parseToJsonElement(
                """
                {
                  "files": [
                    {"kind": "finished", "path": "$home/.cache/zeta-dev/stderr/20261119-095820-k0.log", "size": 100, "modified": 1795053500500},
                    {"kind": "finished", "path": "$home/.cache/zeta-dev/stderr/20261119-095950-k2.log", "size": 300, "modified": 1795053590250},
                    {"kind": "running", "path": "$home/.cache/zeta-dev/hosts/k1/err.log", "size": 2048, "modified": 1795053600000, "title": "修一下 bug"},
                    {"kind": "debug", "path": "$home/.claude/debug/abc.txt", "size": 70000, "modified": 1795053000000, "harness": "claude"},
                    {"kind": "debug", "path": "$home/.gemini/antigravity-cli/log/run.log", "size": 512, "modified": 1795053100000, "harness": "agy"},
                    {"kind": "weird", "path": "/x", "size": 1, "modified": 1},
                    {"kind": "debug", "path": "relative/bad.log", "size": 1, "modified": 1}
                  ]
                }
                """
                    .trimIndent(),
            )
        val files = DiagCore.parseFiles(json)
        assertEquals(
            listOf(
                LogKind.Running,
                LogKind.Finished,
                LogKind.Finished,
                LogKind.Debug,
                LogKind.Debug,
            ),
            files.map { it.kind },
        )
        assertEquals("修一下 bug", files.first().title)
        assertEquals(
            listOf("20261119-095950-k2.log", "20261119-095820-k0.log"),
            files.filter { it.kind == LogKind.Finished }.map { it.name },
        )
        // agy 日志与 claude 调试日志同属 debug 类别，按修改时间倒序排列
        assertEquals(
            listOf("run.log", "abc.txt"),
            files.filter { it.kind == LogKind.Debug }.map { it.name },
        )
        // 属于哪种工具照核心给的
        assertEquals(
            listOf("agy", "claude"),
            files.filter { it.kind == LogKind.Debug }.map { it.harness },
        )
        assertEquals("", files.first().harness)
    }

    @Test
    fun coreDiagTailIsParsed() {
        val json =
            Json.parseToJsonElement(
                """{"text":"line1\nline2","size":80000,"truncated":true}""",
            )
        assertEquals(DiagTail("line1\nline2", 80000L, true), DiagCore.parseTail(json))
        assertNull(DiagCore.parseTail(null))
    }

    @Test
    fun bundleIsRedactedAndNamed() {
        val running =
            LogFile(LogKind.Running, "$home/.cache/zeta-dev/hosts/k1/err.log", 10, 0, "标题")
        val finished =
            LogFile(LogKind.Finished, "$home/.cache/zeta-dev/stderr/20261119-k0.log", 100_000, 0)
        val agyStderr =
            LogFile(
                LogKind.Finished,
                "$home/.cache/zeta-dev/stderr/20261119-agy.log",
                10,
                0,
                harness = "agy",
            )
        val debug = LogFile(LogKind.Debug, "$home/.claude/debug/a b.txt", 10, 0, harness = "claude")
        val agy =
            LogFile(
                LogKind.Debug,
                "$home/.gemini/antigravity-cli/log/session.log",
                10,
                0,
                harness = "agy",
            )
        // 核心没给工具名的调试日志放在 debug/ 下
        val unknown = LogFile(LogKind.Debug, "$home/elsewhere/x.log", 10, 0)
        val files =
            DiagBundle.files(
                info = "Zeta 0.6.21",
                log = "export GH_TOKEN=fake-token-1",
                logcat = "Authorization: Bearer fake-token-2",
                tails =
                    mapOf(
                        running to "boom",
                        finished to "x",
                        agyStderr to "agy err",
                        debug to "{\"accessToken\":\"fake-token-3\"}",
                        agy to "agy ok",
                        unknown to "?",
                    ),
            )
        assertEquals(
            listOf(
                "info.txt",
                "zeta-log.txt",
                "logcat.txt",
                "stderr/running/k1.log",
                "stderr/20261119-k0.log",
                "agy-stderr/20261119-agy.log",
                "claude-debug/a_b.txt",
                "agy-debug/session.log",
                "debug/x.log",
            ),
            files.keys.toList(),
        )
        for ((name, text) in files) assertFalse("$name 里有没打码的", text.contains("fake-token"))
        assertTrue(
            files.getValue("stderr/20261119-k0.log").startsWith("# 原文件 100 KB，这里只有最后 64 KB"),
        )
        assertTrue(
            files.getValue("claude-debug/a_b.txt").startsWith("# $home/.claude/debug/a b.txt\n"),
        )
    }

    @Test
    fun duplicateNamesGetANumber() {
        val a = LogFile(LogKind.Debug, "$home/.claude/debug/a:b.txt", 1, 0, harness = "claude")
        val b = LogFile(LogKind.Debug, "$home/.claude/debug/a;b.txt", 1, 0, harness = "claude")
        assertEquals(
            listOf("claude-debug/a_b.txt", "claude-debug/a_b-2.txt"),
            DiagBundle.files("", "", "", mapOf(a to "1", b to "2")).keys.drop(3),
        )
    }

    /** 真跑一遍版本号探测脚本（临时 HOME，假的 claude 与 agy），核对脚本和解析对得上。 */
    @Test
    fun probeScriptRunsInBash() {
        TestDeps.require("Linux 的 bash", File("/proc/self/cmdline").exists())
        withTestDir("zeta-probe") { dir ->
            File(dir, "bin/claude").apply {
                parentFile!!.mkdirs()
                writeText("#!/bin/sh\necho '9.9.9 (Claude Code)'\n")
                setExecutable(true)
            }
            File(dir, "bin/agy").apply {
                writeText("#!/bin/sh\necho '1.2.3 (Antigravity CLI)'\n")
                setExecutable(true)
            }
            val builder = ProcessBuilder("bash", "-c", DiagScripts.PROBE).directory(dir)
            builder.environment().apply {
                put("HOME", dir.path)
                put("PATH", "${dir.path}/bin:" + System.getenv("PATH"))
            }
            val process = builder.start()
            val out = process.inputStream.bufferedReader().readText()
            assertTrue(process.waitFor(30, TimeUnit.SECONDS))
            val probe = DiagScripts.parseProbe(out)
            assertEquals("9.9.9", probe.claude)
            assertEquals("1.2.3", probe.agy)
        }
    }
}
