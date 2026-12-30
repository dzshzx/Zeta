package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.ZetaSpacing
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 整页（或整块）用不了、没有内容时居中放的说明：标题 [title]、一段话 [message]、[loading] 时一个转圈（还在检查），下面是操作 [actions]，最底下一句小字
 * [hint]。各项都可以没有。占满给它的地方，内容在正中略偏上；放在 LazyColumn 里时给 `Modifier.fillParentMaxSize()` 一类的高度。
 * 分组卡片里没有内容用 [EmptyRow]。
 */
@Composable
fun PageMessage(
    modifier: Modifier = Modifier,
    title: String? = null,
    message: String? = null,
    loading: Boolean = false,
    hint: String? = null,
    actions: (@Composable () -> Unit)? = null,
) {
    val colors = MiuixTheme.colorScheme
    Box(
        modifier = modifier.fillMaxSize().padding(horizontal = 32.dp),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(ZetaSpacing.SmPlus),
            modifier = Modifier.padding(bottom = 56.dp),
        ) {
            if (title != null) {
                Text(
                    text = title,
                    style = MiuixTheme.textStyles.title3,
                    color = colors.onBackground,
                )
            }
            if (message != null) {
                Text(
                    text = message,
                    style = MiuixTheme.textStyles.body2,
                    color = colors.onSurfaceVariantSummary,
                    textAlign = TextAlign.Center,
                )
            }
            if (loading) LoadingSpinner()
            if (actions != null) Box(Modifier.padding(top = ZetaSpacing.Md)) { actions() }
            if (hint != null) {
                Text(
                    text = hint,
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    textAlign = TextAlign.Center,
                )
            }
        }
    }
}

/** 目标已失效时保留原页面标题和返回入口，说明沿用分组卡片里的 [EmptyRow]。 */
@Composable
fun UnavailablePage(title: String, message: String, onBack: () -> Unit) {
    MiuixPage(title = title, onBack = onBack) {
        item(key = "gone") {
            PreferenceGroup { item { EmptyRow(message) } }
        }
    }
}
