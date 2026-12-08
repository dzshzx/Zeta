package com.dzshzx.zeta.assistant

import android.app.Application
import android.app.role.RoleManager
import android.content.ComponentName
import android.provider.Settings
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.voice.SpeechBackend
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.settings.RecognizerRow
import com.dzshzx.zeta.ui.settings.recognizerRow
import org.junit.Assert.assertEquals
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

/**
 * 默认助理是 Zeta 时开机保得住（docs/assistant.md「开机保持默认助理」）：澎湃系统选默认助理时不改 voice_recognition_service，开机时它为空、
 * 或不是默认助理自己的就把默认助理重选成别人。Zeta 的数字助理服务就绪时（ZetaVoiceInteractionService.onReady 起线程调
 * [AssistantRole.claimRecognizer]）用 root 把它换成本包的识别服务，已经是就不动；诊断页「系统语音识别」那一行在换好之前标红。
 * 这里模拟系统设置的三种样子，root 命令换成假的：照着命令改设置，核对发没发、发的是什么，和那一行前后的样子。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class RecognizerClaimTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val ours = ComponentName(app, ZetaRecognitionService::class.java).flattenToShortString()
    private val sent = mutableListOf<String>()

    /** 假的 root：记下命令，照 `settings put secure <键> '<值>'` 改设置。 */
    private fun root(command: String): CommandResult {
        sent += command
        val match = Regex("settings put secure (\\S+) '([^']*)'").matchEntire(command)
        match?.destructured?.let { (key, value) ->
            Settings.Secure.putString(app.contentResolver, key, value)
        }
        return CommandResult(if (match != null) 0 else 1, "", "")
    }

    @Before
    fun zetaIsTheAssistant() {
        shadowOf(app.getSystemService(RoleManager::class.java))
            .addHeldRole(RoleManager.ROLE_ASSISTANT)
        Settings.Secure.putString(
            app.contentResolver,
            "assistant",
            "${app.packageName}/com.dzshzx.zeta.assistant.ZetaVoiceInteractionService",
        )
    }

    private fun recognizer(value: String?) =
        Settings.Secure.putString(app.contentResolver, SpeechBackend.SETTING, value)

    private fun row(): RecognizerRow = recognizerRow(AssistantRole.owner(app))

    private fun assertRed(row: RecognizerRow) {
        assertEquals(Strings.settingsAssistantNotZeta(), row.value)
        assertEquals(Strings.settingsAssistantRecognizerBroken(), row.warning)
    }

    private fun assertClaimed() {
        assertEquals(listOf("settings put secure ${SpeechBackend.SETTING} '$ours'"), sent)
        assertEquals(ours, Settings.Secure.getString(app.contentResolver, SpeechBackend.SETTING))
        val after = row()
        assertNull("换好后不标红", after.warning)
        assertTrue(after.value, after.value.contains("Zeta"))
    }

    @Test
    fun emptyRecognizerIsClaimed() {
        recognizer(null)
        assertRed(row())
        AssistantRole.claimRecognizer(app, ::root)
        assertClaimed()
    }

    @Test
    fun someoneElsesRecognizerIsReplaced() {
        recognizer(SpeechBackend.XIAOMI_NAME)
        assertRed(row())
        AssistantRole.claimRecognizer(app, ::root)
        assertClaimed()
    }

    @Test
    fun ownRecognizerIsLeftAlone() {
        recognizer(ours)
        val before = row()
        assertNull(before.warning)
        assertNotNull(before.value)
        AssistantRole.claimRecognizer(app, ::root)
        assertTrue("已经是本包的识别服务：不发 root 命令", sent.isEmpty())
        assertEquals(before, row())
    }

    /** 默认助理不是 Zeta 时不归 Zeta 管：识别服务是谁都不标红。 */
    @Test
    fun otherAssistantIsNeverRed() {
        shadowOf(app.getSystemService(RoleManager::class.java))
            .removeHeldRole(RoleManager.ROLE_ASSISTANT)
        Settings.Secure.putString(
            app.contentResolver,
            "assistant",
            "com.miui.voiceassist/com.xiaomi.voiceassistant.VoiceService",
        )
        recognizer(null)
        assertNull(row().warning)
    }
}
