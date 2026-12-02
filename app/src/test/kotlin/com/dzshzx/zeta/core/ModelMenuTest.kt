package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.hub.HubConfigDecoder
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.core.hub.ZetaHubProtocol
import com.dzshzx.zeta.ui.chat.buildAgentModelEntries
import com.dzshzx.zeta.ui.settings.choiceEntries
import com.dzshzx.zeta.ui.settings.effortRows
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 中枢 `claudecfg.models` 返回的 Claude Code 模型清单样例（按最新/旧版分好层）；截图（ModelMenuShots）也用它。 */
internal val ReportedModelChoices: HubModelChoices =
    HubModelChoices(
        source = HubModelChoices.SOURCE_HARNESS,
        models =
            listOf(
                    Triple("opus", "claude-opus-5-5", "Opus 5.5"),
                    Triple("fable", "claude-fable-5-2", "Fable 5.2"),
                    Triple("sonnet", "claude-sonnet-5-5", "Sonnet 5.5"),
                    Triple("haiku", "claude-haiku-5-5", "Haiku 5.5"),
                )
                .map { (alias, resolved, name) ->
                    HubModelChoice(
                        value = alias,
                        label = name,
                        id = resolved,
                        idName = name,
                        older = false,
                        effortLevels = EffortLevels.map { it.first },
                    )
                } +
                listOf(
                        "claude-opus-5" to "Opus 5",
                        "claude-opus-4-8" to "Opus 4.8",
                        "claude-opus-4-7" to "Opus 4.7",
                        "claude-opus-4-6" to "Opus 4.6",
                        "claude-fable-5-1" to "Fable 5.1",
                        "claude-fable-5" to "Fable 5",
                        "claude-sonnet-5" to "Sonnet 5",
                        "claude-sonnet-4-6" to "Sonnet 4.6",
                        "claude-haiku-4-5-20251001" to "Haiku 4.5",
                    )
                    .map { (id, name) ->
                        HubModelChoice(
                            value = id,
                            label = name,
                            id = id,
                            idName = name,
                            older = true,
                            effortLevels = EffortLevels.map { it.first },
                        )
                    },
    )

/** 中枢 `composer.model` 推送的 Claude Code 模型菜单样例；截图（ModelMenuShots）也用它。 */
internal val ReportedComposerModelMenu: ComposerModelMenu =
    ComposerModelMenu(
        available = true,
        canOpen = true,
        harness = true,
        inUse = "Opus 5.5",
        inUseDefault = true,
        latest =
            ReportedModelChoices.models
                .filterNot { it.older }
                .map { ComposerModelChoice(it.value, it.label) },
        older =
            ReportedModelChoices.models
                .filter { it.older }
                .map { ComposerModelChoice(it.value, it.label) },
    )

/** 中枢下发的模型目录（[HubModelChoices]）、菜单投影（[ComposerModelMenu]）与界面分层菜单（[choiceEntries]）。 */
class ModelMenuTest {
    /** 默认思考强度页：旧版本排在最新的后面；没设过的标成收起，设过的照常列出。 */
    @Test
    fun effortRowsFoldUnsetOlderModels() {
        val rows =
            effortRows(
                ReportedModelChoices,
                ClaudeDefaults(null, null, mapOf("claude-opus-4-6" to "high"), null),
            )
        assertEquals(
            listOf("claude-opus-5-5", "claude-fable-5-2", "claude-sonnet-5-5", "claude-haiku-5-5"),
            rows.filter { !it.older }.map { it.model }.take(4),
        )
        assertEquals(listOf("claude-opus-4-6"), rows.filter { !it.older }.drop(4).map { it.model })
        assertEquals(
            listOf(
                "claude-opus-5",
                "claude-opus-4-8",
                "claude-opus-4-7",
                "claude-fable-5-1",
                "claude-fable-5",
                "claude-sonnet-5",
                "claude-sonnet-4-6",
                "claude-haiku-4-5-20251001",
            ),
            rows.filter { it.older }.map { it.model },
        )
    }

    /** `claudecfg.models` 解码保留全部字段（来源、旧版标记、完整 ID 的可读名、思考强度档位、Orchestrator 预设名）。 */
    @Test
    fun configDecoderPreservesFullHubModelChoices() {
        val raw =
            ZetaHubProtocol.parseObject(
                """
                {
                  "source": "harness",
                  "models": [
                    {
                      "value": "gemini-4-neon",
                      "label": "Gemini 4 Neon",
                      "id": "gemini-4-neon",
                      "older": false,
                      "effortLevels": ["low", "medium", "high", "xhigh"]
                    },
                    {
                      "value": "gemini-pro-orchestrator-neon",
                      "label": "Orchestrator (Neon)",
                      "id": "gemini-pro-orchestrator-neon",
                      "older": false,
                      "effortLevels": [],
                      "orchestrator": true,
                      "preset": "Neon"
                    },
                    {
                      "value": "claude-opus-4-6",
                      "label": "Opus 4.6",
                      "id": "claude-opus-4-6",
                      "idName": "Opus 4.6",
                      "older": true
                    }
                  ]
                }
                """
                    .trimIndent(),
            )
        val decoded = HubConfigDecoder.decodeModels(raw)
        assertTrue(decoded.isHarness)
        assertFalse(decoded.isRelay)
        assertFalse(decoded.isUnknown)
        assertEquals(3, decoded.models.size)

        val neon = decoded.models[0]
        assertEquals("gemini-4-neon", neon.value)
        assertEquals("Gemini 4 Neon", neon.label)
        assertEquals("gemini-4-neon", neon.id)
        assertFalse(neon.older)
        assertEquals(listOf("low", "medium", "high", "xhigh"), neon.effortLevels)
        assertFalse(neon.orchestrator)
        assertEquals("Gemini 4 Neon", neon.presetLabel)

        val orch = decoded.models[1]
        assertTrue(orch.orchestrator)
        assertEquals("Neon", orch.preset)
        assertEquals("Neon", orch.presetLabel)
        assertEquals(emptyList<String>(), orch.effortLevels)

        val older = decoded.models[2]
        assertTrue(older.older)
        assertNull(older.effortLevels)
        assertEquals("Opus 4.6", older.idName)
        assertEquals("", neon.idName)

        val unknown = HubConfigDecoder.decodeModels(ZetaHubProtocol.parseObject("""{}"""))
        assertTrue(unknown.isUnknown)
        assertTrue(unknown.models.isEmpty())
    }

    /** `choiceEntries` 按预分组的 lead / orchestrators / latest / older 直接出树，selected 为 null 时不勾任何项。 */
    @Test
    fun choiceEntriesRendersPreGroupedSectionsAndSelection() {
        val entries =
            choiceEntries(
                latest = listOf("opus" to "Opus 5.5", "sonnet" to "Sonnet 5.5"),
                older = listOf("claude-opus-4-6" to "Opus 4.6"),
                selected = "claude-opus-4-6",
                onPick = {},
                lead = listOf("" to "默认"),
                orchestrators = listOf("orch-a" to "Neon", "orch-b" to "Carbon"),
            )
        val items = entries.single().items
        assertEquals(
            listOf("默认", "Orchestrator", "Opus 5.5", "Sonnet 5.5", "更多模型"),
            items.map { it.text },
        )
        assertFalse(items[0].selected)
        assertNull(items[1].summary)
        assertEquals(
            listOf("Neon", "Carbon"),
            items[1].children?.flatMap { it.items }?.map { it.text },
        )
        assertEquals("Opus 4.6", items[4].summary)
        assertTrue(items[4].children!!.flatMap { it.items }.single().selected)

        // 接旧会话且未在对话内选模型（selected == null）：「默认」也不勾
        val fromSession =
            choiceEntries(
                    latest = listOf("opus" to "Opus 5.5"),
                    selected = null,
                    onPick = {},
                    lead = listOf("" to "默认"),
                )
                .single()
                .items
        assertTrue(fromSession.none { it.selected })
    }

    /** 聊天页菜单：接旧会话且未在对话内选模型时不勾「默认」；中转不列「默认」；点「默认」回传 null。 */
    @Test
    fun buildAgentModelEntriesHandlesSessionRestoreRelayAndUnavailable() {
        val picked = mutableListOf<String?>()
        val resumedEntries =
            buildAgentModelEntries(
                menu =
                    ComposerModelMenu(
                        available = true,
                        canOpen = true,
                        harness = true,
                        chosen = "",
                        inUse = "Sonnet 5.5",
                        inUseDefault = false,
                        latest = listOf(ComposerModelChoice("opus", "Opus 5.5")),
                    ),
                harness = Harnesses.CLAUDE,
                canSwitchHarness = false,
                modelFromSession = true,
                onSelectHarness = {},
                onSelectModel = { picked += it },
            )
        val resumedItems = resumedEntries.single().items
        assertEquals(listOf("默认", "Opus 5.5"), resumedItems.map { it.text })
        assertTrue(resumedItems.none { it.selected })
        resumedItems.first().onClick?.invoke()
        assertEquals(listOf<String?>(null), picked)

        // 新对话默认选中「默认」
        val freshItems =
            buildAgentModelEntries(
                    menu =
                        ComposerModelMenu(
                            available = true,
                            canOpen = true,
                            harness = true,
                            latest = listOf(ComposerModelChoice("opus", "Opus 5.5")),
                        ),
                    harness = Harnesses.CLAUDE,
                    canSwitchHarness = false,
                    modelFromSession = false,
                    onSelectHarness = {},
                    onSelectModel = {},
                )
                .single()
                .items
        assertTrue(freshItems.first().selected)

        // 中转模式无「默认」项
        val relayItems =
            buildAgentModelEntries(
                    menu =
                        ComposerModelMenu(
                            available = true,
                            canOpen = true,
                            harness = false,
                            latest = listOf(ComposerModelChoice("r1", "Relay 1")),
                        ),
                    harness = Harnesses.CLAUDE,
                    canSwitchHarness = false,
                    modelFromSession = false,
                    onSelectHarness = {},
                    onSelectModel = {},
                )
                .single()
                .items
        assertEquals(listOf("Relay 1"), relayItems.map { it.text })

        // 模型菜单不可用时：允许切工具的新对话只保留工具切换，已有对话返回空列表
        val unavailableNew =
            buildAgentModelEntries(
                menu = ComposerModelMenu(available = false),
                harness = Harnesses.CLAUDE,
                canSwitchHarness = true,
                modelFromSession = false,
                onSelectHarness = {},
                onSelectModel = {},
            )
        assertEquals(1, unavailableNew.size)
        val unavailableExisting =
            buildAgentModelEntries(
                menu = ComposerModelMenu(available = false),
                harness = Harnesses.CLAUDE,
                canSwitchHarness = false,
                modelFromSession = false,
                onSelectHarness = {},
                onSelectModel = {},
            )
        assertTrue(unavailableExisting.isEmpty())
    }
}
