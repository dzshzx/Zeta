package com.dzshzx.zeta.shots

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.overlay.ResultCard
import org.junit.Test
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 一轮结束后屏幕底部的结果卡片：两张图（回答长到要滚动、出错），以及英文界面的样子。卡片怎么收起、平台侧弹不弹见
 * [com.dzshzx.zeta.ui.overlay.ResultCardTest]。窗口本身（叠在别的应用上、返回键、焦点）要上真机看。
 */
class ResultCardShots : ShotTest() {
    @Test
    fun answer() {
        Fixtures.readyRuntime(app)
        shoot("result-card") { OnScreen("整理相册截图", LongAnswer, failed = false) }
    }

    /** 英文界面的结果卡片：标题和两个按钮的译文（每个用例新建 Application，语言随之回到简体中文）。 */
    @Test
    fun answerEnglish() {
        UiLanguage.current = UiLanguage.ENGLISH
        Fixtures.readyRuntime(app)
        shoot("result-card-en") { OnScreen("Tidy up screenshots", LongAnswer, failed = false) }
    }

    @Test
    fun error() {
        Fixtures.readyRuntime(app)
        shoot("result-card-error") {
            OnScreen(
                "打开计算器",
                "API Error: 529 {\"type\":\"overloaded_error\",\"message\":\"Overloaded\"}",
                failed = true,
            )
        }
    }

    /** 卡片贴在屏幕底部（最高半屏：817dp 的一半），后面垫一层页面底色当作别的应用。 */
    @Composable
    private fun OnScreen(title: String, text: String, failed: Boolean) {
        Box(
            Modifier.fillMaxSize().background(MiuixTheme.colorScheme.surface),
            contentAlignment = Alignment.BottomCenter,
        ) {
            ResultCard(
                title = title,
                text = text,
                failed = failed,
                visible = true,
                onDismiss = {},
                onOpen = {},
                maxHeight = 408.dp,
            )
        }
    }

    private companion object {
        val LongAnswer =
            """
            11 月的截图已经按日期归档好了，一共 **86 张**：

            - **1 日–10 日**：23 张，放进「截图/11 月上旬」
            - **11 日–20 日**：41 张，放进「截图/11 月中旬」
            - **21 日–30 日**：22 张，放进「截图/11 月下旬」

            另外有 4 张是重复的（同一个页面连着截了两次），我没有删，放在「截图/待确认」里，你看一下再决定要不要删。

            相册里「最近项目」的排序没有变，原来的截图文件夹现在是空的，我也没有删掉它，免得别的应用还在往里面存。

            要是想按应用分类（微信、浏览器、地图……），告诉我一声，我再整理一遍。
            """
                .trimIndent()
    }
}
