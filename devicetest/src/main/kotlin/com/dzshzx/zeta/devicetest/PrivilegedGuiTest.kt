package com.dzshzx.zeta.devicetest

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import android.util.Base64
import com.dzshzx.zeta.core.TestTimer
import com.dzshzx.zeta.devicetest.kit.BridgeClient
import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.WindowFrame
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaPrefs
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.ZetaWindows
import com.dzshzx.zeta.devicetest.kit.focusedWindow
import com.dzshzx.zeta.devicetest.kit.shortenTimers
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import java.io.BufferedReader
import java.io.InputStreamReader
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread
import kotlin.math.abs
import org.json.JSONArray
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 特权层 GUI 加速端到端验证：利用测试包自带的探针应用（assets/probe.apk）经 BridgeClient 与直连守护覆盖三组场景：
 * 1. 主屏 captureDisplay 有效 JPEG 截屏且无干扰浮窗、双击（tap count=2）生效、主守护 uid=1000 登记与直连报文核验、 剪贴板读写触发懒起
 *    uid=2000 伴生守护闭环；
 * 2. 主屏与后台虚拟屏 FLAG_SECURE 安全页在普通截图、fast_vision 与直连 PrivilegedDaemon capture_display(rejectSecure=0)
 *    下均可直接出非纯黑有效图像，显式传 rejectSecure=1 时仍返回 ERR SECURE；
 * 3. 后台虚拟屏挂出 ZetaCapsule 时主屏胶囊窗口存活，且外部 adb screencap 相对出现前/收起后两份基准图均清晰包含胶囊像素区域。
 */
@ColdStart
class PrivilegedGuiTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun mainCaptureHotPathFlagSecureAndExternalScreencap() {
        BridgeClient.install()
        shortenTimers(TestTimer.BridgeLinger to LINGER_MS)
        ZetaPrefs.set("capsuleSpot" to "")
        val apk = Device.instrumentation.context.assets.open("probe.apk").use { it.readBytes() }
        Device.run("pm uninstall $PROBE; am force-stop $SETTINGS_APP; am force-stop $TRACEUR")
        try {
            Device.writeFile(PROBE_APK, apk)
            Device.sh("pm install -r $PROBE_APK")
            Zeta.coldStart()

            verifyMainCaptureDoubleTapAndClipboard()
            verifyMainFlagSecureCaptured()
            verifyBackgroundFlagSecureCaptured()
            verifyExternalScreencapKeepsCapsule()
        } finally {
            Device.run(
                "rm -f $PROBE_APK $DAEMON_SCRIPT $BEFORE_PNG $AFTER_PNG $AFTER_RELEASE_PNG",
            )
            Device.run("pm uninstall $PROBE")
            Device.run("am force-stop $SETTINGS_APP")
            Device.run("am force-stop $TRACEUR")
        }
    }

    private fun verifyMainCaptureDoubleTapAndClipboard() {
        val open =
            BridgeClient.talk(
                MAIN_KEY,
                BridgeClient.call(2, "open_app", "app" to PROBE, "display" to "main"),
            )
        assertTrue("主屏打开探针 ProbeActivity 失败：$open", open.ok(2))
        waitUntil("探针应用出现在主屏上", 10_000, seen = { "所在屏 ${Zeta.displaysWith("$PROBE/")}" }) {
            0 in Zeta.displaysWith("$PROBE/")
        }

        val ready =
            BridgeClient.talk(
                MAIN_KEY,
                BridgeClient.call(3, "wait", "match" to "probe taps", "timeout_ms" to 15_000),
            )
        expectText(ready, 3, "probe taps=0 doubles=0 drags=0", "主屏等待探针界面就绪")

        val screenCall =
            BridgeClient.start(
                MAIN_KEY,
                BridgeClient.call(4, "screen", "display" to "main", "screenshot" to true),
            )
        val mainNoise = LinkedHashSet<String>()
        var screenReply: BridgeClient.Replies? = null
        try {
            waitUntil("主屏 screen(screenshot=true) 完成并采样干扰浮窗", TOOL_MS, pollMs = 50) {
                mainNoise += ZetaWindows.now().overlays.intersect(ZetaWindows.MAIN_NOISE_OVERLAYS)
                !screenCall.running
            }
            screenReply = screenCall.await()
        } finally {
            if (screenReply == null) {
                try {
                    screenCall.await()
                } catch (_: Throwable) {}
            }
        }
        mainNoise += ZetaWindows.now().overlays.intersect(ZetaWindows.MAIN_NOISE_OVERLAYS)
        assertTrue("主屏截图期间不得出现干扰浮窗：$mainNoise", mainNoise.isEmpty())
        assertValidJpegScreenshot(screenReply, 4, "主屏 screen(screenshot=true)")

        val doubleTap =
            BridgeClient.talk(
                MAIN_KEY,
                BridgeClient.call(5, "tap", "match" to "probe taps", "count" to 2),
            )
        expectText(doubleTap, 5, "probe taps=0 doubles=1 drags=0", "主屏探针双击 tap(count=2)")
        val tapNoise = ZetaWindows.now().overlays.intersect(ZetaWindows.MAIN_NOISE_OVERLAYS)
        assertTrue("主屏双击后不得出现干扰浮窗：$tapNoise", tapNoise.isEmpty())

        // 剪贴板调用前核验：主守护 uid=1000 已登记存活，且懒加载 uid=2000 伴生守护尚未启动
        val primary = assertPrimaryDaemonRegistered()
        val clipBefore = listDaemonProcesses().filter { it.uid == SHELL_UID }
        assertTrue("调用剪贴板前不应预启动 uid=2000 伴生守护：$clipBefore", clipBefore.isEmpty())

        // 直连 PrivilegedDaemon --uid=1000 发送 capture_display，消除无障碍回退掩盖反射失败的盲区
        val directReply = directDaemonCaptureDisplay("1 R capture_display 0 1056 80 1 1")
        assertDirectCaptureOk(directReply, "直连守护 ProbeActivity capture_display")

        val token = "zeta-pgui-${SystemClock.uptimeMillis()}"
        val wrote = BridgeClient.talk(MAIN_KEY, BridgeClient.call(6, "clipboard", "text" to token))
        expectText(wrote, 6, "已把 ${token.length} 个字符写入剪贴板", "剪贴板写入")

        val readBack = BridgeClient.talk(MAIN_KEY, BridgeClient.call(7, "clipboard"))
        assertTrue("剪贴板读回失败：$readBack", readBack.ok(7))
        assertEquals("剪贴板读回内容不匹配", token, contentText(readBack, 7))

        val cleared = BridgeClient.talk(MAIN_KEY, BridgeClient.call(8, "clipboard", "text" to ""))
        expectText(cleared, 8, "已清空剪贴板", "剪贴板清空")

        // 剪贴板读写后核验：已懒起 uid=2000 伴生守护且与主守护 uid=1000 并存
        val clipDaemon =
            waitFor(
                "剪贴板读写后已懒起 uid=2000 PrivilegedDaemon",
                5_000,
                seen = { "${listDaemonProcesses()}" },
            ) {
                listDaemonProcesses().firstOrNull {
                    it.uid == SHELL_UID && "--uid=$SHELL_UID" in it.cmdline
                }
            }
        assertNotEquals("剪贴板伴生守护应为独立进程", primary.pid, clipDaemon.pid)
        val primaryStillAlive =
            listDaemonProcesses().any { it.pid == primary.pid && it.uid == SYSTEM_UID }
        assertTrue("懒起剪贴板守护后主守护 uid=1000（pid=${primary.pid}）应继续存活", primaryStillAlive)
    }

    private fun verifyMainFlagSecureCaptured() {
        val openSecure =
            BridgeClient.talk(
                MAIN_KEY,
                BridgeClient.call(
                    10,
                    "open_app",
                    "app" to PROBE,
                    "uri" to "zeta-probe://secure",
                    "display" to "main",
                ),
            )
        assertTrue("主屏打开 zeta-probe://secure 失败：$openSecure", openSecure.ok(10))

        val ready =
            BridgeClient.talk(
                MAIN_KEY,
                BridgeClient.call(
                    11,
                    "wait",
                    "match" to "probe secure page",
                    "timeout_ms" to 15_000,
                ),
            )
        expectText(ready, 11, "probe secure page", "主屏等待安全页就绪")

        val shotReply =
            BridgeClient.talk(
                MAIN_KEY,
                BridgeClient.call(12, "screen", "display" to "main", "screenshot" to true),
            )
        assertValidJpegScreenshot(shotReply, 12, "主屏安全页 screen(screenshot=true)")

        val fastReply =
            BridgeClient.talk(
                MAIN_KEY,
                BridgeClient.call(
                    13,
                    "screen",
                    "display" to "main",
                    "observe_mode" to "fast_vision",
                ),
            )
        assertValidJpegScreenshot(fastReply, 13, "主屏安全页 screen(observe_mode=fast_vision)")

        // 直连守护验证 rejectSecure=0 可直接截取安全层像素，显式传 rejectSecure=1 时仍返回 ERR SECURE
        val directAllow = directDaemonCaptureDisplay("1 R capture_display 0 1056 80 0 1")
        assertDirectCaptureOk(directAllow, "直连守护安全页 capture_display(rejectSecure=0)")
        val directRefuse = directDaemonCaptureDisplay("1 R capture_display 0 1056 80 1 1")
        assertTrue(
            "直连守护显式 rejectSecure=1 应返回 1 ERR SECURE，实际：${directRefuse.take(300)}",
            directRefuse == "1 ERR SECURE" || directRefuse.startsWith("1 ERR SECURE "),
        )
    }

    private fun verifyBackgroundFlagSecureCaptured() {
        // 先结束主屏前台的探针应用，避免触发 open_app「正开在主屏前台，不把它挪走」的用户前台保护分支
        Device.run("am force-stop $PROBE")
        waitUntil(
            "后台虚拟屏测试前探针应用已退出主屏",
            10_000,
            seen = { "所在屏 ${Zeta.displaysWith("$PROBE/")}" },
        ) {
            Zeta.displaysWith("$PROBE/").isEmpty()
        }
        val openBgSecure =
            BridgeClient.talk(
                BG_KEY,
                BridgeClient.call(
                    14,
                    "open_app",
                    "app" to PROBE,
                    "uri" to "zeta-probe://secure",
                    "display" to "background",
                ),
            )
        assertTrue("后台虚拟屏打开 zeta-probe://secure 失败：$openBgSecure", openBgSecure.ok(14))

        val ready =
            BridgeClient.talk(
                BG_KEY,
                BridgeClient.call(
                    15,
                    "wait",
                    "match" to "probe secure page",
                    "timeout_ms" to 15_000,
                ),
            )
        expectText(ready, 15, "probe secure page", "后台虚拟屏等待安全页就绪")

        val shotReply =
            BridgeClient.talk(
                BG_KEY,
                BridgeClient.call(16, "screen", "display" to "background", "screenshot" to true),
            )
        assertValidJpegScreenshot(shotReply, 16, "后台虚拟屏安全页 screen(screenshot=true)")

        val fastReply =
            BridgeClient.talk(
                BG_KEY,
                BridgeClient.call(
                    17,
                    "screen",
                    "display" to "background",
                    "observe_mode" to "fast_vision",
                ),
            )
        assertValidJpegScreenshot(fastReply, 17, "后台虚拟屏安全页 screen(observe_mode=fast_vision)")

        val released =
            BridgeClient.talk(
                BG_KEY,
                BridgeClient.call(18, "release_gui", "close_background" to true),
            )
        assertTrue("释放后台安全页测试屏失败：$released", released.ok(18))
    }

    private fun verifyExternalScreencapKeepsCapsule() {
        // 先彻底结束探针应用释放 FLAG_SECURE 安全层，再切至静态非安全系统跟踪页等待胶囊自动停靠右侧 SideMini 落稳（避开 1.6s autoDock 飞行窗口）
        Device.run("am force-stop $PROBE")
        waitUntil(
            "探针安全页已彻底退出主屏",
            10_000,
            seen = { "所在屏 ${Zeta.displaysWith("$PROBE/")}" },
        ) {
            Zeta.displaysWith("$PROBE/").isEmpty()
        }
        Device.sh("am start -W --display 0 -f 0x10800000 -n $TRACEUR/.MainActivity >/dev/null")
        waitUntil(
            "系统跟踪窗口取得主屏焦点且 RESUMED（开发者选项开着吗？）",
            10_000,
            seen = { "焦点 ${Zeta.focusedWindow()} 状态 ${Zeta.activityState("$TRACEUR/")}" },
        ) {
            Zeta.focusedWindow()?.startsWith("$TRACEUR/") == true &&
                Zeta.activityState("$TRACEUR/") == "RESUMED"
        }
        waitUntil("后台屏启动前主屏无 ZetaCapsule", 10_000, seen = { "${ZetaWindows.now()}" }) {
            !Zeta.hasWindow("ZetaCapsule")
        }
        assertNull("后台屏启动前不应存在 ZetaCapsule 窗口坐标", WindowFrame.of("ZetaCapsule"))

        capturePng(BEFORE_PNG)

        val bgOpen =
            BridgeClient.talk(
                BG_KEY,
                BridgeClient.call(20, "open_app", "app" to SETTINGS_APP, "display" to "background"),
            )
        assertTrue("后台屏打开系统设置失败：$bgOpen", bgOpen.ok(20))

        val bgWait =
            BridgeClient.start(
                BG_KEY,
                BridgeClient.call(21, "wait", "duration_ms" to WAIT_MS),
            )
        var waited: BridgeClient.Replies? = null
        val displayWidth = Device.ui.displayWidth
        val frame: WindowFrame
        val frameAfter: WindowFrame?
        try {
            waitUntil("后台屏 wait 已连上", 10_000) { bgWait.answered() }
            frame =
                settledCapsuleFrame("后台屏挂出主屏 ZetaCapsule 并自动停靠右侧 SideMini 落稳", 10_000) {
                    it.centerX > displayWidth * 3 / 4 &&
                        it.right == displayWidth &&
                        it.width in 1 until displayWidth / 2 &&
                        it.height > 0
                }
            assertTrue("后台屏 wait 结束前应已拿到稳态胶囊坐标", bgWait.running)
            capturePng(AFTER_PNG)
            frameAfter = WindowFrame.of("ZetaCapsule")
            waited = bgWait.await()
        } finally {
            if (waited == null) {
                try {
                    bgWait.await()
                } catch (_: Throwable) {}
            }
        }
        assertEquals("adb screencap 前后 ZetaCapsule 窗口应保持同一位置存活", frame, frameAfter)
        assertTrue("后台屏 wait 没做完：$waited", waited.ok(21))

        val released =
            BridgeClient.talk(
                BG_KEY,
                BridgeClient.call(22, "release_gui", "close_background" to true),
            )
        assertTrue("释放后台屏失败：$released", released.ok(22))
        waitUntil(
            "释放后台屏且停留过后 ZetaCapsule 收起",
            LINGER_MS + 10_000L,
            seen = { "${ZetaWindows.now()}" },
        ) {
            !Zeta.hasWindow("ZetaCapsule")
        }
        // 收起后在静止的系统跟踪页补采第二份无胶囊基准图，双重杜绝切页过渡帧造成假阳性
        capturePng(AFTER_RELEASE_PNG)

        assertExternalScreencapShowsCapsule(BEFORE_PNG, AFTER_PNG, frame, "出现前基准图")
        assertExternalScreencapShowsCapsule(AFTER_RELEASE_PNG, AFTER_PNG, frame, "收起后基准图")
    }

    private data class DaemonProc(
        val pid: Int,
        val uid: Int,
        val effectiveUid: Int,
        val cmdline: String,
    )

    private fun assertPrimaryDaemonRegistered(): DaemonProc {
        val pid =
            waitFor(
                "Settings.Secure $DAEMON_PID_KEY 已登记存活的主守护 PID",
                10_000,
                seen = {
                    "key=${Device.run("settings get secure $DAEMON_PID_KEY").out.trim()} procs=${listDaemonProcesses()}"
                },
            ) {
                val raw = Device.run("settings get secure $DAEMON_PID_KEY").out.trim()
                val parsed = raw.toIntOrNull()?.takeIf { it > 0 } ?: return@waitFor null
                parsed.takeIf { p ->
                    listDaemonProcesses().any { it.pid == p && it.uid == SYSTEM_UID }
                }
            }
        val proc =
            listDaemonProcesses().firstOrNull { it.pid == pid }
                ?: throw AssertionError("未找到已登记的主守护进程 pid=$pid：${listDaemonProcesses()}")
        assertTrue("主守护 cmdline 缺少类名：$proc", DAEMON_CLASS in proc.cmdline)
        assertEquals("主守护 real Uid 应为 $SYSTEM_UID：$proc", SYSTEM_UID, proc.uid)
        assertEquals("主守护 effective Uid 应为 $SYSTEM_UID：$proc", SYSTEM_UID, proc.effectiveUid)
        return proc
    }

    private fun listDaemonProcesses(): List<DaemonProc> {
        val out =
            Device.sh(
                """
                for d in /proc/[0-9]*; do
                  p=${'$'}{d#/proc/}
                  [ -r "${'$'}d/cmdline" ] || continue
                  cmd=${'$'}(tr '\000' ' ' < "${'$'}d/cmdline" 2>/dev/null) || continue
                  case "${'$'}cmd" in *app_process*$DAEMON_CLASS*) ;; *) continue ;; esac
                  uid_line=${'$'}(awk '/^Uid:/ { print ${'$'}2, ${'$'}3; exit }' "${'$'}d/status" 2>/dev/null)
                  [ -n "${'$'}uid_line" ] || continue
                  echo "${'$'}p ${'$'}uid_line ${'$'}cmd"
                done
                true
                """
                    .trimIndent(),
            )
        return out.lines().mapNotNull { line ->
            val trimmed = line.trim()
            if (trimmed.isEmpty()) return@mapNotNull null
            val parts = trimmed.split(' ', limit = 4)
            if (parts.size < 4) return@mapNotNull null
            val pid = parts[0].toIntOrNull() ?: return@mapNotNull null
            val uid = parts[1].toIntOrNull() ?: return@mapNotNull null
            val euid = parts[2].toIntOrNull() ?: return@mapNotNull null
            DaemonProc(pid = pid, uid = uid, effectiveUid = euid, cmdline = parts[3])
        }
    }

    private fun directDaemonCaptureDisplay(requestLine: String): String {
        val script =
            """
            for kv in ${'$'}(tr '\000' ' ' < /proc/${'$'}(pidof system_server)/environ); do
              case "${'$'}kv" in BOOTCLASSPATH=*|DEX2OATBOOTCLASSPATH=*|SYSTEMSERVERCLASSPATH=*|ANDROID_*=*) export "${'$'}kv";; esac
            done
            apk=${Zeta.APK}
            [ -n "${'$'}apk" ] || { echo "PD_ERR no apk"; exit 1; }
            CLASSPATH="${'$'}apk" exec app_process /system/bin $DAEMON_CLASS --uid=$SYSTEM_UID
            """
                .trimIndent()
        Device.writeFile(DAEMON_SCRIPT, script.toByteArray(), mode = "700")
        val fds = Device.automation.executeShellCommandRwe("sh $DAEMON_SCRIPT")
        val (stdoutFd, stdinFd, stderrFd) = fds
        val lines = LinkedBlockingQueue<String>()
        var errText = ""
        val errReader =
            thread(name = "pgui-daemon-err", isDaemon = true) {
                errText =
                    ParcelFileDescriptor.AutoCloseInputStream(stderrFd).use {
                        String(it.readBytes(), Charsets.UTF_8)
                    }
            }
        val outReader =
            thread(name = "pgui-daemon-out", isDaemon = true) {
                try {
                    BufferedReader(
                            InputStreamReader(
                                ParcelFileDescriptor.AutoCloseInputStream(stdoutFd),
                                Charsets.UTF_8,
                            ),
                        )
                        .use { reader ->
                            while (true) {
                                val line = reader.readLine() ?: break
                                lines.offer(line)
                            }
                        }
                } finally {
                    lines.offer(EOF_SENTINEL)
                }
            }
        val stdin = ParcelFileDescriptor.AutoCloseOutputStream(stdinFd)
        try {
            val ready =
                lines.poll(DAEMON_TIMEOUT_SEC, TimeUnit.SECONDS)
                    ?: throw AssertionError(
                        "直连 PrivilegedDaemon 等待 PD_READY 超时（stderr=${errText.take(300)}）",
                    )
            assertTrue(
                "直连 PrivilegedDaemon 启动失败：$ready（stderr=${errText.take(300)}）",
                ready.startsWith("PD_READY ") && ready != EOF_SENTINEL,
            )
            val readyParts = ready.trim().split(' ')
            assertEquals(
                "直连 PrivilegedDaemon 应以 uid=$SYSTEM_UID 启动：$ready",
                SYSTEM_UID.toString(),
                readyParts.getOrNull(2),
            )
            stdin.write("$requestLine\n".toByteArray(Charsets.UTF_8))
            stdin.flush()
            while (true) {
                val reply =
                    lines.poll(DAEMON_TIMEOUT_SEC, TimeUnit.SECONDS)
                        ?: throw AssertionError(
                            "直连 PrivilegedDaemon 响应超时：$requestLine（stderr=${errText.take(300)}）",
                        )
                if (reply == EOF_SENTINEL) {
                    throw AssertionError(
                        "直连 PrivilegedDaemon 意外退出：$requestLine（stderr=${errText.take(300)}）",
                    )
                }
                if (reply.startsWith("1 ")) {
                    return reply
                }
            }
        } finally {
            try {
                stdin.write("0 R shutdown\n".toByteArray(Charsets.UTF_8))
                stdin.flush()
            } catch (_: Throwable) {}
            try {
                stdin.close()
            } catch (_: Throwable) {}
            outReader.join(5_000)
            errReader.join(2_000)
            Device.run("rm -f $DAEMON_SCRIPT")
        }
    }

    private fun assertDirectCaptureOk(reply: String, label: String) {
        assertTrue("$label 应以 1 OK 开头，实际：${reply.take(300)}", reply.startsWith("1 OK "))
        val payload = reply.removePrefix("1 OK ")
        val sp1 = payload.indexOf(' ')
        val sp2 = if (sp1 > 0) payload.indexOf(' ', sp1 + 1) else -1
        val sp3 = if (sp2 > sp1 + 1) payload.indexOf(' ', sp2 + 1) else -1
        assertTrue(
            "$label 载荷缺少 4 段头部：${payload.take(120)}",
            sp1 > 0 && sp2 > sp1 + 1 && sp3 > sp2 + 1,
        )
        val w = payload.substring(0, sp1).toIntOrNull() ?: 0
        val h = payload.substring(sp1 + 1, sp2).toIntOrNull() ?: 0
        val gridB64 = payload.substring(sp2 + 1, sp3)
        val jpegB64 = payload.substring(sp3 + 1)
        assertTrue("$label 尺寸异常：${w}x$h", w > 0 && h > 0)
        assertEquals(
            "$label luma 网格长度应为 128 字节",
            128,
            Base64.decode(gridB64, Base64.DEFAULT).size,
        )
        assertTrue("$label jpegB64 应以 /9j/ 开头：${jpegB64.take(24)}", jpegB64.startsWith("/9j/"))
        val jpegBytes = Base64.decode(jpegB64, Base64.DEFAULT)
        assertValidJpegBytes(jpegBytes, label)
    }

    private fun capturePng(path: String) {
        val q = Device.q(path)
        Device.sh("screencap -p > $q && [ -s $q ]")
    }

    private fun settledCapsuleFrame(
        what: String,
        timeoutMs: Long,
        condition: (WindowFrame) -> Boolean,
    ): WindowFrame {
        var last: WindowFrame? = null
        return waitFor(what, timeoutMs, seen = { "胶囊窗口 $last" }) {
            val now = WindowFrame.of("ZetaCapsule")
            val same = now == last
            last = now
            now?.takeIf { same && condition(it) }
        }
    }

    private fun assertValidJpegScreenshot(reply: BridgeClient.Replies, id: Int, label: String) {
        assertTrue("$label 失败：$reply", reply.ok(id))
        val items = contentArray(reply, id)
        val images =
            (0 until items.length())
                .map { items.getJSONObject(it) }
                .filter { it.optString("type") == "image" }
        assertEquals("$label 应恰好返回 1 张图片：${reply.byId[id]}", 1, images.size)
        val img = images.single()
        assertEquals("$label 图片 MIME 应为 image/jpeg", "image/jpeg", img.optString("mimeType"))
        val b64 = img.optString("data")
        assertTrue("$label 图片 base64 为空", b64.isNotBlank())
        assertValidJpegBytes(Base64.decode(b64, Base64.DEFAULT), label)
    }

    private fun assertValidJpegBytes(bytes: ByteArray, label: String) {
        assertTrue(
            "$label 不是有效 JPEG 字节（长度=${bytes.size}）",
            bytes.size > 4 &&
                (bytes[0].toInt() and 0xFF) == 0xFF &&
                (bytes[1].toInt() and 0xFF) == 0xD8 &&
                (bytes[bytes.size - 2].toInt() and 0xFF) == 0xFF &&
                (bytes[bytes.size - 1].toInt() and 0xFF) == 0xD9,
        )
        val bitmap =
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size)
                ?: throw AssertionError("$label JPEG 解码为 null（长度=${bytes.size}）")
        try {
            assertTrue(
                "$label 图片尺寸异常：${bitmap.width}x${bitmap.height}",
                bitmap.width > 0 && bitmap.height > 0,
            )
            assertTrue("$label 图片为空白或纯黑帧", hasVisibleContent(bitmap))
        } finally {
            bitmap.recycle()
        }
    }

    private fun assertExternalScreencapShowsCapsule(
        baselinePath: String,
        capsulePath: String,
        frame: WindowFrame,
        baselineLabel: String,
    ) {
        val baselineBytes = Device.readFile(baselinePath)
        val capsuleBytes = Device.readFile(capsulePath)
        val baseline =
            BitmapFactory.decodeByteArray(baselineBytes, 0, baselineBytes.size)
                ?: throw AssertionError(
                    "外部 adb screencap $baselineLabel 解码失败：$baselinePath（${baselineBytes.size} 字节）",
                )
        val capsule =
            try {
                BitmapFactory.decodeByteArray(capsuleBytes, 0, capsuleBytes.size)
                    ?: throw AssertionError(
                        "外部 adb screencap 胶囊图解码失败：$capsulePath（${capsuleBytes.size} 字节）",
                    )
            } catch (e: Throwable) {
                baseline.recycle()
                throw e
            }
        try {
            val w = minOf(baseline.width, capsule.width)
            val h = minOf(baseline.height, capsule.height)
            val left = frame.left.coerceIn(0, w)
            val top = frame.top.coerceIn(0, h)
            val right = frame.right.coerceIn(0, w)
            val bottom = frame.bottom.coerceIn(0, h)
            val cropW = right - left
            val cropH = bottom - top
            assertTrue("胶囊窗口与截图无有效交集：frame=$frame, bmp=${w}x$h", cropW > 0 && cropH > 0)

            val total = cropW * cropH
            val basePx = IntArray(total)
            val capPx = IntArray(total)
            baseline.getPixels(basePx, 0, cropW, left, top, cropW, cropH)
            capsule.getPixels(capPx, 0, cropW, left, top, cropW, cropH)

            var changed = 0
            var minLuma = 255
            var maxLuma = 0
            for (i in 0 until total) {
                val p0 = basePx[i]
                val p1 = capPx[i]
                val diff =
                    abs(((p1 shr 16) and 0xFF) - ((p0 shr 16) and 0xFF)) +
                        abs(((p1 shr 8) and 0xFF) - ((p0 shr 8) and 0xFF)) +
                        abs((p1 and 0xFF) - (p0 and 0xFF))
                if (diff >= CAPSULE_PIXEL_DIFF_THRESHOLD) changed++
                val luma =
                    (((p1 shr 16) and 0xFF) * 77 +
                        ((p1 shr 8) and 0xFF) * 150 +
                        (p1 and 0xFF) * 29) shr 8
                if (luma < minLuma) minLuma = luma
                if (luma > maxLuma) maxLuma = luma
            }
            val ratio = changed.toDouble() / total
            val lumaRange = maxLuma - minLuma
            assertTrue(
                "外部 adb screencap 对比$baselineLabel 胶囊区域像素变化过低（疑被排除）：frame=$frame, changed=$changed/$total (${"%.2f".format(ratio * 100)}%), lumaRange=$lumaRange",
                changed >= CAPSULE_MIN_CHANGED_PIXELS && ratio >= CAPSULE_MIN_CHANGED_RATIO,
            )
            assertTrue(
                "外部 adb screencap 胶囊区域画面过于平坦：frame=$frame, lumaRange=$lumaRange",
                lumaRange >= CAPSULE_MIN_LUMA_RANGE,
            )
        } finally {
            baseline.recycle()
            capsule.recycle()
        }
    }

    private fun hasVisibleContent(bitmap: Bitmap): Boolean {
        val w = bitmap.width
        val h = bitmap.height
        val stepX = (w / 48).coerceAtLeast(1)
        val stepY = (h / 64).coerceAtLeast(1)
        var minLuma = 255
        var maxLuma = 0
        var maxChannel = 0
        var y = 0
        while (y < h) {
            var x = 0
            while (x < w) {
                val px = bitmap.getPixel(x, y)
                val r = (px shr 16) and 0xFF
                val g = (px shr 8) and 0xFF
                val b = px and 0xFF
                val luma = (r * 77 + g * 150 + b * 29) shr 8
                if (luma < minLuma) minLuma = luma
                if (luma > maxLuma) maxLuma = luma
                maxChannel = maxOf(maxChannel, r, g, b)
                x += stepX
            }
            y += stepY
        }
        return maxChannel > 20 && (maxLuma - minLuma) > 10
    }

    private fun contentArray(reply: BridgeClient.Replies, id: Int): JSONArray =
        reply.byId[id]?.optJSONObject("result")?.optJSONArray("content")
            ?: throw AssertionError("调用 #$id 缺少 result.content：$reply")

    private fun contentText(reply: BridgeClient.Replies, id: Int): String {
        val items = contentArray(reply, id)
        return (0 until items.length())
            .map { items.getJSONObject(it) }
            .filter { it.optString("type") == "text" }
            .joinToString("\n") { it.optString("text") }
    }

    private fun expectText(reply: BridgeClient.Replies, id: Int, want: String, label: String) {
        val text = contentText(reply, id)
        assertTrue(
            "$label 应含「$want」，实际（ok=${reply.ok(id)}）：${text.take(400)}",
            reply.ok(id) && want in text,
        )
    }

    private companion object {
        const val PROBE = "com.dzshzx.zeta.probe"
        const val TRACEUR = "com.android.traceur"
        const val DAEMON_CLASS = "com.dzshzx.zeta.phone.PrivilegedDaemon"
        const val DAEMON_PID_KEY = "zeta_daemon_capture_pid_zeta-dev"
        const val SYSTEM_UID = 1000
        const val SHELL_UID = 2000
        const val PROBE_APK = "/data/local/tmp/zeta-probe.apk"
        const val DAEMON_SCRIPT = "/data/local/tmp/zeta-pgui-pd.sh"
        const val BEFORE_PNG = "/data/local/tmp/zeta-pgui-before.png"
        const val AFTER_PNG = "/data/local/tmp/zeta-pgui-after.png"
        const val AFTER_RELEASE_PNG = "/data/local/tmp/zeta-pgui-after-release.png"
        const val EOF_SENTINEL = "@@ZETA_EOF@@"
        const val MAIN_KEY = "pgui-main"
        const val BG_KEY = "pgui-bg"
        const val LINGER_MS = 2_000
        const val WAIT_MS = 12_000
        const val TOOL_MS = 30_000L
        const val DAEMON_TIMEOUT_SEC = 15L
        const val CAPSULE_PIXEL_DIFF_THRESHOLD = 18
        const val CAPSULE_MIN_CHANGED_PIXELS = 1_000
        const val CAPSULE_MIN_CHANGED_RATIO = 0.08
        const val CAPSULE_MIN_LUMA_RANGE = 32
    }
}
