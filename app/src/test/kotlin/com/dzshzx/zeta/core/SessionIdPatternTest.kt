package com.dzshzx.zeta.core

import com.dzshzx.zeta.ui.markdown.conversationLinkId
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Go/Kotlin 双端共享的 `SessionIdPattern` 契约向量测试（`^[A-Za-z0-9][A-Za-z0-9_-]{7,127}$`）。 */
class SessionIdPatternTest {
    private val validVectors =
        listOf(
            "0a1b2c3d-0000-4000-8000-000000000001",
            "ABCDEF01-2345-6789-ABCD-EF0123456789",
            "abcd1234",
            "A1_b-2C3",
            "agy_session_2026-01",
            "codex-rollout_99887766",
            "0" + "a".repeat(127),
            "Z" + "_-".repeat(63) + "9",
        )

    private val invalidVectors =
        listOf(
            "",
            "short",
            "1234567",
            "a" + "b".repeat(128),
            "-abcdef12",
            "_abcdef12",
            ".abcdef12",
            "../etc/passwd",
            "abcd1234/../x",
            "abcd1234/efgh5678",
            "abcd1234\\efgh5678",
            "abcd1234..efgh",
            "abcd1234.efgh",
            "abcd1234:efgh",
            "abcd 1234",
            "abcd\n1234",
            "abcd\t1234",
            "abcd1234\n",
            "abcd1234\t",
            "abcd1234\u0000efgh",
            "\$(id)12345678",
            "r-1/abcd1234",
        )

    @Test
    fun patternMatchesExpectedRegexAndSharedVectors() {
        assertEquals("^[A-Za-z0-9][A-Za-z0-9_-]{7,127}$", SessionIdPattern.pattern)
        for (id in validVectors) {
            assertTrue("应接受合法会话号：$id", SessionIdPattern.matches(id))
        }
        for (id in invalidVectors) {
            assertFalse("应拒绝非法会话号：${id.replace("\u0000", "\\x00")}", SessionIdPattern.matches(id))
        }
    }

    @Test
    fun storageLinkSafetyAndBackupShareUnifiedSessionIdRule() {
        val kept = Storage.keepArguments(validVectors + invalidVectors)
        assertEquals(validVectors.distinct().sorted(), kept)

        for (id in validVectors) {
            assertEquals(id, conversationLinkId("conversation://$id"))
        }
        for (id in invalidVectors.filter { it == it.trim() }) {
            assertNull("conversationLinkId 应拒绝：$id", conversationLinkId("conversation://$id"))
        }

        val validPinnedJson =
            """{"format":"zeta-settings","version":2,"settings":{"pinnedSessions":["r-1/agy_session_2026-01","r-1/codex-rollout_99887766"]}}"""
        val parsedValid = SettingsBackupCore.parse(validPinnedJson) as ParsedBackup.Valid
        assertEquals(
            JsonArray(
                listOf(
                    JsonPrimitive("r-1/agy_session_2026-01"),
                    JsonPrimitive("r-1/codex-rollout_99887766"),
                ),
            ),
            parsedValid.values["pinnedSessions"],
        )

        for (bad in listOf("../escape", "bad:id123", "bad\\id123", "bad id123", "bad\u0000id12")) {
            val escaped = bad.replace("\\", "\\\\").replace("\u0000", "\\u0000")
            val raw =
                """{"format":"zeta-settings","version":2,"settings":{"pinnedSessions":["r-1/$escaped"]}}"""
            val parsedBad = SettingsBackupCore.parse(raw) as ParsedBackup.Valid
            assertTrue("备份置顶应拒绝非法会话号：$bad", parsedBad.skipped.any { it.key == "pinnedSessions" })
        }
    }
}
