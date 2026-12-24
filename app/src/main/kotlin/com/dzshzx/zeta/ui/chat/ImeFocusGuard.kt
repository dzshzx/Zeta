package com.dzshzx.zeta.ui.chat

import android.os.SystemClock
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imeAnimationTarget
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged

internal data class ImeFocusLayoutKey(
    val orientation: Int,
    val screenWidthDp: Int,
    val screenHeightDp: Int,
)

internal const val RotationImeHideGraceMs = 800L

/**
 * 输入法收起自动清焦点守卫： 仅在窗口获焦、生命周期处于 RESUMED、页面未被遮挡且非转屏/分屏瞬时重排期间， 用户主动把可见键盘收起时才清空输入框焦点；转屏、权限弹窗或瞬时浮窗失焦引起的
 * IME 隐藏均保留光标态（P2-05）。
 */
internal class ImeHideFocusGuard(
    initialImeVisible: Boolean,
    initialLayoutKey: ImeFocusLayoutKey,
    private val clockMs: () -> Long = SystemClock::uptimeMillis,
    private val graceMs: Long = RotationImeHideGraceMs,
) {
    var wasImeVisible: Boolean = initialImeVisible
        private set

    private var lastLayoutKey: ImeFocusLayoutKey = initialLayoutKey
    private var suppressHideUntilMs: Long = 0L

    fun onLayoutKeyChanged(layoutKey: ImeFocusLayoutKey) {
        if (layoutKey == lastLayoutKey) return
        lastLayoutKey = layoutKey
        if (wasImeVisible) {
            suppressHideUntilMs = clockMs() + graceMs
        }
    }

    fun onImeVisibilityChanged(
        imeVisible: Boolean,
        fieldFocused: Boolean,
        windowFocused: Boolean,
        lifecycleResumed: Boolean,
        pageOccluded: Boolean,
    ): Boolean {
        val hiding = wasImeVisible && !imeVisible
        wasImeVisible = imeVisible
        if (imeVisible) {
            suppressHideUntilMs = 0L
            return false
        }
        if (!hiding) return false
        val now = clockMs()
        if (suppressHideUntilMs > 0L) {
            val suppressed = now <= suppressHideUntilMs
            suppressHideUntilMs = 0L
            if (suppressed) return false
        }
        return fieldFocused && windowFocused && lifecycleResumed && !pageOccluded
    }
}

private const val ImeHideFocusDebounceMs = 64L

internal fun isImeEffectivelyVisible(
    imeVisible: Boolean,
    imeBottomPx: Int,
    imeTargetBottomPx: Int,
): Boolean = imeVisible || imeBottomPx > 0 || imeTargetBottomPx > 0

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun ClearFocusOnImeHide(
    isFieldFocused: () -> Boolean,
    onImeVisibleChange: ((Boolean) -> Unit)? = null,
    onTypingWithImeChange: ((Boolean) -> Unit)? = null,
) {
    val imeVisible = WindowInsets.isImeVisible
    val imeInsets = WindowInsets.ime
    val imeTargetInsets = WindowInsets.imeAnimationTarget
    val density = LocalDensity.current
    val focusManager = LocalFocusManager.current
    val windowInfo = LocalWindowInfo.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val pageOccluded = LocalPageOccluded.current
    val config = LocalConfiguration.current
    val layoutKey =
        ImeFocusLayoutKey(
            orientation = config.orientation,
            screenWidthDp = config.screenWidthDp,
            screenHeightDp = config.screenHeightDp,
        )
    val currentImeVisible = rememberUpdatedState(imeVisible)
    val currentFocused by rememberUpdatedState(isFieldFocused)
    val currentWindowFocused by rememberUpdatedState(windowInfo.isWindowFocused)
    val currentPageOccluded by rememberUpdatedState(pageOccluded)
    val currentFocusManager by rememberUpdatedState(focusManager)
    val currentLifecycleOwner by rememberUpdatedState(lifecycleOwner)
    val currentOnImeVisibleChange by rememberUpdatedState(onImeVisibleChange)
    val currentOnTypingWithImeChange by rememberUpdatedState(onTypingWithImeChange)
    val guard = remember { ImeHideFocusGuard(imeVisible, layoutKey) }
    SideEffect { guard.onLayoutKeyChanged(layoutKey) }
    LaunchedEffect(guard, imeInsets, imeTargetInsets, density) {
        snapshotFlow {
            isImeEffectivelyVisible(
                imeVisible = currentImeVisible.value,
                imeBottomPx = imeInsets.getBottom(density),
                imeTargetBottomPx = imeTargetInsets.getBottom(density),
            )
        }
            .distinctUntilChanged()
            .collectLatest { effectivelyVisible ->
                currentOnImeVisibleChange?.invoke(effectivelyVisible)
                if (!effectivelyVisible) {
                    // 吸收交互控盘 onEnd 偶发的 1~2 帧 isImeVisible=false 瞬态脉冲，防止推回展开后误清焦点反手 hide(ime())。
                    delay(ImeHideFocusDebounceMs)
                }
                val shouldClear =
                    guard.onImeVisibilityChanged(
                        imeVisible = effectivelyVisible,
                        fieldFocused = currentFocused(),
                        windowFocused = currentWindowFocused,
                        lifecycleResumed =
                            currentLifecycleOwner.lifecycle.currentState.isAtLeast(
                                Lifecycle.State.RESUMED,
                            ),
                        pageOccluded = currentPageOccluded,
                    )
                if (shouldClear) {
                    currentFocusManager.clearFocus()
                }
            }
    }
    val hasTypingObserver = onTypingWithImeChange != null
    LaunchedEffect(hasTypingObserver, imeInsets, imeTargetInsets, density) {
        if (!hasTypingObserver) return@LaunchedEffect
        snapshotFlow {
            val effectivelyVisible =
                isImeEffectivelyVisible(
                    imeVisible = currentImeVisible.value,
                    imeBottomPx = imeInsets.getBottom(density),
                    imeTargetBottomPx = imeTargetInsets.getBottom(density),
                )
            effectivelyVisible && currentFocused() && currentWindowFocused && !currentPageOccluded
        }
            .distinctUntilChanged()
            .collect { typingWithIme -> currentOnTypingWithImeChange?.invoke(typingWithIme) }
    }
    DisposableEffect(hasTypingObserver) {
        onDispose {
            if (hasTypingObserver) {
                currentOnTypingWithImeChange?.invoke(false)
            }
        }
    }
}
