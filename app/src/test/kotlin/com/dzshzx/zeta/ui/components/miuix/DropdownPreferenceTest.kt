package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.hasText
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test

/** 下拉选择行（[DropdownPreference]）的点按：选了一项菜单收起、值跟着变，再点还能打开。借截图测试的 Robolectric 环境，不出图。 */
class DropdownPreferenceTest : ShotTest() {
    private fun placed(text: String) =
        compose.onAllNodes(hasText(text) and IsPlaced).fetchSemanticsNodes().size

    @Test
    fun pickThenReopen() {
        var selected by mutableIntStateOf(0)
        val items = listOf("甲项", "乙项")
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                MiuixPage(title = "页") {
                    item {
                        DropdownPreference("一行", items, selected, { selected = it })
                    }
                }
            }
        }
        settle()
        compose.tap("一行")
        settle()
        assertEquals("菜单没打开", 1, placed("乙项"))
        compose.tap("乙项")
        settle()
        assertEquals(1, selected)
        assertEquals("菜单没收起", 0, placed("甲项"))
        compose.tap("一行")
        settle()
        assertEquals("再点没打开", 1, placed("甲项"))
    }
}
