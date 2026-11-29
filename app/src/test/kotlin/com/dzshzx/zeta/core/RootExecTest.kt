package com.dzshzx.zeta.core

import java.util.concurrent.atomic.AtomicBoolean
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RootExecTest {
    @Test
    fun quoteHandlesSpecialCharacters() {
        assertEquals("''", RootExec.quote(""))
        assertEquals("'plain'", RootExec.quote("plain"))
        assertEquals("'it'\\''s'", RootExec.quote("it's"))
        assertEquals("'a \"b\" \$HOME\nc'", RootExec.quote("a \"b\" \$HOME\nc"))
    }

    /** 纯 Android root 脚本只找 BusyBox，不触发 Debian 磁盘镜像挂载。 */
    @Test
    fun pureAndroidScriptsNeverMountDebianImage() {
        val script = RootExec.busyboxScript("echo \"\$2\"", "hello 'world'")
        assertTrue(script, script.startsWith(RootExec.FIND_BUSYBOX))
        assertFalse(script, script.contains(LinuxEnv.MOUNT_IMAGE))
        assertFalse(script, script.contains(LinuxEnv.OWN_IMAGE))
        assertFalse(script, script.contains(LinuxEnv.IMAGE_SCRIPT))
        assertTrue(
            script,
            script.contains("exec \"\$BB\" nsenter -t 1 -m -- \"\$BB\" sh -c 'echo \"\$2\"'"),
        )
        assertTrue(script, script.endsWith(" zeta-root \"\$BB\" 'hello '\\''world'\\'''"))

        val killScript = RootExec.killTreeScript(12345)
        assertTrue(killScript, killScript.startsWith(RootExec.FIND_BUSYBOX))
        assertFalse(killScript, killScript.contains(LinuxEnv.MOUNT_IMAGE))
        assertFalse(killScript, killScript.contains(LinuxEnv.OWN_IMAGE))
        assertFalse(killScript, killScript.contains(LinuxEnv.IMAGE_SCRIPT))
        assertTrue(killScript, killScript.endsWith("kt 12345"))
    }

    @Test
    fun captureCapturesStdoutStderrAndStdin() {
        val process = ProcessBuilder("sh", "-c", "cat; echo 'err-line' >&2; exit 7").start()
        val result =
            RootExec.capture(
                process,
                stdin = "hello\nworld\n".toByteArray(),
                timeoutMs = 5_000,
                onTimeout = Process::destroyForcibly,
            )
        assertEquals(7, result.exitCode)
        assertEquals("hello\nworld\n", result.stdout)
        assertEquals("err-line\n", result.stderr)
        assertFalse(result.timedOut)
    }

    @Test
    fun captureBytesPreservesBinaryStdout() {
        val process = ProcessBuilder("sh", "-c", "printf '\\000\\001\\377\\376'").start()
        val result =
            RootExec.captureBytes(
                process,
                stdin = null,
                timeoutMs = 5_000,
                onTimeout = Process::destroyForcibly,
            )
        assertEquals(0, result.exitCode)
        assertArrayEquals(byteArrayOf(0, 1, -1, -2), result.stdout)
        assertEquals("", result.stderr)
        assertFalse(result.timedOut)
    }

    @Test
    fun captureMarksTimeoutAndInvokesCallback() {
        val killed = AtomicBoolean(false)
        val process = ProcessBuilder("sh", "-c", "exec sleep 60").start()
        val result =
            RootExec.capture(
                process,
                stdin = null,
                timeoutMs = 100,
                onTimeout = {
                    killed.set(true)
                    it.destroyForcibly()
                },
            )
        assertTrue(killed.get())
        assertTrue(result.timedOut)
        assertEquals(-1, result.exitCode)
        assertEquals(CommandResult.TIMEOUT, result.stderr)
    }

    @Test
    fun runAndHasRootRespectNoRootTestStub() {
        // 单元测试的 PATH 里的 su 总是失败（app/src/test/no-root/su）
        val result = RootExec.run("id -u", 10_000)
        assertEquals(1, result.exitCode)
        assertTrue(result.stderr, "no root" in result.stderr)
        assertFalse(result.timedOut)
        assertFalse(RootExec.hasRoot())
    }
}
