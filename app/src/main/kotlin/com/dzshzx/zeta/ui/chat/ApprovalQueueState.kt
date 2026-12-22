package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.PermissionOption
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.ui.components.currentMotionScale
import kotlin.math.roundToLong
import kotlinx.coroutines.delay

internal const val ApprovalSwitchGuardBaseMs = 250L
internal const val ApprovalSwitchGuardMinMs = 150L

/**
 * 审批队列与非破坏置顶停靠条的显式状态机快照。
 *
 * 四项硬不变量（构造期即校验）：
 * 1. 非破坏底栏：审批出现/展开/收起时绝不卸载 `ConversationInput` / `Talk`（零丢语音草稿，P0-05）；
 * 2. 严格左拒右允：所有按钮栏与快捷条恒为次要/拒绝在左、主操作/允许在右（含 ACP 动态选项排序，T-11）；
 * 3. 队列与高危态一致：队列为空时 `activeIndex == 0`、`!sheetExpanded`、`!guardActive`、`highRiskWarning == null`；
 * 4. 切换防误点：`requestId` 变化后触发 `250ms` 守卫窗口（`0x` 动效缩放下仍保留最低 `150ms` 安全窗），仅禁用允许类主操作（P2-04）。
 */
@Immutable
internal data class ApprovalQueueUiState(
    val queue: List<UserPrompt>,
    val activeIndex: Int,
    val sheetExpanded: Boolean,
    val guardActive: Boolean,
    val highRiskWarning: String?,
) {
    init {
        if (queue.isEmpty()) {
            require(activeIndex == 0) { "Empty approval queue must have activeIndex == 0" }
            require(!sheetExpanded) { "Empty approval queue cannot keep sheetExpanded == true" }
            require(!guardActive) { "Empty approval queue cannot keep guardActive == true" }
            require(highRiskWarning == null) {
                "Empty approval queue cannot carry highRiskWarning"
            }
        } else {
            require(activeIndex in queue.indices) {
                "activeIndex $activeIndex out of bounds for queue size ${queue.size}"
            }
        }
    }

    val active: UserPrompt?
        get() = queue.getOrNull(activeIndex)

    val total: Int
        get() = queue.size

    val displayPosition: String?
        get() = if (total > 1) "${activeIndex + 1}/$total" else null

    /** 允许类主按钮是否可点：切换防误点守卫期间禁用允许，拒绝/跳过永远可立即响应。 */
    val allowActionsEnabled: Boolean
        get() = !guardActive

    /** 是否应渲染最小化置顶审批条（位于 `Composer`/`CrewDock` 上方，永不替代输入框）。 */
    val showsPinnedBar: Boolean
        get() = active != null && !sheetExpanded

    /** 审批期间始终保持输入栏挂载，不触发 `Talk` 销毁。 */
    val keepsComposerMounted: Boolean
        get() = true
}

internal data class ApprovalQueueTransition(
    val state: ApprovalQueueUiState,
    val shouldArmSwitchGuard: Boolean,
)

/**
 * 纯状态机推导器：根据最新审批队列、展开态、当前守卫状态与高危检测结果计算 [ApprovalQueueUiState]， 并在活跃 `requestId` 从一个非空项切换到另一个不同项时发出
 * `shouldArmSwitchGuard = true`。
 */
internal class ApprovalQueueMachine {
    var lastActiveRequestId: String? = null
        private set

    fun resolve(
        queue: List<UserPrompt>,
        sheetExpanded: Boolean,
        guardActive: Boolean,
        detailText: String? = null,
        activeIndex: Int = 0,
    ): ApprovalQueueTransition {
        if (queue.isEmpty()) {
            lastActiveRequestId = null
            return ApprovalQueueTransition(
                state =
                    ApprovalQueueUiState(
                        queue = emptyList(),
                        activeIndex = 0,
                        sheetExpanded = false,
                        guardActive = false,
                        highRiskWarning = null,
                    ),
                shouldArmSwitchGuard = false,
            )
        }
        val clampedIndex = activeIndex.coerceIn(0, queue.lastIndex)
        val active = queue[clampedIndex]
        val previousId = lastActiveRequestId
        val switched = shouldArmSwitchGuard(previousId, active.requestId)
        lastActiveRequestId = active.requestId
        val risk = detectHighRiskPrompt(active, detailText)
        return ApprovalQueueTransition(
            state =
                ApprovalQueueUiState(
                    queue = queue,
                    activeIndex = clampedIndex,
                    sheetExpanded = sheetExpanded,
                    guardActive = guardActive || switched,
                    highRiskWarning = risk,
                ),
            shouldArmSwitchGuard = switched,
        )
    }

    fun reset() {
        lastActiveRequestId = null
    }
}

internal fun shouldArmSwitchGuard(previousRequestId: String?, nextRequestId: String?): Boolean =
    previousRequestId != null && nextRequestId != null && previousRequestId != nextRequestId

/** 计算审批切换防误点守卫时长：默认 250ms；即使在 0x 动效缩放下仍保留最低 150ms 安全保护。 */
internal fun approvalSwitchGuardDelayMs(motionScale: Float): Long {
    val safeScale = if (motionScale.isFinite()) motionScale.coerceAtLeast(0f) else 1f
    val scaled = (ApprovalSwitchGuardBaseMs * safeScale).roundToLong()
    return maxOf(ApprovalSwitchGuardMinMs, scaled)
}

/**
 * 审批请求连续切换 `requestId` 时武装防误点守卫窗口（默认 250ms，0x 动效缩放下保底 150ms）， 供面板与停靠条复用。`activeRequestId == null`
 * 时清空上一次记录；`!active` 时仅解除守卫而保留 `lastRequestId`。
 */
@Composable
internal fun rememberApprovalSwitchGuard(
    activeRequestId: String?,
    active: Boolean = true,
    resetKey: Any? = Unit,
): Boolean {
    var lastRequestId by remember(resetKey) { mutableStateOf<String?>(null) }
    var guardActive by remember(resetKey) { mutableStateOf(false) }
    val switchedNow =
        active && activeRequestId != null && shouldArmSwitchGuard(lastRequestId, activeRequestId)
    LaunchedEffect(activeRequestId, active, resetKey) {
        if (activeRequestId == null) {
            lastRequestId = null
            guardActive = false
            return@LaunchedEffect
        }
        if (!active) {
            guardActive = false
            return@LaunchedEffect
        }
        val shouldGuard = shouldArmSwitchGuard(lastRequestId, activeRequestId)
        if (shouldGuard) {
            guardActive = true
            delay(approvalSwitchGuardDelayMs(currentMotionScale()))
            guardActive = false
        } else {
            guardActive = false
        }
        lastRequestId = activeRequestId
    }
    return guardActive || switchedNow
}

/**
 * 强制单行快捷按钮与 ACP 双按钮按「左拒右允」排序：所有 `isReject` 选项固定排在左侧，非拒绝（允许/确认）排在右侧，
 * 同一组内保持原相对顺序，避免服务端选项顺序翻转导致误触允许（T-11）。
 */
internal fun orderInlineApprovalOptions(options: List<PermissionOption>): List<PermissionOption> =
    options.sortedWith(compareBy { if (it.isReject) 0 else 1 })

/** 判断某个权限选项是否属于允许/确认侧主操作（在切项防误点窗口内禁用）。 */
internal fun isAllowApprovalOption(option: PermissionOption): Boolean = !option.isReject

/** 修复 P2-07 命令重复展示：当 `title` 经首尾裁剪后为空或与 `detail` 完全相同时省略摘要行，仅保留下方 `MonoBlock` 展示一次。 */
internal fun deduplicateToolSummary(title: String?, detail: String?): String? {
    val trimmedTitle = title?.trim().orEmpty()
    if (trimmedTitle.isEmpty()) return null
    val trimmedDetail = detail?.trim().orEmpty()
    if (trimmedDetail.isNotEmpty() && trimmedTitle == trimmedDetail) return null
    return trimmedTitle
}

private data class HighRiskRule(val label: String, val pattern: Regex)

private val HighRiskCommandRules =
    listOf(
        HighRiskRule(
            "rm -rf",
            Regex(
                """(?:^|[;&|(\s])rm\s+(?:[^\n;&|)]*\s+)?(?:(?:-[a-zA-Z]*(?:[rR][a-zA-Z]*f|f[a-zA-Z]*[rR])|--no-preserve-root)\b|(?:-[a-zA-Z]*[rR][a-zA-Z]*|--recursive)\b[^\n;&|)]*\s+(?:-[a-zA-Z]*f[a-zA-Z]*|--force)\b|(?:-[a-zA-Z]*f[a-zA-Z]*|--force)\b[^\n;&|)]*\s+(?:-[a-zA-Z]*[rR][a-zA-Z]*|--recursive)\b)""",
            ),
        ),
        HighRiskRule("sudo", Regex("""(?:^|[;&|(\s])sudo\s+""")),
        HighRiskRule(
            "git push --force",
            Regex(
                """(?:^|[;&|(\s])git\s+push\b[^\n]*(?:\s-f\b|\s--force\b|\s--force-with-lease\b)""",
            ),
        ),
        HighRiskRule(
            "git reset --hard",
            Regex("""(?:^|[;&|(\s])git\s+reset\b[^\n]*\s--hard\b"""),
        ),
        HighRiskRule(
            "git clean -f",
            Regex("""(?:^|[;&|(\s])git\s+clean\b[^\n]*\s-[a-zA-Z]*f"""),
        ),
        HighRiskRule("chmod -R", Regex("""(?:^|[;&|(\s])chmod\s+-[a-zA-Z]*R\b""")),
        HighRiskRule("mkfs", Regex("""(?:^|[;&|(\s])mkfs(?:\.[a-z0-9]+)?\b""")),
        HighRiskRule("dd if=", Regex("""(?:^|[;&|(\s])dd\s+if=""")),
        HighRiskRule(
            "DROP/TRUNCATE",
            Regex("""(?i)\b(?:DROP\s+(?:TABLE|DATABASE|SCHEMA)|TRUNCATE\s+TABLE)\b"""),
        ),
        HighRiskRule("fork bomb", Regex(""":\(\)\s*\{.*\|.*&\s*\};:""")),
    )

/** 检测破坏性高危命令，命中时返回简洁风险标签，否则返回 null。 */
internal fun detectHighRiskCommand(command: String?): String? {
    val text = command?.trim().orEmpty()
    if (text.isEmpty()) return null
    for (rule in HighRiskCommandRules) {
        if (rule.pattern.containsMatchIn(text)) return rule.label
    }
    return null
}

/** 从审批请求中提取潜在命令文本并执行高危检测（仅针对非问答、非计划的普通工具确认）。 */
internal fun detectHighRiskPrompt(prompt: UserPrompt?, detailText: String? = null): String? {
    val request = prompt as? PermissionRequest ?: return null
    if (request.questions.isNotEmpty() || request.isPlan) return null
    val candidates =
        listOfNotNull(
            request.input.str("command"),
            request.input.str("cmd"),
            detailText,
            request.look.title.takeIf { it.isNotBlank() },
        )
    for (candidate in candidates) {
        val hit = detectHighRiskCommand(candidate)
        if (hit != null) return hit
    }
    return null
}

/**
 * 为工具审批提取结构化 [FileDiff]：优先使用中枢下发的 [loadedDiff]（非延迟且含 hunks）， 否则在请求参数包含
 * `old_string`/`new_string`（文件编辑）或 `file_path`+`content`（新写文件）时在本地合成只读差异预览。
 */
internal fun extractPromptDiff(
    request: PermissionRequest,
    loadedDiff: FileDiff? = null,
): FileDiff? {
    if (loadedDiff != null && !loadedDiff.deferred && loadedDiff.hunks.isNotEmpty()) {
        return loadedDiff
    }
    val path =
        request.input.str("file_path")
            ?: request.input.str("path")
            ?: request.look.path
            ?: request.locations.firstOrNull()?.path
            ?: ""
    val oldText = request.input.str("old_string") ?: request.input.str("oldString")
    val newText = request.input.str("new_string") ?: request.input.str("newString")
    if (oldText != null && newText != null && (oldText.isNotEmpty() || newText.isNotEmpty())) {
        return synthesizeEditDiff(path = path, oldText = oldText, newText = newText)
    }
    val writeContent = request.input.str("content")
    if (writeContent != null && path.isNotEmpty() && writeContent.isNotEmpty()) {
        val lines =
            writeContent.split('\n').mapIndexed { idx, line ->
                DiffLine(kind = DiffKind.Added, text = line, oldLine = null, newLine = idx + 1)
            }
        return FileDiff(
            created = true,
            hunks = listOf(DiffHunk(lines)),
            path = path,
            numbered = true,
        )
    }
    return null
}

internal fun synthesizeEditDiff(path: String, oldText: String, newText: String): FileDiff {
    val oldLines = if (oldText.isEmpty()) emptyList() else oldText.split('\n')
    val newLines = if (newText.isEmpty()) emptyList() else newText.split('\n')
    var prefix = 0
    val minSize = minOf(oldLines.size, newLines.size)
    while (prefix < minSize && oldLines[prefix] == newLines[prefix]) {
        prefix++
    }
    var suffix = 0
    while (
        suffix < minSize - prefix &&
            oldLines[oldLines.lastIndex - suffix] == newLines[newLines.lastIndex - suffix]
    ) {
        suffix++
    }
    val lines = ArrayList<DiffLine>(oldLines.size + newLines.size)
    val contextStart = (prefix - 2).coerceAtLeast(0)
    for (i in contextStart until prefix) {
        lines += DiffLine(DiffKind.Context, oldLines[i], oldLine = i + 1, newLine = i + 1)
    }
    for (i in prefix until oldLines.size - suffix) {
        lines += DiffLine(DiffKind.Removed, oldLines[i], oldLine = i + 1, newLine = null)
    }
    for (i in prefix until newLines.size - suffix) {
        lines += DiffLine(DiffKind.Added, newLines[i], oldLine = null, newLine = i + 1)
    }
    val suffixLimit = suffix.coerceAtMost(2)
    for (k in 0 until suffixLimit) {
        val oldIdx = oldLines.size - suffix + k
        val newIdx = newLines.size - suffix + k
        lines +=
            DiffLine(DiffKind.Context, oldLines[oldIdx], oldLine = oldIdx + 1, newLine = newIdx + 1)
    }
    return FileDiff(
        created = oldLines.isEmpty(),
        hunks = if (lines.isEmpty()) emptyList() else listOf(DiffHunk(lines)),
        path = path,
        numbered = true,
    )
}
