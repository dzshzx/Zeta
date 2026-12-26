package com.dzshzx.zeta.core.update

import android.app.Application
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.content.pm.PackageInstaller
import android.provider.Settings
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.waitUntil
import com.dzshzx.zeta.i18n.Strings
import java.io.File
import java.util.concurrent.TimeUnit
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class UpdateInstallerTest {
    @get:Rule val dirRule = TestDir("zeta-installer")

    private val app: Application = ApplicationProvider.getApplicationContext()

    private val manifest =
        UpdateManifest(
            versionCode = 99999,
            versionName = "0.9.9",
            notes = "",
            apk = "Zeta-v0.9.9.apk",
            url = "https://example.com/Zeta-v0.9.9.apk",
            size = 16L,
            sha256 = "0".repeat(64),
        )

    private fun prepareInstalling(): AppUpdates =
        AppUpdates.get(app).apply {
            preview(true, UpdateState.Available(manifest, UpdateStep.Installing(root = false)))
        }

    @Test
    fun canRequestInstallsAndOpenPermissionDelegateToPackageManager() {
        val pm = shadowOf(app.packageManager)
        pm.setCanRequestPackageInstalls(false)
        assertFalse(UpdateInstaller.canRequestInstalls(app))

        pm.setCanRequestPackageInstalls(true)
        assertTrue(UpdateInstaller.canRequestInstalls(app))

        UpdateInstaller.openInstallPermission(app)
        val launched = shadowOf(app).nextStartedActivity
        assertNotNull(launched)
        assertEquals(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, launched.action)
        assertEquals("package:${app.packageName}", launched.dataString)
        assertTrue(launched.flags and Intent.FLAG_ACTIVITY_NEW_TASK != 0)
    }

    @Test
    fun installWithSessionWritesApkAndCommitsPackageInstallerSession() {
        val apk = File(dirRule.file, "test.apk").apply { writeBytes(ByteArray(32) { it.toByte() }) }
        val error = UpdateInstaller.installWithSession(app, apk)
        assertNull(error)

        val sessions = app.packageManager.packageInstaller.allSessions
        assertEquals(1, sessions.size)
        assertEquals(app.packageName, sessions.first().appPackageName)
    }

    @Test
    fun installAsRootReportsFailureWhenSuIsUnavailable() {
        val apk = File(dirRule.file, "root.apk").apply { writeBytes(byteArrayOf(1, 2, 3)) }
        val reason = UpdateInstaller.installAsRoot(apk, "${app.packageName}/.MainActivity", 0)
        assertEquals(Strings.updateInstallFailed("zeta unit test: no root"), reason)
    }

    @Test
    fun receiverOpensConfirmationIntentOnPendingUserAction() {
        val updates = prepareInstalling()
        val confirm = Intent("com.android.packageinstaller.CONFIRM")
        val broadcast =
            Intent(app, UpdateInstallReceiver::class.java)
                .putExtra(
                    PackageInstaller.EXTRA_STATUS,
                    PackageInstaller.STATUS_PENDING_USER_ACTION,
                )
                .putExtra(Intent.EXTRA_INTENT, confirm)

        UpdateInstallReceiver().onReceive(app, broadcast)

        val started = shadowOf(app).nextStartedActivity
        assertNotNull(started)
        assertEquals("com.android.packageinstaller.CONFIRM", started.action)
        assertTrue(started.flags and Intent.FLAG_ACTIVITY_NEW_TASK != 0)
        assertEquals(
            UpdateState.Available(manifest, UpdateStep.Installing(root = false)),
            updates.state,
        )
    }

    @Test
    fun receiverFailsWhenConfirmIntentIsMissingOrStartActivityThrows() {
        val updates = prepareInstalling()
        val missingConfirm =
            Intent(app, UpdateInstallReceiver::class.java)
                .putExtra(
                    PackageInstaller.EXTRA_STATUS,
                    PackageInstaller.STATUS_PENDING_USER_ACTION,
                )
        UpdateInstallReceiver().onReceive(app, missingConfirm)
        assertEquals(
            UpdateState.Available(manifest, UpdateStep.Failed(Strings.updateConfirmUnavailable())),
            updates.state,
        )

        prepareInstalling()
        val throwingContext =
            object : ContextWrapper(app) {
                override fun getApplicationContext(): Context = app

                override fun startActivity(intent: Intent?) {
                    throw SecurityException("blocked")
                }
            }
        val withConfirm =
            Intent(app, UpdateInstallReceiver::class.java)
                .putExtra(
                    PackageInstaller.EXTRA_STATUS,
                    PackageInstaller.STATUS_PENDING_USER_ACTION,
                )
                .putExtra(Intent.EXTRA_INTENT, Intent("com.android.packageinstaller.CONFIRM"))
        UpdateInstallReceiver().onReceive(throwingContext, withConfirm)
        assertEquals(
            UpdateState.Available(manifest, UpdateStep.Failed(Strings.updateConfirmUnavailable())),
            updates.state,
        )
    }

    @Test
    fun receiverHandlesAbortedFailureAndSuccessStatuses() {
        val updates = prepareInstalling()

        UpdateInstallReceiver()
            .onReceive(
                app,
                Intent()
                    .putExtra(
                        PackageInstaller.EXTRA_STATUS,
                        PackageInstaller.STATUS_FAILURE_ABORTED,
                    ),
            )
        assertEquals(UpdateState.Available(manifest, UpdateStep.Downloaded), updates.state)

        prepareInstalling()
        UpdateInstallReceiver()
            .onReceive(
                app,
                Intent()
                    .putExtra(
                        PackageInstaller.EXTRA_STATUS,
                        PackageInstaller.STATUS_FAILURE_CONFLICT,
                    )
                    .putExtra(PackageInstaller.EXTRA_STATUS_MESSAGE, "signature conflict"),
            )
        assertEquals(
            UpdateState.Available(
                manifest,
                UpdateStep.Failed(Strings.updateInstallFailed("signature conflict")),
            ),
            updates.state,
        )

        prepareInstalling()
        UpdateInstallReceiver()
            .onReceive(
                app,
                Intent()
                    .putExtra(
                        PackageInstaller.EXTRA_STATUS,
                        PackageInstaller.STATUS_FAILURE_INVALID,
                    ),
            )
        assertEquals(
            UpdateState.Available(
                manifest,
                UpdateStep.Failed(
                    Strings.updateInstallFailed(
                        Strings.updateStatusCode(
                            PackageInstaller.STATUS_FAILURE_INVALID.toString(),
                        ),
                    ),
                ),
            ),
            updates.state,
        )

        prepareInstalling()
        UpdateInstallReceiver()
            .onReceive(
                app,
                Intent().putExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_SUCCESS),
            )
        assertEquals(
            UpdateState.Available(manifest, UpdateStep.Installing(root = false)),
            updates.state,
        )
    }

    private fun stubBin(binDir: File, logFile: File, failCompile: Boolean = false) {
        binDir.mkdirs()
        fun writeCmd(name: String, body: String) {
            File(binDir, name).apply {
                writeText("#!/bin/sh\n$body\n")
                setExecutable(true)
            }
        }
        writeCmd("pm", "cat >/dev/null; echo Success")
        writeCmd(
            "am",
            """
            echo "am $*" >> "${logFile.path}"
            ${if (failCompile) "exit 1" else "exit 0"}
            """
                .trimIndent(),
        )
        writeCmd(
            "cmd",
            """
            echo "cmd $*" >> "${logFile.path}"
            ${if (failCompile) "exit 1" else "exit 0"}
            """
                .trimIndent(),
        )
        val sleepBin = if (File("/bin/sleep").isFile) "/bin/sleep" else "/usr/bin/sleep"
        writeCmd("sleep", "exec $sleepBin 0.2")
    }

    private fun runRootInstallScript(
        binDir: File,
        apk: File,
        component: String,
        displayId: Int = 0,
    ): Pair<Int, String> {
        val script =
            File(dirRule.file, "root-install.sh").apply {
                writeText(UpdateInstaller.ROOT_INSTALL + "\n")
            }
        val proc =
            ProcessBuilder(
                    "sh",
                    script.path,
                    "ignored",
                    apk.path,
                    apk.length().toString(),
                    component,
                    displayId.toString(),
                )
                .apply {
                    environment()["PATH"] = "${binDir.path}:${System.getenv("PATH")}"
                    redirectErrorStream(true)
                }
                .start()
        val output = proc.inputStream.bufferedReader().readText().trim()
        assertTrue("脚本应迅速退出不被后台编译阻塞", proc.waitFor(2, TimeUnit.SECONDS))
        return proc.exitValue() to output
    }

    @Test
    fun rootInstallScriptTriggersNonBlockingProfileCompileAfterSuccess() {
        val binDir = File(dirRule.file, "bin-ok")
        val logFile = File(dirRule.file, "calls.log")
        val apk = File(dirRule.file, "sample.apk").apply { writeBytes(byteArrayOf(1, 2, 3, 4)) }
        stubBin(binDir, logFile, failCompile = false)

        val startNs = System.nanoTime()
        val (exit, output) =
            runRootInstallScript(binDir, apk, "com.example.sample/.MainActivity", 3)
        val elapsedMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - startNs)

        assertEquals(0, exit)
        assertEquals("Success", output)
        assertFalse("安装成功后应删掉临时 APK", apk.exists())
        assertTrue("后台编译不得阻塞安装脚本返回（实际 ${elapsedMs}ms）", elapsedMs < 1_000L)

        assertTrue(
            "后台应触发 ProfileInstaller 广播与 speed-profile 编译",
            waitUntil(5) {
                logFile.isFile && logFile.readLines().size >= 3
            },
        )
        val lines = logFile.readLines()
        assertEquals("am start --display 3 -n com.example.sample/.MainActivity", lines[0])
        assertTrue(
            lines.any {
                it ==
                    "am broadcast -a androidx.profileinstaller.action.INSTALL_PROFILE com.example.sample/androidx.profileinstaller.ProfileInstallReceiver"
            },
        )
        assertTrue(lines.any { it == "cmd package compile -m speed-profile com.example.sample" })
    }

    @Test
    fun rootInstallScriptIgnoresCompileFailureAndRejectsUnsafePackageName() {
        val failBin = File(dirRule.file, "bin-fail")
        val failLog = File(dirRule.file, "fail.log")
        val apk1 = File(dirRule.file, "fail.apk").apply { writeBytes(byteArrayOf(1)) }
        stubBin(failBin, failLog, failCompile = true)

        val (exit1, output1) =
            runRootInstallScript(failBin, apk1, "com.example.sample/.MainActivity")
        assertEquals("后台或 am 失败不得影响安装结果", 0, exit1)
        assertEquals("Success", output1)

        val safeBin = File(dirRule.file, "bin-safe")
        val safeLog = File(dirRule.file, "safe.log")
        val pwned = File(dirRule.file, "pwned")
        val apk2 = File(dirRule.file, "safe.apk").apply { writeBytes(byteArrayOf(1)) }
        stubBin(safeBin, safeLog, failCompile = false)

        val (exit2, output2) =
            runRootInstallScript(safeBin, apk2, "com.bad;touch ${pwned.path}/.MainActivity")
        assertEquals(0, exit2)
        assertEquals("Success", output2)
        assertFalse("非法包名不得触发命令注入", pwned.exists())
        Thread.sleep(300L)
        val safeLines = if (safeLog.isFile) safeLog.readLines() else emptyList()
        assertFalse("非法包名应跳过后台编译", safeLines.any { it.startsWith("cmd package compile") })
    }
}
