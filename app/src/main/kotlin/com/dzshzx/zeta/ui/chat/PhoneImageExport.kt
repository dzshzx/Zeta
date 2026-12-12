package com.dzshzx.zeta.ui.chat

import android.content.Context
import android.view.WindowInsetsController
import android.view.WindowManager
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.window.DialogWindowProvider
import com.dzshzx.zeta.core.ImageExport
import com.dzshzx.zeta.core.saveToGallery
import com.dzshzx.zeta.core.share
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.core.writeShareFile
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.findActivity
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

internal class PhoneImageExporter(
    private val context: Context,
    private val scope: CoroutineScope,
) {
    fun save(image: ImageExport) {
        scope.saveImage(context, image)
    }

    fun share(image: ImageExport) {
        scope.shareImage(context, image)
    }
}

@Composable
internal fun rememberPhoneImageExporter(): PhoneImageExporter {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    return remember(context, scope) { PhoneImageExporter(context, scope) }
}

private fun CoroutineScope.saveImage(context: Context, image: ImageExport) = launch {
    val saved = withContext(Dispatchers.IO) { image.saveToGallery(context) }
    context.showToast(
        if (saved) Strings.chatSavedToGallery() else Strings.chatSaveFailed(),
        long = !saved,
    )
}

private fun CoroutineScope.shareImage(context: Context, image: ImageExport) = launch {
    val file =
        withContext(Dispatchers.IO) { runCatching { image.writeShareFile(context) }.getOrNull() }
    val shared = file != null && image.share(context.findActivity() ?: context, file)
    if (!shared) context.showToast(Strings.chatShareFailed(), long = true)
}

@Composable
internal fun ImmersiveWindow() {
    val view = LocalView.current
    DisposableEffect(view) {
        (view.parent as? DialogWindowProvider)?.window?.let { window ->
            window.setDimAmount(0f)
            window.setWindowAnimations(0)
            window.attributes =
                window.attributes.also {
                    it.layoutInDisplayCutoutMode =
                        WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS
                }
            window.isNavigationBarContrastEnforced = false
            window.insetsController?.setSystemBarsAppearance(
                0,
                WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS or
                    WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS,
            )
        }
        onDispose {}
    }
}
