package com.dzshzx.zeta.core

import java.io.ByteArrayInputStream
import java.io.File
import java.nio.file.Files
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

class LinuxTransfersTest {
    @get:Rule val dirRule = TestDir("zeta-transfers")
    private val dir: File
        get() = dirRule.file

    private class Run(val code: Int, val stdout: String)

    private fun import(
        target: File,
        name: String,
        content: String,
        temp: String = ".zeta-import-test",
    ): Run {
        val dot = name.lastIndexOf('.')
        val stem = if (dot > 0) name.substring(0, dot) else name
        val extension = if (dot > 0) name.substring(dot) else ""
        val process =
            ProcessBuilder(
                    "bash",
                    "-c",
                    LinuxTransfers.ImportScript,
                    "zeta-import",
                    target.path,
                    name,
                    stem,
                    extension,
                    temp,
                )
                .start()
        val result = RootExec.capture(process, content.toByteArray(), 15_000)
        return Run(result.exitCode, result.stdout.trim())
    }

    private fun leftovers(target: File) =
        target.list().orEmpty().filter { it.startsWith(".zeta-import-") }

    @Test
    fun importNeverOverwritesAndNamesTheCopy() {
        val target = File(dir, "in").apply { mkdirs() }
        assertEquals("a.txt", import(target, "a.txt", "one").stdout)
        assertEquals("a (1).txt", import(target, "a.txt", "two").stdout)
        assertEquals("a (2).txt", import(target, "a.txt", "three").stdout)
        assertEquals("one", File(target, "a.txt").readText())
        assertEquals("two", File(target, "a (1).txt").readText())
        assertEquals("three", File(target, "a (2).txt").readText())
        Files.createSymbolicLink(File(target, "notes").toPath(), File(target, "gone").toPath())
        assertEquals("notes (1)", import(target, "notes", "x").stdout)
        assertTrue(Files.isSymbolicLink(File(target, "notes").toPath()))
        assertEquals(emptyList<String>(), leftovers(target))
    }

    @Test
    fun importFailuresHaveTheirExitCodesAndLeaveNoTempFile() {
        val run = import(File(dir, "nope"), "a.txt", "x")
        assertEquals("进不去目录", 3, run.code)

        val readOnly = File(dir, "ro").apply { mkdirs() }
        readOnly.setWritable(false, false)
        try {
            assertEquals("目录写不进", 4, import(readOnly, "a.txt", "x").code)
        } finally {
            readOnly.setWritable(true, false)
        }
        assertEquals(emptyList<String>(), readOnly.list().orEmpty().toList())

        val target = File(dir, "in").apply { mkdirs() }
        assertEquals(5, import(target, "a.txt", "x", temp = "sub/.zeta-import-test").code)
        assertEquals(emptyList<String>(), target.list().orEmpty().toList())
    }

    @Test
    fun exportSkipsShellNoiseBeforeTheMarker() {
        val marker = "ZETA-EXPORT-12345678"
        val source = ByteArrayInputStream("motd\n$marker-not\n$marker\npayload\n".toByteArray())
        assertTrue(LinuxTransfers.skipPast(source, marker))
        assertEquals("payload\n", source.readBytes().decodeToString())

        assertFalse(
            "没有记号那一行时不当成文件内容",
            LinuxTransfers.skipPast(ByteArrayInputStream("motd\n".toByteArray()), marker),
        )
        assertFalse(
            "记号要单独成行",
            LinuxTransfers.skipPast(ByteArrayInputStream("x$marker\n".toByteArray()), marker),
        )
    }
}
