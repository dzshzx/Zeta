package com.dzshzx.zeta.phone

import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 后台屏幕上的应用，音频焦点跟着屏的睡和醒走：屏醒着才禁，禁哪些按醒来那一刻屏上还有谁。 */
class BackgroundAudioFocusTest {
    private val music = "com.miui.player"
    private val video = "com.example.video"
    private val system = FakePhone()
    private val store = FakeAudioStore()
    private val audio = AudioFocusGuard(system, store, user = 0)
    private val display = FakeAgentDisplay(displayId = 7, log = system.log)
    private val phone =
        testPhoneTools(
            shell = system,
            observer =
                FakeScreenObserver(
                    apps =
                        listOf(
                            InstalledApps.Launcher("音乐", music, ".Main"),
                            InstalledApps.Launcher("视频", video, ".Main"),
                        ),
                ),
            createDisplay = { display },
            audio = audio,
        )

    private fun openInBackground(vararg labels: String) {
        for (label in labels) {
            val reply =
                phone.handle(
                    mcpToolCall(
                        "open_app",
                        buildJsonObject {
                            put("app", label)
                            put("display", "background")
                        },
                    ),
                )
            assertFalse(toolTextOf(reply), toolIsError(reply))
        }
        val opened = system.tasks.filter { it.display == 7 }.map { it.packageName }
        assertEquals("都开到了后台屏幕上", labels.size, opened.size)
        for (app in opened) assertEquals("屏醒着时禁着", "ignore", system.mode(app))
    }

    private fun look() {
        val reply = phone.handle(mcpToolCall("screen"))
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertFalse("读屏前先唤醒了", display.asleep.value)
    }

    private fun logIndex(text: String): Int = system.log.indexOfFirst { text in it }

    @Test
    fun sleepingRestoresFocusAndWakingMutesAgainBeforeTheScreenIsOn() {
        openInBackground("视频")

        display.sleep()
        assertEquals("睡下就还原", "foreground", system.mode(video))
        assertTrue("记录清空：${store.entries}", store.entries.isEmpty())

        system.log.clear()
        look()
        assertEquals("醒来又禁上", "ignore", system.mode(video))
        assertEquals(setOf("$video=foreground"), store.entries)
        val muted = logIndex(" set --user 0 '$video' TAKE_AUDIO_FOCUS ignore")
        assertTrue("先禁焦点再唤醒：${system.log}", muted in 0 until logIndex("wake"))
    }

    @Test
    fun appTakenToTheMainScreenWhileAsleepIsNotMutedOnWake() {
        openInBackground("音乐", "视频")
        display.sleep()
        assertEquals("foreground", system.mode(music))
        assertEquals("foreground", system.mode(video))

        system.open(music, display = 0)
        audio.onWindowShown(music, 0) { 0 }
        // 用户又回到桌面，音乐在后台接着放：不是靠「它正在主屏前台」才没被禁
        system.open("com.miui.home", display = 0)
        look()
        assertEquals("已经在主屏那边的不再禁", "foreground", system.mode(music))
        assertEquals("还在后台屏幕上的照样禁", "ignore", system.mode(video))
        assertEquals(setOf("$video=foreground"), store.entries)
    }

    @Test
    fun unreadableTaskListDoesNotKeepTheScreenAsleep() {
        openInBackground("视频")
        display.sleep()
        assertEquals("foreground", system.mode(video))

        system.taskListsLeft = 0
        look()
        assertEquals("foreground", system.mode(video))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun revokedRootDoesNotKeepTheScreenAsleep() {
        openInBackground("视频")
        display.sleep()

        system.rootGone = true
        checkNotNull(display.beforeWake).invoke()
        assertEquals("foreground", system.mode(video))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun failedWakeRestoresFocusAgain() {
        openInBackground("视频")
        display.sleep()

        display.wakeResult = false
        system.log.clear()
        val reply = phone.handle(mcpToolCall("screen"))
        assertTrue("没醒成要报错：${toolTextOf(reply)}", toolIsError(reply))
        assertTrue("醒之前禁过：${system.log}", logIndex("TAKE_AUDIO_FOCUS ignore") >= 0)
        assertEquals("没醒成就还原", "foreground", system.mode(video))
        assertTrue(store.entries.isEmpty())
    }
}
