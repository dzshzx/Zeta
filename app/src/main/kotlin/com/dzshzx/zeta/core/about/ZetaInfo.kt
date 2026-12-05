package com.dzshzx.zeta.core.about

import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.i18n.Strings

/** Zeta 自己的版权、授权声明和源码地址：设置「关于」一组和「许可证」页用。 */
object ZetaInfo {
    const val REPO = "https://github.com/dzshzx/Zeta"

    const val COPYRIGHT = "Copyright © 2026 dzshzx"

    /** Zeta 自己的许可证（SPDX 标识）：仓根 LICENSE 是 GPL 第 3 版全文，构建时拷进 assets 的 licenses/ 下。 */
    const val LICENSE = "GPL-3.0-only"

    /** 界面上显示的本包版本名和版本号，取自构建。测试版的版本名带提交号，截图测试换成固定值，图不随提交变。检查更新、比较新旧仍直接用构建里的值。 */
    @Volatile var versionName: String = BuildConfig.VERSION_NAME

    @Volatile var versionCode: Int = BuildConfig.VERSION_CODE

    /** 非官方声明，按界面语言出字。 */
    val unofficial: String
        get() = Strings.aboutUnofficial()

    /** GPL 要求界面上显示的「适当法律声明」：可以按 GPL 第 3 版再分发、不提供担保、许可证全文在下面。版权行另在 [COPYRIGHT]。 */
    val legalNotice: List<String>
        get() =
            listOf(
                Strings.aboutLegalFree(),
                Strings.aboutLegalWarranty(),
            )

    /**
     * 这个版本的源码在 GitHub 上的哪个 tag 或提交：正式版（版本名是 0.7.1 这样的）是它的 tag v0.7.1，测试版和别的预发布
     * （0.7.2-dev.3+gabc1234）是版本名里的提交号，认不出时是 null。版本名的写法见 app/build.gradle.kts。
     */
    fun sourceRef(versionName: String): String? =
        when {
            Regex("""\d+\.\d+\.\d+""").matches(versionName) -> "v$versionName"
            else -> Regex("""\+g([0-9a-f]{7,40})$""").find(versionName)?.groupValues?.get(1)
        }

    /** 这个版本的源码：[sourceRef] 那个 tag 或提交的目录，认不出时是仓库首页。 */
    fun sourceUrl(versionName: String): String =
        sourceRef(versionName)?.let { "$REPO/tree/$it" } ?: REPO

    /** 正式版 [versionName]（0.7.2 这样的）在 GitHub 上的发布页：应用内更新走不通时去那里手动下载安装包。 */
    fun releaseUrl(versionName: String): String = "$REPO/releases/tag/v$versionName"
}
