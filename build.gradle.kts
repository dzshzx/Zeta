buildscript {
    repositories {
        google()
        mavenCentral()
    }
    dependencies {
        // AGP 内置 Kotlin 与 Compose 编译插件共用同一版本。
        classpath(libs.kotlin.gradle.plugin)
    }
}

plugins {
    alias(libs.plugins.android.application) apply false
    alias(libs.plugins.android.test) apply false
    alias(libs.plugins.kotlin.compose) apply false
    alias(libs.plugins.kotlin.serialization) apply false
}

fun run(vararg args: String): String? {
    val out = providers.exec {
        commandLine(*args)
        isIgnoreExitValue = true
    }
    return out.standardOutput.asText.get().trim().takeIf {
        out.result.get().exitValue == 0 && it.isNotEmpty()
    }
}

// 需要固定占位版本以保留配置缓存、BuildConfig 与 Kotlin 全链时传入 -Pzeta.placeholderVersion=1（如合入前快速检查）；
// 正常构建、装机、全量检查与发版均不传该参数，照常读取 tools/version.sh 与 tools/build-helper.sh。
val zetaPlaceholderVersion = providers.gradleProperty("zeta.placeholderVersion").orNull

require(zetaPlaceholderVersion == null || zetaPlaceholderVersion == "1") {
    "zeta.placeholderVersion 只认 1（现在是 $zetaPlaceholderVersion）"
}

val placeholderVersion by extra(zetaPlaceholderVersion == "1")
val versionFields =
    if (placeholderVersion) {
        listOf("1", "0.0.0-fast")
    } else {
        run("bash", rootDir.resolve("tools/version.sh").path)?.split(" ")
            ?: error("tools/version.sh 没算出版本号")
    }
val commitCount by extra(versionFields[0].toInt())
val versionLabel by extra(versionFields[1])

// zeta-helper 的构建序号：helper/ 与仓根 go.mod/go.sum 最后一次提交的时刻（Unix
// 秒），编进程序（main.build）。主机上同一个包只留一个核心，
// 构建序号大的 serve 让旧核心交班（见 docs/core.md「托管进程与核心交班」）；手机版和桌面版从同一个提交编出来的相同。
val helperBuild by
    extra(
        if (placeholderVersion) {
            "0"
        } else {
            run("bash", rootDir.resolve("tools/build-helper.sh").path, "--build-id") ?: "0"
        },
    )
