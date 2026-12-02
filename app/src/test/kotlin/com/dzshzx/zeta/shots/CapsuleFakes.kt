package com.dzshzx.zeta.shots

import androidx.compose.ui.geometry.Rect
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.TouchMark
import com.dzshzx.zeta.phone.VirtualScreen
import com.dzshzx.zeta.ui.overlay.CapsuleControls
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow

/** 状态胶囊画图和测试用的假焦点：摆出某个阶段、哪一步、在想什么，按钮都不做事。 */
internal class FakeOverlayFocus(
    override val phase: OverlayPhase,
    override val step: String,
    override val thought: String,
    override val screen: VirtualScreen? = null,
    override val title: String = "整理相册里的截图",
    override val inZeta: Boolean = true,
) : OverlayFocus {
    override val appName = "相册"
    override val actingOnMain = false
    override val userControlling = phase == OverlayPhase.CONTROLLING
    override val touches: SharedFlow<TouchMark> = MutableSharedFlow()

    override fun takeOver() = Unit

    override fun resumeAuto() = Unit

    override fun pause() = Unit

    override fun resume() = Unit

    override fun stop() = Unit

    override fun supplement(text: String) = Unit

    override fun userTap(x: Float, y: Float, longPress: Boolean) = Unit

    override fun userSwipe(
        startX: Float,
        startY: Float,
        endX: Float,
        endY: Float,
        durationMs: Int,
    ) = Unit

    override fun handoffToMain() = Unit

    override fun openInZeta() = Unit
}

/** 胶囊的控制回调都不做事。 */
internal object NoCapsuleControls : CapsuleControls {
    override fun toggle() = Unit

    override fun collapse() = Unit

    override fun onCollapsedSettled() = Unit

    override fun onExitSettled() = Unit

    override fun setInputMode(enabled: Boolean) = Unit

    override fun reportContentHeight(px: Int) = Unit

    override fun onScreenChanged() = Unit

    override fun takeOver() = Unit

    override fun fullscreen(stage: Rect, frame: VirtualScreen.Frame?) = Unit

    override fun openInZeta() = Unit
}
