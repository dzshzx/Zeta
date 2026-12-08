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
import com.dzshzx.zeta.i18n.Strings
import java.io.File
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

/** [UpdateInstaller] 权限判断、会话提交、root 失败输出与 [UpdateInstallReceiver] 各类安装结果回调测试。 */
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

        // 有 confirm Intent 但 startActivity 抛异常时同样落入 updateConfirmUnavailable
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

        // 带详细错误信息的失败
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

        // 缺少 statusMessage 时退回错误码文案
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

        // STATUS_SUCCESS 不改当前状态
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
}
