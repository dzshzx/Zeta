package com.dzshzx.zeta.ui.setup

import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.DiskImageStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.force
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Test

/**
 * 「磁盘镜像」页：环境在镜像里时显示挂没挂上和镜像上限（按 GB 整数），还是普通目录时给转换的入口。 状态要 root
 * 才查得到，这里直接摆上去。真的转换、检查、调整大小在模拟器上验（devicetest 的
 * DiskImageConvertTest、DiskImageMaintainTest、DiskImagePageTest）。
 */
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

    /** 页面每次打开都会重新查一遍（没有 root，查出来是空的），查完再把 [status] 摆上去。 */
    private fun open(status: DiskImageStatus) {
        val runtime = Fixtures.readyRuntime(app)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) { DiskImageScreen(onBack = {}) }
            }
        }
        awaitUi { runtime.platform.environment.image.refreshCount > 0 }
        runtime.platform.environment.image.force("status", status)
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
