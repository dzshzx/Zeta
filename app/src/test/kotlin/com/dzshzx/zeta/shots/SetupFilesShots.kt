package com.dzshzx.zeta.shots

import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.setup.LinuxFilesScreen
import org.junit.Test

/** Linux 文件浏览。列目录要 root，这里显示成列不出来的样子。 */
class SetupFilesShots : ShotTest() {
    @Test
    fun browser() {
        val runtime = Fixtures.readyRuntime(app)
        shoot("linux-files") { ProvideAppModules(runtime) { LinuxFilesScreen(onBack = {}) } }
    }

    /** 右上角“更多”菜单。 */
    @Test
    fun browserMenu() {
        val runtime = Fixtures.readyRuntime(app)
        shoot(
            "linux-files-menu",
            prepare = { onNodeWithContentDescription(Strings.componentsMore()).performClick() },
        ) {
            ProvideAppModules(runtime) { LinuxFilesScreen(onBack = {}) }
        }
    }
}
