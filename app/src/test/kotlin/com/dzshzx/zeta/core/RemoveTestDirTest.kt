package com.dzshzx.zeta.core

import java.io.File
import org.junit.After
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.Description
import org.junit.runners.model.Statement

class RemoveTestDirTest {
    @get:Rule val dirRule = TestDir("zeta-remove")
    @get:Rule val elsewhereRule = TestDir("zeta-remove-elsewhere")
    private val dir: File
        get() = dirRule.file

    private val elsewhere: File
        get() = elsewhereRule.file

    private val started = ArrayList<Process>()

    @Before
    fun setUp() {
        TestDeps.require("Linux 的 /proc", File("/proc/self/environ").exists())
    }

    @After
    fun tearDown() {
        started.forEach { it.destroyForcibly() }
    }

    private fun start(builder: ProcessBuilder): Process = builder.start().also { started += it }

    @Test
    fun processesWithThisHomeAndTheirChildrenEndBeforeTheDirectoryGoes() {
        val parent =
            start(
                HostTesting.builder(
                    dir,
                    listOf(
                        "bash",
                        "-c",
                        "sleep 1000 & echo \$!; while :; do mkdir -p \"\$HOME/a/b\"; rm -rf \"\$HOME/a\"; done",
                    ),
                ),
            )
        val child = parent.inputStream.bufferedReader().readLine().trim().toInt()
        assertTrue(HostTesting.alive(child))

        removeTestDir(dir)

        assertFalse("父进程还在", HostTesting.alive(parent.pid().toInt()))
        assertFalse("后台的子进程还在", HostTesting.alive(child))
        assertFalse(dir.exists())
    }

    @Test
    fun aProcessWorkingInsideTheDirectoryEndsToo() {
        val inside = File(dir, "work").apply { mkdirs() }
        val process =
            start(
                ProcessBuilder("sleep", "1000").directory(inside).apply {
                    environment()["HOME"] = elsewhere.path
                },
            )

        removeTestDir(dir)

        assertFalse(HostTesting.alive(process.pid().toInt()))
        assertFalse(dir.exists())
    }

    @Test
    fun aProcessWithAnotherVariablePointingInsideEndsToo() {
        val process =
            start(
                HostTesting.builder(
                    elsewhere,
                    listOf("sleep", "1000"),
                    mapOf("ZETA_CORE_DIR" to File(dir, "core").path),
                ),
            )

        removeTestDir(dir)

        assertFalse(HostTesting.alive(process.pid().toInt()))
        assertFalse(dir.exists())
    }

    @Test
    fun otherProcessesAreLeftAlone() {
        val other = start(HostTesting.builder(elsewhere, listOf("sleep", "1000")))

        removeTestDir(dir)

        assertTrue(HostTesting.alive(other.pid().toInt()))
        assertFalse(dir.exists())
    }

    @Test
    fun ruleCleansUpEvenWhenSkippedByAssumeTrue() {
        val rule = TestDir("zeta-rule-skip")
        var created: File? = null
        val statement =
            rule.apply(
                object : Statement() {
                    override fun evaluate() {
                        created = rule.file
                        assertTrue(rule.file.isDirectory)
                        assumeTrue("模拟条件跳过", false)
                    }
                },
                Description.createTestDescription(javaClass, "skip"),
            )
        runCatching { statement.evaluate() }
        assertTrue("Rule 应该已创建临时目录", created != null)
        assertFalse("assumeTrue 跳过后 Rule 仍应删掉临时目录", created!!.exists())
    }

    @Test
    fun withTestDirRemovesDirectoryAndStopsProcesses() {
        var created: File? = null
        var pid = -1
        withTestDir("zeta-with") { tmp ->
            created = tmp
            val proc = start(HostTesting.builder(tmp, listOf("sleep", "1000")))
            pid = proc.pid().toInt()
            assertTrue(HostTesting.alive(pid))
        }
        assertFalse(HostTesting.alive(pid))
        assertFalse(created!!.exists())
    }
}
