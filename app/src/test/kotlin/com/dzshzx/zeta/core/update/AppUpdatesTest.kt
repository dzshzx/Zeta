package com.dzshzx.zeta.core.update

import android.Manifest
import android.app.Application
import android.app.NotificationManager
import android.content.Context
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Notifier
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.testRuntime
import com.sun.net.httpserver.HttpServer
import java.io.File
import java.net.InetAddress
import java.net.InetSocketAddress
import java.security.MessageDigest
import java.util.Collections
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AppUpdatesTest {
    private val app: Application = ApplicationProvider.getApplicationContext()
    private val runtimes = mutableListOf<ZetaRuntime>()
    private lateinit var server: HttpServer
    private val hits: MutableList<String> = Collections.synchronizedList(ArrayList())
    private val routes = HashMap<String, (com.sun.net.httpserver.HttpExchange) -> Unit>()

    private val apkBytes = ByteArray(2048) { (it * 17 % 251).toByte() }
    private val apkSha = UpdateHttp.hex(MessageDigest.getInstance("SHA-256").digest(apkBytes))

    private val baseUrl
        get() = "http://127.0.0.1:${server.address.port}"

    private val manifestUrl
        get() = "$baseUrl/update.json"

    private fun manifestJson(versionCode: Int = BuildConfig.VERSION_CODE + 10): String =
        """
        {"versionCode": $versionCode, "versionName": "9.9.9", "notes": "- 新版本",
         "apk": "Zeta-v9.9.9.apk", "url": "$baseUrl/Zeta-v9.9.9.apk",
         "size": ${apkBytes.size}, "sha256": "$apkSha"}
        """
            .trimIndent()

    private fun newManifest(versionCode: Int = BuildConfig.VERSION_CODE + 10): UpdateManifest =
        UpdateManifest(
            versionCode = versionCode,
            versionName = "9.9.9",
            notes = "- 新版本",
            apk = "Zeta-v9.9.9.apk",
            url = "$baseUrl/Zeta-v9.9.9.apk",
            size = apkBytes.size.toLong(),
            sha256 = apkSha,
        )

    @Before
    fun setUp() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        app.getSystemService(NotificationManager::class.java).cancelAll()
        server = HttpServer.create(InetSocketAddress(InetAddress.getByName("127.0.0.1"), 0), 0)
        server.createContext("/") { exchange ->
            val path = exchange.requestURI.rawPath
            hits += path
            val handler = routes[path]
            if (handler != null) {
                handler(exchange)
            } else {
                val body = "not found".toByteArray()
                exchange.sendResponseHeaders(404, body.size.toLong())
                exchange.responseBody.use { it.write(body) }
            }
        }
        server.start()
        app.getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)
            .edit()
            .putString("updateDevManifest", manifestUrl)
            .commit()
    }

    @After
    fun tearDown() {
        runCatching { server.stop(0) }
        runCatching {
            val updates = AppUpdates.get(app)
            updates.cancelAllForTest()
            awaitMain(5_000L) { updates.operationCompleted }
            shadowOf(Looper.getMainLooper()).idle()
        }
        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
        ZetaRuntime.setForTest(null)
    }

    private fun respondJson(path: String, code: Int, body: String) {
        routes[path] = { exchange ->
            val bytes = body.toByteArray()
            exchange.sendResponseHeaders(code, bytes.size.toLong())
            exchange.responseBody.use { it.write(bytes) }
        }
    }

    private fun respondBytes(path: String, bytes: ByteArray) {
        routes[path] = { exchange ->
            exchange.sendResponseHeaders(200, bytes.size.toLong())
            exchange.responseBody.use { it.write(bytes) }
        }
    }

    private fun setupHubRuntime(
        autoUpdateCheck: Boolean = true,
        checkedAt: Long = 0L,
        notified: Int = 0,
        syncInitialSnapshot: Boolean = false,
    ): Pair<ZetaRuntime, InMemoryHubTransport> {
        val s = Settings.of(app)
        s.autoUpdateCheck = autoUpdateCheck
        s.updateCheckedAt = checkedAt
        s.updateNotified = notified
        val transport =
            InMemoryHubTransport()
                .onCall("prefs") { buildJsonObject { put("auto_load_remote_images", false) } }
                .onCall("prefs.set") { InMemoryHubTransport.OK_REPLY }
        val runtime =
            testRuntime(
                    app = app,
                    transport = transport,
                    syncInitialSnapshot = syncInitialSnapshot,
                    registerProcess = true,
                )
                .also(runtimes::add)
        return runtime to transport
    }

    @Test
    fun disabledBuildDoesNotCheckOnManualOrForegroundTrigger() {
        respondJson("/update.json", 200, manifestJson())
        val updates = AppUpdates.get(app)
        assertFalse(updates.enabled)

        updates.check()
        updates.onForeground()
        shadowOf(Looper.getMainLooper()).idle()

        assertEquals(UpdateState.Idle, updates.state)
        assertEquals(emptyList<String>(), hits)
    }

    @Test
    fun manualCheckTransitionsAcrossAvailableUpToDateAndCheckFailed() {
        val (runtime, _) = setupHubRuntime(syncInitialSnapshot = true)
        val updates = AppUpdates.get(app)
        updates.preview(true, UpdateState.Idle)

        respondJson("/update.json", 200, manifestJson(BuildConfig.VERSION_CODE + 1))
        updates.check()
        awaitMain { updates.state is UpdateState.Available }
        val available = updates.state as UpdateState.Available
        assertEquals(BuildConfig.VERSION_CODE + 1, available.manifest.versionCode)
        assertEquals(UpdateStep.Ready, available.step)
        assertTrue(runtime.settings.updateCheckedAt > 0L)

        hits.clear()
        updates.check()
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(emptyList<String>(), hits)

        updates.preview(true, UpdateState.Idle)
        respondJson("/update.json", 200, manifestJson(BuildConfig.VERSION_CODE))
        updates.check()
        awaitMain { updates.state == UpdateState.UpToDate }

        updates.preview(true, UpdateState.Idle)
        respondJson("/update.json", 500, "error")
        updates.check()
        awaitMain { updates.state is UpdateState.CheckFailed }
    }

    @Test
    fun autoCheckIfDueThrottlesWithinSameDayAndRespectsPrefs() {
        val (runtime, transport) =
            setupHubRuntime(autoUpdateCheck = true, checkedAt = 0L, notified = 0)
        respondJson("/update.json", 200, manifestJson(BuildConfig.VERSION_CODE + 2))
        val updates = AppUpdates.get(app)
        updates.preview(true, UpdateState.Idle)

        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        val prefsBefore = transport.calls("prefs").size
        updates.onForeground()
        awaitMain { !updates.autoChecking }
        shadowOf(Looper.getMainLooper()).idle()
        assertTrue("state=${updates.state}", updates.state is UpdateState.Available)
        assertEquals(
            "自动检查更新直接读本地 zeta.xml，不应额外触发中枢 prefs RPC",
            prefsBefore,
            transport.calls("prefs").size,
        )
        assertEquals(0, transport.calls("prefs.set").size)
        assertEquals(listOf("/update.json"), hits)
        val notification =
            shadowOf(app.getSystemService(NotificationManager::class.java))
                .getNotification(Notifier.ID_UPDATE)
        assertNotNull(notification)
        assertEquals(BuildConfig.VERSION_CODE + 2, runtime.settings.updateNotified)

        hits.clear()
        updates.preview(true, UpdateState.Idle)
        updates.onForeground()
        awaitMain { !updates.autoChecking }
        assertEquals(prefsBefore, transport.calls("prefs").size)
        assertEquals(0, transport.calls("prefs.set").size)
        assertEquals(emptyList<String>(), hits)
        assertEquals(UpdateState.Idle, updates.state)
    }

    @Test
    fun autoCheckSkipsWhenDisabledAndDoesNotRepeatNotificationForSameVersion() {
        val (_, _) = setupHubRuntime(autoUpdateCheck = false, checkedAt = 0L, notified = 0)
        respondJson("/update.json", 200, manifestJson(BuildConfig.VERSION_CODE + 5))
        val updates = AppUpdates.get(app)
        updates.preview(true, UpdateState.Idle)

        updates.onForeground()
        awaitMain { !updates.autoChecking }
        assertEquals(emptyList<String>(), hits)
        assertEquals(UpdateState.Idle, updates.state)

        runtimes.forEach { runCatching { it.host.shutdown() } }
        runtimes.clear()
        val (runtime2, _) =
            setupHubRuntime(
                autoUpdateCheck = true,
                checkedAt = 0L,
                notified = BuildConfig.VERSION_CODE + 5,
            )
        assertFalse(runtime2.deviceSettings.prefsSynced)
        updates.preview(true, UpdateState.Idle)
        updates.onForeground()
        awaitMain { !updates.autoChecking }
        assertTrue(
            "state=${updates.state} auto=${runtime2.settings.autoUpdateCheck} checked=${runtime2.settings.updateCheckedAt} hits=$hits",
            updates.state is UpdateState.Available,
        )
        assertNull(
            shadowOf(app.getSystemService(NotificationManager::class.java))
                .getNotification(Notifier.ID_UPDATE),
        )
    }

    @Test
    fun cancelIncrementsRunTokenAndBlocksStaleWriteback() {
        val firstChunkSent = CountDownLatch(1)
        val releaseServer = CountDownLatch(1)
        routes["/Zeta-v9.9.9.apk"] = { exchange ->
            exchange.sendResponseHeaders(200, apkBytes.size.toLong())
            exchange.responseBody.use { out ->
                out.write(apkBytes, 0, apkBytes.size / 2)
                out.flush()
                firstChunkSent.countDown()
                releaseServer.await(10, TimeUnit.SECONDS)
                runCatching {
                    out.write(apkBytes, apkBytes.size / 2, apkBytes.size - apkBytes.size / 2)
                }
            }
        }
        val manifest = newManifest()
        val updates = AppUpdates.get(app)
        updates.preview(true, UpdateState.Available(manifest, UpdateStep.Ready))

        updates.start()
        val activeRun = updates.run
        awaitMain { firstChunkSent.count == 0L }
        awaitMain { (updates.state as? UpdateState.Available)?.step is UpdateStep.Downloading }

        updates.cancel()
        assertEquals(activeRun + 1, updates.run)
        assertEquals(UpdateState.Available(manifest, UpdateStep.Ready), updates.state)

        updates.setStep(activeRun, UpdateStep.Verifying)
        releaseServer.countDown()
        awaitMain { updates.operationCompleted }
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(UpdateState.Available(manifest, UpdateStep.Ready), updates.state)
    }

    @Test
    fun waitingIdleSuspendsInBackgroundAndProceedsWhenForegrounded() {
        setupHubRuntime(syncInitialSnapshot = true)
        val manifest = newManifest()
        val updates = AppUpdates.get(app)
        updates.preview(true, UpdateState.Available(manifest, UpdateStep.Ready))
        updates.onForeground()
        updates.onBackground()

        updates.dir.mkdirs()
        File(updates.dir, manifest.apk).writeBytes(apkBytes)
        updates.preview(true, UpdateState.Available(manifest, UpdateStep.Downloaded))

        updates.installNow()
        awaitMain {
            updates.state == UpdateState.Available(manifest, UpdateStep.WaitingIdle)
        }
        val waitingRun = updates.run
        updates.cancel()
        assertEquals(waitingRun + 1, updates.run)
        assertEquals(UpdateState.Available(manifest, UpdateStep.Downloaded), updates.state)

        shadowOf(app.packageManager).setCanRequestPackageInstalls(false)
        updates.installNow()
        awaitMain {
            updates.state == UpdateState.Available(manifest, UpdateStep.WaitingIdle)
        }
        updates.onForeground()
        awaitCore(15_000) {
            updates.state == UpdateState.Available(manifest, UpdateStep.NeedsPermission)
        }

        val installer = app.packageManager.packageInstaller
        shadowOf(app.packageManager).setCanRequestPackageInstalls(true)
        updates.installNow()
        awaitMain { installer.allSessions.size == 1 }
        awaitMain { updates.operationCompleted }
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(app.packageName, installer.allSessions.single().appPackageName)
    }

    @Test
    fun cachedFileIsReusedWithoutRedownloadAndStaleFilesAreCleaned() {
        val manifest = newManifest()
        val updates = AppUpdates.get(app)
        updates.dir.mkdirs()
        val stale = File(updates.dir, "stale.apk").apply { writeBytes(byteArrayOf(1, 2, 3)) }
        assertTrue(stale.isFile)

        updates.preview(true, UpdateState.Available(manifest, UpdateStep.Ready))
        updates.onForeground()
        assertFalse(stale.exists())

        val cached = File(updates.dir, manifest.apk).apply { writeBytes(apkBytes) }
        assertTrue(updates.downloaded(cached, manifest))

        respondBytes("/Zeta-v9.9.9.apk", apkBytes)
        hits.clear()
        updates.start()
        awaitMain {
            val step = (updates.state as? UpdateState.Available)?.step
            step is UpdateStep.Failed && !step.retryable
        }
        assertEquals(emptyList<String>(), hits)
        assertFalse(cached.exists())

        val leftover = File(updates.dir, "leftover.apk").apply { writeBytes(byteArrayOf(9)) }
        File(updates.dir, manifest.apk).writeBytes(byteArrayOf(1, 2))
        assertFalse(updates.downloaded(File(updates.dir, manifest.apk), manifest))
        updates.preview(true, UpdateState.Available(manifest, UpdateStep.Ready))
        updates.start()
        awaitMain {
            val step = (updates.state as? UpdateState.Available)?.step
            step is UpdateStep.Failed && !step.retryable
        }
        assertEquals(listOf("/Zeta-v9.9.9.apk"), hits)
        assertFalse(leftover.exists())
    }

    @Test
    fun installCancelledAndFailedUpdateStepOnlyForCurrentRun() {
        val manifest = newManifest()
        val updates = AppUpdates.get(app)
        updates.preview(true, UpdateState.Available(manifest, UpdateStep.Installing(root = false)))

        updates.installCancelled()
        assertEquals(UpdateState.Available(manifest, UpdateStep.Downloaded), updates.state)

        updates.installFailed("install error")
        assertEquals(
            UpdateState.Available(manifest, UpdateStep.Failed("install error")),
            updates.state,
        )
    }
}
