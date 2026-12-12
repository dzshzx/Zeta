package com.dzshzx.zeta.assistant

import com.dzshzx.zeta.RobolectricTests
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
class AssistantRoleTest {
    private val ours = "com.dzshzx.zeta.dev/com.dzshzx.zeta.assistant.ZetaRecognitionService"

    @Test
    fun recognizerCommandOnlyWhenNotAlreadyOurs() {
        assertNull(AssistantRole.recognizerCommand(ours, ours))
        assertNull(
            AssistantRole.recognizerCommand(
                "com.dzshzx.zeta/.assistant.ZetaRecognitionService",
                "com.dzshzx.zeta/com.dzshzx.zeta.assistant.ZetaRecognitionService",
            ),
        )
        assertEquals(
            "settings put secure voice_recognition_service '$ours'",
            AssistantRole.recognizerCommand(null, ours),
        )
        assertEquals(
            "settings put secure voice_recognition_service '$ours'",
            AssistantRole.recognizerCommand("", ours),
        )
        assertEquals(
            "settings put secure voice_recognition_service '$ours'",
            AssistantRole.recognizerCommand("com.xiaomi.mibrain.speech/.asr.AsrService", ours),
        )
    }

    @Test
    fun keepsOnBootWhenZetaAssistantHasItsOwnRecognizer() {
        val dev = "com.dzshzx.zeta.dev"
        assertTrue(
            AssistantOwner(self = true, packageName = dev, label = null, recognizerPackage = dev)
                .keepsOnBoot,
        )
        assertFalse(
            AssistantOwner(self = true, packageName = dev, label = null, recognizerPackage = null)
                .keepsOnBoot,
        )
        assertFalse(
            AssistantOwner(
                    self = false,
                    packageName = "com.dzshzx.zeta",
                    label = null,
                    recognizerPackage = dev,
                )
                .keepsOnBoot,
        )
        assertTrue(
            AssistantOwner(
                    self = false,
                    packageName = "com.miui.voiceassist",
                    label = null,
                    recognizerPackage = null,
                )
                .keepsOnBoot,
        )
        assertEquals("未设置", AssistantOwner(true, dev, null, null).recognizerSummary)
        assertEquals("Zeta 测试版", AssistantOwner(true, dev, null, dev).recognizerSummary)
        assertEquals("Zeta 正式版", AssistantOwner(false, "com.dzshzx.zeta", null, null).summary)
    }
}
