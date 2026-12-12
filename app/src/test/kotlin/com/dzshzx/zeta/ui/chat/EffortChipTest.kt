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
import com.dzshzx.zeta.core.conv.ComposerSpeed
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** [EffortChip]、[effortGauge] 与 [effortMenuEntries] 的刻度缩放、全部档位包含（没声明档位时不含不思考）与超范围值勾选。 */
class EffortChipTest : ComposeUiTest() {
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

    /** Ultracode 是菜单末尾单独一组的开关：不打勾（菜单里只有档位一个勾），图标分开关，读屏念开没开；开着时表盘压在闪电上。 */
    @Test
    fun ultracodeToggleGroupAndBoltGauge() {
        val levels = EffortLevels.filter { it.first in listOf("low", "high") }
        assertEquals(1, effortMenuEntries("默认", "high", levels, ultracode = null, onPick = {}).size)
        val toggled = mutableListOf<Boolean>()
        for (on in listOf(false, true)) {
            val groups =
                effortMenuEntries(
                    "默认",
                    "high",
                    levels,
                    ultracode = on,
                    onUltracode = { toggled += it },
                    onPick = {},
                )
            assertEquals(2, groups.size)
            val item = groups[1].items.single()
            assertEquals("Ultracode", item.text)
            assertSame(if (on) ZetaIcons.UltracodeOn else ZetaIcons.UltracodeOff, item.icon)
            assertEquals(
                if (on) Strings.composerUltracodeOn() else Strings.composerUltracodeOff(),
                item.stateDescription,
            )
            assertEquals(1, groups.sumOf { g -> g.items.count { it.selected } })
            item.onClick?.invoke()
        }
        assertEquals(listOf(true, false), toggled)

        // 模型不支持思考强度：只有 Ultracode 那组；选过的档位照列，好退回默认
        val toggleOnly = effortMenuEntries("默认", null, emptyList(), ultracode = false, onPick = {})
        assertEquals(listOf("Ultracode"), toggleOnly.flatMap { g -> g.items.map { it.text } })
        assertEquals(
            2,
            effortMenuEntries("默认", "high", emptyList(), ultracode = false, onPick = {}).size,
        )

        val plain = effortGauge(2, 4)
        val bolt = effortGauge(2, 4, ultracode = true)
        assertTrue(plain !== bolt)
        assertSame(bolt, effortGauge(2, 4, ultracode = true))
        assertEquals(
            plain.root.filterIsInstance<VectorPath>().size + 1,
            bolt.root.filterIsInstance<VectorPath>().size,
        )
    }

    /** 速度档是档位后面单独一组单选，勾在生效的那一档；模型不支持思考强度时只列这一组。 */
    @Test
    fun speedGroupChecksActiveAndReportsPick() {
        val speed =
            ComposerSpeed(
                "priority",
                listOf(
                    "default" to "标准",
                    "priority" to "Fast",
                    "ultrafast" to "Ultrafast",
                ),
            )
        val levels = EffortLevels.filter { it.first in listOf("low", "high") }
        val picked = mutableListOf<String>()
        val groups =
            effortMenuEntries(
                "默认",
                "high",
                levels,
                speed = speed,
                onSpeed = { picked += it },
                onPick = {},
            )
        assertEquals(2, groups.size)
        assertEquals(speed.choices.map { it.second }, groups[1].items.map { it.text })
        assertEquals(listOf(false, true, false), groups[1].items.map { it.selected })
        assertEquals(
            listOf(ZetaIcons.UltracodeOff, ZetaIcons.UltracodeOn, ZetaIcons.BoltDouble),
            groups[1].items.map { it.icon },
        )
        // 档位前面是对应格数的刻度表，「默认」刻度全暗；整个菜单都不打勾
        assertEquals(List(3) { effortGauge(it, 2) }, groups[0].items.map { it.icon })
        assertTrue(groups.all { g -> g.items.none { it.check } })
        groups[1].items.forEach { it.onClick?.invoke() }
        assertEquals(listOf("default", "priority", "ultrafast"), picked)

        val speedOnly = effortMenuEntries("默认", null, emptyList(), speed = speed, onPick = {})
        assertEquals(speed.choices.map { it.second }, speedOnly.single().items.map { it.text })
    }

    /** 比标准快时按钮的读屏说明带上速度，点菜单里的一档报出它的值。 */
    @Test
    fun effortChipSaysFasterSpeedAndPicksFromMenu() {
        val picked = mutableListOf<String>()
        val speed = ComposerSpeed("priority", listOf("default" to "标准", "priority" to "Fast"))
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold(containerColor = MiuixTheme.colorScheme.surface) { padding ->
                    Box(Modifier.fillMaxSize().padding(padding).padding(16.dp)) {
                        EffortChip(
                            effort = "high",
                            applied = "high",
                            allowed = listOf("low", "high"),
                            onChange = {},
                            speed = speed,
                            onSpeed = { picked += it },
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        val description = Strings.composerEffortDescriptionSpeed(effortLabel("high")!!, "Fast")
        compose.onNode(hasContentDescription(description)).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("标准").performClick()
        compose.waitForIdle()
        assertEquals(listOf("default"), picked)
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
