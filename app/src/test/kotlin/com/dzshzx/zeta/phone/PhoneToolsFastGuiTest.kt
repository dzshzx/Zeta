package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.CommandResult
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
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
        assertTrue(toolTextOf(openReply).contains("bg(7) image_size=475x1056"))
        assertTrue(toolTextOf(openReply).contains("image_px 0..474x0..1055"))
        assertFalse(
            "fast_vision 状态头不得暴露物理分辨率 1080x2400",
            toolTextOf(openReply).contains("1080x2400"),
        )
    }

    @Test
    fun mainScreenTapAndSwipePreferMainInputInjectorWithPressAndHoldAndDynamicDisplay() {
        val mainInjector = FakeDisplayInputInjector()
        val injected = mainInjector.events
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                displaySizes = mapOf(5 to PhoneTools.Screen(1220, 2656)),
                snapshotProvider = { _, _, _ -> snapOf(Triple("设置", 500, 500)) },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val phone =
            testPhoneTools(
                settings = testSettings(mapOf("phoneDisplay" to 5)),
                shell = shell,
                observer = observer,
                mainInput = mainInjector,
            )
        // Take a fast_vision screenshot on main screen (display 5 -> 485x1056)
        val shotReply =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "main")
                        put("observe_mode", "fast_vision")
                    },
                ),
            )
        assertFalse(toolTextOf(shotReply), toolIsError(shotReply))
        assertTrue(toolTextOf(shotReply).contains("image_size=485x1056"))

        // Tap using default image_px (no coordinate_space needed!): center (242, 528) -> ~ (610,
        // 1328) on display 5
        val tapReply =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 242)
                        put("y", 528)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(tapReply), toolIsError(tapReply))
        assertEquals(listOf("tap:5:610,1329:25"), injected)
        assertFalse("走主屏常驻注入不应调 su input", shell.commands.any { it.contains("input -d 5 tap") })

        // Out-of-bounds image_px (>= 485 or >= 1056) MUST error rather than silently clamp!
        for ((bx, by) in listOf(485 to 500, 200 to 1056, 900 to 1500)) {
            val oobReply =
                phone.handle(
                    mcpToolCall(
                        "tap",
                        buildJsonObject {
                            put("x", bx)
                            put("y", by)
                            put("observe_mode", "none")
                        },
                    ),
                )
            assertTrue("超出或等于 image_px 尺寸 ($bx,$by) 应直接报错", toolIsError(oobReply))
            assertTrue(toolTextOf(oobReply).contains("485"))
        }

        // Drag with hold_ms passes pressMs and DROP_HOLD_MS through to mainInput.injectSwipe on
        // display 5!
        val dragReply =
            phone.handle(
                mcpToolCall(
                    "swipe",
                    buildJsonObject {
                        put("x1", 242)
                        put("y1", 800)
                        put("x2", 242)
                        put("y2", 300)
                        put("duration_ms", 400)
                        put("hold_ms", 600)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(dragReply), toolIsError(dragReply))
        assertTrue(
            "swipe 必须透传 pressMs=600 与 holdMs=300 到主屏注入器：$injected",
            injected.last().startsWith("swipe:5:") && injected.last().endsWith(":400:600:300"),
        )
    }

    @Test
    fun invalidateTreeObservationsClearsStaleNodesWhilePreservingVisionGrid() {
        val display = FakeAgentDisplay(displayId = 7)
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("删除", 500, 800)) },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val phone = testPhoneTools(observer = observer, createDisplay = { display })
        phone.handle(
            mcpToolCall(
                "open_app",
                buildJsonObject {
                    put("app", "设置")
                    put("observe_mode", "tree")
                },
            ),
        )
        phone.onReply("m1")
        assertNotNull("树观测后 node=0 应存在", phone.listed(0))
        val grid = ByteArray(128) { 80.toByte() }
        phone.lastVisionGrid = grid

        // Switching to fast_vision must invalidate stale tree nodes WITHOUT erasing lastVisionGrid
        phone.handle(
            mcpToolCall(
                "screen",
                buildJsonObject { put("observe_mode", "fast_vision") },
            ),
        )
        phone.onReply("m2")
        assertEquals("切入 fast_vision 后旧树节点必须作废", null, phone.listed(0))
        assertNotNull("lastVisionGrid 不得被误清", phone.lastVisionGrid)
    }

    @Test
    fun visionBlankSurfaceDetectionRecognizesSolidBlackAndAllowsDarkUi() {
        val black = ByteArray(128) { 2.toByte() }
        val darkUi = ByteArray(128) { i -> if (i in 16..31) 180.toByte() else 12.toByte() }
        assertTrue("全黑网格应识别为 blank_surface", isVisionBlank(black))
        assertFalse("深色主题 UI 不得误报 blank_surface", isVisionBlank(darkUi))
    }

    @Test
    fun observeModeTreeNeverTriggersAutoFallbackEvenOnBlankSnapshotWhileAutoTransitionDoes() {
        val display = FakeAgentDisplay(displayId = 7)
        val nonEmptySnap = snapOf(Triple("删除", 500, 800))
        val blankSnap =
            ScreenSnapshot(found = emptyList(), lines = emptyList(), topApp = "com.example.blank")
        var currentSnap = blankSnap
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> currentSnap },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val phone = testPhoneTools(observer = observer, createDisplay = { display })

        // Explicit observe_mode="tree" on screen() MUST NOT attach screenshot even on blank
        // snapshot
        val treeReply =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "main")
                        put("observe_mode", "tree")
                    },
                ),
            )
        assertFalse(toolIsError(treeReply))
        val treeContent = (treeReply["result"] as JsonObject)["content"] as JsonArray
        assertEquals("显式 tree 严禁触发 auto_fallback 附图", 1, treeContent.size)

        // First observe a non-empty page, then tap transitioning into a 0-node blank dialog -> AUTO
        // attaches screenshot!
        currentSnap = nonEmptySnap
        phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        currentSnap = blankSnap
        val tapAutoReply =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 500)
                        put("y", 500)
                        put("coordinate_space", "normalized")
                    },
                ),
            )
        assertFalse(toolIsError(tapAutoReply))
        val autoContent = (tapAutoReply["result"] as JsonObject)["content"] as JsonArray
        assertEquals("AUTO 模式从非空页切入 0 节点自绘弹窗应自动附截图", 2, autoContent.size)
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

    @Test
    fun fastVisionAllowsPasswordCaptureOnBackgroundDisplayEvenWhenImeIsHidden() {
        val display = FakeAgentDisplay(displayId = 7)
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                imeOpen = false,
                passwordTyping = true,
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val phone = testPhoneTools(observer = observer, createDisplay = { display })

        val reply =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("package", "com.android.settings")
                        put("observe_mode", "fast_vision")
                    },
                ),
            )
        assertFalse(toolTextOf(reply), toolIsError(reply))
        val content = (reply["result"] as JsonObject)["content"] as JsonArray
        assertEquals("密码框不再拦截图，fast_vision 应正常返回图像", 2, content.size)
        assertEquals("ZmFrZS1qcGVn", (content[1] as JsonObject)["data"]?.toString()?.trim('"'))
    }

    @Test
    fun fastVisionUnchangedNoteTriggersOnlyOnActionsNotReadOnlyScreenAndClearsAcrossTreeTurns() {
        val gridA = ByteArray(128) { 90.toByte() }
        val display = FakeAgentDisplay(displayId = 7).apply { injectResult = true }
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("设置", 500, 500)) },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
                fakeVisionGridProvider = { gridA },
            )
        val phone = testPhoneTools(observer = observer, createDisplay = { display })

        // 1. Read-only screen(fast_vision) twice on identical image MUST NOT emit [画面未变化]
        val s1 =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("app", "设置")
                        put("observe_mode", "fast_vision")
                    },
                ),
            )
        assertFalse(toolTextOf(s1).contains("画面未变化"))
        val s2 =
            phone.handle(
                mcpToolCall("screen", buildJsonObject { put("observe_mode", "fast_vision") }),
            )
        assertFalse("只读 screen(fast_vision) 不应误报画面未变化", toolTextOf(s2).contains("画面未变化"))

        // 2. Action tap(fast_vision) on identical image MUST emit [画面未变化]
        val tapSame =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 200)
                        put("y", 400)
                        put("observe_mode", "fast_vision")
                    },
                ),
            )
        assertTrue("动作后画面网格一致应提醒画面未变化", toolTextOf(tapSame).contains("画面未变化"))

        // 3. Switching through a TREE turn clears lastVisionGrid so A->B->A does not falsely warn
        phone.handle(
            mcpToolCall(
                "tap",
                buildJsonObject {
                    put("x", 200)
                    put("y", 400)
                    put("observe_mode", "tree")
                },
            ),
        )
        val afterTree =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 200)
                        put("y", 400)
                        put("observe_mode", "fast_vision")
                    },
                ),
            )
        assertFalse(
            "经过 TREE 回合后 lastVisionGrid 应清空，防止 A->B->A 误报",
            toolTextOf(afterTree).contains("画面未变化"),
        )
    }

    @Test
    fun mainScreenKeysAndPasteUseMainInputInjectorFastPath() {
        val mainInjector = FakeDisplayInputInjector()
        val injectedKeys = mainInjector.displayKeys
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer =
            FakeScreenObserver(
                rootsProvider = { _, _, _ -> emptyList() },
                imeOpen = true,
            )
        val phone = testPhoneTools(shell = shell, observer = observer, mainInput = mainInjector)

        // enter / delete on main screen use mainInput.injectKey (zero su input keyevent!)
        val enterRes =
            phone.handle(
                mcpToolCall(
                    "press_key",
                    buildJsonObject {
                        put("key", "enter")
                        put("observe_mode", "none")
                    },
                ),
            )
        val delRes =
            phone.handle(
                mcpToolCall(
                    "press_key",
                    buildJsonObject {
                        put("key", "delete")
                        put("observe_mode", "none")
                    },
                ),
            )
        // Chinese type_text fallback paste + submit=true also use mainInput.injectKey(279) & (66)
        val zhRes =
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "万象城")
                        put("submit", true)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(enterRes), toolIsError(enterRes))
        assertFalse(toolTextOf(delRes), toolIsError(delRes))
        assertFalse(toolTextOf(zhRes), toolIsError(zhRes))
        assertEquals(listOf("0:66", "0:67", "0:279", "0:66"), injectedKeys)
        assertFalse(
            "主屏常驻按键注入成功时不应冷起 su input keyevent：${shell.commands}",
            shell.commands.any { it.contains("keyevent") },
        )
    }

    @Test
    fun waitRespectsObserveModeFastVisionAndNone() {
        var snapshotCalls = 0
        var now = 1_000L
        val observer =
            FakeScreenObserver(
                snapshotProvider = { _, _, _ ->
                    snapshotCalls++
                    snapOf(Triple("内容", 500, 500))
                },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val phone =
            testPhoneTools(observer = observer, clock = { now }, sleep = { ms -> now += ms })

        val fvReply =
            phone.handle(
                mcpToolCall(
                    "wait",
                    buildJsonObject {
                        put("duration_ms", 100)
                        put("observe_mode", "fast_vision")
                    },
                ),
            )
        assertFalse(toolTextOf(fvReply), toolIsError(fvReply))
        assertEquals("wait(fast_vision) 不应触发无障碍树扫描", 0, snapshotCalls)
        val fvContent = (fvReply["result"] as JsonObject)["content"] as JsonArray
        assertEquals(2, fvContent.size)
        assertTrue(toolTextOf(fvReply).contains("image_size="))

        val noneReply =
            phone.handle(
                mcpToolCall(
                    "wait",
                    buildJsonObject {
                        put("duration_ms", 100)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(noneReply), toolIsError(noneReply))
        assertEquals("wait(none) 不应触发无障碍树扫描", 0, snapshotCalls)
    }

    @Test
    fun runStepsCapsMidStepWaitAndSkipsExtraSettleAfterTrailingWait() {
        val sleeps = ArrayList<Long>()
        val display = FakeAgentDisplay(displayId = 7).apply { injectResult = true }
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("秒表", 500, 500)) },
            )
        val phone =
            testPhoneTools(
                observer = observer,
                createDisplay = { display },
                sleep = { ms -> sleeps += ms },
            )

        // 1. Mid-step wait 8000ms must be capped to 3000ms, while 1500ms stopwatch timing is kept
        // intact!
        val reply =
            phone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        put("observe_mode", "none")
                        put("step_delay_ms", 0)
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "wait")
                                put("duration_ms", 8000)
                            }
                            addJsonObject {
                                put("op", "wait")
                                put("duration_ms", 1500)
                            }
                        }
                    },
                ),
            )
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertEquals(
            "单步 wait 上限应为 3000ms 且保留 1500ms 计时，末尾 wait 后不额外补 settle",
            listOf(3000L, 1500L),
            sleeps,
        )
    }

    @Test
    fun openAppInheritsExplicitMainCanvasWithoutLeakingToBackground() {
        var createdDisplays = 0
        val shell = RecordingShell { CommandResult(0, "", "") }
        val clockApp =
            InstalledApps.Launcher(
                label = "时钟",
                packageName = "com.google.android.deskclock",
                activity = ".DeskClock",
            )
        val observer = FakeScreenObserver(apps = listOf(settingsApp, clockApp))
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                createDisplay = {
                    createdDisplays++
                    FakeAgentDisplay(displayId = 9)
                },
            )

        // 1. Explicitly open first app on main -> CanvasState.Main(explicit = true)
        val first =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("app", "设置")
                        put("display", "main")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(first), toolIsError(first))
        assertEquals(CanvasState.Main(explicit = true), phone.canvasState.get())
        assertEquals(0, createdDisplays)

        // 2. Subsequent open_app omitting display MUST inherit explicit main (no background leak!)
        shell.commands.clear()
        val second =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("app", "时钟")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(second), toolIsError(second))
        assertEquals("显式主屏会话中 open_app 省略 display 应保持在主屏", 0, createdDisplays)
        assertEquals(CanvasState.Main(explicit = true), phone.canvasState.get())
        assertTrue(shell.commands.any { it.contains("am start --user 0 --display 0") })

        // 3. Explicit display="background" still overrides and creates background display!
        val third =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("app", "设置")
                        put("display", "background")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(third), toolIsError(third))
        assertEquals(1, createdDisplays)
        assertTrue(phone.canvasState.get() is CanvasState.Background)

        // 4. After release_gui (explicit=false), open_app(auto) returns to background default!
        phone.handle(
            mcpToolCall("release_gui", buildJsonObject { put("close_background", true) }),
        )
        assertEquals(CanvasState.Main(explicit = false), phone.canvasState.get())
        val fourth =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("app", "时钟")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(fourth), toolIsError(fourth))
        assertEquals(2, createdDisplays)
        assertTrue(phone.canvasState.get() is CanvasState.Background)
    }

    @Test
    fun scrollFastVisionSkipsAccessibilityTreeWalkAndInjectsDirectSwipe() {
        val mainInjector = FakeDisplayInputInjector()
        val swipes = mainInjector.swipes
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1220, 2656),
                rootsProvider = { _, _, _ -> emptyList() },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val phone = testPhoneTools(observer = observer, mainInput = mainInjector)

        val reply =
            phone.handle(
                mcpToolCall(
                    "scroll",
                    buildJsonObject {
                        put("direction", "down")
                        put("observe_mode", "fast_vision")
                    },
                ),
            )
        assertFalse(toolTextOf(reply), toolIsError(reply))
        assertEquals("scroll(fast_vision) 无目标时不得调用 observer.roots()", 0, observer.rootsCalls)
        assertEquals("scroll(fast_vision) 不得触发无障碍树快照", 0, observer.snapshotCalls)
        assertEquals(1, swipes.size)
        assertTrue("应带 holdMs=150 止惯性：${swipes[0]}", swipes[0].endsWith(":150"))
    }

    @Test
    fun screenToolDefsSchemaIsSlimAndFreshWithoutStaleCoordsOrMissingKeys() {
        val json = JsonArray(ScreenToolDefs.tools.map { it.definition }).toString()
        val bytes = json.toByteArray(Charsets.UTF_8).size
        assertTrue("ScreenToolDefs JSON 应瘦身至 <8192B，当前=${bytes}B", bytes < 8192)
        assertFalse("不得残留旧 0..999 坐标文案", json.contains("0..999"))
        assertFalse("不得残留旧 default 960 文案", json.contains("default 960"))
        assertEquals(13, ScreenToolDefs.tools.size)
        val pressKeyJson =
            ScreenToolDefs.tools.first { it.name == "press_key" }.definition.toString()
        for (k in listOf("wake", "notifications", "quick_settings", "back", "home", "paste")) {
            assertTrue("press_key 必须保留 $k", pressKeyJson.contains("\"$k\""))
        }
        val waitJson = ScreenToolDefs.tools.first { it.name == "wait" }.definition.toString()
        assertTrue("wait 必须区分 duration_ms 与 timeout_ms", waitJson.contains("without match/id/app"))
        val scrollJson = ScreenToolDefs.tools.first { it.name == "scroll" }.definition.toString()
        assertTrue(
            "scroll 必须说明 target 仅匹配可见容器而非 scrollIntoView",
            scrollJson.contains("scrollIntoView"),
        )
    }

    @Test
    fun runStepsScrollFastVisionUsesFastLaneAndEmitsVisionUnchanged() {
        val gridA = ByteArray(128) { 90.toByte() }
        val mainInjector = FakeDisplayInputInjector()
        val swipes = mainInjector.swipes
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1220, 2656),
                rootsProvider = { _, _, _ -> emptyList() },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
                fakeVisionGridProvider = { gridA },
            )
        val phone = testPhoneTools(observer = observer, mainInput = mainInjector)
        // Baseline screenshot so next unchanged scroll triggers [画面未变化]
        phone.handle(
            mcpToolCall(
                "screen",
                buildJsonObject {
                    put("display", "main")
                    put("observe_mode", "fast_vision")
                },
            ),
        )
        val batchReply =
            phone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        put("observe_mode", "fast_vision")
                        put("step_delay_ms", 0)
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "scroll")
                                put("direction", "down")
                            }
                        }
                    },
                ),
            )
        assertFalse(toolTextOf(batchReply), toolIsError(batchReply))
        assertEquals("run_steps 内 scroll(fast_vision) 不得调 observer.roots()", 0, observer.rootsCalls)
        assertEquals(1, swipes.size)
        assertTrue(
            "run_steps 末步 scroll(fast_vision) 画面未变时应发出 [画面未变化]：${toolTextOf(batchReply)}",
            toolTextOf(batchReply).contains("画面未变化"),
        )
    }

    @Test
    fun releaseGuiResetsExplicitMainWithoutBackgroundDisplayAndTargetsMainChecksDisconnectedRunSteps() {
        var createdDisplays = 0
        val shell = RecordingShell { CommandResult(0, "", "") }
        val observer = FakeScreenObserver(apps = listOf(settingsApp))
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                createDisplay = {
                    createdDisplays++
                    FakeAgentDisplay(displayId = 11)
                },
            )
        // Pure main-screen session (screenRef == null) -> release_gui() MUST reset explicit=false!
        phone.handle(
            mcpToolCall(
                "open_app",
                buildJsonObject {
                    put("app", "设置")
                    put("display", "main")
                    put("observe_mode", "none")
                },
            ),
        )
        assertEquals(CanvasState.Main(explicit = true), phone.canvasState.get())
        phone.handle(mcpToolCall("release_gui", buildJsonObject {}))
        assertEquals(
            "纯主屏会话 release_gui 后必须复位 explicit=false，避免永久劫持后续后台任务",
            CanvasState.Main(explicit = false),
            phone.canvasState.get(),
        )
        // Next auto open_app now opens on background virtual display as expected
        phone.handle(
            mcpToolCall(
                "open_app",
                buildJsonObject {
                    put("app", "设置")
                    put("observe_mode", "none")
                },
            ),
        )
        assertEquals(1, createdDisplays)
        assertTrue(phone.canvasState.get() is CanvasState.Background)

        // BackgroundDisconnected + run_steps containing open_app(display="main") MUST target main
        // display!
        val tomb = CanvasState.BackgroundDisconnected(7, 1L, DisconnectReason.HELPER_EXITED)
        val recoverBatch = buildJsonObject {
            putJsonArray("steps") {
                addJsonObject {
                    put("op", "open_app")
                    put("app", "设置")
                    put("display", "main")
                }
                addJsonObject {
                    put("op", "tap")
                    put("x", 100)
                    put("y", 100)
                }
            }
        }
        assertTrue(
            "墓碑态下含 open_app(main) 的 run_steps 必须命中主屏锁",
            targetsMainDisplay(tomb, "run_steps", recoverBatch),
        )
    }

    @Test
    fun coordinateGesturesStayInFastVisionWithinSameAppAndResetOnTreeOrAppChange() {
        val mainInjector = FakeDisplayInputInjector()
        var currentPkg = "com.example.sheet"
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1220, 2656),
                foregroundByDisplay = mutableMapOf(0 to currentPkg),
                snapshotProvider = { _, _, _ -> snapOf(Triple("外壳顶栏", 500, 100)) },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val phone = testPhoneTools(observer = observer, mainInput = mainInjector)

        // 1. Enter fast_vision via screen()
        val s1 =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "main")
                        put("observe_mode", "fast_vision")
                    },
                ),
            )
        assertFalse(toolIsError(s1))
        assertEquals(0, observer.snapshotCalls)

        // 2. Coordinate swipe omitting observe_mode MUST auto-stay in fast_vision (no wasted screen
        // round-trip!)
        val sw =
            phone.handle(
                mcpToolCall(
                    "swipe",
                    buildJsonObject {
                        put("x1", 400)
                        put("y1", 500)
                        put("x2", 100)
                        put("y2", 500)
                    },
                ),
            )
        assertFalse(toolTextOf(sw), toolIsError(sw))
        assertEquals("同应用 fast_vision 流中的坐标 swipe 应自动沿用 fast_vision 零树扫", 0, observer.snapshotCalls)
        assertEquals(2, ((sw["result"] as JsonObject)["content"] as JsonArray).size)

        // 3. Unset-target scroll omitting observe_mode also takes fast_vision zero-tree fast lane!
        val sc = phone.handle(mcpToolCall("scroll", buildJsonObject { put("direction", "down") }))
        assertFalse(toolTextOf(sc), toolIsError(sc))
        assertEquals(0, observer.rootsCalls)
        assertEquals(0, observer.snapshotCalls)
        assertEquals(2, ((sc["result"] as JsonObject)["content"] as JsonArray).size)

        // 4. Foreground app change resets sticky fast_vision back to AUTO tree!
        observer.foregroundByDisplay[0] = "com.example.other"
        val tapOtherApp =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 200)
                        put("y", 400)
                    },
                ),
            )
        assertFalse(toolTextOf(tapOtherApp), toolIsError(tapOtherApp))
        assertEquals("前台应用切换后必须退出粘性 fast_vision 恢复树观测", 1, observer.snapshotCalls)
        assertEquals(1, ((tapOtherApp["result"] as JsonObject)["content"] as JsonArray).size)
    }

    @Test
    fun stickyFastVisionGuardsAppChangeNullFrontTurnEndBatchAndErrors() {
        val mainInjector = FakeDisplayInputInjector()
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1220, 2656),
                foregroundByDisplay = mutableMapOf(0 to "com.example.sheet"),
                snapshotProvider = { _, _, _ -> snapOf(Triple("内容", 500, 500)) },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val phone = testPhoneTools(observer = observer, mainInput = mainInjector)

        // 1. Pure-coordinate run_steps stays in sticky fast_vision within the same app
        phone.handle(
            mcpToolCall(
                "screen",
                buildJsonObject {
                    put("display", "main")
                    put("observe_mode", "fast_vision")
                },
            ),
        )
        val batch =
            phone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        put("step_delay_ms", 0)
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "tap")
                                put("x", 200)
                                put("y", 400)
                            }
                            addJsonObject {
                                put("op", "scroll")
                                put("direction", "down")
                            }
                        }
                    },
                ),
            )
        assertFalse(toolTextOf(batch), toolIsError(batch))
        assertEquals("同应用纯坐标 run_steps 应保持粘滞 fast_vision 零树扫", 0, observer.snapshotCalls)
        assertEquals(0, observer.rootsCalls)
        assertEquals(2, ((batch["result"] as JsonObject)["content"] as JsonArray).size)

        // 2. scroll after app change must NOT take blind fast-vision fast lane (no split-brain)
        observer.foregroundByDisplay[0] = "com.example.browser"
        val crossScroll =
            phone.handle(mcpToolCall("scroll", buildJsonObject { put("direction", "down") }))
        assertEquals("跨应用 scroll 不得再走快视盲滑快车道，必须走普通滚动路径", 1, observer.rootsCalls)
        assertFalse("跨应用 scroll 退出快车道后必须清除粘滞 fast_vision", phone.lastVisionModeActive)
        assertEquals(1, ((crossScroll["result"] as JsonObject)["content"] as JsonArray).size)

        // 3. currentFront == null must fail-closed (exit sticky fast_vision)
        observer.foregroundByDisplay[0] = "com.example.sheet"
        phone.handle(
            mcpToolCall("screen", buildJsonObject { put("observe_mode", "fast_vision") }),
        )
        observer.foregroundByDisplay.remove(0)
        val nullFrontTap =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 200)
                        put("y", 400)
                    },
                ),
            )
        assertFalse(toolTextOf(nullFrontTap), toolIsError(nullFrontTap))
        assertEquals("前台包名为空时必须 fail-closed 退出粘滞 fast_vision", 1, observer.snapshotCalls)

        // 4. Non-pure-coord error exit (missing node) clears sticky fast_vision
        observer.foregroundByDisplay[0] = "com.example.sheet"
        phone.handle(
            mcpToolCall("screen", buildJsonObject { put("observe_mode", "fast_vision") }),
        )
        val missingNode = phone.handle(mcpToolCall("tap", buildJsonObject { put("node", 21) }))
        assertTrue(toolIsError(missingNode))
        assertFalse("非纯坐标动作报错退出后必须清除粘滞 fast_vision", phone.lastVisionModeActive)

        // 5. onTurnEnded() and cancelWaiting() clear sticky fast_vision
        phone.handle(
            mcpToolCall("screen", buildJsonObject { put("observe_mode", "fast_vision") }),
        )
        assertTrue(phone.lastVisionModeActive)
        phone.onTurnEnded()
        assertFalse("onTurnEnded 必须清除粘滞 fast_vision", phone.lastVisionModeActive)

        phone.handle(
            mcpToolCall("screen", buildJsonObject { put("observe_mode", "fast_vision") }),
        )
        assertTrue(phone.lastVisionModeActive)
        phone.cancelWaiting("stopped")
        assertFalse("cancelWaiting 必须清除粘滞 fast_vision", phone.lastVisionModeActive)

        // 6. observe_mode="none" clears sticky fast_vision and stale lastVisionGrid
        phone.handle(
            mcpToolCall("screen", buildJsonObject { put("observe_mode", "fast_vision") }),
        )
        assertTrue(phone.lastVisionModeActive)
        phone.handle(
            mcpToolCall(
                "tap",
                buildJsonObject {
                    put("x", 200)
                    put("y", 400)
                    put("observe_mode", "none")
                },
            ),
        )
        assertFalse("observe_mode=none 必须清除粘滞 fast_vision", phone.lastVisionModeActive)
        assertNull("observe_mode=none 必须清空过期 lastVisionGrid", phone.lastVisionGrid)

        // 7. run_steps rejects non-final release_gui instead of waking screen & swallowing errors
        val badBatch =
            phone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        putJsonArray("steps") {
                            addJsonObject { put("op", "release_gui") }
                            addJsonObject {
                                put("op", "tap")
                                put("x", 100)
                                put("y", 200)
                            }
                        }
                    },
                ),
            )
        assertTrue("非末步 release_gui 必须被拒绝", toolIsError(badBatch))
    }

    @Test
    fun isVisionBlankIgnoresTopStatusBarAndBottomGesturePill() {
        // 8x16 = 128 luma grid: all black interior (rows 1..14) with bright top status bar (row 0)
        // and bright white bottom navigation gesture pill (row 15) must still be detected as blank!
        val blackWithBars = ByteArray(128) { 0 }
        for (c in 0 until 8) {
            blackWithBars[c] = 180.toByte() // row 0 (top status bar)
            blackWithBars[15 * 8 + c] = 255.toByte() // row 15 (bottom gesture bar)
        }
        assertTrue("带顶栏/底部白条的全黑画面必须判定为黑屏", isVisionBlank(blackWithBars))

        // Real UI content in the interior (rows 1..14) must NOT be treated as blank
        val realContent = blackWithBars.copyOf()
        realContent[5 * 8 + 3] = 200.toByte()
        realContent[6 * 8 + 4] = 190.toByte()
        assertFalse("主体区域含正常像素内容不应误判黑屏", isVisionBlank(realContent))
    }

    @Test
    fun uncertainDaemonOutcomeNeverFallsBackToDuplicateShellInput() {
        val shell = RecordingShell()
        val uncertainInjector = FakeDisplayInputInjector(outcome = InjectOutcome.UNCERTAIN)
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1080, 2400),
                snapshotProvider = { _, _, _ -> snapOf(Triple("提交", 540, 1200)) },
            )
        val phone =
            testPhoneTools(shell = shell, observer = observer, mainInput = uncertainInjector)

        val tapReply =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 540)
                        put("y", 1200)
                        put("coordinate_space", "screen")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue("UNCERTAIN 必须报错中止而非静默成功", toolIsError(tapReply))
        assertTrue(
            "UNCERTAIN 严禁回退 su input tap 造成双点：${shell.commands}",
            shell.commands.none { "input " in it },
        )

        val swipeReply =
            phone.handle(
                mcpToolCall(
                    "swipe",
                    buildJsonObject {
                        put("x1", 500)
                        put("y1", 1600)
                        put("x2", 500)
                        put("y2", 600)
                        put("coordinate_space", "screen")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(swipeReply))
        assertTrue(
            "UNCERTAIN 严禁回退 su input swipe：${shell.commands}",
            shell.commands.none { "input " in it },
        )

        val keyReply =
            phone.handle(
                mcpToolCall(
                    "press_key",
                    buildJsonObject {
                        put("key", "enter")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(keyReply))
        assertTrue(
            "UNCERTAIN 严禁回退 su input keyevent：${shell.commands}",
            shell.commands.none { "input " in it },
        )
    }

    @Test
    fun runStepsPreservesStepNotesIncludingSecretMarkAndReleaseGuiActingOnMain() {
        val shell = RecordingShell()
        val observer =
            FakeScreenObserver(
                imeOpen = true,
                passwordTyping = true,
                rootsProvider = { _, _, _ -> emptyList() },
                snapshotProvider = { _, _, _ ->
                    ScreenSnapshot(emptyList(), emptyList(), imeShown = true, typingPassword = true)
                },
            )
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                mainInput = FakeDisplayInputInjector(),
            )
        phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        assertTrue("主屏 screen 后 actingOnMain 应为 true", phone.actingOnMain)

        val batch =
            phone.handle(
                mcpToolCall(
                    "run_steps",
                    buildJsonObject {
                        put("step_delay_ms", 0)
                        putJsonArray("steps") {
                            addJsonObject {
                                put("op", "type_text")
                                put("text", "Secret99")
                            }
                            addJsonObject { put("op", "release_gui") }
                        }
                    },
                ),
            )
        assertFalse(toolTextOf(batch), toolIsError(batch))
        assertTrue(
            "run_steps 必须透传子步骤 SECRET_TYPED_MARK：${toolTextOf(batch)}",
            toolTextOf(batch).contains(SECRET_TYPED_MARK),
        )
        assertFalse(
            "run_steps 末尾执行 release_gui 后 actingOnMain 必须保持 false，不得被 callScreenTool 覆写",
            phone.actingOnMain,
        )
    }

    @Test
    fun failedFastVisionCaptureClearsStickyStateAndOmitsZeroSizeHeader() {
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1080, 2400),
                foregroundByDisplay = mutableMapOf(0 to "com.example.bank"),
                fakeScreenshotBase64 = null,
            )
        val phone =
            testPhoneTools(
                observer = observer,
                mainInput = FakeDisplayInputInjector(),
                privileged =
                    FakePrivilegedRpc(
                        captureDisplayHandler = { _, _, _, _, _ ->
                            CaptureDisplayOutcome.Unavailable
                        },
                    ),
            )

        val blocked =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "main")
                        put("observe_mode", "fast_vision")
                    },
                ),
            )
        val text = toolTextOf(blocked)
        assertFalse("无图截屏失败时不得写入 stickyVision", phone.lastVisionModeActive)
        assertNull("无图截屏失败时不得残留 lastImageBounds", phone.lastImageBounds)
        assertFalse("无图时不得输出畸形的 image_size=0x0 头：$text", text.contains("image_size=0x0"))
        assertFalse("无图时不得输出 0..0x0..0 坐标契约：$text", text.contains("0..0x0..0"))
    }

    @Test
    fun explicitMainResetsOnTurnEndDetachAndCancelWaitingSoAutoOpenResumesBackground() {
        val shell = FakePhone()
        val created = ArrayList<FakeAgentDisplay>()
        val galleryApp =
            InstalledApps.Launcher(
                label = "相册",
                packageName = "com.example.gallery",
                activity = ".GalleryActivity",
            )
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1080, 2400),
                apps = listOf(settingsApp, galleryApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("内容", 540, 500)) },
            )
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                createDisplay = {
                    FakeAgentDisplay(displayId = 10 + created.size).also { created += it }
                },
                mainInput = FakeDisplayInputInjector(),
            )

        // 显式切到主屏后结束本轮（未调 release_gui）
        phone.handle(
            mcpToolCall(
                "open_app",
                buildJsonObject {
                    put("app", "设置")
                    put("display", "main")
                    put("observe_mode", "none")
                },
            ),
        )
        assertEquals(CanvasState.Main(explicit = true), phone.canvasState.get())
        assertTrue(created.isEmpty())

        // onTurnEnded 必须清除 explicit=true，使下一轮 auto open_app 回到后台虚拟屏
        phone.onTurnEnded()
        assertEquals(CanvasState.Main(explicit = false), phone.canvasState.get())
        val bgOpen =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("app", "相册")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(bgOpen), toolIsError(bgOpen))
        assertEquals("新一轮默认 open_app 必须恢复在后台虚拟屏打开", 1, created.size)
        assertTrue(phone.onAgentDisplay)

        // 再次显式切主屏后由 detach / cancelWaiting 均可复位
        phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        assertEquals(CanvasState.Main(explicit = true), phone.canvasState.get())
        phone.detach()
        assertEquals(CanvasState.Main(explicit = false), phone.canvasState.get())

        phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))
        assertEquals(CanvasState.Main(explicit = true), phone.canvasState.get())
        phone.cancelWaiting("stopped")
        assertEquals(CanvasState.Main(explicit = false), phone.canvasState.get())
    }

    @Test
    fun standaloneTimeWaitInheritsStickyFastVisionInSameApp() {
        var now = 1_000L
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1080, 2400),
                foregroundByDisplay = mutableMapOf(0 to "com.example.canvas"),
                snapshotProvider = { _, _, _ -> snapOf(Triple("内容", 500, 500)) },
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
            )
        val phone =
            testPhoneTools(
                observer = observer,
                clock = { now },
                sleep = { now += it },
                mainInput = FakeDisplayInputInjector(),
            )

        phone.handle(
            mcpToolCall(
                "screen",
                buildJsonObject {
                    put("display", "main")
                    put("observe_mode", "fast_vision")
                },
            ),
        )
        assertTrue(phone.lastVisionModeActive)

        val waited = phone.handle(mcpToolCall("wait", buildJsonObject { put("duration_ms", 500) }))
        assertFalse(toolTextOf(waited), toolIsError(waited))
        assertEquals("粘滞 fast_vision 下纯时长 wait 应继承视觉路径零树扫", 0, observer.snapshotCalls)
        assertEquals(2, ((waited["result"] as JsonObject)["content"] as JsonArray).size)
        assertTrue("纯时长 wait 后应继续保持粘滞 fast_vision", phone.lastVisionModeActive)
    }

    @Test
    fun mcpToolsCallMetaReplyIdFreezesSeenSnapshot() {
        var screenPass = 0
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1080, 2400),
                snapshotProvider = { _, _, _ ->
                    screenPass++
                    if (screenPass == 1) snapOf(Triple("旧按钮", 100, 100))
                    else snapOf(Triple("新按钮", 800, 800))
                },
            )
        val phone = testPhoneTools(observer = observer, mainInput = FakeDisplayInputInjector())
        phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }))

        // 通过 _meta.replyId 触发 onReply 冻结 seen 快照
        val req = buildJsonObject {
            put("jsonrpc", "2.0")
            put("id", 99)
            put("method", "tools/call")
            putJsonObject("params") {
                put("name", "screen")
                putJsonObject("arguments") { put("display", "main") }
                putJsonObject("_meta") { put("replyId", "turn-42") }
            }
        }
        phone.handle(req)
        // seen 已在本次调用前冻结为第一屏（旧按钮），即使本次 screen 改写了 latest（新按钮），listed(0) 仍指旧快照
        assertEquals("旧按钮", phone.listed(0)?.label)
        assertEquals("新按钮", phone.latest.firstOrNull()?.label)
    }

    @Test
    fun cancelRequestWakesWaitControlGateAndQueuedLockImmediately() {
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1080, 2400),
                snapshotProvider = { _, _, _ -> snapOf(Triple("内容", 540, 1200)) },
            )
        // 1. 取消正在 wait(30000ms) 的请求（走真实 lockChanged.await）
        val phone =
            testPhoneTools(
                observer = observer,
                clock = System::currentTimeMillis,
                sleep = PhoneTools.DEFAULT_SLEEP,
                mainInput = FakeDisplayInputInjector(),
            )
        val waitResult = java.util.concurrent.atomic.AtomicReference<JsonObject>()
        val waitDone = java.util.concurrent.CountDownLatch(1)
        val waitThread =
            kotlin.concurrent.thread(isDaemon = true) {
                waitResult.set(
                    phone.handle(
                        mcpToolCall(
                            "wait",
                            buildJsonObject { put("duration_ms", 30_000) },
                            id = 71,
                        ),
                    ),
                )
                waitDone.countDown()
            }
        val deadline = System.currentTimeMillis() + 3_000L
        while (!phone.cancelRequest(JsonPrimitive(71), "request timed out")) {
            if (System.currentTimeMillis() > deadline) break
            Thread.sleep(10)
        }
        assertTrue(
            "取消通知必须在 2s 内唤醒 30s wait",
            waitDone.await(2, java.util.concurrent.TimeUnit.SECONDS),
        )
        waitThread.join(1_000)
        assertTrue("被取消的 wait 必须返回错误", toolIsError(waitResult.get()))
        assertTrue(
            "取消错误文案应说明取消原因：${toolTextOf(waitResult.get())}",
            toolTextOf(waitResult.get()).contains("request timed out"),
        )

        // 2. 取消卡在 ControlGate.await() 的请求，且不得私自解除用户的暂停态
        phone.pauseByUser()
        assertTrue(phone.paused)
        val gateResult = java.util.concurrent.atomic.AtomicReference<JsonObject>()
        val gateDone = java.util.concurrent.CountDownLatch(1)
        kotlin.concurrent.thread(isDaemon = true) {
            gateResult.set(
                phone.handle(
                    mcpToolCall("screen", buildJsonObject { put("display", "main") }, id = 72),
                ),
            )
            gateDone.countDown()
        }
        val gateDeadline = System.currentTimeMillis() + 3_000L
        while (!phone.cancelRequest(JsonPrimitive(72), "client cancelled")) {
            if (System.currentTimeMillis() > gateDeadline) break
            Thread.sleep(10)
        }
        assertTrue(
            "取消通知必须立刻唤醒 ControlGate.await",
            gateDone.await(2, java.util.concurrent.TimeUnit.SECONDS),
        )
        assertTrue(toolIsError(gateResult.get()))
        assertTrue("单次请求取消不得清除用户暂停状态", phone.paused)
        // 暂停态下 release_gui 必须绕过 ControlGate 立即完成收尾，不得卡死 30 分钟
        val releaseWhilePaused =
            phone.handle(mcpToolCall("release_gui", JsonObject(emptyMap()), id = 74))
        assertFalse(
            "暂停态下 release_gui 应直接成功：${toolTextOf(releaseWhilePaused)}",
            toolIsError(releaseWhilePaused),
        )
        phone.resumeByUser()

        // 3. 取消在 PhoneTools.lock 与 MainDisplayGate 上排队的请求
        val mainGate = MainDisplayGate()
        phone.mainDisplayGate = mainGate
        val gateHeld = java.util.concurrent.CountDownLatch(1)
        val releaseMainGate = java.util.concurrent.CountDownLatch(1)
        val holder =
            kotlin.concurrent.thread(isDaemon = true) {
                mainGate.withDisplay(onAgentDisplay = false) {
                    gateHeld.countDown()
                    releaseMainGate.await(5, java.util.concurrent.TimeUnit.SECONDS)
                }
            }
        assertTrue(gateHeld.await(2, java.util.concurrent.TimeUnit.SECONDS))
        val queuedResult = java.util.concurrent.atomic.AtomicReference<JsonObject>()
        val queuedDone = java.util.concurrent.CountDownLatch(1)
        kotlin.concurrent.thread(isDaemon = true) {
            queuedResult.set(
                phone.handle(
                    mcpToolCall("screen", buildJsonObject { put("display", "main") }, id = 73),
                ),
            )
            queuedDone.countDown()
        }
        val qDeadline = System.currentTimeMillis() + 3_000L
        while (!phone.cancelRequest(JsonPrimitive(73), "gate timeout")) {
            if (System.currentTimeMillis() > qDeadline) break
            Thread.sleep(10)
        }
        assertTrue(
            "取消通知必须立即中断 MainDisplayGate 排队等待",
            queuedDone.await(2, java.util.concurrent.TimeUnit.SECONDS),
        )
        assertTrue(toolIsError(queuedResult.get()))
        releaseMainGate.countDown()
        holder.join(2_000)
    }

    @Test
    fun releaseGuiPreemptsWedgedBinderHolderWithoutBlockingAndPreventsStaleOverwrite() {
        val enteredBinder = java.util.concurrent.CountDownLatch(1)
        val finishBinder = java.util.concurrent.CountDownLatch(1)
        val bgDisplay = FakeAgentDisplay(displayId = 9)
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1080, 2400),
                foregroundByDisplay =
                    mutableMapOf(0 to "com.example.hang", 9 to "com.example.hang"),
                fakeScreenshotBase64 = "ZmFrZS1qcGVn",
                snapshotProvider = { _, _, _ ->
                    // 模拟不可中断的底层 Binder IPC（忽略 Thread.interrupt，一直等到 finishBinder）
                    enteredBinder.countDown()
                    val end = System.currentTimeMillis() + 5_000L
                    while (System.currentTimeMillis() < end) {
                        try {
                            if (finishBinder.await(100, java.util.concurrent.TimeUnit.MILLISECONDS))
                                break
                        } catch (_: InterruptedException) {}
                    }
                    snapOf(Triple("过期按钮", 100, 100))
                },
            )
        val phone =
            testPhoneTools(
                observer = observer,
                createDisplay = { bgDisplay },
                mainInput = FakeDisplayInputInjector(),
            )
        phone.releaseLockWaitMs = 60L
        // 先绑定后台虚拟屏，模拟存在活跃后台屏与显式主屏状态
        phone.slot.setDisplayForTest(bgDisplay)
        phone.lock.lock()
        try {
            phone.slot.ensure { null }
        } finally {
            phone.lock.unlock()
        }

        // 启动一个卡在“不可中断 Binder IPC”里的主屏 screen 调用（长期持有 PhoneTools.lock）
        val zombieDone = java.util.concurrent.CountDownLatch(1)
        kotlin.concurrent.thread(isDaemon = true) {
            phone.handle(mcpToolCall("screen", buildJsonObject { put("display", "main") }, id = 81))
            zombieDone.countDown()
        }
        assertTrue(
            "阻塞调用应已进入模拟 Binder IPC",
            enteredBinder.await(3, java.util.concurrent.TimeUnit.SECONDS),
        )

        // 此时不释放 finishBinder，直接调用 release_gui：必须在 releaseLockWaitMs 附近抢占返回，绝不死等锁！
        val t0 = System.currentTimeMillis()
        val relReply = phone.handle(mcpToolCall("release_gui", JsonObject(emptyMap()), id = 82))
        val relElapsed = System.currentTimeMillis() - t0
        assertFalse(toolTextOf(relReply), toolIsError(relReply))
        assertTrue("release_gui 应走抢占路径在 1s 内返回，实际 ${relElapsed}ms", relElapsed < 1_000L)
        assertTrue("抢占释放必须让后台虚拟屏休眠", bgDisplay.sleepCalls >= 1)
        assertFalse("抢占释放必须清零 actingOnMain", phone.actingOnMain)
        assertEquals(CanvasState.Main(explicit = false), phone.canvasState.get())

        // 放行阻塞线程，确认其事后退出绝不把 actingOnMain / latest 覆写污染回来
        finishBinder.countDown()
        assertTrue(zombieDone.await(3, java.util.concurrent.TimeUnit.SECONDS))
        assertFalse("过时阻塞调用退出后不得把 actingOnMain 覆写回 true", phone.actingOnMain)
        assertTrue("过时阻塞调用退出后不得污染 latest 控件快照", phone.latest.isEmpty())
    }

    @Test
    fun cancelRequestStopsRunStepsBetweenStepsWithoutExecutingRemainingSteps() {
        val enteredStep1 = java.util.concurrent.CountDownLatch(1)
        val mainInjector = FakeDisplayInputInjector()
        val observer =
            FakeScreenObserver(
                mainSize = PhoneTools.Screen(1080, 2400),
                snapshotProvider = { _, _, _ -> snapOf(Triple("按钮", 540, 1200)) },
            )
        val phone =
            testPhoneTools(
                observer = observer,
                sleep = { ms ->
                    enteredStep1.countDown()
                    Thread.sleep(ms)
                },
                mainInput = mainInjector,
            )
        val batchReply = java.util.concurrent.atomic.AtomicReference<JsonObject>()
        val done = java.util.concurrent.CountDownLatch(1)
        kotlin.concurrent.thread(isDaemon = true) {
            batchReply.set(
                phone.handle(
                    mcpToolCall(
                        "run_steps",
                        buildJsonObject {
                            putJsonArray("steps") {
                                addJsonObject {
                                    put("op", "wait")
                                    put("duration_ms", 3_000)
                                }
                                addJsonObject {
                                    put("op", "tap")
                                    put("x", 540)
                                    put("y", 1200)
                                    put("coordinate_space", "screen")
                                }
                            }
                        },
                        id = 83,
                    ),
                ),
            )
            done.countDown()
        }
        assertTrue(enteredStep1.await(2, java.util.concurrent.TimeUnit.SECONDS))
        assertTrue(phone.cancelRequest(JsonPrimitive(83), "batch cancelled"))
        assertTrue(done.await(2, java.util.concurrent.TimeUnit.SECONDS))
        assertTrue(toolIsError(batchReply.get()))
        assertTrue("取消后后续 tap 步骤绝不得继续执行：${mainInjector.taps}", mainInjector.taps.isEmpty())
    }

    @Test
    fun releaseGuiPreemptPreventsOrphanScreenAndAbortsWhenCancelledItself() {
        val enteredCreate = java.util.concurrent.CountDownLatch(1)
        val allowCreateFinish = java.util.concurrent.CountDownLatch(1)
        val createdScreenRef = java.util.concurrent.atomic.AtomicReference<FakeAgentDisplay?>()
        val phone =
            testPhoneTools(
                observer =
                    FakeScreenObserver(
                        apps = listOf(settingsApp),
                        mainSize = PhoneTools.Screen(1080, 2400),
                        snapshotProvider = { _, _, _ -> snapOf(Triple("内容", 540, 1200)) },
                    ),
                createDisplay = {
                    enteredCreate.countDown()
                    allowCreateFinish.await(5, java.util.concurrent.TimeUnit.SECONDS)
                    FakeAgentDisplay(displayId = 19).also { createdScreenRef.set(it) }
                },
                mainInput = FakeDisplayInputInjector(),
            )
        phone.releaseLockWaitMs = 50L

        val openDone = java.util.concurrent.CountDownLatch(1)
        kotlin.concurrent.thread(isDaemon = true) {
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("package", "com.android.settings")
                        put("display", "background")
                    },
                    id = 91,
                ),
            )
            openDone.countDown()
        }
        assertTrue(
            "open_app 应已进入 createDisplay()",
            enteredCreate.await(3, java.util.concurrent.TimeUnit.SECONDS),
        )

        // release_gui 超时抢占返回时虚拟屏尚未建完
        val relReply =
            phone.handle(
                mcpToolCall(
                    "release_gui",
                    buildJsonObject { put("close_background", true) },
                    id = 92,
                ),
            )
        assertFalse(toolTextOf(relReply), toolIsError(relReply))

        // 放行慢速 createDisplay()：新屏必须被立即关闭，绝不能注册为孤儿后台屏
        allowCreateFinish.countDown()
        assertTrue(openDone.await(3, java.util.concurrent.TimeUnit.SECONDS))
        val created = createdScreenRef.get()
        assertNotNull("慢速建屏工厂应返回过屏对象", created)
        assertEquals("被抢占后建出的后台屏必须立即 close", 1, created!!.closeCalls)
        assertNull("slot.current 必须保持为空，不得残留孤儿屏", phone.slot.current)
        assertFalse("agentDisplayAlive 必须为 false", phone.agentDisplayAlive)

        // 验证 release_gui 自身在等待锁期间被取消时，必须中止返回错误而不是误走抢占释放
        val bg = FakeAgentDisplay(displayId = 20)
        val phone2 =
            testPhoneTools(
                observer = FakeScreenObserver(mainSize = PhoneTools.Screen(1080, 2400)),
                createDisplay = { bg },
                mainInput = FakeDisplayInputInjector(),
            )
        phone2.releaseLockWaitMs = 5_000L
        phone2.slot.setDisplayForTest(bg)
        phone2.lock.lock()
        try {
            phone2.slot.ensure { null }
        } finally {
            phone2.lock.unlock()
        }
        val lockHeld = java.util.concurrent.CountDownLatch(1)
        val releaseHolder = java.util.concurrent.CountDownLatch(1)
        val holderThread =
            kotlin.concurrent.thread(isDaemon = true) {
                phone2.lock.lock()
                try {
                    lockHeld.countDown()
                    releaseHolder.await(5, java.util.concurrent.TimeUnit.SECONDS)
                } finally {
                    phone2.lock.unlock()
                }
            }
        assertTrue(lockHeld.await(2, java.util.concurrent.TimeUnit.SECONDS))
        val seqBefore = phone2.releaseSeq.get()
        val cancelRelReply = java.util.concurrent.atomic.AtomicReference<JsonObject>()
        val cancelRelDone = java.util.concurrent.CountDownLatch(1)
        kotlin.concurrent.thread(isDaemon = true) {
            cancelRelReply.set(
                phone2.handle(
                    mcpToolCall(
                        "release_gui",
                        buildJsonObject { put("close_background", true) },
                        id = 93,
                    ),
                ),
            )
            cancelRelDone.countDown()
        }
        val dl = System.currentTimeMillis() + 3_000L
        while (!phone2.cancelRequest(JsonPrimitive(93), "release aborted")) {
            if (System.currentTimeMillis() > dl) break
            Thread.sleep(10)
        }
        assertTrue(cancelRelDone.await(2, java.util.concurrent.TimeUnit.SECONDS))
        releaseHolder.countDown()
        holderThread.join(2_000)
        assertTrue("被取消的 release_gui 必须返回取消错误", toolIsError(cancelRelReply.get()))
        assertEquals("被取消的 release_gui 不得推进 releaseSeq", seqBefore, phone2.releaseSeq.get())
        assertEquals("被取消的 release_gui 不得关闭后台屏", 0, bg.closeCalls)
        assertEquals("被取消的 release_gui 不得休眠后台屏", 0, bg.sleepCalls)
    }

    @Test
    fun releaseGuiPreservesBackgroundScreenWhileUserControlling() {
        val bg = FakeAgentDisplay(displayId = 21)
        val phone =
            testPhoneTools(
                observer = FakeScreenObserver(mainSize = PhoneTools.Screen(1080, 2400)),
                createDisplay = { bg },
                mainInput = FakeDisplayInputInjector(),
            )
        phone.slot.setDisplayForTest(bg)
        phone.lock.lock()
        try {
            phone.slot.ensure { null }
        } finally {
            phone.lock.unlock()
        }
        phone.takeOverByUser()
        assertTrue(phone.userControlling)

        val closeReply =
            phone.handle(
                mcpToolCall(
                    "release_gui",
                    buildJsonObject { put("close_background", true) },
                    id = 94,
                ),
            )
        assertFalse(toolTextOf(closeReply), toolIsError(closeReply))
        assertTrue(toolTextOf(closeReply).contains("接管"))
        assertEquals("用户接管期间 release_gui(close_background=true) 不得关闭后台屏", 0, bg.closeCalls)
        assertEquals("用户接管期间 release_gui 不得休眠后台屏", 0, bg.sleepCalls)
        assertTrue("用户接管状态必须保持", phone.userControlling)

        val sleepReply = phone.handle(mcpToolCall("release_gui", JsonObject(emptyMap()), id = 95))
        assertFalse(toolTextOf(sleepReply), toolIsError(sleepReply))
        assertEquals(0, bg.sleepCalls)
        phone.resumeByUser()
    }

    @Test
    fun preemptedOpenAppCannotOverwriteCanvasOrActingOnMain() {
        val enteredShell = java.util.concurrent.CountDownLatch(1)
        val allowShellFinish = java.util.concurrent.CountDownLatch(1)
        val blockingShell = RecordingShell { cmd ->
            if (cmd.contains("am start")) {
                enteredShell.countDown()
                val end = System.currentTimeMillis() + 5_000L
                while (System.currentTimeMillis() < end) {
                    try {
                        if (allowShellFinish.await(100, java.util.concurrent.TimeUnit.MILLISECONDS))
                            break
                    } catch (_: InterruptedException) {}
                }
            }
            CommandResult(0, "", "")
        }
        val phone =
            testPhoneTools(
                shell = blockingShell,
                observer =
                    FakeScreenObserver(
                        apps = listOf(settingsApp),
                        mainSize = PhoneTools.Screen(1080, 2400),
                        snapshotProvider = { _, _, _ -> snapOf(Triple("主页", 540, 1200)) },
                    ),
                mainInput = FakeDisplayInputInjector(),
            )
        phone.releaseLockWaitMs = 50L
        val openDone = java.util.concurrent.CountDownLatch(1)
        kotlin.concurrent.thread(isDaemon = true) {
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("package", "com.android.settings")
                        put("display", "main")
                    },
                    id = 96,
                ),
            )
            openDone.countDown()
        }
        assertTrue(enteredShell.await(3, java.util.concurrent.TimeUnit.SECONDS))

        val relReply = phone.handle(mcpToolCall("release_gui", JsonObject(emptyMap()), id = 97))
        assertFalse(toolTextOf(relReply), toolIsError(relReply))
        assertFalse(phone.actingOnMain)

        // 放行被抢占的 open_app(display="main")，不得通过 transitionCanvas 把状态写回 explicit=true /
        // actingOnMain=true
        allowShellFinish.countDown()
        assertTrue(openDone.await(3, java.util.concurrent.TimeUnit.SECONDS))
        assertEquals(CanvasState.Unbound, phone.canvasState.get())
        assertFalse("被抢占的 open_app 恢复后不得覆写 actingOnMain=true", phone.actingOnMain)
    }

    @Test
    fun cancelRequestIsIsolatedPerConnectionScope() {
        val phone =
            testPhoneTools(
                observer = FakeScreenObserver(mainSize = PhoneTools.Screen(1080, 2400)),
                clock = System::currentTimeMillis,
                sleep = PhoneTools.DEFAULT_SLEEP,
                mainInput = FakeDisplayInputInjector(),
            )
        val scopeA = Any()
        val scopeB = Any()
        val replyA = java.util.concurrent.atomic.AtomicReference<JsonObject>()
        val replyB = java.util.concurrent.atomic.AtomicReference<JsonObject>()
        val doneA = java.util.concurrent.CountDownLatch(1)
        val doneB = java.util.concurrent.CountDownLatch(1)

        // 连接 A 先持锁进入 wait(30_000)，连接 B 携带相同的 JSON-RPC id=1 排队等待
        kotlin.concurrent.thread(isDaemon = true) {
            replyA.set(
                phone.handleScoped(
                    mcpToolCall("wait", buildJsonObject { put("duration_ms", 30_000) }, id = 1),
                    cancelScope = scopeA,
                ),
            )
            doneA.countDown()
        }
        kotlin.concurrent.thread(isDaemon = true) {
            replyB.set(
                phone.handleScoped(
                    mcpToolCall("wait", buildJsonObject { put("duration_ms", 30_000) }, id = 1),
                    cancelScope = scopeB,
                ),
            )
            doneB.countDown()
        }

        // 等两条同号请求都登记后，仅取消 scopeA 的 id=1
        val dl = System.currentTimeMillis() + 3_000L
        var cancelledA = false
        while (!cancelledA && System.currentTimeMillis() < dl) {
            Thread.sleep(20)
            // 先探测 scopeB 是否已经注册（不能取消 scopeB），这里先稍等两个线程都进入 handleScoped
            if (phone.inCall) {
                cancelledA =
                    phone.cancelRequest(JsonPrimitive(1), "scopeA cancel", cancelScope = scopeA)
            }
        }
        assertTrue("scopeA 的 id=1 应成功触发取消", cancelledA)
        assertTrue("scopeA 应在 2s 内退出", doneA.await(2, java.util.concurrent.TimeUnit.SECONDS))
        assertTrue(toolIsError(replyA.get()))
        assertTrue(toolTextOf(replyA.get()).contains("scopeA cancel"))

        // scopeB 的同号请求不得被误杀
        assertFalse(
            "取消 scopeA 的 id=1 绝不能波及 scopeB 的同号请求",
            doneB.await(150, java.util.concurrent.TimeUnit.MILLISECONDS),
        )

        // 最后显式取消 scopeB 清理现场
        val dlB = System.currentTimeMillis() + 3_000L
        while (!phone.cancelRequest(JsonPrimitive(1), "scopeB cancel", cancelScope = scopeB)) {
            if (System.currentTimeMillis() > dlB) break
            Thread.sleep(10)
        }
        assertTrue(doneB.await(2, java.util.concurrent.TimeUnit.SECONDS))
        assertTrue(toolIsError(replyB.get()))
    }

    @Test
    fun daemonOnlineHotPathsAchieveZeroShellCallsAcrossCoreOperations() {
        val shell = RecordingShell { CommandResult(0, "", "") }
        val tasksByCall = java.util.concurrent.atomic.AtomicReference<List<RootTask>>(emptyList())
        val rpc =
            FakePrivilegedRpc(
                listTasksHandler = {
                    RpcResult.Ok(PrivilegedActions.encodeTasksTsv(tasksByCall.get()))
                },
                moveTaskHandler = { taskId, targetDisplayId ->
                    tasksByCall.set(
                        tasksByCall.get().map {
                            if (it.id == taskId) {
                                RootTask(
                                    id = it.id,
                                    displayId = targetDisplayId,
                                    packageName = it.packageName,
                                    visible = it.visible,
                                    topActivity = it.topActivity,
                                )
                            } else {
                                it
                            }
                        },
                    )
                    RpcResult.Ok("")
                },
                resolveActivityHandler = { call ->
                    if (call.uri == "zeta://none") RpcResult.Ok("NONE")
                    else RpcResult.Ok("com.android.settings/.Settings")
                },
                displaySizeHandler = { RpcResult.Ok("1220 2656") },
            )
        val bg = FakeAgentDisplay(displayId = 7).apply { injectResult = true }
        val userTapLatch = java.util.concurrent.CountDownLatch(1)
        val userSwipeLatch = java.util.concurrent.CountDownLatch(1)
        val userDisplay =
            object : AgentDisplay by bg {
                override fun injectTap(x: Int, y: Int, durationMs: Long): InjectOutcome {
                    val out = bg.injectTap(x, y, durationMs)
                    userTapLatch.countDown()
                    return out
                }

                override fun injectSwipe(
                    x1: Int,
                    y1: Int,
                    x2: Int,
                    y2: Int,
                    durationMs: Long,
                    pressMs: Long,
                    holdMs: Long,
                ): InjectOutcome {
                    val out = bg.injectSwipe(x1, y1, x2, y2, durationMs, pressMs, holdMs)
                    userSwipeLatch.countDown()
                    return out
                }
            }
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                snapshotProvider = { _, _, _ -> snapOf(Triple("设置", 500, 500)) },
                rootsProvider = { _, _, _ -> emptyList() },
                imeOpen = true,
            )
        val appOpsModes = HashMap<String, String>()
        val fakeAppOps =
            object : AppOpsBackend {
                override fun get(
                    user: Int,
                    packageName: String,
                    opCode: Int,
                ): AppOpsBackend.GetResult =
                    AppOpsBackend.GetResult.Ok(
                        AudioFocusGuard.Modes(
                            packageMode = appOpsModes[packageName],
                            uidMode = null,
                            defaultMode = "foreground",
                        ),
                    )

                override fun set(
                    user: Int,
                    packageName: String,
                    opCode: Int,
                    mode: String,
                ): Boolean {
                    appOpsModes[packageName] = mode
                    return true
                }
            }
        val phone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                privileged = rpc,
                createDisplay = { userDisplay },
                audio = AudioFocusGuard(fakeAppOps, FakeAudioStore(), user = 0),
            )

        // 1. open_app 普通应用（后台屏自动传 noAnim = true）
        val openBg =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("app", "设置")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(openBg), toolIsError(openBg))
        assertEquals(1, rpc.startCalls.size)
        assertTrue("后台屏启动必须传 noAnim=true", rpc.startCalls[0].noAnim)
        assertEquals(7, rpc.startCalls[0].displayId)
        assertEquals("com.android.settings/.Settings", rpc.startCalls[0].component)

        // 2. 后台屏 ASCII 输入、连点
        val bgType =
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "Hello Zeta")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(bgType), toolIsError(bgType))
        assertTrue(bg.injectedEvents.contains("text_ascii:Hello Zeta"))

        val bgMultiTap =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 500)
                        put("y", 500)
                        put("coordinate_space", "normalized")
                        put("count", 2)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(bgMultiTap), toolIsError(bgMultiTap))
        assertTrue(bg.injectedEvents.any { it.startsWith("multi_tap:") && ",2," in it })

        // 3. userTap / userSwipe 优先走 screen.injectTap / screen.injectSwipe
        phone.slot.setDisplayForTest(userDisplay)
        phone.userTap(0.5f, 0.5f, longPress = false)
        assertTrue(userTapLatch.await(2, java.util.concurrent.TimeUnit.SECONDS))
        phone.userSwipe(0.2f, 0.8f, 0.8f, 0.2f, 300)
        assertTrue(userSwipeLatch.await(2, java.util.concurrent.TimeUnit.SECONDS))
        assertTrue(bg.injectedEvents.any { it.startsWith("tap:") })
        assertTrue(bg.injectedEvents.any { it.startsWith("swipe:") })
        phone.resumeByUser()

        // 4. show_to_user / moveTopToMain：Tier 1 moveTask + 末尾 listTasks 查剩余任务并关闭空后台屏
        tasksByCall.set(
            listOf(
                RootTask(
                    id = 42,
                    displayId = 7,
                    packageName = "com.android.settings",
                    visible = true,
                    topActivity = "com.android.settings/.Settings",
                ),
            ),
        )
        val showRes =
            phone.handle(
                mcpToolCall("show_to_user", buildJsonObject { put("observe_mode", "none") }),
            )
        assertFalse(toolTextOf(showRes), toolIsError(showRes))
        assertEquals(listOf(42 to 0), rpc.moveCalls)
        assertEquals("空后台屏确认无剩余任务后应收起", 1, bg.closeCalls)

        // 5. open_app intent（主屏 noAnim=false）以及 OK NONE 不回退 cmd package
        val openIntent =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("action", "android.intent.action.VIEW")
                        put("uri", "https://example.com")
                        put("display", "main")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(openIntent), toolIsError(openIntent))
        assertEquals(1, rpc.resolveCalls.size)
        assertEquals(2, rpc.startCalls.size)
        assertFalse("主屏启动传 noAnim=false", rpc.startCalls[1].noAnim)

        val openNone =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("action", "android.intent.action.VIEW")
                        put("uri", "zeta://none")
                        put("display", "main")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue("OK NONE 必须明确返回无应用能打开", toolIsError(openNone))
        assertTrue(toolTextOf(openNone).contains("没有应用能打开"))

        // 6. screen(detail=true) + display_size 兜底
        observer.returnNullDisplaySize = true
        val detailRes =
            phone.handle(
                mcpToolCall(
                    "screen",
                    buildJsonObject {
                        put("display", "main")
                        put("detail", true)
                    },
                ),
            )
        assertFalse(toolTextOf(detailRes), toolIsError(detailRes))
        assertTrue(toolTextOf(detailRes).contains("1220×2656"))
        assertTrue(rpc.displaySizeCalls.contains(0))

        // 7. 主屏 multiTap、ASCII type_text、press_key(wake/notifications/quick_settings)
        val mainMultiTap =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 500)
                        put("y", 500)
                        put("coordinate_space", "normalized")
                        put("count", 3)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(mainMultiTap), toolIsError(mainMultiTap))
        assertEquals(1, rpc.multiTapCalls.size)

        val mainType =
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "Main ASCII")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(mainType), toolIsError(mainType))
        assertEquals(listOf("text_ascii:0:Main ASCII"), rpc.textAsciiCalls)

        for (k in listOf("wake", "notifications", "quick_settings")) {
            val res =
                phone.handle(
                    mcpToolCall(
                        "press_key",
                        buildJsonObject {
                            put("key", k)
                            put("observe_mode", "none")
                        },
                    ),
                )
            assertFalse("$k 不应报错：${toolTextOf(res)}", toolIsError(res))
        }
        assertTrue(rpc.events.contains("key:0:224"))
        assertEquals(listOf("expand_notifications", "expand_settings"), rpc.statusBarCalls)

        assertTrue(
            "守护在线时全部 GUI 热路径 Shell 调用次数必须恒为 0，实际：${shell.commands}",
            shell.commands.isEmpty(),
        )
    }

    @Test
    fun errPermDegradesOnlyFailingOpPerSessionWhileHealthyOpsStayOnDaemon() {
        val shell = RecordingShell { cmd ->
            when {
                cmd == "am stack list" ->
                    CommandResult(
                        0,
                        "RootTask id=9 bounds=[0,0][1080,2400] displayId=0 userId=0\n" +
                            "  taskId=9: com.android.settings/.Settings bounds=[0,0][1080,2400] userId=0 " +
                            "visible=true topActivity=ComponentInfo{com.android.settings/.Settings}",
                        "",
                    )
                cmd.startsWith("wm size -d ") -> CommandResult(0, "Physical size: 1080x2400", "")
                cmd.startsWith("cmd package resolve-activity ") ->
                    CommandResult(0, "priority=0\ncom.android.settings/.Settings", "")
                else -> CommandResult(0, "", "")
            }
        }
        val rpc =
            FakePrivilegedRpc(
                startActivityHandler = { RpcResult.Err(PrivilegedActions.ERR_PERM, "denied") },
                listTasksHandler = { RpcResult.Err(PrivilegedActions.ERR_PERM, "denied") },
                moveTaskHandler = { _, _ -> RpcResult.Err(PrivilegedActions.ERR_PERM, "denied") },
                resolveActivityHandler = { RpcResult.Err(PrivilegedActions.ERR_PERM, "denied") },
                statusBarHandler = { RpcResult.Err(PrivilegedActions.ERR_PERM, "denied") },
                displaySizeHandler = { RpcResult.Err(PrivilegedActions.ERR_PERM, "denied") },
                textAsciiHandler = { _, _ -> RpcResult.Err(PrivilegedActions.ERR_PERM, "denied") },
                multiTapHandler = { _, _, _, _, _, _ ->
                    RpcResult.Err(PrivilegedActions.ERR_PERM, "denied")
                },
            )
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                rootsProvider = { _, _, _ -> emptyList() },
                imeOpen = true,
                returnNullDisplaySize = true,
            )
        val phone = testPhoneTools(shell = shell, observer = observer, privileged = rpc)

        // 1. display_size ERR PERM -> 回退 wm size，且第 2 次不再打守护
        phone.handle(
            mcpToolCall(
                "screen",
                buildJsonObject {
                    put("display", "main")
                    put("detail", true)
                },
            ),
        )
        phone.handle(
            mcpToolCall(
                "screen",
                buildJsonObject {
                    put("display", "main")
                    put("detail", true)
                },
            ),
        )
        assertEquals("display_size 遇 ERR PERM 后本会话仅调用 1 次守护", 1, rpc.displaySizeCalls.size)
        assertEquals("list_tasks 遇 ERR PERM 后本会话仅调用 1 次守护", 1, rpc.listTaskCalls.get())
        assertTrue(shell.commands.any { it == "wm size -d 0" })
        assertTrue(shell.commands.any { it == "am stack list" })

        // 2. resolve_activity & start_activity ERR PERM -> 回退 cmd package / am start，第 2 次不再打守护
        repeat(2) {
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("action", "android.intent.action.VIEW")
                        put("uri", "https://example.com")
                        put("display", "main")
                        put("observe_mode", "none")
                    },
                ),
            )
        }
        assertEquals("resolve_activity 仅调用 1 次守护", 1, rpc.resolveCalls.size)
        assertEquals("start_activity 仅调用 1 次守护", 1, rpc.startCalls.size)
        assertTrue(shell.commands.any { it.startsWith("cmd package resolve-activity ") })
        assertTrue(shell.commands.any { it.startsWith("am start ") })

        // 3. statusbar ERR PERM -> 回退 cmd statusbar，第 2 次不再打守护
        repeat(2) {
            phone.handle(
                mcpToolCall(
                    "press_key",
                    buildJsonObject {
                        put("key", "notifications")
                        put("observe_mode", "none")
                    },
                ),
            )
        }
        assertEquals("statusbar 仅调用 1 次守护", 1, rpc.statusBarCalls.size)
        assertTrue(shell.commands.any { it == "cmd statusbar expand-notifications" })

        // 4. text_ascii ERR PERM -> 回退 input text，第 2 次不再打守护
        repeat(2) {
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "abc")
                        put("observe_mode", "none")
                    },
                ),
            )
        }
        assertEquals("text_ascii 仅调用 1 次守护", 1, rpc.textAsciiCalls.size)
        assertTrue(shell.commands.any { it.contains("input -d 0 text") })

        // 5. multi_tap ERR PERM -> 标记降级且第 2 次不再打守护（无无障碍服务时返回开启提示）
        repeat(2) {
            val mt =
                phone.handle(
                    mcpToolCall(
                        "tap",
                        buildJsonObject {
                            put("x", 500)
                            put("y", 500)
                            put("coordinate_space", "normalized")
                            put("count", 2)
                            put("observe_mode", "none")
                        },
                    ),
                )
            assertTrue(toolIsError(mt))
            assertTrue(toolTextOf(mt).contains("无障碍"))
        }
        assertEquals("multi_tap 仅调用 1 次守护", 1, rpc.multiTapCalls.size)

        // 6. move_task ERR PERM -> 回退 am display move-stack，第 2 次不再打守护
        val bg = FakeAgentDisplay(displayId = 8)
        val moveShell = RecordingShell { cmd ->
            if (cmd == "am stack list") {
                CommandResult(
                    0,
                    "RootTask id=15 bounds=[0,0][1080,2400] displayId=8 userId=0\n" +
                        "  taskId=15: com.android.settings/.Settings bounds=[0,0][1080,2400] userId=0 " +
                        "visible=true topActivity=ComponentInfo{com.android.settings/.Settings}",
                    "",
                )
            } else {
                CommandResult(0, "", "")
            }
        }
        val movePhone =
            testPhoneTools(
                shell = moveShell,
                observer = observer,
                privileged = rpc,
                createDisplay = { bg },
            )
        movePhone.slot.setDisplayForTest(bg)
        movePhone.lock.lock()
        try {
            movePhone.slot.ensure { null }
            assertNull(movePhone.moveTopToMain(bg))
            assertNull(movePhone.moveTopToMain(bg))
        } finally {
            movePhone.lock.unlock()
        }
        assertEquals("move_task 遇 ERR PERM 后同会话仅调用 1 次守护", 1, rpc.moveCalls.size)
        assertTrue(moveShell.commands.any { it == "am display move-stack 15 0" })

        // 7. 其他正常 RPC（如 wake 按键）仍照常走守护不波及；同会话中已降级的 display_size 仍直接回落 wm size
        shell.commands.clear()
        val wakeRes =
            phone.handle(
                mcpToolCall(
                    "press_key",
                    buildJsonObject {
                        put("key", "wake")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertFalse(toolTextOf(wakeRes), toolIsError(wakeRes))
        assertTrue(rpc.events.contains("key:0:224"))
        assertEquals(
            "wake 仍走守护零 input 回退，仅已降级的 display_size 直接走 wm size",
            listOf("wm size -d 0"),
            shell.commands,
        )
        assertEquals("display_size 降级后仍不应再重复打守护", 1, rpc.displaySizeCalls.size)
    }

    @Test
    fun uncertainNonIdempotentRpcsNeverFallbackOrRetryAndUnverifiedMoveKeepsScreen() {
        val shell = RecordingShell { cmd ->
            if (cmd == "am stack list") CommandResult(1, "", "failed") else CommandResult(0, "", "")
        }
        val rpc =
            FakePrivilegedRpc(
                startActivityHandler = { RpcResult.Uncertain },
                multiTapHandler = { _, _, _, _, _, _ -> RpcResult.Uncertain },
                textAsciiHandler = { _, _ -> RpcResult.Uncertain },
                moveTaskHandler = { _, _ -> RpcResult.Ok("") },
                listTasksHandler = { RpcResult.Unavailable },
            )
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                rootsProvider = { _, _, _ -> emptyList() },
                imeOpen = true,
            )
        val phone = testPhoneTools(shell = shell, observer = observer, privileged = rpc)

        // 1. start_activity UNCERTAIN 绝不回退 am start
        val openErr =
            phone.handle(
                mcpToolCall(
                    "open_app",
                    buildJsonObject {
                        put("app", "设置")
                        put("display", "main")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(openErr))
        assertTrue(shell.commands.none { it.startsWith("am start ") })

        // 2. multi_tap UNCERTAIN 绝不回退无障碍或 input
        val multiTapErr =
            phone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 500)
                        put("y", 500)
                        put("coordinate_space", "normalized")
                        put("count", 2)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(multiTapErr))
        assertFalse(toolTextOf(multiTapErr).contains("无障碍"))
        assertTrue(shell.commands.none { "input " in it })

        // 3. text_ascii UNCERTAIN 绝不回退 input text
        val typeErr =
            phone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "no-retry")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(typeErr))
        assertTrue(shell.commands.none { "input " in it })

        // 4. 后台屏 userTap 遇 UNCERTAIN 绝不回退 root input
        val userUncertainLatch = java.util.concurrent.CountDownLatch(1)
        val userShell = RecordingShell()
        val bg =
            object : AgentDisplay by FakeAgentDisplay(displayId = 12) {
                override fun injectTap(x: Int, y: Int, durationMs: Long): InjectOutcome {
                    userUncertainLatch.countDown()
                    return InjectOutcome.UNCERTAIN
                }
            }
        val userPhone =
            testPhoneTools(shell = userShell, observer = observer, createDisplay = { bg })
        userPhone.slot.setDisplayForTest(bg)
        userPhone.lock.lock()
        try {
            userPhone.slot.ensure { null }
        } finally {
            userPhone.lock.unlock()
        }
        userShell.commands.clear()
        userPhone.userTap(0.5f, 0.5f, longPress = false)
        assertTrue(userUncertainLatch.await(2, java.util.concurrent.TimeUnit.SECONDS))
        Thread.sleep(50L)
        assertTrue(
            "userTap 遇 UNCERTAIN 绝不回退 root input：${userShell.commands}",
            userShell.commands.none { "input " in it },
        )

        // 4b. 后台屏 multi_tap / text_ascii 遇 UNCERTAIN 绝不回退无障碍或 input text
        val bgUncertain =
            FakeAgentDisplay(displayId = 15).apply { injectOutcome = InjectOutcome.UNCERTAIN }
        val bgUncertainShell = RecordingShell()
        val bgUncertainPhone =
            testPhoneTools(
                shell = bgUncertainShell,
                observer = observer,
                createDisplay = { bgUncertain },
            )
        bgUncertainPhone.handle(
            mcpToolCall(
                "open_app",
                buildJsonObject {
                    put("app", "设置")
                    put("observe_mode", "none")
                },
            ),
        )
        bgUncertainShell.commands.clear()
        val bgMultiErr =
            bgUncertainPhone.handle(
                mcpToolCall(
                    "tap",
                    buildJsonObject {
                        put("x", 500)
                        put("y", 500)
                        put("coordinate_space", "normalized")
                        put("count", 2)
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(bgMultiErr))
        assertFalse(toolTextOf(bgMultiErr).contains("无障碍"))
        val bgTypeErr =
            bgUncertainPhone.handle(
                mcpToolCall(
                    "type_text",
                    buildJsonObject {
                        put("text", "bg-no-retry")
                        put("observe_mode", "none")
                    },
                ),
            )
        assertTrue(toolIsError(bgTypeErr))
        assertTrue(bgUncertainShell.commands.none { "input " in it })

        // 5. moveTopToMain 迁移后若守护与 root 均查不到剩余任务，绝不误收后台屏
        val baseBg = FakeAgentDisplay(displayId = 13)
        val moveShell = RecordingShell { cmd ->
            if (cmd == "am stack list") CommandResult(1, "", "failed") else CommandResult(0, "", "")
        }
        var moveRpcCalls = 0
        val moveRpc =
            FakePrivilegedRpc(
                listTasksHandler = {
                    if (moveRpcCalls == 0) {
                        moveRpcCalls++
                        RpcResult.Ok(
                            PrivilegedActions.encodeTasksTsv(
                                listOf(
                                    RootTask(
                                        id = 55,
                                        displayId = 13,
                                        packageName = "com.android.settings",
                                        visible = true,
                                        topActivity = "com.android.settings/.Settings",
                                    ),
                                ),
                            ),
                        )
                    } else {
                        RpcResult.Unavailable
                    }
                },
                moveTaskHandler = { _, _ -> RpcResult.Ok("") },
            )
        val keepPhone =
            testPhoneTools(
                shell = moveShell,
                observer = observer,
                privileged = moveRpc,
                createDisplay = { baseBg },
            )
        keepPhone.slot.setDisplayForTest(baseBg)
        keepPhone.lock.lock()
        try {
            keepPhone.slot.ensure { null }
            assertNull(keepPhone.moveTopToMain(baseBg))
        } finally {
            keepPhone.lock.unlock()
        }
        assertEquals("查不到剩余任务时绝不能误收后台屏", 0, baseBg.closeCalls)

        // 6. launchFallbackToMain 分支 1 返回 UNCERTAIN 时绝不继续尝试分支 2 或 am start
        val fallbackShell = RecordingShell { CommandResult(1, "", "failed") }
        val fallbackRpc =
            FakePrivilegedRpc(
                startActivityHandler = { RpcResult.Uncertain },
                moveTaskHandler = { _, _ -> RpcResult.Unavailable },
                listTasksHandler = {
                    RpcResult.Ok(
                        PrivilegedActions.encodeTasksTsv(
                            listOf(
                                RootTask(
                                    id = 66,
                                    displayId = 14,
                                    packageName = "com.android.settings",
                                    visible = true,
                                    topActivity = "com.android.settings/.Settings",
                                ),
                            ),
                        ),
                    )
                },
            )
        val fbBg = FakeAgentDisplay(displayId = 14)
        val fbPhone =
            testPhoneTools(
                shell = fallbackShell,
                observer = observer,
                privileged = fallbackRpc,
                createDisplay = { fbBg },
            )
        fbPhone.slot.setDisplayForTest(fbBg)
        fbPhone.lock.lock()
        try {
            fbPhone.slot.ensure { null }
            assertNotNull(fbPhone.moveTopToMain(fbBg))
        } finally {
            fbPhone.lock.unlock()
        }
        assertEquals("分支 1 返回 UNCERTAIN 后严禁继续触发分支 2", 1, fallbackRpc.startCalls.size)
        assertTrue(fallbackShell.commands.none { it.startsWith("am start ") })

        // 7. move_task 返回 UNCERTAIN 时立即报错中止，绝不穿透到 screen.moveTaskToDisplay / move-stack /
        // launchFallbackToMain / release
        val moveUncertainShell = RecordingShell { CommandResult(0, "", "") }
        var screenMoveCalls = 0
        val baseMoveUncertainBg = FakeAgentDisplay(displayId = 16)
        val moveUncertainBg =
            object : AgentDisplay by baseMoveUncertainBg {
                override fun moveTaskToDisplay(taskId: Int, targetDisplayId: Int): Boolean {
                    screenMoveCalls++
                    return true
                }
            }
        val moveUncertainRpc =
            FakePrivilegedRpc(
                listTasksHandler = {
                    RpcResult.Ok(
                        PrivilegedActions.encodeTasksTsv(
                            listOf(
                                RootTask(
                                    id = 77,
                                    displayId = 16,
                                    packageName = "com.android.settings",
                                    visible = true,
                                    topActivity = "com.android.settings/.Settings",
                                ),
                            ),
                        ),
                    )
                },
                moveTaskHandler = { _, _ -> RpcResult.Uncertain },
            )
        val moveUncertainPhone =
            testPhoneTools(
                shell = moveUncertainShell,
                observer = observer,
                privileged = moveUncertainRpc,
                createDisplay = { moveUncertainBg },
            )
        moveUncertainPhone.handle(
            mcpToolCall(
                "open_app",
                buildJsonObject {
                    put("app", "设置")
                    put("observe_mode", "none")
                },
            ),
        )
        moveUncertainRpc.startCalls.clear()
        moveUncertainShell.commands.clear()
        val showUncertainReply =
            moveUncertainPhone.handle(
                mcpToolCall("show_to_user", buildJsonObject { put("observe_mode", "none") }),
            )
        assertTrue("move_task UNCERTAIN 必须报错中止", toolIsError(showUncertainReply))
        assertTrue(toolTextOf(showUncertainReply).contains("未自动重试"))
        assertEquals("严禁穿透调用 screen.moveTaskToDisplay", 0, screenMoveCalls)
        assertTrue(
            "严禁穿透调用 am display move-stack",
            moveUncertainShell.commands.none { it.startsWith("am display move-stack ") },
        )
        assertEquals("严禁穿透触发 start_activity", 0, moveUncertainRpc.startCalls.size)
        assertTrue(
            "严禁穿透触发 am start",
            moveUncertainShell.commands.none { it.startsWith("am start ") },
        )
        assertEquals("move_task UNCERTAIN 时严禁收起后台屏", 0, baseMoveUncertainBg.closeCalls)
    }

    @Test
    fun transientUnavailableAndNoServiceRecoverWithoutPoisoningPermDeniedOps() {
        var healthy = false
        var firstErr: RpcResult = RpcResult.Unavailable
        fun reply(okPayload: String): RpcResult = if (healthy) RpcResult.Ok(okPayload) else firstErr
        val shell = RecordingShell { cmd ->
            when {
                cmd == "am stack list" ->
                    CommandResult(
                        0,
                        "RootTask id=9 bounds=[0,0][1080,2400] displayId=0 userId=0\n" +
                            "  taskId=9: com.android.settings/.Settings bounds=[0,0][1080,2400] userId=0 " +
                            "visible=true topActivity=ComponentInfo{com.android.settings/.Settings}\n" +
                            "RootTask id=21 bounds=[0,0][1080,2400] displayId=18 userId=0\n" +
                            "  taskId=21: com.android.settings/.Settings bounds=[0,0][1080,2400] userId=0 " +
                            "visible=true topActivity=ComponentInfo{com.android.settings/.Settings}",
                        "",
                    )
                cmd.startsWith("wm size -d ") -> CommandResult(0, "Physical size: 1080x2400", "")
                cmd.startsWith("cmd package resolve-activity ") ->
                    CommandResult(0, "priority=0\ncom.android.settings/.Settings", "")
                else -> CommandResult(0, "", "")
            }
        }
        val rpc =
            FakePrivilegedRpc(
                startActivityHandler = { reply("0") },
                resolveActivityHandler = { reply("com.android.settings/.Settings") },
                listTasksHandler = {
                    if (healthy) {
                        RpcResult.Ok(
                            PrivilegedActions.encodeTasksTsv(
                                listOf(
                                    RootTask(
                                        id = 21,
                                        displayId = 18,
                                        packageName = "com.android.settings",
                                        visible = true,
                                        topActivity = "com.android.settings/.Settings",
                                    ),
                                ),
                            ),
                        )
                    } else {
                        firstErr
                    }
                },
                moveTaskHandler = { _, _ -> reply("") },
                statusBarHandler = { reply("") },
                displaySizeHandler = { reply("1220 2656") },
                textAsciiHandler = { _, _ -> reply("") },
                multiTapHandler = { _, _, _, _, _, _ -> reply("") },
            )
        val observer =
            FakeScreenObserver(
                apps = listOf(settingsApp),
                rootsProvider = { _, _, _ -> emptyList() },
                imeOpen = true,
                returnNullDisplaySize = true,
            )
        val phone = testPhoneTools(shell = shell, observer = observer, privileged = rpc)

        // 第一轮返回 Unavailable 触发临时回退
        phone.handle(
            mcpToolCall(
                "screen",
                buildJsonObject {
                    put("display", "main")
                    put("detail", true)
                },
            ),
        )
        phone.handle(
            mcpToolCall(
                "open_app",
                buildJsonObject {
                    put("action", "android.intent.action.VIEW")
                    put("uri", "https://example.com")
                    put("display", "main")
                    put("observe_mode", "none")
                },
            ),
        )
        phone.handle(
            mcpToolCall(
                "press_key",
                buildJsonObject {
                    put("key", "notifications")
                    put("observe_mode", "none")
                },
            ),
        )
        phone.handle(
            mcpToolCall(
                "type_text",
                buildJsonObject {
                    put("text", "tmp")
                    put("observe_mode", "none")
                },
            ),
        )
        // 第二轮返回 ERR_NO_SERVICE 仍不得写入 permDeniedOps
        firstErr = RpcResult.Err(PrivilegedActions.ERR_NO_SERVICE, "service missing")
        phone.handle(
            mcpToolCall(
                "tap",
                buildJsonObject {
                    put("x", 500)
                    put("y", 500)
                    put("coordinate_space", "normalized")
                    put("count", 2)
                    put("observe_mode", "none")
                },
            ),
        )
        val bg = FakeAgentDisplay(displayId = 18)
        val movePhone =
            testPhoneTools(
                shell = shell,
                observer = observer,
                privileged = rpc,
                createDisplay = { bg },
            )
        movePhone.slot.setDisplayForTest(bg)
        movePhone.lock.lock()
        try {
            movePhone.slot.ensure { null }
            assertNull(movePhone.moveTopToMain(bg))
        } finally {
            movePhone.lock.unlock()
        }

        // 验证所有 op 均未误入 permDeniedOps
        for (op in
            listOf(
                PhoneTools.OP_START_ACTIVITY,
                PhoneTools.OP_RESOLVE_ACTIVITY,
                PhoneTools.OP_LIST_TASKS,
                PhoneTools.OP_MOVE_TASK,
                PhoneTools.OP_STATUSBAR,
                PhoneTools.OP_DISPLAY_SIZE,
                PhoneTools.OP_TEXT_ASCII,
                PhoneTools.OP_MULTI_TAP,
            )) {
            assertFalse("临时故障不得把 $op 写入 permDeniedOps", phone.isRpcPermDenied(op))
            assertFalse("临时故障不得把 $op 写入 permDeniedOps", movePhone.isRpcPermDenied(op))
        }

        // 第三轮守护恢复 Ok：所有调用必须重新命中守护、零 Shell 回退
        healthy = true
        shell.commands.clear()
        val dsBefore = rpc.displaySizeCalls.size
        val ltBefore = rpc.listTaskCalls.get()
        val resBefore = rpc.resolveCalls.size
        val stBefore = rpc.startCalls.size
        val sbBefore = rpc.statusBarCalls.size
        val taBefore = rpc.textAsciiCalls.size
        val mtBefore = rpc.multiTapCalls.size
        val mvBefore = rpc.moveCalls.size

        assertFalse(
            toolIsError(
                phone.handle(
                    mcpToolCall(
                        "screen",
                        buildJsonObject {
                            put("display", "main")
                            put("detail", true)
                        },
                    ),
                ),
            ),
        )
        assertFalse(
            toolIsError(
                phone.handle(
                    mcpToolCall(
                        "open_app",
                        buildJsonObject {
                            put("action", "android.intent.action.VIEW")
                            put("uri", "https://example.com")
                            put("display", "main")
                            put("observe_mode", "none")
                        },
                    ),
                ),
            ),
        )
        assertFalse(
            toolIsError(
                phone.handle(
                    mcpToolCall(
                        "press_key",
                        buildJsonObject {
                            put("key", "notifications")
                            put("observe_mode", "none")
                        },
                    ),
                ),
            ),
        )
        assertFalse(
            toolIsError(
                phone.handle(
                    mcpToolCall(
                        "type_text",
                        buildJsonObject {
                            put("text", "ok")
                            put("observe_mode", "none")
                        },
                    ),
                ),
            ),
        )
        assertFalse(
            toolIsError(
                phone.handle(
                    mcpToolCall(
                        "tap",
                        buildJsonObject {
                            put("x", 500)
                            put("y", 500)
                            put("coordinate_space", "normalized")
                            put("count", 2)
                            put("observe_mode", "none")
                        },
                    ),
                ),
            ),
        )
        movePhone.lock.lock()
        try {
            assertNull(movePhone.moveTopToMain(bg))
        } finally {
            movePhone.lock.unlock()
        }

        assertTrue("恢复后 display_size 应重新命中守护", rpc.displaySizeCalls.size > dsBefore)
        assertTrue("恢复后 list_tasks 应重新命中守护", rpc.listTaskCalls.get() > ltBefore)
        assertTrue("恢复后 resolve_activity 应重新命中守护", rpc.resolveCalls.size > resBefore)
        assertTrue("恢复后 start_activity 应重新命中守护", rpc.startCalls.size > stBefore)
        assertTrue("恢复后 statusbar 应重新命中守护", rpc.statusBarCalls.size > sbBefore)
        assertTrue("恢复后 text_ascii 应重新命中守护", rpc.textAsciiCalls.size > taBefore)
        assertTrue("恢复后 multi_tap 应重新命中守护", rpc.multiTapCalls.size > mtBefore)
        assertTrue("恢复后 move_task 应重新命中守护", rpc.moveCalls.size > mvBefore)
        assertTrue("守护恢复后 Shell 调用必须为 0，实际：${shell.commands}", shell.commands.isEmpty())
    }
}
