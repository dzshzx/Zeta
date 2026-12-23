package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.CommandResult
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PhoneToolsFastGuiTest {
    private val settingsApp =
        InstalledApps.Launcher(
            label = "设置",
            packageName = "com.android.settings",
            activity = ".Settings",
        )

    private fun snapOf(vararg items: Triple<String, Int, Int>): ScreenSnapshot =
        ScreenSnapshot(
            found = items.map { (label, x, y) -> PhoneTools.Seen(null, x, y, label) },
            lines = items.mapIndexed { i, (label, x, y) -> "[$i] Button \"$label\" ($x,$y) 可点" },
            topApp = "com.android.settings",
        )

    @Test
    fun openRequestAcceptsPackageAlias() {
        val parsed = OpenRequest.parse(buildJsonObject { put("package", "com.android.settings") })
        assertNotNull(parsed.value)
        assertEquals("com.android.settings", parsed.value!!.app)
    }

    @Test
    fun observeModeParsesAllValues() {
        assertEquals(ObserveMode.FAST_VISION, ObserveMode.parse("fast_vision"))
        assertEquals(ObserveMode.FAST_VISION, ObserveMode.parse("vision"))
        assertEquals(ObserveMode.TREE, ObserveMode.parse("tree"))
        assertEquals(ObserveMode.HYBRID, ObserveMode.parse("hybrid"))
        assertEquals(ObserveMode.NONE, ObserveMode.parse("none"))
        assertEquals(ObserveMode.AUTO, ObserveMode.parse(null))
        assertEquals(ObserveMode.AUTO, ObserveMode.parse("unknown"))
    }

    @Test
    fun visionGridChangeDetectionDistinguishesStaticVsMoved() {
        val a = ByteArray(128) { 100.toByte() }
        val sameWithTinyJitter = ByteArray(128) { i -> (if (i == 0) 103 else 100).toByte() }
        val moved = ByteArray(128) { i -> (if (i < 64) 40 else 180).toByte() }
        assertTrue(isVisionUnchanged(a, sameWithTinyJitter))
        assertFalse(isVisionUnchanged(a, moved))
    }

    @Test
    fun fastVisionSkipsControlTreeSnapshotAndReturnsCompactHeader() {
        var snapshotCalls = 0
        val display = FakeAgentDisplay(displayId = 7)
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ ->
                    snapshotCalls++
                    snapOf(Triple("搜索", 500, 100))
                },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val phone = testPhoneTools(shell = shell, observer = observer, createDisplay = { display })

        val openReply =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("package", "com.android.settings")
                        put("observe_mode", "fast_vision")
                    },
                ),
            )
        assertFalse(toolTextOf(openReply), toolIsError(openReply))
        assertEquals("fast_vision 不应触发无障碍树快照", 0, snapshotCalls)
        val content = (openReply["result"] as JsonObject)["content"] as JsonArray
        assertEquals(2, content.size)
        assertTrue(toolTextOf(openReply).contains("bg(7) 1080x2400"))
        assertTrue(toolTextOf(openReply).contains("normalized 0..999"))
    }

    @Test
    fun runStepsBatchesOpenTapKeyAndReleaseUsingFastVdHelperInjection() {
        val display = FakeAgentDisplay(displayId = 7).apply { injectResult = true }
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("项1", 200, 400)) },
            )
        val phone = testPhoneTools(shell = shell, observer = observer, createDisplay = { display })

        val reply =
            phone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        put("coordinate_space", "normalized")
                        put("observe_mode", "none")
                        put("step_delay_ms", 0)
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "open_app")
                                put("package", "com.android.settings")
                            }
                            addJsonObject {
                                put("op", "tap")
                                put("x", 500)
                                put("y", 500)
                            }
                            addJsonObject {
                                put("op", "press_key")
                                put("key", "back")
                            }
                            addJsonObject {
                                put("op", "release_gui")
                                put("close_background", true)
                            }
                        }
                    },
                ),
            )
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertTrue(toolTextOf(reply).contains("4/4"))
        assertTrue(display.injectedEvents.any { it.startsWith("tap:") })
        assertTrue(display.injectedEvents.contains("key:4"))
        assertEquals(1, display.closeCalls)
        assertFalse(
            "走 VdHelper 常驻注入不应冷起 input keyevent",
            shell.commands.any { it.contains("input -d 7 keyevent") },
        )
    }

    @Test
    fun runStepsAbortsImmediatelyOnInvalidStepAndReportsExecutedCount() {
        val display = FakeAgentDisplay(displayId = 7).apply { injectResult = true }
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("项1", 200, 400)) },
            )
        val phone = testPhoneTools(shell = shell, observer = observer, createDisplay = { display })

        val reply =
            phone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        put("step_delay_ms", 0)
                        put("observe_mode", "tree")
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "open_app")
                                put("app", "设置")
                            }
                            addJsonObject {
                                put("op", "tap")
                                put("x", 500)
                                put("y", 500)
                                put("coordinate_space", "normalized")
                            }
                            addJsonObject {
                                put("op", "unknown_op")
                            }
                            addJsonObject {
                                put("op", "press_key")
                                put("key", "back")
                            }
                        }
                    },
                ),
            )
        assertTrue(toolIsError(reply))
        assertTrue(toolTextOf(reply).contains("已执行 2/4 步"))
        assertFalse("中止后不应继续执行后续按键", display.injectedEvents.contains("key:4"))
    }

    @Test
    fun runStepsTargetsMainDisplayWhenStepOpensMainOrUsesGlobalKey() {
        val bgStep = buildJsonObject {
            putJsonArray("steps") {
                addJsonObject {
                    put("op", "tap")
                    put("x", 100)
                    put("y", 100)
                }
            }
        }
        val mainStep = buildJsonObject {
            putJsonArray("steps") {
                addJsonObject {
                    put("op", "open_app")
                    put("app", "设置")
                    put("display", "main")
                }
            }
        }
        val globalKeyStep = buildJsonObject {
            putJsonArray("steps") {
                addJsonObject {
                    put("op", "press_key")
                    put("key", "notifications")
                }
            }
        }
        assertFalse(targetsMainDisplay(onAgentDisplay = true, name = "run_steps", a = bgStep))
        assertTrue(targetsMainDisplay(onAgentDisplay = true, name = "run_steps", a = mainStep))
        assertTrue(targetsMainDisplay(onAgentDisplay = true, name = "run_steps", a = globalKeyStep))
        assertEquals(JsonPrimitive("none"), JsonPrimitive(ObserveMode.NONE.wire))
    }
}
