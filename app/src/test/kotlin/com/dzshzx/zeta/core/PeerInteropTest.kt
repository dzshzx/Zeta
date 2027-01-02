package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.conv.userPromptOf
import com.dzshzx.zeta.core.hub.wire.ChatItemWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.peerSenderTitle
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PeerInteropTest {
    private fun decodeChatItem(o: kotlinx.serialization.json.JsonObject): ChatItem =
        HubWireJson.decode(ChatItemWire.serializer(), o, "chat_item").toChatItem()

    @Test
    fun peerItemDefaultCompatAndRoundTrip() {
        val legacy =
            Json.parseToJsonElement("""{"kind":"user","id":"u1","text":"hello","peer":"alpha"}""")
                .jsonObject
        val legacyItem = decodeChatItem(legacy) as UserItem
        assertEquals("alpha", legacyItem.peer)
        assertNull(legacyItem.peerSession)
        assertNull(legacyItem.peerHarness)

        val full =
            Json.parseToJsonElement(
                    """{"kind":"user","id":"u2","text":"跨工具","peer":"Codex 助手","peer_session":"11111111-1111-4111-8111-111111111111","peer_harness":"codex"}""",
                )
                .jsonObject
        val fullItem = decodeChatItem(full) as UserItem
        assertEquals("Codex 助手", fullItem.peer)
        assertEquals("11111111-1111-4111-8111-111111111111", fullItem.peerSession)
        assertEquals("codex", fullItem.peerHarness)
        assertEquals(fullItem, decodeChatItem(chatItemJson(fullItem)))
    }

    @Test
    fun peerHoldRequestRespectsCanDeliverFalseAndMissing() {
        val omitted =
            userPromptOf(
                Json.parseToJsonElement(
                        """{
                    "kind": "peer_hold",
                    "request_id": "peer:h0",
                    "peer_from": "peer-ro",
                    "peer_harness": "claude",
                    "peer_cause": "permissionMismatch",
                    "peer_preview": "只读省略字段"
                }""",
                    )
                    .jsonObject,
            )
                as PeerHoldRequest
        assertFalse(omitted.peerCanDeliver)
        assertFalse(omitted.peerCanAlways)
        assertEquals("peer-ro", omitted.peerFrom)

        val explicitFalse =
            userPromptOf(
                Json.parseToJsonElement(
                        """{
                    "kind": "peer_hold",
                    "request_id": "peer:h1",
                    "peer_from": "peer-ro2",
                    "peer_can_deliver": false
                }""",
                    )
                    .jsonObject,
            )
                as PeerHoldRequest
        assertFalse(explicitFalse.peerCanDeliver)

        val allowed =
            userPromptOf(
                Json.parseToJsonElement(
                        """{
                    "kind": "peer_hold",
                    "request_id": "peer:h2",
                    "peer_from": "peer-ok",
                    "peer_session": "22222222-2222-4222-8222-222222222222",
                    "peer_harness": "codex",
                    "peer_cause": "loopGuard",
                    "peer_preview": "放行消息",
                    "peer_truncated": true,
                    "peer_can_deliver": true,
                    "peer_can_always": true
                }""",
                    )
                    .jsonObject,
            )
                as PeerHoldRequest
        assertTrue(allowed.peerCanDeliver)
        assertTrue(allowed.peerCanAlways)
        assertTrue(allowed.peerTruncated)
        assertEquals("22222222-2222-4222-8222-222222222222", allowed.peerSession)
    }

    @Test
    fun peerSenderTitleFormatsWithAndWithoutHarness() {
        assertEquals(Strings.chatFromSession("alpha"), peerSenderTitle("alpha", null))
        assertEquals(Strings.chatFromSession("alpha"), peerSenderTitle("alpha", ""))
        assertEquals(
            Strings.chatFromSessionWithHarness(Harnesses.shortTitle("codex"), "alpha"),
            peerSenderTitle("alpha", "codex"),
        )
    }
}
