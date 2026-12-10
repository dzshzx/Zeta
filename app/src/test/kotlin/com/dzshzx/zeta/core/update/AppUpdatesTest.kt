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
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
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

/** [AppUpdates] 状态流转、`cancel()` 令牌隔离、`WaitingIdle` 挂起与恢复、`autoCheckIfDue` 同日节流及缓存复用/清理测试。 */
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
        var curAutoUpdate = autoUpdateCheck
        var curCheckedAt = checkedAt
        var curNotified = notified
        val transport =
            InMemoryHubTransport()
                .onCall("prefs") {
                    buildJsonObject {
                        put("auto_load_remote_images", false)
                        put("auto_update_check", curAutoUpdate)
                        put("update_checked_at", curCheckedAt)
                        put("update_notified", curNotified)
                    }
                }
                .onCall("prefs.set") { params ->
                    params["auto_update_check"]
                        ?.jsonPrimitive
                        ?.content
                        ?.toBooleanStrictOrNull()
                        ?.let { curAutoUpdate = it }
                    params["update_checked_at"]?.jsonPrimitive?.longOrNull?.let {
                        curCheckedAt = it
                    }
                    params["update_notified"]?.jsonPrimitive?.intOrNull?.let { curNotified = it }
                    InMemoryHubTransport.OK_REPLY
                }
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

        // 1. 有新版本
        respondJson("/update.json", 200, manifestJson(BuildConfig.VERSION_CODE + 1))
        updates.check()
        awaitMain { updates.state is UpdateState.Available }
        val available = updates.state as UpdateState.Available
        assertEquals(BuildConfig.VERSION_CODE + 1, available.manifest.versionCode)
        assertEquals(UpdateStep.Ready, available.step)
        assertTrue(runtime.deviceSettings.updateCheckedAt > 0L)

        // 已有可用版本时再点 check() 不会重复请求
        hits.clear()
        updates.check()
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(emptyList<String>(), hits)

        // 2. 已是最新
        updates.preview(true, UpdateState.Idle)
        respondJson("/update.json", 200, manifestJson(BuildConfig.VERSION_CODE))
        updates.check()
        awaitMain { updates.state == UpdateState.UpToDate }

        // 3. 请求失败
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

        // 首次回前台：尚未同步偏好，走 prefs RPC 后检查更新并发送通知
        updates.onForeground()
        awaitMain { updates.state is UpdateState.Available }
        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        val firstPrefsCalls = transport.calls("prefs").size
        assertTrue(firstPrefsCalls >= 1)
        assertEquals(listOf("/update.json"), hits)
        val notification =
            shadowOf(app.getSystemService(NotificationManager::class.java))
                .getNotification(Notifier.ID_UPDATE)
        assertNotNull(notification)
        assertEquals(BuildConfig.VERSION_CODE + 2, runtime.deviceSettings.updateNotified)

        // 同一天再次回前台：本地已同步且今天查过，跳过 RPC 与 HTTP 请求
        hits.clear()
        updates.preview(true, UpdateState.Idle)
        updates.onForeground()
        awaitMain { !updates.autoChecking }
        assertEquals(firstPrefsCalls, transport.calls("prefs").size)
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
        // 自动检查先到 IO 线程读中枢偏好，再回主线程决定查不查：等它整个结束。只 idle 一次时它可能还在读偏好，
        // 下面「没拉清单」的断言会在它跑完前白白通过；换运行时后的 onForeground 也会因为它还没结束被跳过，一直等不到新版本
        awaitMain { !updates.autoChecking }
        assertEquals(emptyList<String>(), hits)
        assertEquals(UpdateState.Idle, updates.state)

        // 换成开启自动检查、但该版本号已经通知过的新运行时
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
        awaitMain { updates.state is UpdateState.Available }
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

        // 取消下载：状态回到 Ready，run 令牌递增
        updates.cancel()
        assertEquals(activeRun + 1, updates.run)
        assertEquals(UpdateState.Available(manifest, UpdateStep.Ready), updates.state)

        // 旧令牌的回调与放行后的服务器流均不能覆盖当前状态
        updates.setStep(activeRun, UpdateStep.Verifying)
        releaseServer.countDown()
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(UpdateState.Available(manifest, UpdateStep.Ready), updates.state)
    }

    @Test
    fun waitingIdleSuspendsInBackgroundAndProceedsWhenForegrounded() {
        setupHubRuntime(syncInitialSnapshot = true)
        val manifest = newManifest()
        val updates = AppUpdates.get(app)
        // 先跑一次 onForeground 完成首次 cleaned，避免后续唤醒时删掉我们准备的本地包
        updates.preview(true, UpdateState.Available(manifest, UpdateStep.Ready))
        updates.onForeground()
        updates.onBackground()

        updates.dir.mkdirs()
        File(updates.dir, manifest.apk).writeBytes(apkBytes)
        updates.preview(true, UpdateState.Available(manifest, UpdateStep.Downloaded))

        // 后台调用 installNow 挂起到 WaitingIdle，并验证取消回到 Downloaded
        updates.installNow()
        awaitMain {
            updates.state == UpdateState.Available(manifest, UpdateStep.WaitingIdle)
        }
        val waitingRun = updates.run
        updates.cancel()
        assertEquals(waitingRun + 1, updates.run)
        assertEquals(UpdateState.Available(manifest, UpdateStep.Downloaded), updates.state)

        // 再次挂起到 WaitingIdle，切回前台后在无安装权限时推进到 NeedsPermission
        shadowOf(app.packageManager).setCanRequestPackageInstalls(false)
        updates.installNow()
        awaitMain {
            updates.state == UpdateState.Available(manifest, UpdateStep.WaitingIdle)
        }
        updates.onForeground()
        awaitCore(15_000) {
            updates.state == UpdateState.Available(manifest, UpdateStep.NeedsPermission)
        }

        // 授予安装权限并在前台直接安装，推进到 Installing(root = false) 并提交会话
        // 先在主线程初始化 PackageInstaller，避免 ApplicationPackageManager.getPackageInstaller() 无锁并发建出两份实例
        val installer = app.packageManager.packageInstaller
        shadowOf(app.packageManager).setCanRequestPackageInstalls(true)
        updates.installNow()
        awaitMain { installer.allSessions.size == 1 }
        assertEquals(app.packageName, installer.allSessions.single().appPackageName)
    }

    @Test
    fun cachedFileIsReusedWithoutRedownloadAndStaleFilesAreCleaned() {
        val manifest = newManifest()
        val updates = AppUpdates.get(app)
        updates.dir.mkdirs()
        val stale = File(updates.dir, "stale.apk").apply { writeBytes(byteArrayOf(1, 2, 3)) }
        assertTrue(stale.isFile)

        // 首次回前台清掉 update/ 下残留文件
        updates.preview(true, UpdateState.Available(manifest, UpdateStep.Ready))
        updates.onForeground()
        assertFalse(stale.exists())

        // 写入大小和 sha256 与清单完全匹配的缓存文件
        val cached = File(updates.dir, manifest.apk).apply { writeBytes(apkBytes) }
        assertTrue(updates.downloaded(cached, manifest))

        // start() 命中本地缓存，不发 HTTP 下载请求，直接进入校验（非真实 APK 校验失败并清理该文件）
        respondBytes("/Zeta-v9.9.9.apk", apkBytes)
        hits.clear()
        updates.start()
        awaitMain {
            val step = (updates.state as? UpdateState.Available)?.step
            step is UpdateStep.Failed && !step.retryable
        }
        assertEquals(emptyList<String>(), hits)
        assertFalse(cached.exists())

        // 大小不对的残缺缓存与旁边的旧文件在重新下载前会被 cleanDownloads 清掉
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
