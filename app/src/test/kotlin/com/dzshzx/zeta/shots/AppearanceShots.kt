package com.dzshzx.zeta.shots

import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.settings.AppearanceScreen
import org.junit.Test

class AppearanceShots : ShotTest() {
    @Test
    fun appearance() {
        val runtime = Fixtures.readyRuntime(app)
        shoot("appearance") { ProvideAppModules(runtime) { AppearanceScreen(onBack = {}) } }
    }

    @Test
    fun scaleDialog() {
        val runtime = Fixtures.readyRuntime(app)
        shoot(
            "appearance-scale-dialog",
            prepare = {
                onAllNodesWithText(Strings.settingsAppearanceScale()).onFirst().performClick()
            },
        ) {
            ProvideAppModules(runtime) { AppearanceScreen(onBack = {}) }
        }
    }
}
