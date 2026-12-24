package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.PrivilegedProcessLauncher
import com.dzshzx.zeta.core.ShizukuState
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.hub.HubComposerOps
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.tools.Shell
import java.io.File
import java.time.LocalDateTime
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

class ScreenRecordingTest {
    @get:Rule val tempDir = TestDir("screen-recording-test")

    private val noopShell = Shell { _, _ -> CommandResult(0, "", "") }

    private fun textOf(result: JsonObject): String =
        ((result["content"] as JsonArray).first() as JsonObject).str("text").orEmpty()

    private class StubRecording(
        staging: RecordStaging,
        private val bytes: Long = 2048L,
        private val ms: Long = 3_500L,
        private val byLimit: Boolean = false,
        private val onFinish: () -> Unit = {},
        private val onAbort: () -> Unit = {},
    ) : Recording("主屏", staging) {
        val finishedCount = AtomicInteger(0)
        val abortedCount = AtomicInteger(0)

        init {
            staging.dir.mkdirs()
            staging.file.writeBytes(ByteArray(bytes.toInt()) { 1 })
        }

        override fun finish(sh: Shell): FinishedRecording {
            finishedCount.incrementAndGet()
            onFinish()
            return FinishedRecording(staging, bytes, ms, byLimit)
        }

        override fun abort(sh: Shell) {
            abortedCount.incrementAndGet()
            onAbort()
            cleanup(sh)
        }
    }

    @Test
    fun limitDefaultsAndCaps() {
        assertEquals(ScreenRecording.DEFAULT_SECONDS, ScreenRecording.limit(null))
        assertEquals(1, ScreenRecording.limit(0))
        assertEquals(180, ScreenRecording.limit(999))
        assertEquals(30, ScreenRecording.limit(30))
    }

    @Test
    fun stagingGoesToAndroidPrivateCacheWithoutRootfs() {
        val root = File(tempDir.file, "screen-record")
        val staging =
            ScreenRecording.staging(
                root,
                LocalDateTime.of(2026, 11, 21, 9, 5, 7),
                id = "ab12cd34",
            )
        assertEquals(File(root, "ab12cd34"), staging.dir)
        assertEquals(File(root, "ab12cd34/screen-20261121-090507.mp4"), staging.file)
        assertEquals(File(root, "ab12cd34/screenrecord.log"), staging.log)
    }

    @Test
    fun rootCommandsUseAppUidOwnershipAndMode600() {
        assertEquals(
            "screenrecord --time-limit 30 --bit-rate 6000000 '/r/a b.mp4' </dev/null >/dev/null 2>'/r/screenrecord.log' & echo \$!",
            ScreenRecording.screenrecordCommand("/r/a b.mp4", 30, "/r/screenrecord.log"),
        )
        val stop = ScreenRecording.stopCommand(4321)
        assertTrue(
            stop,
            stop.startsWith(
                "p=4321; is() { [ -d /proc/\$p ] && grep -q screenrecord /proc/\$p/cmdline",
            ),
        )
        assertTrue(
            stop,
            "kill -INT \$p" in stop && stop.indexOf("kill -INT") < stop.indexOf("kill -9"),
        )
        assertEquals(
            "[ -s '/r/x.mp4' ] && chown 10234:10234 '/r/x.mp4' && chmod 600 '/r/x.mp4' && stat -c %s '/r/x.mp4'",
            ScreenRecording.finalizeRootFileCommand("/r/x.mp4", 10234),
        )
    }

    @Test
    fun remoteDeliveryUploadsStagedFileAndCleansUpOnSuccessAndFailure() {
        val root = File(tempDir.file, "remote-delivery")
        var stagedSeen: File? = null
        var uploadedBackend: String? = null
        var nextResult: HubComposerOps.StagedUploadResult =
            HubComposerOps.StagedUploadResult.Uploaded(
                "/home/alice/.cache/zeta/files/ab/screen.mp4",
            )

        val recorder =
            ScreenRecorder(
                stagingRoot = root,
                delivery =
                    RecordDelivery.Remote("host-a") { backend, file, _ ->
                        uploadedBackend = backend
                        stagedSeen = file
                        assertTrue("上传时暂存文件应存在", file.isFile)
                        nextResult
                    },
                sh = noopShell,
                appUid = 10001,
                createRecording = { _, staging, _, _, _ -> StubRecording(staging) },
            )

        val started = recorder.start(RecordTarget.Main(0), 15)
        assertFalse(started.bool("isError") == true)
        val stopped = recorder.stop("stop")
        assertFalse(stopped.bool("isError") == true)
        assertEquals("host-a", uploadedBackend)
        assertTrue(
            textOf(stopped),
            textOf(stopped).contains("/home/alice/.cache/zeta/files/ab/screen.mp4"),
        )
        assertNotNull(stagedSeen)
        assertFalse("上传成功后应清理本地暂存目录", stagedSeen!!.parentFile!!.exists())

        // 超限报错并清理暂存文件
        nextResult = HubComposerOps.StagedUploadResult.TooLarge
        recorder.start(RecordTarget.Main(0), 15)
        val tooLarge = recorder.stop("stop")
        assertEquals(true, tooLarge.bool("isError"))
        assertTrue(textOf(tooLarge), textOf(tooLarge).contains("超过上传上限"))
        assertFalse("超限后应清理暂存目录", stagedSeen!!.parentFile!!.exists())

        // 断连报错并清理暂存文件
        nextResult = HubComposerOps.StagedUploadResult.Unavailable
        recorder.start(RecordTarget.Main(0), 15)
        val unavailable = recorder.stop("stop")
        assertEquals(true, unavailable.bool("isError"))
        assertTrue(textOf(unavailable), textOf(unavailable).contains("未连接"))
        assertFalse("断连后应清理暂存目录", stagedSeen!!.parentFile!!.exists())

        // 其他失败报错并清理暂存文件
        nextResult = HubComposerOps.StagedUploadResult.Failed("ssh broken pipe")
        recorder.start(RecordTarget.Main(0), 15)
        val failed = recorder.stop("stop")
        assertEquals(true, failed.bool("isError"))
        assertTrue(textOf(failed), textOf(failed).contains("ssh broken pipe"))
        assertFalse("失败后应清理暂存目录", stagedSeen!!.parentFile!!.exists())
    }

    @Test
    fun timeoutAutoStopStillAllowsCallerToRetrieveVideo() {
        val root = File(tempDir.file, "timeout-retrieve")
        val recorder =
            ScreenRecorder(
                stagingRoot = root,
                delivery =
                    RecordDelivery.Remote("host-b") { _, _, _ ->
                        HubComposerOps.StagedUploadResult.Uploaded("/remote/timeout.mp4")
                    },
                sh = noopShell,
                appUid = 10001,
                createRecording = { _, staging, _, _, _ -> StubRecording(staging, byLimit = true) },
            )
        recorder.start(RecordTarget.Main(0), 10)
        val result = recorder.stop("stop")
        assertFalse(result.bool("isError") == true)
        val text = textOf(result)
        assertTrue(text, text.contains("到了时限自己停的"))
        assertTrue(text, text.contains("/remote/timeout.mp4"))
    }

    @Test
    fun stopBlocksReentryDuringFinalizationButRunsUploadOutsideLock() {
        val root = File(tempDir.file, "concurrency")
        val finishEntered = CountDownLatch(1)
        val allowFinish = CountDownLatch(1)
        val uploadEntered = CountDownLatch(1)
        val allowUpload = CountDownLatch(1)
        val secondRecordingStarted = AtomicBoolean(false)

        val recorder =
            ScreenRecorder(
                stagingRoot = root,
                delivery =
                    RecordDelivery.Remote("host-c") { _, _, _ ->
                        uploadEntered.countDown()
                        assertTrue(allowUpload.await(5, TimeUnit.SECONDS))
                        HubComposerOps.StagedUploadResult.Uploaded("/remote/first.mp4")
                    },
                sh = noopShell,
                appUid = 10001,
                createRecording = { _, staging, _, _, _ ->
                    if (secondRecordingStarted.get()) {
                        StubRecording(staging)
                    } else {
                        StubRecording(
                            staging,
                            onFinish = {
                                finishEntered.countDown()
                                assertTrue(allowFinish.await(5, TimeUnit.SECONDS))
                            },
                        )
                    }
                },
            )

        recorder.start(RecordTarget.Main(0), 30)
        val stopResult = AtomicReference<JsonObject>()
        val stopper = thread(isDaemon = true) { stopResult.set(recorder.stop("stop")) }

        assertTrue("应进入编码收尾阶段", finishEntered.await(5, TimeUnit.SECONDS))
        // 编码收尾未完成前禁止重入 start 和重复 stop
        val reentryStart = recorder.start(RecordTarget.Main(0), 10)
        assertEquals(true, reentryStart.bool("isError"))
        assertTrue(textOf(reentryStart), textOf(reentryStart).contains("正在收尾"))

        val reentryStop = recorder.stop("stop")
        assertEquals(true, reentryStop.bool("isError"))
        assertTrue(textOf(reentryStop), textOf(reentryStop).contains("正在收尾"))

        // 放行编码收尾，进入锁外上传阶段
        allowFinish.countDown()
        assertTrue("应进入锁外上传阶段", uploadEntered.await(5, TimeUnit.SECONDS))

        // 上传在锁外执行：此时可以开始下一段录屏而不被上传阻塞
        secondRecordingStarted.set(true)
        val nextStart = recorder.start(RecordTarget.Main(0), 10)
        assertFalse("上传期间不应阻塞新的 start", nextStart.bool("isError") == true)

        allowUpload.countDown()
        stopper.join(5_000)
        assertNotNull(stopResult.get())
        assertFalse(stopResult.get()!!.bool("isError") == true)
        assertTrue(textOf(stopResult.get()!!).contains("/remote/first.mp4"))
        recorder.stopQuietly()
    }

    @Test
    fun stopQuietlyOnlyFinalizesAndCleansUpWithoutUploading() {
        val root = File(tempDir.file, "quiet-stop")
        val uploaded = AtomicBoolean(false)
        val aborted = CountDownLatch(1)
        var createdStaging: RecordStaging? = null

        val recorder =
            ScreenRecorder(
                stagingRoot = root,
                delivery =
                    RecordDelivery.Remote("host-d") { _, _, _ ->
                        uploaded.set(true)
                        HubComposerOps.StagedUploadResult.Uploaded("/should/not/upload.mp4")
                    },
                sh = noopShell,
                appUid = 10001,
                createRecording = { _, staging, _, _, _ ->
                    createdStaging = staging
                    StubRecording(staging, onAbort = { aborted.countDown() })
                },
            )

        recorder.start(RecordTarget.Main(0), 30)
        recorder.stopQuietly()
        assertTrue("stopQuietly 应触发静默中止", aborted.await(5, TimeUnit.SECONDS))
        // 等待后台线程完成目录删除
        val deadline = System.currentTimeMillis() + 2_000
        while (createdStaging!!.dir.exists() && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
        }
        assertFalse("stopQuietly 不得触发上传", uploaded.get())
        assertFalse("stopQuietly 应清理暂存目录", createdStaging!!.dir.exists())
        val after = recorder.stop("stop")
        assertEquals(true, after.bool("isError"))
    }

    @Test
    fun endingTheSessionWhileTheRecordingIsStartingStopsIt() {
        val aborted = AtomicBoolean(false)
        var createdStaging: RecordStaging? = null
        lateinit var recorder: ScreenRecorder
        recorder =
            ScreenRecorder(
                stagingRoot = File(tempDir.file, "closed-while-starting"),
                sh = noopShell,
                appUid = 10001,
                createRecording = { _, staging, _, _, _ ->
                    createdStaging = staging
                    recorder.stopQuietly()
                    StubRecording(staging, onAbort = { aborted.set(true) })
                },
            )

        val started = recorder.start(RecordTarget.Main(0), 30)
        assertEquals(true, started.bool("isError"))
        assertTrue("启动途中会话没了，录制要停下", aborted.get())
        assertFalse(createdStaging!!.dir.exists())
        assertEquals("之后也不再录", true, recorder.start(RecordTarget.Main(0), 30).bool("isError"))
    }

    @Test
    fun localDeliveryKeepsTempFileAndCleansUpExpiredOnes() {
        val root = File(tempDir.file, "local-delivery")
        val expiredDir = File(root, "old-1").apply { mkdirs() }
        val expiredFile = File(expiredDir, "screen-old.mp4").apply { writeBytes(ByteArray(16)) }
        expiredFile.setLastModified(1_000L)
        expiredDir.setLastModified(1_000L)

        var now = 100_000L
        var createdStaging: RecordStaging? = null
        val recorder =
            ScreenRecorder(
                stagingRoot = root,
                delivery = RecordDelivery.Local,
                sh = noopShell,
                appUid = 10001,
                nowMs = { now },
                localRetentionMs = 10_000L,
                createRecording = { _, staging, _, _, _ ->
                    createdStaging = staging
                    StubRecording(staging)
                },
            )

        recorder.start(RecordTarget.Main(0), 10)
        assertFalse("过期旧录屏应在启动时被清理", expiredDir.exists())
        val stopped = recorder.stop("stop")
        assertFalse(stopped.bool("isError") == true)
        val localFile = createdStaging!!.file
        assertTrue("本机 root 客户端应保留临时文件", localFile.isFile)
        assertTrue(textOf(stopped), textOf(stopped).contains(localFile.path))

        // 模拟文件到期后再启动新录屏，旧文件应被自动清理
        localFile.setLastModified(100_000L)
        localFile.parentFile!!.setLastModified(100_000L)
        now = 200_000L
        recorder.start(RecordTarget.Main(0), 10)
        assertFalse("到期后的本机临时录屏应被清理", localFile.parentFile!!.exists())
        recorder.stopQuietly()
    }

    @Test
    fun encodeSizeKeepsAspectInBlocksOf16() {
        assertEquals(576 to 1280, ScreenRecording.encodeSize(1220, 2656))
        assertEquals(1280 to 576, ScreenRecording.encodeSize(2656, 1220))
        assertEquals(720 to 1280, ScreenRecording.encodeSize(720, 1280))
        assertEquals(320 to 480, ScreenRecording.encodeSize(330, 490))
        assertEquals(16 to 1280, ScreenRecording.encodeSize(1, 5000))
    }

    @Test
    fun spokenSizes() {
        assertEquals("12.3 秒", ScreenRecording.seconds(12_340))
        assertEquals("1 KB", ScreenRecording.size(10))
        assertEquals("850 KB", ScreenRecording.size(850_000))
        assertEquals("2.5 MB", ScreenRecording.size(2_500_000))
    }

    @Test
    fun mainScreenRecordingRejectsShizukuNonRootAndNoPrivilegeWithoutRunningShell() {
        val shellCalls = AtomicInteger(0)
        val countingShell = Shell { _, _ ->
            shellCalls.incrementAndGet()
            CommandResult(1, "", "should not run")
        }

        val shizukuRootDir = File(tempDir.file, "shizuku-non-root")
        val shizukuRecorder =
            ScreenRecorder(
                stagingRoot = shizukuRootDir,
                sh = countingShell,
                appUid = 10001,
                mainRecordPrivilege = { MainRecordPrivilege.SHIZUKU_NON_ROOT },
            )
        val shizukuRes = shizukuRecorder.start(RecordTarget.Main(0), 15)
        assertEquals(true, shizukuRes.bool("isError"))
        val shizukuMsg = textOf(shizukuRes)
        assertTrue(shizukuMsg, "Shizuku" in shizukuMsg)
        assertTrue(shizukuMsg, "Root" in shizukuMsg)
        assertTrue(shizukuMsg, "chown" in shizukuMsg)
        assertEquals("仅 Shizuku 非 Root 时不应执行任何 shell 命令", 0, shellCalls.get())
        assertFalse("失败前不应残留暂存目录", shizukuRootDir.exists())

        val noPrivRootDir = File(tempDir.file, "no-privilege")
        val noPrivRecorder =
            ScreenRecorder(
                stagingRoot = noPrivRootDir,
                sh = countingShell,
                appUid = 10001,
                mainRecordPrivilege = { MainRecordPrivilege.NONE },
            )
        val noPrivRes = noPrivRecorder.start(RecordTarget.Main(0), 15)
        assertEquals(true, noPrivRes.bool("isError"))
        val noPrivMsg = textOf(noPrivRes)
        assertTrue(noPrivMsg, "Root" in noPrivMsg)
        assertTrue(noPrivMsg, "chown" in noPrivMsg)
        assertEquals("无特权后端时不应执行任何 shell 命令", 0, shellCalls.get())
        assertFalse("失败前不应残留暂存目录", noPrivRootDir.exists())
    }

    @Test
    fun resolveMainRecordPrivilegeAndPermissionDeniedDetection() {
        assertEquals(
            MainRecordPrivilege.ROOT,
            resolveMainRecordPrivilege(PrivilegedProcessLauncher.Backend.ROOT, 0),
        )
        assertEquals(
            MainRecordPrivilege.ROOT,
            resolveMainRecordPrivilege(
                PrivilegedProcessLauncher.Backend.SHIZUKU,
                ShizukuState.ROOT_UID,
            ),
        )
        assertEquals(
            MainRecordPrivilege.SHIZUKU_NON_ROOT,
            resolveMainRecordPrivilege(
                PrivilegedProcessLauncher.Backend.SHIZUKU,
                ShizukuState.SHELL_UID,
            ),
        )
        assertEquals(
            MainRecordPrivilege.SHIZUKU_NON_ROOT,
            resolveMainRecordPrivilege(PrivilegedProcessLauncher.Backend.SHIZUKU, null),
        )
        assertEquals(
            MainRecordPrivilege.NONE,
            resolveMainRecordPrivilege(PrivilegedProcessLauncher.Backend.NONE, null),
        )

        assertTrue(ScreenRecording.isPermissionDenied("chown: Operation not permitted"))
        assertTrue(ScreenRecording.isPermissionDenied("Permission denied"))
        assertFalse(ScreenRecording.isPermissionDenied("No space left on device"))
    }
}
