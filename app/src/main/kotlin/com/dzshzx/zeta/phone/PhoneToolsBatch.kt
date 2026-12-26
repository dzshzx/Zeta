package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.PhoneTools.Missing
import com.dzshzx.zeta.phone.PhoneTools.Screen
import com.dzshzx.zeta.phone.tools.toolFailure
import com.dzshzx.zeta.phone.tools.toolText
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/**
 * 批量乐观执行多步 GUI 动作（`run_steps`）：
 * - 步骤操作字段为 `op`（`open_app|tap|long_press|swipe|scroll|type_text|press_key|wait|release_gui`），
 *   彻底避免与 `open_app` 的 intent `action`（如 `android.settings.DEVICE_INFO_SETTINGS`）撞名；同时兼容旧 `action`
 *   写法。
 * - 任一步失败、目标缺失、虚拟屏断连或（开启 `abort_on_window_change` 时）顶层应用异常切换即立刻刹车，返回已完成步数与当前实况画面；
 * - 支持在末尾直接附带 `release_gui` 步骤，省掉收尾多跑一轮对话。
 */
internal fun PhoneTools.runSteps(a: JsonObject): JsonObject {
    val rawSteps = a["steps"] as? JsonArray ?: return toolFailure("缺少 steps 数组")
    if (rawSteps.isEmpty()) return toolFailure("steps 不能为空")
    if (rawSteps.size > MAX_BATCH_STEPS) {
        return toolFailure("单次 run_steps 最多支持 $MAX_BATCH_STEPS 步，收到 ${rawSteps.size} 步")
    }
    val steps = rawSteps.mapIndexed { idx, el ->
        (el as? JsonObject) ?: return toolFailure("steps[$idx] 必须是对象")
    }
    for (idx in 0 until steps.lastIndex) {
        if (resolveStepOp(steps[idx]) == "release_gui") {
            return toolFailure("release_gui 只能放在 steps 的最后一步（steps[$idx] 后仍有操作）")
        }
    }

    val stepDelayMs = (a.int("step_delay_ms") ?: DEFAULT_STEP_DELAY_MS).coerceIn(0, 1000).toLong()
    val abortOnWindowChange = a.bool("abort_on_window_change") == true
    val defaultCoordSpace = a.str("coordinate_space")?.trim()?.takeIf { it.isNotEmpty() }
    val mode = parseObserveMode(a)
    val imageMaxEdge = parseOptionalImageMaxEdge(a)
    val allStepsStickyEligible =
        steps.isNotEmpty() &&
            steps.all { step ->
                val op = resolveStepOp(step)
                op == "wait" ||
                    (op in setOf("tap", "long_press", "swipe", "scroll") &&
                        isPureCoordinateAction(step))
            }
    val stickyFastBatch = isStickyFastVisionActive(display, a, allStepsStickyEligible)
    val startReleaseSeq = expectedReleaseSeqForCurrentCall()
    val notes = ArrayList<String>()

    var executed = 0
    var releasedGui = false
    var touchedGlobalKey = false
    var abortReason: String? = null
    var lastFrameBefore = screenRef?.frameCount ?: 0L
    var lastSettleToken: SettleToken? = null
    var lastActionVisible = false
    var anchorApp = if (abortOnWindowChange) currentTopPackage() else null

    try {
        for ((idx, step) in steps.withIndex()) {
            checkNotCancelled()
            // 每步执行前清理上一步可能留下的滚动树，仅当末步为 scroll 且正常完成时末尾 observe() 才复用
            pendingScrollRoots = null
            val op = resolveStepOp(step)
            if (op.isEmpty()) {
                abortReason =
                    "steps[$idx] 缺少 op（open_app|tap|long_press|swipe|scroll|type_text|press_key|wait|release_gui）"
                break
            }
            val nextOp = steps.getOrNull(idx + 1)?.let(::resolveStepOp)

            if (op == "release_gui") {
                val closeBg = step.bool("close_background") == true
                val relRes = releaseGui(closeBackground = closeBg)
                executed++
                releasedGui = true
                notes += "已连续执行 $executed/${steps.size} 步并释放屏幕"
                if (idx == steps.lastIndex) {
                    return withBatchNotes(relRes, notes)
                }
                continue
            }

            if (op == "open_app") {
                val normalized = normalizeOpenStep(step)
                val res = openApp(normalized)
                if (res.bool("isError") == true) {
                    abortReason = "steps[$idx](open_app) 失败：${extractFirstText(res)}"
                    break
                }
                executed++
                if (abortOnWindowChange) anchorApp = currentTopPackage()
                lastActionVisible = true
                continue
            }

            if (op == "wait") {
                val hasCondition =
                    step["match"] != null ||
                        step["id"] != null ||
                        step["app"] != null ||
                        step["gone"] != null
                if (hasCondition) {
                    val parsed = WaitRequest.parse(step)
                    val waitReq = parsed.value
                    if (waitReq == null) {
                        abortReason = "steps[$idx](wait) 失败：${parsed.problem.orEmpty()}"
                        break
                    }
                    readyFailure()?.let {
                        return it
                    }
                    val packageName =
                        (waitReq as? WaitRequest.App)?.let { appReq ->
                            resolvePackage(appReq.app)
                                ?: run {
                                    abortReason =
                                        "steps[$idx](wait) 失败：没有找到应用“${appReq.app}”，可以用 find_apps 查一下"
                                    null
                                }
                        }
                    if (waitReq is WaitRequest.App && packageName == null) break
                    val limit =
                        when (waitReq) {
                            is WaitRequest.Time -> waitReq.ms
                            is WaitRequest.Control -> waitReq.timeoutMs
                            is WaitRequest.App -> waitReq.timeoutMs
                        }
                    var initialRoots =
                        if (waitReq is WaitRequest.Control) {
                            observer.roots(display, dropCache = false, enableIfOff = true)
                                ?: run {
                                    abortReason = "steps[$idx](wait) 失败：无障碍服务没有开启，等不了屏幕上的变化"
                                    break
                                }
                        } else null
                    val start = clock()
                    var met = false
                    var stopped: String? = null
                    while (true) {
                        checkNotCancelled()
                        val preloaded = initialRoots.also { initialRoots = null }
                        met = waitMet(waitReq, packageName, preloaded)
                        val elapsed = clock() - start
                        if (met || elapsed >= limit) break
                        stopped = waitInterrupted()
                        if (stopped != null) break
                        sleep(minOf(BATCH_WAIT_POLL_MS, limit - elapsed))
                        lostAgentDisplayUnavailable()?.let {
                            return it
                        }
                    }
                    if (!met || stopped != null) {
                        val secs = "%.1f".format(java.util.Locale.ROOT, (clock() - start) / 1000.0)
                        abortReason =
                            "steps[$idx](wait) 中止：${stopped ?: waitSummary(waitReq, met = false, secs, packageName)}"
                        break
                    }
                } else {
                    val ms =
                        (step.int("duration_ms") ?: step.int("ms") ?: 300)
                            .coerceIn(50, MAX_BATCH_WAIT_MS)
                            .toLong()
                    sleep(ms)
                }
                executed++
                // 末尾刚做过显式等待，无需再叠加一次动作静默等待
                lastSettleToken = null
                continue
            }

            readyFailure()?.let {
                return it
            }
            val pinned = pinTargetForAction()
            val screen =
                pinned.screen?.let { bound ->
                    ensureTargetAlive(pinned)
                    Screen(bound.width, bound.height)
                }
                    ?: screen()
                    ?: return lostAgentDisplayUnavailable()
                        ?: toolFailure("找不到编号为 ${pinned.displayId} 的屏幕")

            if (abortOnWindowChange && idx > 0) {
                val nowApp = currentTopPackage()
                if (anchorApp != null && nowApp != null && nowApp != anchorApp) {
                    abortReason = "在 steps[$idx]($op) 前检测到顶层应用变化（$anchorApp -> $nowApp），已提前中止"
                    break
                }
            }

            val frameBefore = pinned.screen?.frameCount ?: 0L
            val settleToken = UiSettleTracker.beginAction(pinned.displayId)
            val stepNotes = ArrayList<String>()
            val effectiveStep = withInheritedCoordinateSpace(step, defaultCoordSpace)
            val err: String? =
                try {
                    when (op) {
                        "tap" ->
                            tapTimes(
                                screen,
                                effectiveStep,
                                stepNotes,
                                locateGraceMs = BATCH_LOCATE_GRACE_MS,
                            )
                        "long_press" ->
                            tap(
                                screen,
                                effectiveStep,
                                longPressMs =
                                    (effectiveStep.int("duration_ms") ?: 700)
                                        .coerceIn(300, 5000)
                                        .toLong(),
                                stepNotes,
                            )
                        "swipe" -> swipe(screen, effectiveStep)
                        "scroll" ->
                            scroll(
                                screen,
                                effectiveStep,
                                stepNotes,
                                fastVisionOverride =
                                    mode == ObserveMode.FAST_VISION ||
                                        (stickyFastBatch &&
                                            isStickyFastVisionActive(pinned.displayId, a, true)),
                                settleAfterFastVision = false,
                            )
                        "type_text" ->
                            typeText(
                                screen,
                                effectiveStep,
                                stepNotes,
                                locateGraceMs = BATCH_LOCATE_GRACE_MS,
                            )
                        "press_key" -> {
                            val key = effectiveStep.str("key").orEmpty()
                            if (key.lowercase() in PhoneTools.GLOBAL_KEYS) touchedGlobalKey = true
                            pressKey(key, stepNotes)
                        }
                        else -> "steps[$idx] 不支持的 op：$op"
                    }
                } catch (missing: Missing) {
                    missing.message ?: "未找到目标控件"
                }

            if (stepNotes.isNotEmpty()) {
                notes += stepNotes
            }

            if (err != null) {
                abortReason = "steps[$idx]($op) 中止：$err"
                break
            }

            executed++
            lastFrameBefore = frameBefore
            lastSettleToken = settleToken
            lastActionVisible = op in VISIBLE_STEP_OPS

            // 非末步仅做轻量步间等待；下一步是 type_text 时只短让出 50ms，由 typeText 自身动态轮询焦点（最长 800ms）
            if (idx < steps.lastIndex) {
                when {
                    nextOp == "type_text" -> sleep(50L)
                    nextOp == "release_gui" -> if (stepDelayMs > 0) sleep(minOf(stepDelayMs, 50L))
                    op == "scroll" || op == "swipe" -> {
                        val bg = pinned.screen
                        if (bg != null) {
                            bg.awaitFrameStable(
                                afterFrameCount = frameBefore,
                                quietMs = 90L,
                                initialWaitMs = 120L,
                                maxWaitMs = 350L,
                            )
                        } else if (stepDelayMs > 0) {
                            sleep(maxOf(stepDelayMs, 120L))
                        }
                    }
                    stepDelayMs > 0 -> sleep(stepDelayMs)
                }
            }
        }

        if (releasedGui) {
            return toolText(notes.joinToString("\n"))
        }
        checkNotCancelled()

        postActingOnMain(
            onMain = !onAgentDisplay || touchedGlobalKey,
            expectedReleaseSeq = startReleaseSeq,
        )

        if (abortReason != null) {
            notes += "已执行 $executed/${steps.size} 步，$abortReason"
        } else {
            notes += "已连续执行 $executed/${steps.size} 步"
            val tok = lastSettleToken
            if (tok != null) {
                val pinned = runCatching { pinTargetForAction() }.getOrNull()
                if (pinned != null) {
                    fastSettleAfterAction(
                        pinned,
                        lastFrameBefore,
                        tok,
                        fallbackMs = 250L,
                        maxWaitMs = 550L,
                    )
                }
            }
        }

        val finalObserveMode =
            if (
                abortReason == null &&
                    stickyFastBatch &&
                    isStickyFastVisionActive(display, a, allStepsStickyEligible)
            ) {
                ObserveMode.FAST_VISION
            } else {
                mode
            }
        val seen =
            observe(
                screenshot = a.bool("screenshot") == true,
                maxNodes = 60,
                notes = notes,
                observeMode = finalObserveMode,
                imageMaxEdge = imageMaxEdge,
                retryBlankTransition = lastActionVisible && abortReason == null,
                checkVisionUnchanged = lastActionVisible && abortReason == null,
            )
        return if (abortReason == null) seen
        else JsonObject(seen + ("isError" to JsonPrimitive(true)))
    } finally {
        pendingScrollRoots = null
    }
}

/**
 * 当子步骤仅用坐标定位（未给 `node`/`match`/`id`）且未填 `coordinate_space` 时，自动继承 `run_steps` 顶层的
 * `coordinate_space`。
 */
private fun withInheritedCoordinateSpace(step: JsonObject, defaultSpace: String?): JsonObject {
    if (defaultSpace == null || step["coordinate_space"] != null) return step
    if (!isPureCoordinateAction(step)) return step
    val hasCoord =
        step["x"] != null || step["y"] != null || step["x1"] != null || step["y1"] != null
    if (!hasCoord) return step
    return JsonObject(step + ("coordinate_space" to JsonPrimitive(defaultSpace)))
}

internal fun resolveStepOp(step: JsonObject): String {
    val explicit = step.str("op")?.trim()?.lowercase()
    if (!explicit.isNullOrEmpty()) return explicit
    val legacy = step.str("action")?.trim()?.lowercase().orEmpty()
    return if (legacy in KNOWN_STEP_OPS) legacy else ""
}

/**
 * 规范化 open_app 步骤参数：剥离非 intent 的 `action: "open_app"`、兼容 `package` 别名，强制中间步 `observe_mode: "none"`。
 */
private fun normalizeOpenStep(step: JsonObject): JsonObject {
    val map = LinkedHashMap(step)
    if (map["app"] == null && map["package"] != null) {
        map["app"] = map["package"]!!
    }
    if (map["action"]?.let { (it as? JsonPrimitive)?.content?.lowercase() } == "open_app") {
        map.remove("action")
    }
    if (map["action"] == null && map["intent_action"] != null) {
        map["action"] = map["intent_action"]!!
    }
    map["observe_mode"] = JsonPrimitive(ObserveMode.NONE.wire)
    return JsonObject(map)
}

private fun PhoneTools.currentTopPackage(): String? =
    observer.foregroundApp(display)?.substringBefore('/')

private fun extractFirstText(obj: JsonObject): String {
    val arr = obj["content"] as? JsonArray ?: return ""
    val first = arr.firstOrNull() as? JsonObject ?: return ""
    return first.str("text").orEmpty().take(120)
}

private fun withBatchNotes(res: JsonObject, notes: List<String>): JsonObject {
    if (notes.isEmpty()) return res
    val text = notes.joinToString("\n")
    val existing = extractFirstText(res)
    return toolText(if (existing.isBlank()) text else "$text\n$existing")
}

private const val MAX_BATCH_STEPS = 16
private const val DEFAULT_STEP_DELAY_MS = 50
private const val MAX_BATCH_WAIT_MS = 3_000
private const val BATCH_WAIT_POLL_MS = 100L
private const val BATCH_LOCATE_GRACE_MS = 450L
private val KNOWN_STEP_OPS =
    setOf(
        "open_app",
        "tap",
        "long_press",
        "swipe",
        "scroll",
        "type_text",
        "press_key",
        "wait",
        "release_gui",
    )
private val VISIBLE_STEP_OPS = setOf("tap", "long_press", "swipe", "scroll", "press_key")
