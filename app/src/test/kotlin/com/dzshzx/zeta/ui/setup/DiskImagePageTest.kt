package com.dzshzx.zeta.ui.setup

import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.DiskImageStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Test

class DiskImagePageTest : ComposeUiTest() {
    private fun status(image: Boolean, sizeGb: Long) =
        DiskImageStatus(
            image = image,
            convertible = !image,
            mounted = image,
            sizeBytes = sizeGb * DiskImageStatus.GB,
            allocatedBytes = 3L * DiskImageStatus.GB,
            usedBytes = if (image) 4L * DiskImageStatus.GB else null,
            availableBytes = if (image) 12L * DiskImageStatus.GB else null,
            oldDirectory = false,
            freeBytes = 120L * DiskImageStatus.GB,
            op = null,
        )

    private fun open(status: DiskImageStatus) {
        val runtime = Fixtures.readyRuntime(app)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    DiskImageContent(runtime.platform.environment.image, status, onBack = {})
                }
            }
        }
        advanceUi()
    }

    @Test
    fun imageShowsItsLimit() {
        open(status(image = true, sizeGb = 16))
        compose.onNodeWithText(Strings.setupImageMounted()).assertExists()
        compose.onNodeWithText(Strings.setupImageLimit()).assertExists()
        compose.onNodeWithText("16 GB").assertExists()
    }

    @Test
    fun plainDirectoryHasNoLimitRow() {
        open(status(image = false, sizeGb = 0))
        compose.onNodeWithText(Strings.setupImageLimit()).assertDoesNotExist()
    }
}
