package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import kotlinx.coroutines.flow.distinctUntilChanged
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

const val EarlierRowKey = "earlier"

private val EarlierRowHeight = 44.dp

private const val LoadAhead = 3

@Composable
fun EarlierHistoryRow(
    skipped: Int,
    state: EarlierState,
    onLoad: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val retry = (state as? EarlierState.Failed)?.retry == true
    Box(
        modifier =
            modifier
                .fillMaxWidth()
                .heightIn(min = EarlierRowHeight)
                .then(
                    if (retry) Modifier.clickable(role = Role.Button, onClick = onLoad)
                    else Modifier,
                )
                .padding(horizontal = ZetaSpacing.Xl, vertical = ZetaSpacing.Xs),
        contentAlignment = Alignment.Center,
    ) {
        when (state) {
            EarlierState.Idle ->
                ActionPill(text = Strings.chatLoadEarlier(skipped), onClick = onLoad)
            EarlierState.Loading ->
                ActionPill(text = Strings.chatLoadingEarlier(), onClick = onLoad, loading = true)
            is EarlierState.Failed ->
                Text(
                    text =
                        if (state.retry) Strings.chatTapToRetry(state.message) else state.message,
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    textAlign = TextAlign.Center,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
        }
    }
}

private class SeenFirstKey {
    var key: Any? = null
}

/**
 * 往前接上一页（列表前面多了内容）时，让上次排版时屏上第一条消息停在原来的位置：在新列表排版之前（同一帧）找到它的新下标， requestScrollToItem
 * 到那里、偏移照旧。“更早的记录”那行不算（翻到最顶上时它是第一项）。[firstKey] 是列表里第一条消息的 key， 它变了才找；[indexOf] 给出 key 在新列表里的下标（找不到是
 * -1，比如开头那几轮被删了，这时照 LazyColumn 自己的）。
 */
@Composable
fun KeepReadingPosition(listState: LazyListState, firstKey: Any?, indexOf: (Any) -> Int) {
    val seen = remember(listState) { SeenFirstKey() }
    SideEffect {
        val before = seen.key
        seen.key = firstKey
        if (before == null || before == firstKey) return@SideEffect
        val anchor =
            listState.layoutInfo.visibleItemsInfo.firstOrNull { it.key != EarlierRowKey }
                ?: return@SideEffect
        val index = indexOf(anchor.key)
        if (index >= 0 && index != anchor.index)
            listState.requestScrollToItem(index, -anchor.offset)
    }
}

@Composable
fun rememberEarlierPaging(
    conversation: Conversation,
    listState: LazyListState,
    onLoad: () -> Unit,
): NestedScrollConnection {
    val demand = remember(conversation) { mutableStateOf<Int?>(null) }
    val latestOnLoad by rememberUpdatedState(onLoad)
    val connection = remember(demand) { EarlierPagingConnection(conversation, demand) }
    LaunchedEffect(conversation, listState) {
        snapshotFlow {
            val earlier = conversation.earlier
            earlier != null &&
                demand.value == earlier &&
                conversation.earlierState == EarlierState.Idle &&
                listState.layoutInfo.totalItemsCount > 0 &&
                listState.firstVisibleItemIndex <= LoadAhead
        }
            .distinctUntilChanged()
            .collect { ready ->
                if (ready) {
                    demand.value = null
                    latestOnLoad()
                    conversation.loadEarlier()
                }
            }
    }
    return connection
}

@Stable
private class EarlierPagingConnection(
    private val conversation: Conversation,
    private val demand: MutableState<Int?>,
) : NestedScrollConnection {
    private fun scrolled(y: Float) {
        if (y != 0f) demand.value = if (y > 0f) conversation.earlier else null
    }

    override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
        if (source == NestedScrollSource.UserInput) scrolled(available.y)
        return Offset.Zero
    }

    override fun onPostScroll(
        consumed: Offset,
        available: Offset,
        source: NestedScrollSource,
    ): Offset {
        scrolled(consumed.y)
        return Offset.Zero
    }
}
