package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.HarnessOption
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.ui.chat.permissionModesOf
import com.dzshzx.zeta.ui.chat.toolPermissionsOf
import org.junit.Assert.assertEquals
import org.junit.Test

class HarnessSettingsPreferencesTest {
    @Test
    fun dynamicDescriptorOptionsAndToolPermissionFallback() {
        val custom =
            HarnessDesc(
                name = Harnesses.AGY,
                permissionModeOptions = listOf(HarnessOption("custom-mode", "Custom Mode")),
                toolPermissionOptions =
                    listOf(
                        HarnessOption("review", "Review"),
                        HarnessOption("auto", "Auto"),
                    ),
            )
        assertEquals(listOf("custom-mode" to "Custom Mode"), permissionModesOf(custom))
        val toolChoices = toolPermissionsOf(custom)
        assertEquals(listOf("review" to "Review", "auto" to "Auto"), toolChoices)
        assertEquals("review", effectiveToolPermission(null, toolChoices))
        assertEquals("review", effectiveToolPermission("", toolChoices))
        assertEquals("auto", effectiveToolPermission("auto", toolChoices))
    }
}
