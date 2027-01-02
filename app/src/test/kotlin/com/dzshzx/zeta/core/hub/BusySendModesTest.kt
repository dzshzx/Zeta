package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.convMessageOf
import com.dzshzx.zeta.core.hub.wire.ChatWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class BusySendModesTest {
    @Test
    fun normalizeMapsThreeModesAndLegacyAliases() {
        assertEquals(BusySendModes.AFTER_STEP, BusySendModes.normalize(null))
        assertEquals(BusySendModes.AFTER_STEP, BusySendModes.normalize(""))
        assertEquals(BusySendModes.AFTER_STEP, BusySendModes.normalize("   "))
        assertEquals(BusySendModes.AFTER_STEP, BusySendModes.normalize("queue"))
        assertEquals(BusySendModes.AFTER_STEP, BusySendModes.normalize("after_step"))
        assertEquals(BusySendModes.AFTER_STEP, BusySendModes.normalize("unknown"))

        assertEquals(BusySendModes.INTERRUPT, BusySendModes.normalize("interrupt"))
        assertEquals(BusySendModes.INTERRUPT, BusySendModes.normalize("steer"))
        assertEquals(BusySendModes.INTERRUPT, BusySendModes.normalize(" interrupt "))
        assertEquals(BusySendModes.INTERRUPT, BusySendModes.normalize(" steer "))

        assertEquals(BusySendModes.AFTER_TURN, BusySendModes.normalize("after_turn"))
        assertEquals(BusySendModes.AFTER_TURN, BusySendModes.normalize(" after_turn "))
    }

    @Test
    fun hubPrefsDefaultsAndWireRoundTrip() {
        val defaults =
            HubPrefs(
                dark = null,
                autoLoadRemoteImages = false,
            )
        assertEquals(BusySendModes.AFTER_STEP, defaults.busySendMode)

        val decodedLegacyQueue =
            HubConfigDecoder.decodePrefs(HubWireJson.parseObject("""{"busy_send_mode":"queue"}"""))
        assertEquals(BusySendModes.AFTER_STEP, decodedLegacyQueue.busySendMode)

        val decodedLegacySteer =
            HubConfigDecoder.decodePrefs(HubWireJson.parseObject("""{"busy_send_mode":"steer"}"""))
        assertEquals(BusySendModes.INTERRUPT, decodedLegacySteer.busySendMode)

        val decodedAfterTurn =
            HubConfigDecoder.decodePrefs(
                HubWireJson.parseObject("""{"busy_send_mode":"after_turn"}"""),
            )
        assertEquals(BusySendModes.AFTER_TURN, decodedAfterTurn.busySendMode)

        val decodedMissing = HubConfigDecoder.decodePrefs(HubWireJson.parseObject("""{}"""))
        assertEquals(BusySendModes.AFTER_STEP, decodedMissing.busySendMode)

        val encoded =
            HubConfigDecoder.encodePrefsPatch(
                HubPrefsPatch(busySendMode = BusySendModes.AFTER_TURN),
            )
        assertEquals(
            "after_turn",
            encoded["busy_send_mode"]?.toString()?.trim('"'),
        )
    }

    @Test
    fun queuedWaitModeAndCanCancelDecodeFromRawComposerAndJson() {
        val chatRaw =
            HubChatDecoder.fromChatWire(
                    HubWireJson.decode(
                        ChatWire.serializer(),
                        HubWireJson.parseObject(
                            """{"conv_id":"c1","raw_queued":[""" +
                                """{"uuid":"r1","text":"不可撤回","wait_mode":"after_step","can_cancel":false},""" +
                                """{"uuid":"r2","text":"整轮后","wait_mode":"after_turn","can_cancel":true},""" +
                                """{"uuid":"r3","text":"缺省"}]}""",
                        ),
                        "chat",
                    ),
                    isDelta = false,
                )
                .state
                .queued
        assertEquals(
            listOf(
                ConvMessage("r1", "不可撤回", waitMode = "after_step", canCancel = false),
                ConvMessage("r2", "整轮后", waitMode = "after_turn", canCancel = true),
                ConvMessage("r3", "缺省", waitMode = "", canCancel = true),
            ),
            chatRaw,
        )

        val chatPreview =
            HubChatDecoder.fromChatWire(
                    HubWireJson.decode(
                        ChatWire.serializer(),
                        HubWireJson.parseObject(
                            """{"conv_id":"c1","composer":{"queued":[""" +
                                """{"uuid":"c1","preview":"已注入","wait_mode":"after_step","can_cancel":false},""" +
                                """{"uuid":"c2","preview":"整轮","wait_mode":"after_turn","can_cancel":null}]}}""",
                        ),
                        "chat",
                    ),
                    isDelta = false,
                )
                .state
                .queued
        assertEquals("after_step", chatPreview[0].waitMode)
        assertFalse(chatPreview[0].canCancel)
        assertEquals("after_turn", chatPreview[1].waitMode)
        assertTrue(chatPreview[1].canCancel)

        val direct =
            convMessageOf(
                HubWireJson.parseObject(
                    """{"uuid":"d1","text":"hi","wait_mode":"after_turn","can_cancel":false}""",
                ),
            )
        assertEquals("after_turn", direct.waitMode)
        assertFalse(direct.canCancel)
    }
}
