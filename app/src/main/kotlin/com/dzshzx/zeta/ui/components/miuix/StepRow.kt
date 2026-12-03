package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.statusTextColor
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.InfiniteProgressIndicator
import top.yukonga.miuix.kmp.basic.LinearProgressIndicator

/** 长操作里一步的状态。 */
enum class StepState {
    /** 还没做到：整行置灰。 */
    Pending,

    /** 正在做。 */
    Running,

    /** 做完了。 */
    Done,

    /** 在这一步失败了。 */
    Failed,
}

/**
 * 设置分组卡片里长操作的一步（装环境、维护镜像、导入导出）：标题、说明，行尾按 [state] 写「完成」「失败」。正在做时知道比例（[fraction]）就写百分比、下面放进度条，
 * 不知道就转圈。放在 [PreferenceGroup] 的 `item { }` 里。
 */
@Composable
fun StepRow(
    title: String,
    state: StepState,
    summary: String? = null,
    fraction: Float? = null,
) {
    val progress = fraction?.takeIf { state == StepState.Running }
    BasicComponent(
        title = title,
        summary = summary,
        enabled = state != StepState.Pending,
        endActions = stepEnd(state, progress),
        bottomAction =
            progress?.let { f ->
                { LinearProgressIndicator(progress = f, modifier = Modifier.fillMaxWidth()) }
            },
    )
}

/** 行尾：完成、失败、百分比或转圈；还没做到的步骤什么也不放。 */
private fun stepEnd(state: StepState, progress: Float?): (@Composable RowScope.() -> Unit)? =
    when {
        state == StepState.Done -> ({ PreferenceValue(Strings.setupStepDone(), clickable = false) })
        state == StepState.Failed -> ({
                PreferenceValue(
                    Strings.setupStepFailed(),
                    color = statusTextColor(StatusTone.Error),
                    clickable = false,
                )
            })
        progress != null -> ({ PreferenceValue("${(progress * 100).toInt()}%", clickable = false) })
        state == StepState.Running -> ({ InfiniteProgressIndicator() })
        else -> null
    }
