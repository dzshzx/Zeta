package com.dzshzx.zeta.shots

import com.dzshzx.zeta.core.about.ThirdParty
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.settings.ComponentScreen
import com.dzshzx.zeta.ui.settings.CreditsScreen
import com.dzshzx.zeta.ui.settings.LicenseScreen
import com.dzshzx.zeta.ui.settings.OpenSourceScreen
import org.junit.Test

/** 设置 › 关于下面的几页：许可证、开源许可、组件详情、鸣谢（首页的「关于」一组见 SettingsShots 的 settings-bottom）。 */
class AboutShots : ShotTest() {
    /** 「许可证」：Zeta 的版权和 GPL 要求的声明，下面是 GPL-3.0 全文的开头。 */
    @Test
    fun license() {
        shoot("about-license") { LicenseScreen(onBack = {}) }
    }

    /** 英文界面的「许可证」和鸣谢（每个用例新建 Application，语言随之回到简体中文）。 */
    @Test
    fun licenseEnglish() {
        UiLanguage.current = UiLanguage.ENGLISH
        shoot("about-license-en") { LicenseScreen(onBack = {}) }
    }

    @Test
    fun creditsEnglish() {
        UiLanguage.current = UiLanguage.ENGLISH
        shoot("about-credits-en") { CreditsScreen(onBack = {}) }
    }

    /** 「开源许可」：手写的几条在上，下面是 licensee 生成的依赖库（读的是这次构建打进 assets 的清单）。 */
    @Test
    fun openSource() {
        shoot("about-open-source") { OpenSourceScreen(onBack = {}) }
    }

    /** 一个手写条目的详情：COUI 2 的版权行和拷来改写的文件。 */
    @Test
    fun bundledComponent() {
        val coui = ThirdParty.BUNDLED.single { it.name == "COUI 2" }
        shoot("about-component-coui") { ComponentScreen(coui, onBack = {}) }
    }

    /** 一个 Maven 依赖的详情：materialkolor 的版权行（POM 没写、手补的），下面是 MIT 的全文。 */
    @Test
    fun mavenComponent() {
        val kolor =
            ThirdParty.loadMaven(app).first { c ->
                c.artifacts.any { it.startsWith("com.materialkolor:") }
            }
        shoot("about-component-materialkolor") { ComponentScreen(kolor, onBack = {}) }
    }

    @Test
    fun credits() {
        shoot("about-credits") { CreditsScreen(onBack = {}) }
    }
}
