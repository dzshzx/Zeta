package com.dzshzx.zeta.core.about

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import java.io.File
import java.nio.ByteBuffer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class ThirdPartyTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val repo = File("..").absoluteFile.normalize()

    private fun asset(path: String): ByteArray = app.assets.open(path).use { it.readBytes() }

    private val maven: List<Component> by lazy {
        ThirdParty.maven(String(asset(ThirdParty.REPORT)))
    }

    private val all: List<Component>
        get() = ThirdParty.BUNDLED + maven

    @Test
    fun mavenLicensesAreRecognised() {
        assertTrue("licensee 的清单是空的", maven.isNotEmpty())
        for (c in maven) {
            assertTrue(
                "${c.artifacts} 的许可证 ${c.license} 没登记：网址加进 ThirdParty.LICENSE_URLS",
                "LicenseRef-" !in c.license,
            )
        }
        val report = String(asset(ThirdParty.REPORT))
        for (url in ThirdParty.LICENSE_URLS.keys) assertTrue(
            "ThirdParty.LICENSE_URLS 的 $url 已经没有依赖用了",
            "\"$url\"" in report,
        )
        val coordinates = maven.flatMap { it.artifacts }.toSet()
        for (key in ThirdParty.MAVEN_NOTES.keys) assertTrue(
            "ThirdParty.MAVEN_NOTES 的 $key 已经不在依赖里了",
            key in coordinates,
        )
        for (group in ThirdParty.MAVEN_PROJECTS.keys) assertTrue(
            "ThirdParty.MAVEN_PROJECTS 的 $group 已经不在依赖里了",
            coordinates.any { it.startsWith("$group:") },
        )
    }

    @Test
    fun licencesAreAllowedAndNoticesPresent() {
        for (c in all) {
            val usable =
                Licenses.alternatives(c.license).filter { alt -> alt.all { it in PERMISSIVE } }
            assertTrue("${c.name} 是 ${c.license}，不在允许名单里", usable.isNotEmpty())
            if (c.parts.isEmpty() && usable.all { alt -> alt.any { it in NEEDS_NOTICE } }) {
                assertTrue(
                    "${c.name} 是 ${c.license}，要附版权行（Maven 依赖写进 ThirdParty.MAVEN_NOTES）",
                    c.copyright.isNotEmpty(),
                )
            }
            val covered = Licenses.ids(c.license).toSet()
            for (part in c.parts) {
                val options =
                    Licenses.alternatives(part.license).filter { alt -> alt.all { it in covered } }
                assertTrue(
                    "${c.name} 里的 ${part.name} 是 ${part.license}，不在 ${c.license} 之内",
                    options.isNotEmpty(),
                )
                if (options.all { alt -> alt.any { it in NEEDS_NOTICE } }) {
                    assertTrue(
                        "${c.name} 里的 ${part.name} 只能按 ${part.license} 用，要附版权行",
                        part.copyright != null,
                    )
                }
            }
        }
        assertTrue(
            "允许名单的写法",
            allowedIn("Unlicense OR MIT") &&
                !allowedIn("GPL-3.0-only") &&
                !allowedIn("MIT AND GPL-3.0-only"),
        )
    }

    private fun allowedIn(expression: String) =
        Licenses.alternatives(expression).any { alt -> alt.all { it in PERMISSIVE + "Unlicense" } }

    @Test
    fun licenceTextsShip() {
        val used = all.flatMap { Licenses.ids(it.license) }.toSet() + ZetaInfo.LICENSE
        assertEquals("Licenses.titles 和实际用到的许可证", used, Licenses.titles.keys)
        for (id in used) assertTrue(
            "$id 的全文 ${Licenses.asset(id)} 是空的",
            String(asset(Licenses.asset(id))).isNotBlank(),
        )
        val shipped = app.assets.list("licenses").orEmpty().toSet()
        assertEquals(
            used.map { Licenses.asset(it).removePrefix("licenses/") }.toSet() + "artifacts.json",
            shipped,
        )
        assertEquals(
            "Zeta 自己的许可证全文要和仓根 LICENSE 一样",
            File(repo, "LICENSE").readText(),
            String(asset(Licenses.asset(ZetaInfo.LICENSE))),
        )
    }

    private val goMod: GoMod by lazy { GoMod.parse(File(repo, "go.mod").readText()) }

    @Test
    fun goModulesMatchGoMod() {
        val stdlib = ThirdParty.BUNDLED.single { it.name == "Go 标准库与运行时" }
        assertEquals("Go 标准库那条的版本照仓根 go.mod 的 go 行", goMod.go, stdlib.version)
        assertGoModules(
            names = allowlistExternal("helper/go-deps-allowlist.txt"),
            actual = ThirdParty.GO_MODULES,
            label = "ThirdParty.GO_MODULES 和 helper/go-deps-allowlist.txt、仓根 go.mod 的版本一致",
        )
    }

    @Test
    fun zetaHubModulesMatchGoMod() {
        val hubExternal = allowlistExternal("hub/go-deps-allowlist.txt")
        val androidExcluded = setOf("github.com/tetratelabs/wazero", "golang.org/x/sys")
        for (excluded in androidExcluded) assertTrue(
            "安卓版中枢的排除项 $excluded 已经不在 hub/go-deps-allowlist.txt 里，删掉排除项",
            excluded in hubExternal,
        )
        val helperNames = ThirdParty.GO_MODULES.map(Component::name).toSet()
        assertGoModules(
            names = hubExternal - androidExcluded - helperNames,
            actual = ThirdParty.ZETA_HUB_MODULES,
            label =
                "ThirdParty.ZETA_HUB_MODULES 和 hub/go-deps-allowlist.txt（减 GO_MODULES 与安卓排除项）一致",
        )
    }

    private fun assertGoModules(names: Set<String>, actual: List<Component>, label: String) {
        val expected = names.associateWith { name ->
            goMod.require[name] ?: error("仓根 go.mod 里没有 $name")
        }
        assertEquals(label, expected, actual.associate { it.name to it.version })
        for (c in actual) assertTrue("${c.name} 也要在 ThirdParty.BUNDLED 里", c in ThirdParty.BUNDLED)
    }

    private fun allowlistExternal(path: String): Set<String> =
        File(repo, path)
            .readLines()
            .map(String::trim)
            .filter { it.isNotEmpty() && !it.startsWith("#") }
            .toSet()

    @Test
    fun catalogVersionsMatch() {
        val versions =
            File(repo, "gradle/libs.versions.toml")
                .readLines()
                .mapNotNull {
                    Regex("""^([\w-]+)\s*=\s*"([^"]+)"""").find(it)?.destructured?.let { (k, v) ->
                        k to v
                    }
                }
                .toMap()
        assertEquals(
            "升级 RaTeX 后重核 KaTeX 字体和 RATEX_RUST，再改 RATEX_VERSION",
            versions["ratex"],
            ThirdParty.RATEX_VERSION,
        )
        assertEquals(
            ThirdParty.RATEX_VERSION,
            maven.single { "io.github.erweixin:ratex-android" in it.artifacts }.version,
        )
    }

    @Test
    fun katexFontsMatch() {
        val shipped = app.assets.list("fonts").orEmpty().sorted()
        assertEquals("assets/fonts/ 应仅含 RaTeX 的 KaTeX 字体", ThirdParty.KATEX_FONTS.sorted(), shipped)
        val listed =
            ThirdParty.BUNDLED.single { it.name == "KaTeX 字体" }.copyright.joinToString("\n")
        for (font in shipped) {
            // 字体里写的是「Copyright (c) 2009-2010 Design Science, Inc.」这样的两行，条目照许可证声明的写法多了标点和网址
            for (holder in
                FontNames.read(asset("fonts/$font"))[0].orEmpty().lines().map {
                    it.replace(Regex("""^Copyright \(c\) [\d-]+,? *"""), "")
                        .substringBefore(",")
                        .trim()
                }) {
                assertTrue("$font 的版权人 $holder 不在条目里", holder.isNotBlank() && holder in listed)
            }
        }
    }

    @Test
    fun jetBrainsMonoMatches() {
        val mono = ThirdParty.BUNDLED.single { it.name == "JetBrains Mono NL" }
        for (path in mono.files) {
            val names = FontNames.read(File(repo, path).readBytes())
            assertEquals(path, mono.copyright.single(), names[0])
            assertTrue(
                "$path 的版本：${names[5]}",
                names[5].orEmpty().startsWith("Version ${mono.version};"),
            )
        }
        val fonts =
            File(repo, "app/src/main/res/font")
                .list()
                .orEmpty()
                .map { "app/src/main/res/font/$it" }
                .toSet()
        assertEquals("res/font 里的字体都要有条目", fonts, mono.files.toSet())
    }

    @Test
    fun bundledFilesExist() {
        for (c in ThirdParty.BUNDLED) for (path in c.files) assertTrue(
            "$path 不在了：改 ThirdParty.BUNDLED 里 ${c.name} 的 files",
            File(repo, path).isFile,
        )
    }

    @Test
    fun noticeFileIsCurrent() {
        val expected = ThirdPartyNotice.render(ThirdParty.BUNDLED, maven)
        val file = File(repo, "THIRD_PARTY.md")
        if (!file.isFile || file.readText() != expected) {
            val fresh = File(repo, "app/build/THIRD_PARTY.md").apply { writeText(expected) }
            fail("THIRD_PARTY.md 过时了：cp ${fresh.relativeTo(repo)} THIRD_PARTY.md")
        }
    }

    private companion object {
        val PERMISSIVE = setOf("Apache-2.0", "MIT", "BSD-3-Clause", "ISC", "OFL-1.1", "Unicode-3.0")

        /** 要求随包附上版权行的许可证（Apache-2.0 只要求附全文，Unicode-3.0 的全文里自带版权行）。 */
        val NEEDS_NOTICE = setOf("MIT", "BSD-3-Clause", "ISC", "OFL-1.1")
    }
}

private data class GoMod(
    val go: String,
    val require: Map<String, String>,
) {
    companion object {
        fun parse(text: String): GoMod {
            var go = ""
            val require = linkedMapOf<String, String>()
            var inBlock = false
            for (raw in text.lines()) {
                val line = raw.substringBefore("//").trim()
                when {
                    line.startsWith("go ") -> go = line.removePrefix("go ").trim()
                    line == "require (" -> inBlock = true
                    inBlock && line == ")" -> inBlock = false
                    inBlock && line.isNotEmpty() ->
                        line.split(Regex("""\s+""")).let { require[it[0]] = it[1] }
                    line.startsWith("require ") ->
                        line.removePrefix("require ").trim().split(Regex("""\s+""")).let {
                            require[it[0]] = it[1]
                        }
                }
            }
            return GoMod(go, require)
        }
    }
}

/** 读 TrueType 字体的 name 表（Windows 平台的 UTF-16 记录）：0 是版权，5 是版本。 */
private object FontNames {
    fun read(font: ByteArray): Map<Int, String> {
        require(font.size >= 12) { "sfnt 文件过短（长度 ${font.size}）" }
        val buffer = ByteBuffer.wrap(font)
        val tables = buffer.getShort(4).toInt() and 0xFFFF
        require(12L + 16L * tables <= font.size) {
            "sfnt 表目录越界（tables=$tables，文件长度 ${font.size}）"
        }
        val record =
            (0 until tables)
                .map { 12 + 16 * it }
                .firstOrNull { String(font, it, 4, Charsets.US_ASCII) == "name" }
                ?: error("字体缺少 name 表")
        val table = Integer.toUnsignedLong(buffer.getInt(record + 8))
        require(table + 6L <= font.size) { "name 表偏移越界：$table" }
        val tableInt = table.toInt()
        val count = buffer.getShort(tableInt + 2).toInt() and 0xFFFF
        val strings = table + (buffer.getShort(tableInt + 4).toInt() and 0xFFFF)
        require(table + 6L + 12L * count <= font.size && strings <= font.size) {
            "name 表记录越界（count=$count，strings=$strings）"
        }
        val names = HashMap<Int, String>()
        for (i in 0 until count) {
            val at = tableInt + 6 + 12 * i
            val platform = buffer.getShort(at).toInt()
            val id = buffer.getShort(at + 6).toInt() and 0xFFFF
            val length = buffer.getShort(at + 8).toInt() and 0xFFFF
            val offset = buffer.getShort(at + 10).toInt() and 0xFFFF
            val start = strings + offset
            require(start + length <= font.size) { "name 表字符串越界：$start+$length" }
            if (platform == 3)
                names.putIfAbsent(id, String(font, start.toInt(), length, Charsets.UTF_16BE))
        }
        return names
    }
}
