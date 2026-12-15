package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.width
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test

class FilterPillRowTest : ComposeUiTest() {
    @Test
    fun keepsIdSeparateFromLabelAndClearsRepeatedSelection() {
        var filter by mutableStateOf("MAIN")
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                FilterPillRow(filter, { filter = it }, Modifier.width(140.dp), ignoreCase = true) {
                    option("", "全部")
                    option("main", "#main")
                    option("other", "其他频道")
                }
            }
        }
        compose.onNodeWithText("#main").assertIsSelected().performClick()
        compose.onNodeWithText("全部").assertIsSelected()
        assertEquals("", filter)
        compose.onNodeWithText("其他频道").performScrollTo().performClick()
        compose.onNodeWithText("其他频道").assertIsSelected()
        assertEquals("other", filter)
        compose.onNodeWithText("全部").performScrollTo().performClick()
        compose.onNodeWithText("其他频道").assertIsNotSelected()
        assertEquals("", filter)
    }

    @Test
    fun distinguishesCaseSensitiveIdsByDefault() {
        var filter by mutableStateOf("A")
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                FilterPillRow(filter, { filter = it }) {
                    option("A")
                    option("a")
                }
            }
        }
        compose.onNodeWithText("A").assertIsSelected()
        compose.onNodeWithText("a").assertIsNotSelected().performClick()
        compose.onNodeWithText("a").assertIsSelected()
        assertEquals("a", filter)
    }
}
