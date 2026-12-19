package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.joinThreadsNamed
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AudioFocusGuardTest {
    private val music = "com.miui.player"

    private val usual = "foreground"
    private val video = "com.example.video"

    private fun guard(phone: FakePhone, store: FakeAudioStore = FakeAudioStore(log = phone.log)) =
        AudioFocusGuard(phone, store, user = 0)

    @Test
    fun parsesAppOpsOutput() {
        val none = AudioFocusGuard.parse("No operations.\nDefault mode: allow\n")!!
        assertNull(none.packageMode)
        assertNull(none.uidMode)
        assertEquals("allow", none.defaultMode)

        val used =
            AudioFocusGuard.parse("TAKE_AUDIO_FOCUS: allow; time=+2d3h ago; duration=+1s\n")!!
        assertEquals("allow", used.packageMode)

        val both =
            AudioFocusGuard.parse(
                "Uid mode: TAKE_AUDIO_FOCUS: ignore\nTAKE_AUDIO_FOCUS: allow; time=+5m ago\n",
            )!!
        assertEquals("ignore", both.uidMode)
        assertEquals("allow", both.packageMode)

        assertNull(AudioFocusGuard.parse(""))
        assertNull(AudioFocusGuard.parse("Error: No UID for x.y in user 0"))
    }

    @Test
    fun onlyDefaultModeIsChanged() {
        fun original(out: String) = AudioFocusGuard.originalMode(AudioFocusGuard.parse(out))
        assertEquals("allow", original("No operations.\nDefault mode: allow"))
        assertEquals("foreground", original("No operations.\nDefault mode: foreground"))
        assertEquals("allow", original("TAKE_AUDIO_FOCUS: allow; time=+1m ago"))
        assertEquals("foreground", original("TAKE_AUDIO_FOCUS: foreground; time=+6d4h ago"))
        assertNull(original("No operations."))
        for (mode in listOf("ignore", "deny", "default")) assertNull(
            mode,
            original("TAKE_AUDIO_FOCUS: $mode"),
        )
        assertNull(original("Uid mode: TAKE_AUDIO_FOCUS: ignore"))
        assertNull(original("Uid mode: TAKE_AUDIO_FOCUS: allow\nTAKE_AUDIO_FOCUS: allow"))
        assertNull(original("something went wrong"))
    }

    @Test
    fun muteRecordsBeforeChangingAndRestoresOnMoveToMain() {
        val phone = FakePhone()
        phone.modes[music] = "foreground"
        val store = FakeAudioStore(log = phone.log)
        val guard = guard(phone, store)
        assertTrue(guard.mute(music, display = 7) { "com.miui.home" })
        assertEquals("ignore", phone.mode(music))
        assertEquals(setOf("$music=foreground"), store.entries)
        val saved = phone.log.indexOfFirst { it.startsWith("save") }
        val set = phone.log.indexOfFirst { it.contains(" set ") }
        assertTrue(phone.log.toString(), saved in 0 until set)

        guard.movedToMain(music)
        assertEquals("foreground", phone.mode(music))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun olderSystemsGetAllowBack() {
        val phone = FakePhone(defaultMode = "allow")
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        assertTrue(guard.mute(music, 7) { null })
        assertEquals(setOf("$music=allow"), store.entries)
        guard.screenGone(7)
        assertEquals("allow", phone.modes[music])
    }

    @Test
    fun appInFrontOfTheUserIsNotChanged() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        assertFalse(guard(phone, store).mute(music, display = 7) { music })
        assertNull(phone.modes[music])
        assertTrue(store.entries.isEmpty())
        assertTrue(phone.log.none { it.contains(" set ") })
    }

    @Test
    fun explicitSettingsAreLeftAlone() {
        val phone = FakePhone()
        phone.modes[music] = "deny"
        phone.uidModes[video] = "ignore"
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        assertFalse(guard.mute(music, 7) { null })
        assertFalse(guard.mute(video, 7) { null })
        assertEquals("deny", phone.modes[music])
        assertNull(phone.modes[video])
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun alreadyMutedByUsJustAddsTheScreen() {
        val phone = FakePhone()
        val guard = guard(phone)
        assertTrue(guard.mute(music, 7) { null })
        val commands = phone.log.size
        assertTrue(guard.mute(music, 8) { error("不该再问前台") })
        assertEquals(commands, phone.log.size)
    }

    @Test
    fun restoredWhenTheLastScreenThatOpenedItCloses() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        guard.mute(music, 7) { null }
        guard.mute(video, 8) { null }
        guard.mute(music, 8) { null }

        guard.screenGone(7)
        assertEquals("ignore", phone.mode(music))
        assertEquals("ignore", phone.mode(video))

        guard.screenGone(8)
        assertEquals(usual, phone.mode(music))
        assertEquals(usual, phone.mode(video))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun screenClosingOnlyRestoresItsOwnApps() {
        val phone = FakePhone()
        val guard = guard(phone)
        guard.mute(music, 7) { null }
        guard.mute(video, 8) { null }
        guard.screenGone(7)
        assertEquals(usual, phone.mode(music))
        assertEquals("ignore", phone.mode(video))
    }

    @Test
    fun leftoversFromAKilledProcessAreRestoredOnStart() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        guard(phone, store).mute(music, 7) { null }
        val next = guard(phone, store)
        next.restoreLeftovers()
        assertEquals(usual, phone.mode(music))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun leftoversAreRestoredWhenAScreenIsCreatedOrClosed() {
        val phone = FakePhone()
        phone.modes[music] = "ignore"
        phone.modes[video] = "ignore"
        val store = FakeAudioStore(setOf("$music=foreground", "$video=foreground"))
        val guard = guard(phone, store)
        guard.mute(video, 9) { null }
        guard.restoreLeftovers()
        assertEquals("foreground", phone.mode(music))
        assertEquals("ignore", phone.mode(video))
        assertEquals(setOf("$video=foreground"), store.entries)
    }

    @Test
    fun restoreWritesTheOriginalModeNotDefault() {
        val phone = FakePhone()
        phone.modes[music] = "ignore"
        phone.modes[video] = "ignore"
        val store = FakeAudioStore(setOf("$music=default", "$video=deny"))
        guard(phone, store).restoreLeftovers()
        assertEquals("allow", phone.mode(music))
        assertEquals("deny", phone.mode(video))
    }

    @Test
    fun changedByOthersMeanwhileIsNotOverwritten() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        guard.mute(music, 7) { null }
        phone.modes[music] = "deny"
        guard.screenGone(7)
        assertEquals("deny", phone.mode(music))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun failedRestoreKeepsTheRecordForLater() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        guard.mute(music, 7) { null }
        phone.rootWorks = false
        guard.screenGone(7)
        assertEquals("ignore", phone.mode(music))
        assertEquals(setOf("$music=foreground"), store.entries)

        phone.rootWorks = true
        guard.restoreLeftovers()
        assertEquals(usual, phone.mode(music))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun failedMuteLeavesNothingBehind() {
        val phone = FakePhone()
        phone.setWorks = false
        val store = FakeAudioStore()
        assertFalse(guard(phone, store).mute(music, 7) { null })
        assertNull(phone.modes[music])
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun uninstalledAppsAreForgotten() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        guard.mute(music, 7) { null }
        phone.installed -= music
        guard.screenGone(7)
        assertTrue(store.entries.isEmpty())
        assertEquals(
            AudioFocusGuard.Restore.LATER,
            AudioFocusGuard.restoreAction(CommandResult(1, "", "su: not found")),
        )
    }

    @Test
    fun releaseAndDevBuildsKeepTheirOwnRecords() {
        val phone = FakePhone()
        val releaseStore = FakeAudioStore()
        val devStore = FakeAudioStore()
        val release = guard(phone, releaseStore)
        val dev = guard(phone, devStore)
        release.mute(music, 7) { null }
        assertFalse(dev.mute(music, 12) { null })
        assertTrue(devStore.entries.isEmpty())
        dev.restoreLeftovers()
        dev.screenGone(12)
        assertEquals("ignore", phone.mode(music))
        release.screenGone(7)
        assertEquals(usual, phone.mode(music))
    }

    @Test
    fun windowOnTheMainScreenRestores() {
        val phone = FakePhone()
        val store = FakeAudioStore()
        val guard = guard(phone, store)
        guard.mute(music, 7) { null }
        guard.onWindowShown(music, 7) { 0 }
        guard.onWindowShown(video, 0) { 0 }
        guard.onWindowShown(null, 0) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals("ignore", phone.mode(music))

        guard.onWindowShown(music, 0) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals(usual, phone.mode(music))
        assertTrue(store.entries.isEmpty())
    }

    @Test
    fun recordsRoundTripAndBadEntriesAreDropped() {
        val records = mapOf(music to "allow", video to "deny")
        assertEquals(records, AudioFocusGuard.decode(AudioFocusGuard.encode(records)))
        val decoded =
            AudioFocusGuard.decode(
                setOf("bad name=allow", "x=allow", "com.a.b=", "com.c.d=weird", "com.e.f=ignore"),
            )
        assertEquals(
            mapOf("com.a.b" to "allow", "com.c.d" to "allow", "com.e.f" to "allow"),
            decoded,
        )
    }

    @Test
    fun badPackageNamesRunNothing() {
        val phone = FakePhone()
        assertFalse(guard(phone).mute("x; reboot", 7) { null })
        assertTrue(phone.log.isEmpty())
    }

    @Test
    fun onWindowShownRetriesAfterTransientFailureAndDedupesMainForeground() {
        val phone = FakePhone()
        val guard = guard(phone)
        var mainFg: String? = null
        val seen = java.util.Collections.synchronizedList(mutableListOf<String>())
        guard.registerVirtualDisplay(7, { mainFg }) { seen += it }

        // 1. 临时 appops 失败后应清除 attemptedUnmuted，下次同包事件会重试并静音成功
        phone.rootWorks = false
        guard.onWindowShown(music, 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertNull(phone.modes[music])

        phone.rootWorks = true
        guard.onWindowShown(music, 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals("ignore", phone.mode(music))

        // 2. 切回主屏后清理虚拟屏缓存，再次回到虚拟屏会重新静音
        guard.movedToMain(music)
        assertEquals(usual, phone.mode(music))
        guard.onWindowShown(music, 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals("ignore", phone.mode(music))

        // 3. 主屏前台同包时跳过静音但不反复起线程/查 appops
        mainFg = video
        val beforeCmds = phone.log.size
        guard.onWindowShown(video, 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        val afterFirstCmds = phone.log.size
        guard.onWindowShown(video, 7) { 0 }
        joinThreadsNamed("zeta-audio-focus")
        assertEquals(beforeCmds, afterFirstCmds)
        assertEquals(afterFirstCmds, phone.log.size)
        assertNull(phone.modes[video])
    }

    @Test
    fun onWindowShownDropsStaleGenerationCallback() {
        val firstEntered = java.util.concurrent.CountDownLatch(1)
        val releaseFirst = java.util.concurrent.CountDownLatch(1)
        val blockedShell =
            object : com.dzshzx.zeta.phone.tools.Shell {
                private val delegate = FakePhone()

                override fun run(command: String, timeoutMs: Long): CommandResult {
                    if (music in command && "get" in command) {
                        firstEntered.countDown()
                        releaseFirst.await(2, java.util.concurrent.TimeUnit.SECONDS)
                    }
                    return delegate.run(command, timeoutMs)
                }
            }
        val guard = AudioFocusGuard(blockedShell, FakeAudioStore(), user = 0)
        val seen = java.util.Collections.synchronizedList(mutableListOf<String>())
        guard.registerVirtualDisplay(7, { null }) { seen += it }

        guard.onWindowShown(music, 7) { 0 }
        assertTrue(firstEntered.await(2, java.util.concurrent.TimeUnit.SECONDS))
        // 在 music 仍在跑 appops 时，同屏切到了 video（更高 gen）
        guard.onWindowShown(video, 7) { 0 }
        releaseFirst.countDown()
        joinThreadsNamed("zeta-audio-focus")

        assertEquals(listOf(video), seen.toList())
    }
}
