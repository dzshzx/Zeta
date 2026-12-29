package com.dzshzx.zeta.phone

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PhoneDeviceProfileTest {
    @Test
    fun instructionLineIsSingleConstantLineWithZeroDynamicWords() {
        val profile =
            PhoneDeviceProfile(
                model = "Xiaomi 17",
                androidVersion = "17",
                osVersion = "OS4.0.1.0",
                soc = "SM8850",
                rootGranted = true,
            )
        val line = profile.toInstructionLine()
        assertFalse("画像必须是单行：$line", '\n' in line)
        assertTrue(line.startsWith("Device profile (static): "))
        assertTrue(line.contains("Xiaomi 17"))
        assertTrue(line.contains("Android 17"))
        assertTrue(line.contains("HyperOS 4.0.1.0"))
        assertTrue(line.contains("SoC SM8850"))
        assertTrue(line.contains("root=yes"))

        val dynamicTerms =
            listOf("battery", "%", "°C", "wifi", "foreground", "memory", "uptime", "UTC")
        for (term in dynamicTerms) {
            assertFalse("静态画像严禁包含动态词 '$term'：$line", line.contains(term, ignoreCase = true))
        }
    }

    @Test
    fun instructionsForInjectsProfileWithoutTrimmingOrScreenshotPixels() {
        val profile =
            PhoneDeviceProfile(
                model = "Xiaomi 17",
                androidVersion = "17",
                osVersion = "HyperOS 4.0",
                soc = "SM8850",
                rootGranted = true,
            )
        val combined = PhoneToolCatalog.instructionsFor(profile)
        assertTrue(combined.contains("coordinate_space"))
        assertTrue(combined.contains("release_gui"))
        assertTrue(combined.contains(profile.toInstructionLine()))
        assertFalse(
            "U4 应清除旧 screenshot pixels 文案",
            combined.contains("screenshot pixels", ignoreCase = true),
        )
        assertFalse(
            "应保持宿主中立，避免硬编码 Bash 工具名",
            combined.contains("Bash tool", ignoreCase = true),
        )
        assertTrue("总工具数应为 36（含 release_gui 与 run_steps）", PhoneToolCatalog.tools.size == 36)
        assertTrue(PhoneToolCatalog.tools.any { it.name == "release_gui" })
        assertTrue(PhoneToolCatalog.tools.any { it.name == "run_steps" })
    }
}
