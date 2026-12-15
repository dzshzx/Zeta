package com.dzshzx.zeta.core

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class LinuxEnvTest {
    private val config =
        LinuxEnvConfig(LinuxEnv.OWN_ROOTFS, "dzshzx", 5000, 5000, "/home/dzshzx", "/home/dzshzx")
    private val bind = "mount -o bind ${LinuxEnv.WORKSPACE} \"\$R/workspace\""

    @Test
    fun workspaceIsZetasOwnDirectory() {
        val script = LinuxEnv.enterScript(config, "true")
        assertTrue(script, script.contains(bind))
        assertFalse(script, script.contains("/data/local/tmp/eta"))
        val enter = File("src/main/assets/zeta_enter.sh").readText()
        assertTrue(enter, enter.contains(bind))
        assertFalse(enter, enter.contains("/data/local/tmp/eta"))
    }

    @Test
    fun workspaceLivesOutsideTheEnvironment() {
        assertFalse(LinuxEnv.WORKSPACE.startsWith(LinuxEnv.OWN_BASE + "/"))
        assertFalse(LinuxEnv.WORKSPACE.startsWith(LinuxEnv.OWN_ROOTFS + "/"))
    }

    @Test
    fun debianScriptsIncludeMountImageBeforeNsenter() {
        val scripts =
            listOf(
                LinuxEnv.enterScript(config, "true"),
                LinuxEnv.androidScript("echo \"\$2\"", "arg"),
                LinuxEnv.androidScript(
                    "echo \"\$4\"",
                    "status",
                    LinuxEnv.OWN_BASE,
                    LinuxEnv.OWN_ROOTFS,
                ),
                LinuxEnv.detectScript(LinuxEnv.OWN_ROOTFS),
            )
        for (script in scripts) {
            assertTrue(script, script.startsWith(LinuxEnv.FIND_BUSYBOX_MOUNTED))
            assertTrue(
                script,
                script.indexOf(LinuxEnv.MOUNT_IMAGE) in 0 until script.indexOf("nsenter"),
            )
        }
    }

    /** 所有进 Debian 入口统一使用 slave 传播：子命名空间挂载不外泄到 Android，同时宿主卸载（如 OTA 卸载复用分区）可单向同步进来。 */
    @Test
    fun debianEntriesUseSlaveMountPropagation() {
        val entries =
            listOf(
                "LinuxEnv.enterScript" to LinuxEnv.enterScript(config, "true"),
                "zeta_enter.sh" to File("src/main/assets/zeta_enter.sh").readText(),
                "zeta_setup_android.sh" to File("src/main/assets/zeta_setup_android.sh").readText(),
            )
        for ((name, script) in entries) {
            assertTrue("$name 缺少 --propagation slave", script.contains("--propagation slave"))
            assertFalse(
                "$name 不应使用 --propagation private",
                script.contains("--propagation private"),
            )
        }
    }

    @Test
    fun setupStatusDistinguishesTheSelectedRootFromTheInstallerDirectory() {
        withTestDir("env-status") { dir ->
            val saved = dir.resolve("my root's files")
            fun status(vararg args: String): List<String> {
                val process =
                    ProcessBuilder(
                            "sh",
                            "src/main/assets/zeta_setup_android.sh",
                            "busybox",
                            "status",
                            dir.path,
                            *args,
                        )
                        .start()
                val lines = process.inputStream.bufferedReader().use { it.readLines() }
                assertEquals(0, process.waitFor())
                return lines
            }
            assertEquals(listOf("base=0"), status(saved.path))
            val bash = saved.resolve("bin/bash")
            bash.parentFile.mkdirs()
            bash.writeText("")
            assertTrue(bash.setExecutable(true))
            assertEquals(listOf("saved=1", "base=0"), status(saved.path))
            assertEquals(listOf("base=0"), status())
        }
    }

    @Test
    fun quoteDelegatesToRootExec() {
        assertEquals(RootExec.quote("it's ok"), LinuxEnv.quote("it's ok"))
    }
}
