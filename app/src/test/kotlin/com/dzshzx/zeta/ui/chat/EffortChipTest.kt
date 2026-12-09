package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.VectorPath
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** [EffortChip]、[effortGauge] 与 [effortMenuEntries] 的刻度缩放、全部档位包含（没声明档位时不含不思考）与超范围值勾选。 */
class EffortChipTest : ShotTest() {
    @Test
    fun effortGaugeScalesToStepCountAndCaches() {
        for (steps in listOf(3, 4, 5, 6)) {
            for (level in 0..steps) {
                val icon = effortGauge(level, steps)
                assertSame(icon, effortGauge(level, steps))
                val paths = icon.root.filterIsInstance<VectorPath>()
                // steps 段刻度弧 + 1 条指针 + 1 个中心圆点
                assertEquals(steps + 2, paths.size)
                val litAlphas = paths.take(steps).map { it.strokeAlpha }
                assertEquals(
                    (0 until steps).map { i -> if (i < level) 1f else 0.4f },
                    litAlphas,
                )
            }
        }
    }

    @Test
    fun effortMenuEntriesIncludeUltraAndOutOfRangeSelectedFallback() {
        val threeLevels = EffortLevels.filter { it.first in listOf("low", "medium", "high") }
        val picked = mutableListOf<String?>()
        val outOfRange =
            effortMenuEntries(
                    defaultText = "默认",
                    effort = "ultra",
                    shownLevels = threeLevels,
                    onPick = { picked += it },
                )
                .single()
                .items
        assertEquals(listOf("默认", "低", "中", "高", "极致"), outOfRange.map { it.text })
        assertEquals(listOf(false, false, false, false, true), outOfRange.map { it.selected })
        outOfRange.last().onClick?.invoke()
        outOfRange[1].onClick?.invoke()
        assertEquals(listOf<String?>("ultra", "low"), picked)

        val all =
            effortMenuEntries(
                    defaultText = "默认",
                    effort = "ultra",
                    shownLevels = EffortLevels,
                    onPick = {},
                )
                .single()
                .items
        assertEquals(
            listOf("默认", "不思考", "低", "中", "高", "超高", "最高", "极致"),
            all.map { it.text },
        )
        assertEquals(1, all.count { it.selected })
        assertTrue(all.last().selected)
    }

    @Test
    fun effortChipOpensMenuWithOutOfRangeFallbackAndSixLevels() {
        val chosen = mutableListOf<String?>()
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold(containerColor = MiuixTheme.colorScheme.surface) { padding ->
                    Box(Modifier.fillMaxSize().padding(padding).padding(16.dp)) {
                        EffortChip(
                            effort = "ultra",
                            applied = "high",
                            allowed = listOf("low", "medium", "high"),
                            onChange = { chosen += it },
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNode(hasContentDescription(Strings.chatEffort(), substring = true)).performClick()
        compose.waitForIdle()

        compose.onNodeWithText(effortLabel("ultra")!!).assertExists()
        compose.onNodeWithText(effortLabel("medium")!!).performClick()
        compose.waitForIdle()
        assertEquals(listOf<String?>("medium"), chosen)
    }

    @Test
    fun effortChipWithoutAllowedListsFallbackLevelsWithoutNone() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold(containerColor = MiuixTheme.colorScheme.surface) { padding ->
                    Box(Modifier.fillMaxSize().padding(padding).padding(16.dp)) {
                        EffortChip(effort = null, applied = "high", onChange = {})
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNode(hasContentDescription(Strings.chatEffort(), substring = true)).performClick()
        compose.waitForIdle()

        compose.onNodeWithText(effortLabel("low")!!).assertExists()
        compose.onNodeWithText(effortLabel("ultra")!!).assertExists()
        compose.onAllNodesWithText(effortLabel("none")!!).assertCountEquals(0)
    }

    @Test
    fun effortChipHidesWhenAllowedIsEmpty() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold(containerColor = MiuixTheme.colorScheme.surface) { padding ->
                    Box(Modifier.fillMaxSize().padding(padding).padding(16.dp)) {
                        EffortChip(
                            effort = "high",
                            applied = "high",
                            allowed = emptyList(),
                            onChange = {},
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.chatEffort(), substring = true).assertCountEquals(0)
    }
}
