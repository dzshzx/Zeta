package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import java.time.DayOfWeek
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DayPillsTest : ComposeUiTest() {
    @Test
    fun narrowWeekWrapsAndKeepsDaysIndependent() {
        val language = UiLanguage.current
        try {
            UiLanguage.current = UiLanguage.ENGLISH
            var days by mutableStateOf(setOf(DayOfWeek.MONDAY))
            compose.setContent {
                ZetaTheme(windowBackdrop = false) {
                    CompositionLocalProvider(LocalDensity provides Density(2f, fontScale = 1.8f)) {
                        Box(Modifier.width(280.dp)) { DayPills(days) { days = it } }
                    }
                }
            }
            val options =
                DayOfWeek.entries.map { day ->
                    val node = compose.onNodeWithText(Schedules.dayShort(day)).assertIsDisplayed()
                    assertEquals(
                        Role.Checkbox,
                        node.fetchSemanticsNode().config[SemanticsProperties.Role],
                    )
                    node
                }
            assertTrue(options.last().getBoundsInRoot().top > options.first().getBoundsInRoot().top)
            options.first().assertIsOn()
            options.last().assertIsOff().performClick()
            options.last().assertIsOn()
            options.first().assertIsOn().performClick()
            assertEquals(setOf(DayOfWeek.SUNDAY), days)
        } finally {
            UiLanguage.current = language
        }
    }
}
