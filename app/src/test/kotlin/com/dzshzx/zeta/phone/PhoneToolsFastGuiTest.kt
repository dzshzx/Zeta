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

    @Test
    fun openRequestIgnoresHarmlessLauncherActionAliases() {
        for (alias in listOf("main", "VIEW", "launch", "open_app", "android.intent.action.MAIN")) {
            val parsed =
                OpenRequest.parse(
                    buildJsonObject {
                        put("app", "com.android.settings")
                        put("action", alias)
                    },
                )
            val req = requireNotNull(parsed.value) { "alias=$alias 应允许直接按应用启动" }
            assertEquals("com.android.settings", req.app)
            assertFalse("alias=$alias 不应走 intent", req.isIntent)
        }
        // 带 uri 时 VIEW 仍按 intent 处理
        val withUri =
            OpenRequest.parse(
                buildJsonObject {
                    put("app", "com.android.chrome")
                    put("uri", "https://example.com")
                    put("action", "android.intent.action.VIEW")
                },
            )
        val uriReq = requireNotNull(withUri.value)
        assertTrue(uriReq.isIntent)
    }

    @Test
    fun observeModeTreeNeverAttachesScreenshotEvenWhenFlagTrue() {
        val display = FakeAgentDisplay(displayId = 7)
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("搜索", 500, 100)) },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val phone = testPhoneTools(shell = shell, observer = observer, createDisplay = { display })

        val reply =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("app", "com.android.settings")
                        put("screenshot", true)
                        put("observe_mode", "tree")
                    },
                ),
            )
        assertFalse(toolTextOf(reply), toolIsError(reply))
        val content = (reply["result"] as JsonObject)["content"] as JsonArray
        assertEquals("observe_mode=tree 不应附带图片", 1, content.size)
    }

    @Test
    fun tapWarnsOnConflictingNodeAndCoordsAndFallsBackWhenNodeMissing() {
        val display = FakeAgentDisplay(displayId = 7).apply { injectResult = true }
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("数字2", 600, 1300)) },
            )
        val phone = testPhoneTools(shell = shell, observer = observer, createDisplay = { display })

        // 先走 fast_vision 保持 latest 为空，验证无效 node 回退到附带坐标
        phone.handle(
            mcpToolCall(
                "open_app",
                buildJsonObject {
                    put("app", "com.android.settings")
                    put("observe_mode", "fast_vision")
                },
            ),
        )
        val fallbackReply =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("node", 5)
                        put("x", 500)
                        put("y", 500)
                        put("coordinate_space", "normalized")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(fallbackReply), toolIsError(fallbackReply))
        assertTrue(toolTextOf(fallbackReply).contains("已改用附带坐标"))

        // 切回 tree 填充 latest[0]=(600,1300)，再混传偏差 >160px 的坐标，应提醒冲突
        phone.handle(
            mcpToolCall("screen", buildJsonObject { put("observe_mode", "tree") }),
        )
        val conflictReply =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("node", 0)
                        put("x", 100)
                        put("y", 100)
                        put("coordinate_space", "screen")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(conflictReply), toolIsError(conflictReply))
        assertTrue(toolTextOf(conflictReply).contains("请勿同时传 node 与坐标"))
    }

    @Test
    fun runStepsAllowsUpTo16Steps() {
        val display = FakeAgentDisplay(displayId = 7).apply { injectResult = true }
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("键", 200, 400)) },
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
                                put("app", "com.android.settings")
                            }
                            repeat(11) {
                                addJsonObject {
                                    put("op", "tap")
                                    put("x", 500)
                                    put("y", 500)
                                }
                            }
                        }
                    },
                ),
            )
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertTrue(toolTextOf(reply).contains("12/12"))
    }

    @Test
    fun typeTextFallsBackWhenImeOpenOnCustomComposeInput() {
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer =
            FakeScreenObserver(
                rootsProvider = { _, _, _ -> emptyList() },
                imeOpen = true,
            )
        val phone = testPhoneTools(shell = shell, observer = observer)

        // 1. 纯 ASCII 在软键盘开启且无障碍未暴露节点时自动降级 input text
        val asciiReply =
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "Zeta Bench")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(asciiReply), toolIsError(asciiReply))
        assertTrue(
            shell.commands.any { it.contains("input -d 0 text") && it.contains("Zeta%sBench") },
        )

        // 2. 中文文字在软键盘开启且无障碍未暴露节点时自动降级剪贴板粘贴（KEYCODE_PASTE=279）
        val zhReply =
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "万象城")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(zhReply), toolIsError(zhReply))
        assertEquals(listOf("万象城"), observer.clipboardWrites)
        assertTrue(shell.commands.any { it.contains("input -d 0 keyevent 279") })

        // 3. 软键盘未开启且无障碍找不到输入框时，依然安全拒单不盲打
        observer.imeOpen = false
        val noImeReply =
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "abc")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(noImeReply))
        assertTrue(toolTextOf(noImeReply).contains("没有找到输入框"))
    }

    @Test
    fun handoffToMainByUserCancelsHeldGateInsteadOfStrandingInvisiblePause() {
        val shell = RecordingShell { CommandResult(0, "", "") }
        val phone = testPhoneTools(shell = shell)
        phone.gate.set(pause = false, control = true)
        assertTrue(phone.userControlling && phone.gate.held)

        val entered = java.util.concurrent.CountDownLatch(1)
        val waiter =
            java.util.concurrent.CompletableFuture.supplyAsync {
                entered.countDown()
                phone.gate.await()
            }
        assertTrue(entered.await(2, java.util.concurrent.TimeUnit.SECONDS))
        val stillBlocked =
            try {
                waiter.get(150, java.util.concurrent.TimeUnit.MILLISECONDS)
                false
            } catch (_: java.util.concurrent.TimeoutException) {
                true
            }
        assertTrue("应先在闸门前挂起等待", stillBlocked)
        phone.handoffToMainByUser()

        val reason = waiter.get(2, java.util.concurrent.TimeUnit.SECONDS)
        assertTrue("移到主屏后必须作废闸门前挂起的调用而不是死等：$reason", reason != null && "主屏" in reason)
        assertFalse("不得留下无入口解除的暂停态", phone.paused)
        assertFalse(phone.userControlling)
        assertFalse(phone.gate.held)
    }
}
