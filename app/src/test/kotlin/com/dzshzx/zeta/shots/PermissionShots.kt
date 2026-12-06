package com.dzshzx.zeta.shots

import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.performScrollToIndex
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.settings.PermissionHealthScreen
import org.junit.Test

/** 权限健康页：JVM 上没有 root、无障碍和通知使用权，各项显示成没给的样子。一屏放不下，另画一张滚到底的。 */
class PermissionShots : ShotTest() {
    /** 等各项的状态从后台线程查回来（不再有“检查中”的行）：查回来前后行高不同，先滚再查回来时停的位置每次不一样。 每轮时钟走一帧，10 秒内等不到就失败。 */
    private val awaitStatus: AndroidComposeTestRule<*, *>.() -> Unit = {
        awaitMain(10_000) {
            mainClock.advanceTimeByFrame()
            onAllNodesWithText(Strings.commonChecking()).fetchSemanticsNodes().isEmpty()
        }
    }

    @Test
    fun page() {
        val runtime = Fixtures.readyRuntime(app)
        shoot("permissions", prepare = awaitStatus) {
            ProvideAppModules(runtime) { PermissionHealthScreen(onBack = {}, onOpenLinux = {}) }
        }
    }

    /** 英文界面：看译文在一行里放不放得下（每个用例新建 Application，语言随之回到简体中文）。 */
    @Test
    fun pageEnglish() {
        UiLanguage.current = UiLanguage.ENGLISH
        val runtime = Fixtures.readyRuntime(app)
        shoot("permissions-en", prepare = awaitStatus) {
            ProvideAppModules(runtime) { PermissionHealthScreen(onBack = {}, onOpenLinux = {}) }
        }
    }

    @Test
    fun bottom() {
        val runtime = Fixtures.readyRuntime(app)
        // 列表里是权限一组、一键授予一组、页尾留白；跳到页尾，不用滚动动画
        shoot(
            "permissions-bottom",
            prepare = {
                awaitStatus()
                onNode(hasScrollToIndexAction()).performScrollToIndex(2)
            },
        ) {
            ProvideAppModules(runtime) { PermissionHealthScreen(onBack = {}, onOpenLinux = {}) }
        }
    }
}
