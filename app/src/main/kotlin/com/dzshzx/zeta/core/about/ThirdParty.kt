package com.dzshzx.zeta.core.about

import android.content.Context
import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.i18n.Strings
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/**
 * APK 里的一个第三方组件：设置「开源许可」页的一行，仓根 THIRD_PARTY.md 的一行。 [license] 是 SPDX 表达式（`AND` 是都要遵守，`OR`
 * 是任选其一）；[copyright] 是要随包附上的版权行， MIT、BSD、ISC、OFL 都要求保留，Apache-2.0 不要求。
 */
@Immutable
internal data class Component(
    val name: String,
    val version: String,
    val license: String,
    val url: String?,
    val copyright: List<String> = emptyList(),
    /** 它是什么、在 APK 的哪里。手写的条目才有。 */
    val note: String? = null,
    /** 从它拷来的、仓里的文件（相对仓根）。 */
    val files: List<String> = emptyList(),
    /** 它里面各自有许可证的部分（原生库静态链接的 crate）。 */
    val parts: List<Part> = emptyList(),
    /** Maven 坐标（group:artifact）：同名、同版本、同许可证的几个构件（Kotlin 多平台的元数据和 Android 构件）并成一项。 */
    val artifacts: List<String> = emptyList(),
)

/** 组件里的一部分，[license] 照上游写的；用的是要附版权行的那种时 [copyright] 写上。 */
@Immutable
internal data class Part(
    val name: String,
    val version: String,
    val license: String,
    val copyright: String? = null,
)

/**
 * 随 APK 分发的第三方组件，两部分：
 * - Maven 依赖（[maven]）：构建时 licensee 从这个变体的运行时依赖生成 assets 的 [REPORT]，许可证不在 app/build.gradle.kts
 *   的允许名单里就构建失败。POM 只写了许可证网址的，按 [LICENSE_URLS] 认成 SPDX 标识；版权行和 POM 写得不准的地方在 [MAVEN_NOTES] 补。
 * - 不在 Maven 上的（[BUNDLED]）：手写，ThirdPartyTest 核对它们和仓里的实际情况一致（go.mod、版本目录、字体、拷来的文件）。 仓根
 *   THIRD_PARTY.md 由 ThirdPartyTest 从这两部分生成（简体中文），和应用里显示的是同一份。手写条目的名字和说明按界面语言出字，所以这几张清单每次取都现做。
 */
internal object ThirdParty {
    const val REPORT = "licenses/artifacts.json"

    /**
     * POM 只给了网址、没有 SPDX 标识的许可证：核对过网址上的全文是哪一种。app/build.gradle.kts 的 licensee 一节按网址放行，
     * 新放行一个网址时这里也要加（ThirdPartyTest 拦着）。
     */
    val LICENSE_URLS: Map<String, String> =
        mapOf(
            "https://github.com/compose-miuix-ui/miuix/blob/main/LICENSE" to "Apache-2.0",
            "https://github.com/jordond/materialkolor/blob/master/LICENSE" to "MIT",
        )

    /** Maven 依赖要补的：版权行（取自构件里的许可证文件），以及 POM 写得不对的许可证和上游地址。键是 group:artifact。 */
    val MAVEN_NOTES: Map<String, MavenNote> =
        mapOf(
            "com.materialkolor:material-color-utilities" to
                MavenNote(copyright = listOf("Copyright (c) 2025 Jordon de Hoog")),
            "com.materialkolor:material-color-utilities-android" to
                MavenNote(copyright = listOf("Copyright (c) 2025 Jordon de Hoog")),
            "org.checkerframework:checker-qual" to
                MavenNote(
                    copyright =
                        listOf("Copyright 2004-present by the Checker Framework developers"),
                ),
            // Health Connect 里改了包名的 protobuf
            "androidx.health.connect:connect-client-external-protobuf" to
                MavenNote(copyright = listOf("Copyright 2008 Google Inc.")),
            "io.github.erweixin:ratex-android" to
                MavenNote(copyright = listOf("Copyright (c) erweixin")),
            "com.google.j2objc:j2objc-annotations" to
                MavenNote(url = "https://github.com/google/j2objc"),
        )

    /**
     * 拆成多个构件发布、构件名又只是模块名（miuix-ui、miuix-blur）的项目：整个 group 用项目名显示，同版本、同许可证的并成一项， 清单里才认得出是它。键是
     * groupId。
     */
    val MAVEN_PROJECTS: Map<String, String> = mapOf("top.yukonga.miuix.kmp" to "Miuix")

    @Immutable
    data class MavenNote(
        val license: String? = null,
        val copyright: List<String> = emptyList(),
        val url: String? = null,
    )

    /** Kotlin 源码目录（相对仓根）。 */
    const val APP_SOURCES = "app/src/main/kotlin/com/dzshzx/zeta/"

    /**
     * RaTeX 的版本（gradle/libs.versions.toml 的 ratex）：下面 KaTeX 字体和 Rust 依赖两条照这个版本核对过，升级 RaTeX 时一起重核。
     */
    const val RATEX_VERSION = "0.1.16"

    /** RaTeX 的 AAR 带进 assets/fonts/ 的字体。 */
    val KATEX_FONTS: List<String> =
        listOf(
                "AMS-Regular",
                "Caligraphic-Bold",
                "Caligraphic-Regular",
                "Fraktur-Bold",
                "Fraktur-Regular",
                "Main-Bold",
                "Main-BoldItalic",
                "Main-Italic",
                "Main-Regular",
                "Math-BoldItalic",
                "Math-Italic",
                "SansSerif-Bold",
                "SansSerif-Italic",
                "SansSerif-Regular",
                "Script-Regular",
                "Size1-Regular",
                "Size2-Regular",
                "Size3-Regular",
                "Size4-Regular",
                "Typewriter-Regular",
            )
            .map { "KaTeX_$it.ttf" }

    /**
     * RaTeX 的原生库（lib/arm64-v8a/libratex_ffi.so）静态链接的 Rust 代码：按 RaTeX 这个版本的 Cargo.lock 从 ratex-ffi
     * 往下数（不算只在编译时用的过程宏和只给 Windows 的），标准库的版本取自库里留下的 rustc 版本号。 几种许可证任选的，用不要求附版权行的那种（Apache-2.0）；只能用
     * MIT 的附上版权行。
     */
    val RATEX_RUST: List<Part>
        get() =
            listOf(Part(Strings.thirdPartyRustStd(), "1.100.0", "MIT OR Apache-2.0")) + RATEX_CRATES

    private val RATEX_CRATES: List<Part> =
        listOf(
            Part("aho-corasick", "1.1.5", "Unlicense OR MIT", "Copyright (c) 2015 Andrew Gallant"),
            Part("bit-set", "0.8.0", "Apache-2.0 OR MIT"),
            Part("bit-vec", "0.8.0", "Apache-2.0 OR MIT"),
            Part("bytes", "1.12.1", "MIT", "Copyright (c) 2018 Carl Lerche"),
            Part("cesu8", "1.1.0", "Apache-2.0 OR MIT"),
            Part("cfg-if", "1.0.5", "MIT OR Apache-2.0"),
            Part("combine", "4.6.9", "MIT", "Copyright (c) 2015 Markus Westerlind"),
            Part("fancy-regex", "0.20.0", "MIT", "Copyright 2015 The Fancy Regex Authors."),
            Part("itoa", "1.0.18", "MIT OR Apache-2.0"),
            Part("jni", "0.21.1", "MIT OR Apache-2.0"),
            Part("jni-sys", "0.3.1, 0.4.1", "MIT OR Apache-2.0"),
            Part("log", "0.4.34", "MIT OR Apache-2.0"),
            Part("memchr", "2.8.3", "Unlicense OR MIT", "Copyright (c) 2015 Andrew Gallant"),
            Part("phf", "0.13.1", "MIT", "Copyright (c) 2014-2022 Steven Fackler, Yuki Okushi"),
            Part(
                "phf_shared",
                "0.13.1",
                "MIT",
                "Copyright (c) 2014-2022 Steven Fackler, Yuki Okushi",
            ),
            Part("regex", "1.13.1", "MIT OR Apache-2.0"),
            Part("regex-automata", "0.4.18", "MIT OR Apache-2.0"),
            Part("regex-lite", "0.1.9", "MIT OR Apache-2.0"),
            Part("regex-syntax", "0.8.11", "MIT OR Apache-2.0"),
            Part("serde", "1.0.229", "MIT OR Apache-2.0"),
            Part("serde_core", "1.0.229", "MIT OR Apache-2.0"),
            Part("serde_json", "1.0.154", "MIT OR Apache-2.0"),
            Part("siphasher", "1.0.4", "MIT OR Apache-2.0"),
            Part("thiserror", "1.0.69", "MIT OR Apache-2.0"),
            Part("tinyvec", "1.13.3", "Zlib OR Apache-2.0 OR MIT"),
            Part("unicode-normalization", "0.1.26", "(MIT OR Apache-2.0) AND Unicode-3.0"),
            Part("zmij", "1.0.23", "MIT", "David Tolnay"),
        )

    /**
     * zeta-helper（仓根 helper/，Go）静态链接的第三方模块，和 helper/go-deps-allowlist.txt、仓根 go.mod 一一对应、版本相同
     * （ThirdPartyTest 核对）。
     */
    val GO_MODULES: List<Component>
        get() =
            listOf(
                Component(
                    name = "github.com/dustin/go-humanize",
                    version = "v1.1.0",
                    license = "MIT",
                    url = "https://github.com/dustin/go-humanize",
                    copyright = listOf("Copyright (c) 2005-2008  Dustin Sallings <dustin@spy.net>"),
                    note = Strings.thirdPartyGoHumanizeNote(),
                ),
                Component(
                    name = "github.com/egoist/mygo",
                    version = "v1.0.0-beta.13",
                    license = "MIT",
                    url = "https://github.com/egoist/mygo",
                    copyright = listOf("Copyright (c) 2026 MyGo contributors"),
                    note = Strings.thirdPartyMygoNote(),
                ),
                Component(
                    name = "github.com/google/uuid",
                    version = "v1.6.0",
                    license = "BSD-3-Clause",
                    url = "https://github.com/google/uuid",
                    copyright = listOf("Copyright (c) 2009,2014 Google Inc. All rights reserved."),
                    note = Strings.thirdPartyGoogleUuidNote(),
                ),
                Component(
                    name = "github.com/klauspost/compress",
                    version = "v1.20.5",
                    license = "BSD-3-Clause",
                    url = "https://github.com/klauspost/compress",
                    copyright =
                        listOf(
                            "Copyright (c) 2012 The Go Authors. All rights reserved.",
                            "Copyright (c) 2019 Klaus Post. All rights reserved.",
                        ),
                    note = Strings.thirdPartyCompressNote(),
                ),
                Component(
                    name = "github.com/pelletier/go-toml/v2",
                    version = "v2.4.3",
                    license = "MIT",
                    url = "https://github.com/pelletier/go-toml",
                    copyright = listOf("Copyright (c) 2021 - 2023 Thomas Pelletier"),
                    note = Strings.thirdPartyGoTomlNote(),
                ),
                Component(
                    name = "github.com/remyoudompheng/bigfft",
                    version = "v0.0.0-20230129092748-24d4a6f8daec",
                    license = "BSD-3-Clause",
                    url = "https://github.com/remyoudompheng/bigfft",
                    copyright = listOf("Copyright (c) 2012 The Go Authors. All rights reserved."),
                    note = Strings.thirdPartyBigfftNote(),
                ),
                Component(
                    name = "golang.org/x/image",
                    version = "v0.48.0",
                    license = "BSD-3-Clause",
                    url = "https://go.googlesource.com/image",
                    copyright = listOf("Copyright 2009 The Go Authors."),
                    note = Strings.thirdPartyXImageNote(),
                ),
                Component(
                    name = "golang.org/x/sys",
                    version = "v0.50.0",
                    license = "BSD-3-Clause",
                    url = "https://go.googlesource.com/sys",
                    copyright = listOf("Copyright 2009 The Go Authors."),
                    note = Strings.thirdPartyXSysNote(),
                ),
                Component(
                    name = "golang.org/x/text",
                    version = "v0.44.0",
                    license = "BSD-3-Clause",
                    url = "https://go.googlesource.com/text",
                    copyright = listOf("Copyright 2009 The Go Authors."),
                    note = Strings.thirdPartyXTextNote(),
                ),
                Component(
                    name = "modernc.org/libc",
                    version = "v1.80.1",
                    license = "BSD-3-Clause",
                    url = "https://gitlab.com/cznic/libc",
                    copyright = listOf("Copyright (c) 2017 The Libc Authors. All rights reserved."),
                    note = Strings.thirdPartyModerncLibcNote(),
                ),
                Component(
                    name = "modernc.org/mathutil",
                    version = "v1.7.1",
                    license = "BSD-3-Clause",
                    url = "https://gitlab.com/cznic/mathutil",
                    copyright =
                        listOf("Copyright (c) 2014 The mathutil Authors. All rights reserved."),
                    note = Strings.thirdPartyModerncMathutilNote(),
                ),
                Component(
                    name = "modernc.org/memory",
                    version = "v1.12.1",
                    license = "BSD-3-Clause",
                    url = "https://gitlab.com/cznic/memory",
                    copyright =
                        listOf(
                            "Copyright (c) 2017 The Memory Authors. All rights reserved.",
                            "Copyright (c) 2009 The Go Authors. All rights reserved.",
                            "Copyright (c) 2011, Evan Shaw <edsrzf@gmail.com>",
                        ),
                    note = Strings.thirdPartyModerncMemoryNote(),
                ),
                Component(
                    name = "modernc.org/sqlite",
                    version = "v1.64.0",
                    license = "BSD-3-Clause",
                    url = "https://gitlab.com/cznic/sqlite",
                    copyright =
                        listOf("Copyright (c) 2017 The Sqlite Authors. All rights reserved."),
                    note = Strings.thirdPartyModerncSqliteNote(),
                ),
            )

    /**
     * zeta-hub（仓根 hub/cmd/zeta-hub，Go，带 no_embed_assets 构建标签）在 [GO_MODULES]
     * 之外额外静态链接的第三方模块（hub/go-deps-allowlist.txt 中实际编进 Android 二进制的模块，版本取自仓根 go.mod；wazero 与 x/sys
     * 未链接）。
     */
    val ZETA_HUB_MODULES: List<Component>
        get() =
            listOf(
                Component(
                    name = "golang.org/x/crypto",
                    version = "v0.59.0",
                    license = "BSD-3-Clause",
                    url = "https://go.googlesource.com/crypto",
                    copyright = listOf("Copyright 2009 The Go Authors."),
                    note = Strings.thirdPartyXCryptoNote(),
                ),
            )

    /** 不在 Maven 依赖里、手写的条目。 */
    val BUNDLED: List<Component>
        get() =
            listOf(
                Component(
                    name = "JetBrains Mono NL",
                    version = "2.304",
                    license = "OFL-1.1",
                    url = "https://github.com/JetBrains/JetBrainsMono",
                    copyright =
                        listOf(
                            "Copyright 2020 The JetBrains Mono NL Project Authors (https://github.com/JetBrains/JetBrainsMonoNL)",
                        ),
                    note = Strings.thirdPartyJetBrainsMonoNote(),
                    files =
                        listOf(
                            "app/src/main/res/font/jetbrains_mono_regular.ttf",
                            "app/src/main/res/font/jetbrains_mono_bold.ttf",
                        ),
                ),
                Component(
                    name = Strings.thirdPartyKatexFonts(),
                    version = Strings.thirdPartyWithRatex(RATEX_VERSION),
                    license = "OFL-1.1",
                    url = "https://github.com/KaTeX/KaTeX",
                    copyright =
                        listOf(
                            "Copyright (c) 2009-2010, Design Science, Inc. (<www.mathjax.org>)",
                            "Copyright (c) 2014-2018 Khan Academy (<www.khanacademy.org>),",
                            "with Reserved Font Names KaTeX_AMS, KaTeX_Caligraphic, KaTeX_Fraktur, KaTeX_Main, KaTeX_Math, KaTeX_SansSerif, " +
                                "KaTeX_Script, KaTeX_Size1, KaTeX_Size2, KaTeX_Size3, KaTeX_Size4, KaTeX_Typewriter.",
                        ),
                    note = Strings.thirdPartyKatexNote(RATEX_VERSION, KATEX_FONTS.size),
                ),
                Component(
                    name = "Lucide",
                    version = "1.77.0",
                    // server 一个取自 Feather，仍是 MIT
                    license = "ISC AND MIT",
                    url = "https://github.com/lucide-icons/lucide",
                    copyright =
                        listOf(
                            "Copyright (c) 2026 Lucide Icons and Contributors",
                            "Copyright (c) 2013-present Cole Bemis",
                        ),
                    note = Strings.thirdPartyLucideNote(),
                    files = listOf(APP_SOURCES + "ui/components/miuix/ZetaIcons.kt"),
                ),
                Component(
                    name = "Mermaid",
                    version = "13.0.0",
                    license = "MIT",
                    url = "https://github.com/mermaid-js/mermaid",
                    copyright = listOf("Copyright (c) 2014 - 2026 Knut Sveidqvist"),
                    note = Strings.thirdPartyMermaidNote(),
                    files = listOf("app/src/main/assets/mermaid/mermaid.min.js"),
                ),
                Component(
                    name = "Shizuku-API",
                    version = "13.1.6",
                    license = "MIT",
                    url = "https://github.com/RikkaApps/Shizuku-API",
                    copyright = listOf("Copyright (c) 2021 RikkaW"),
                    note = Strings.thirdPartyShizukuApiNote(),
                    files =
                        listOf(
                            "app/src/main/aidl/moe/shizuku/server/IRemoteProcess.aidl",
                            "app/src/main/aidl/moe/shizuku/server/IShizukuApplication.aidl",
                            "app/src/main/aidl/moe/shizuku/server/IShizukuService.aidl",
                            "app/src/main/aidl/moe/shizuku/server/IShizukuServiceConnection.aidl",
                            "app/src/main/java/moe/shizuku/api/BinderContainer.java",
                        ),
                ),
                Component(
                    name = Strings.thirdPartyRatexRust(),
                    version = Strings.thirdPartyWithRatex(RATEX_VERSION),
                    license = "Apache-2.0 AND MIT AND Unicode-3.0",
                    url = "https://github.com/erweixin/RaTeX/blob/v$RATEX_VERSION/Cargo.lock",
                    note = Strings.thirdPartyRatexRustNote(),
                    parts = RATEX_RUST,
                ),
                Component(
                    name = Strings.thirdPartyGoStd(),
                    version = "1.27.5",
                    license = "BSD-3-Clause",
                    url = "https://go.dev/",
                    copyright = listOf("Copyright 2009 The Go Authors."),
                    note = Strings.thirdPartyGoStdNote(),
                ),
            ) + GO_MODULES + ZETA_HUB_MODULES

    private val json = Json { ignoreUnknownKeys = true }

    /** 打进 APK 的 Maven 依赖，按名字排；读不出 licensee 的清单时是空的。 */
    fun loadMaven(context: Context): List<Component> = runCatching {
        context.assets.open(REPORT).bufferedReader().use { maven(it.readText()) }
    }
        .getOrDefault(emptyList())

    /** licensee 的清单（[REPORT]）换成组件：同名（[MAVEN_PROJECTS] 里的 group 用项目名）、同版本、同许可证的构件并成一项，按名字排。 */
    fun maven(report: String): List<Component> {
        val artifacts = json.decodeFromString<List<LicenseeArtifact>>(report)
        return artifacts
            .map { it to resolve(it) }
            .groupBy { (artifact, resolved) ->
                Triple(
                    MAVEN_PROJECTS[artifact.groupId] ?: artifact.name ?: artifact.artifactId,
                    artifact.version,
                    resolved.license,
                )
            }
            .map { (key, group) ->
                val coordinates = group.map { (artifact, _) ->
                    "${artifact.groupId}:${artifact.artifactId}"
                }
                Component(
                    name = key.first,
                    version = key.second,
                    license = key.third,
                    url = group.firstNotNullOfOrNull { it.second.url },
                    copyright = group.flatMap { it.second.copyright }.distinct(),
                    artifacts = coordinates,
                )
            }
            .sortedWith(
                compareBy(String.CASE_INSENSITIVE_ORDER, Component::name).thenBy { it.version },
            )
    }

    private data class Resolved(val license: String, val copyright: List<String>, val url: String?)

    /** 一个构件的许可证表达式、版权行和上游地址。网址没登记在 [LICENSE_URLS] 的照原样写成 `LicenseRef-<网址>`，测试会拦下。 */
    private fun resolve(artifact: LicenseeArtifact): Resolved {
        val note = MAVEN_NOTES["${artifact.groupId}:${artifact.artifactId}"]
        val ids =
            artifact.spdxLicenses.map { it.identifier } +
                artifact.unknownLicenses.map { license ->
                    license.url?.let { LICENSE_URLS[it] }
                        ?: "LicenseRef-${license.url ?: license.name}"
                }
        return Resolved(
            // POM 里列几个许可证时，Maven 的约定是任选其一
            license = note?.license ?: ids.distinct().joinToString(" OR "),
            copyright = note?.copyright.orEmpty(),
            url = note?.url ?: artifact.scm?.url,
        )
    }

    @Serializable
    private data class LicenseeArtifact(
        val groupId: String,
        val artifactId: String,
        val version: String,
        val name: String? = null,
        val spdxLicenses: List<SpdxLicense> = emptyList(),
        val unknownLicenses: List<UnknownLicense> = emptyList(),
        val scm: Scm? = null,
    )

    @Serializable private data class SpdxLicense(val identifier: String)

    @Serializable
    private data class UnknownLicense(val name: String? = null, val url: String? = null)

    @Serializable private data class Scm(val url: String)
}
