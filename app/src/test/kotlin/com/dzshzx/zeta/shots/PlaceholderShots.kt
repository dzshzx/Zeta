package com.dzshzx.zeta.shots

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.TypingRow
import org.junit.Test
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 占位与文字零件的样板：转圈占位、聊天里的跳点，一格一种用法。 */
class PlaceholderShots : ShotTest() {
    @Test
    fun placeholders() {
        shoot("placeholders") {
            LazyColumn(Modifier.fillMaxSize().background(MiuixTheme.colorScheme.background)) {
                loadingSamples()
                typingSamples()
            }
        }
    }
}

private fun LazyListScope.loadingSamples() {
    section("转圈占位：列表里一行 / 带说明 / 占满一块")
    item { LoadingPlaceholder() }
    item { LoadingPlaceholder(text = "正在读取更早的消息") }
    item { Box(Modifier.fillMaxWidth().height(72.dp)) { LoadingPlaceholder(fill = true) } }
}

private fun LazyListScope.section(title: String) {
    item { SmallTitle(text = title) }
}

private fun LazyListScope.typingSamples() {
    section("聊天里的跳点：只有跳点 / 带说明")
    item { TypingRow() }
    item { TypingRow("已等待 12 秒") }
}
