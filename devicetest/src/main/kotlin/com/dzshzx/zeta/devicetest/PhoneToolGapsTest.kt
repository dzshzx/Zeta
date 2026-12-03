package com.dzshzx.zeta.devicetest

import android.media.MediaDataSource
import android.media.MediaExtractor
import android.media.MediaFormat
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.ToolResult
import com.dzshzx.zeta.devicetest.kit.ToolResults
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 手机工具里要系统真做的几样：app_control 真的装、清数据、卸载，tap 的 count 被系统认成双击，swipe 的 hold_ms 被认成拖动，
 * screen_record（后台屏幕由 Zeta 自己编码，主屏用系统的 screenrecord）。 拿探针应用
 * com.dzshzx.zeta.probe（:devicetest:probe，整屏一行字， 数单击、双击和拖动，打进测试包的 assets）试，假 Claude 经 Zeta
 * 真调手机工具，一轮里按顺序做完；要在两步之间看设备的地方，剧本等测试放标记。 不卸载、不清除离不开的包，录不了时、count
 * 超出时的说法由单元测试覆盖（PhoneToolRepliesTest），录屏的参数、命令和编码尺寸由 ScreenRecordingTest 覆盖。
 */
class PhoneToolGapsTest {
    @get:Rule val zeta = ZetaRule()

    private val recordings = mutableListOf<String>()

    @Test
    fun installGesturesRecordingAndRemoval() {
        // Claude 给的是它在 Linux 里看到的路径：放在 Debian 的 /tmp（Android 一侧在 rootfs 里）
        val apk = Device.instrumentation.context.assets.open("probe.apk").use { it.readBytes() }
        removeProbe()
        Device.writeFile("${Zeta.ROOTFS}$PROBE_APK", apk)
        try {
            FakeClaude.play(turn("假 Claude · 手机工具里要系统真做的", *steps()))
            // 不要求冷启动：测试版没在跑时打开它，开着时拉到前台
            Zeta.launch()
            Zeta.send("phone-tool-gaps")
            val results = ToolResults()
            installs(results)
            gestures(results)
            clearsAndRemoves(results)
            recordsMainScreen(results)
        } finally {
            val dirs =
                recordings.joinToString(" ") { Device.q(Zeta.ROOTFS + it.substringBeforeLast('/')) }
            Device.run("rm -rf $dirs; rm -f ${Zeta.ROOTFS}$PROBE_APK")
            removeProbe()
        }
    }

    private fun steps() =
        arrayOf(
            // 1–4：安装、找到、打开；刚装的应用冷启动，open_app 交回时可能还没画出字：等它画出来再看计数
            Step.phone("app_control", "action" to "install", "path" to PROBE_APK),
            Step.phone("find_apps", "query" to "Zeta Probe"),
            Step.phone("open_app", "app" to PROBE),
            Step.phone("wait", "match" to "probe taps", "timeout_ms" to 15_000),
            // 5–8：后台屏幕录屏，中间双击、拖动
            Step.phone("screen_record", "action" to "start", "time_limit_seconds" to 30),
            Step.phone("tap", "match" to "probe taps", "count" to 2),
            Step.phone(
                "swipe",
                "x1" to SWIPE_X,
                "y1" to SWIPE_Y1,
                "x2" to SWIPE_X,
                "y2" to SWIPE_Y2,
                "duration_ms" to 500,
                "hold_ms" to 800,
            ),
            Step.phone("screen_record", "action" to "stop"),
            // 9：清数据（测试先看过 files/ 里有探针留下的文件）
            Step.wait("before-clear"),
            Step.phone("app_control", "action" to "clear_data", "package" to PROBE),
            // 10–11：卸载，再卸一次（已经没了）
            Step.wait("cleared"),
            Step.phone("app_control", "action" to "uninstall", "package" to PROBE),
            Step.phone("app_control", "action" to "uninstall", "package" to PROBE),
            // 12–14：主屏（Zeta 的「主屏」就是模拟器的 0 号屏）录一段，只录、不动它，到时限自己停
            Step.phone("screen", "display" to "main"),
            Step.phone("screen_record", "action" to "start", "time_limit_seconds" to 1),
            Step.wait("main-stopped"),
            Step.phone("screen_record", "action" to "stop"),
            Step.text("好了。"),
        )

    private fun installs(results: ToolResults) {
        expect(results.await(1, TOOL_MS), false, "installed Zeta Probe ($PROBE) version 1.0")
        expect(results.await(2, TOOL_MS), false, PROBE)
        expect(results.await(3, TOOL_MS), false, "已在后台屏幕上打开 Zeta Probe")
        val waited = results.await(4, TOOL_MS)
        expect(waited, false, "probe taps=0 doubles=0 drags=0")
        // 拖动用的是定好的坐标：后台屏幕得比它大
        val size = Regex("""(\d+)×(\d+)（截图坐标）""").find(waited.text)
        assertTrue("读不出后台屏幕的大小：${waited.text.take(200)}", size != null)
        val (w, h) = size!!.destructured
        assertTrue(
            "后台屏幕 ${w}×$h 容不下拖动的坐标（$SWIPE_X, $SWIPE_Y1→$SWIPE_Y2）",
            w.toInt() > SWIPE_X && h.toInt() > SWIPE_Y2,
        )
    }

    private fun gestures(results: ToolResults) {
        expect(results.await(5, TOOL_MS), false, "开始录屏：后台屏幕")
        // 双击被认成双击，不是两次单击
        expect(results.await(6, TOOL_MS), false, "probe taps=0 doubles=1 drags=0")
        expect(results.await(7, TOOL_MS), false, "doubles=1 drags=1")
        val stopped = results.await(8, TOOL_MS)
        expect(stopped, false, "录屏已结束：")
        assertTrue("后台屏幕的录像里没有画面", videoFrames(recording(stopped)) > 0)
    }

    private fun clearsAndRemoves(results: ToolResults) {
        assertTrue("探针启动后没在 files/ 里留下 opened.txt：${probeFiles()}", "opened.txt" in probeFiles())
        FakeClaude.mark("before-clear")
        expect(results.await(9, TOOL_MS), false, "cleared data of Zeta Probe ($PROBE)")
        assertFalse("清除数据后 opened.txt 还在：${probeFiles()}", "opened.txt" in probeFiles())
        FakeClaude.mark("cleared")
        expect(results.await(10, TOOL_MS), false, "uninstalled Zeta Probe ($PROBE)")
        expect(results.await(11, TOOL_MS), true, "没有安装 $PROBE")
        val left = Device.sh("pm list packages $PROBE").trim()
        assertTrue("卸载后 $PROBE 还在：$left", left.isEmpty())
    }

    private fun recordsMainScreen(results: ToolResults) {
        expect(results.await(13, TOOL_MS), false, "开始录屏：主屏")
        // 系统的 screenrecord 到了时限自己退出，之后再让剧本叫停
        waitUntil("主屏的 screenrecord 到时限退出", 15_000) {
            Device.run("pidof screenrecord").out.isBlank()
        }
        FakeClaude.mark("main-stopped")
        val stopped = results.await(14, TOOL_MS)
        expect(stopped, false, "到了时限自己停的")
        // screenrecord 只在画面变了时出帧：0 号屏没人动时可能只有一帧
        assertTrue("主屏的录像里没有画面", videoFrames(recording(stopped)) > 0)
    }

    private fun expect(result: ToolResult, error: Boolean, want: String) {
        assertTrue(
            "工具结果要含「$want」（出错=$error），实际（出错=${result.error}）：${result.text.take(400)}",
            result.error == error && result.text.contains(want),
        )
    }

    /** 录屏结果里的录像路径（Linux 里的），记下来测完删掉。 */
    private fun recording(result: ToolResult): String {
        val path = Regex("""/home/[^（\s]*\.mp4""").find(result.text)?.value
        assertTrue("结果里没有录像的路径：${result.text.take(400)}", path != null)
        recordings += path!!
        return path
    }

    /** 录像 [linuxPath]（Linux 里的路径）里视频轨的帧数，系统的解封装器读不了时为 0。 */
    private fun videoFrames(linuxPath: String): Int {
        val bytes = Device.readFile(Zeta.ROOTFS + linuxPath)
        if (bytes.isEmpty()) return 0
        val extractor = MediaExtractor()
        try {
            extractor.setDataSource(BytesSource(bytes))
            val track =
                (0 until extractor.trackCount).firstOrNull {
                    extractor
                        .getTrackFormat(it)
                        .getString(MediaFormat.KEY_MIME)
                        .orEmpty()
                        .startsWith("video/")
                } ?: return 0
            extractor.selectTrack(track)
            var frames = 0
            while (extractor.sampleTrackIndex >= 0) {
                frames++
                extractor.advance()
            }
            return frames
        } finally {
            extractor.release()
        }
    }

    private class BytesSource(private val bytes: ByteArray) : MediaDataSource() {
        override fun readAt(position: Long, buffer: ByteArray, offset: Int, size: Int): Int {
            if (position >= bytes.size) return -1
            val n = minOf(size.toLong(), bytes.size - position).toInt()
            System.arraycopy(bytes, position.toInt(), buffer, offset, n)
            return n
        }

        override fun getSize(): Long = bytes.size.toLong()

        override fun close() = Unit
    }

    private fun probeFiles(): String = Device.run("ls /data/user/0/$PROBE/files").out

    private fun removeProbe() {
        Device.run("pm uninstall $PROBE")
    }

    private companion object {
        const val PROBE = "com.dzshzx.zeta.probe"

        /** 探针 APK 在 Debian 里的路径。 */
        const val PROBE_APK = "/tmp/zeta-probe.apk"

        /** 拖动：在探针整屏的字上竖着拖（截图坐标）。 */
        const val SWIPE_X = 200
        const val SWIPE_Y1 = 400
        const val SWIPE_Y2 = 900
        const val TOOL_MS = 30_000L
    }
}
