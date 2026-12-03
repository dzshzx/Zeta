// 探针应用 com.dzshzx.zeta.probe：PhoneToolGapsTest 拿它试 app_control 的装、清数据、卸载，数 tap 的双击和 swipe 的拖动。
// 只编 debug 一个变体，APK 经 probeApk 这个配置交给 :devicetest，放进测试包的 assets（probe.apk），测试写到设备 Debian 里再让 Zeta
// 装。
import com.android.build.api.artifact.SingleArtifact

plugins { alias(libs.plugins.android.application) }

android {
    namespace = "com.dzshzx.zeta.probe"
    compileSdk {
        version =
            release(libs.versions.android.compileSdk.get().toInt()) {
                minorApiLevel = libs.versions.android.compileSdkMinor.get().toInt()
            }
    }
    buildToolsVersion = "37.0.0"

    defaultConfig {
        applicationId = "com.dzshzx.zeta.probe"
        minSdk = libs.versions.android.minSdk.get().toInt()
        targetSdk = 37
        // 测试核对 app_control install 答的「version 1.0」
        versionCode = 1
        versionName = "1.0"
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_25
        targetCompatibility = JavaVersion.VERSION_25
    }
}

// 源码只有 Java：不带 AGP 默认加上的 Kotlin 标准库（2.6 MB），探针 APK 只有几 KB，写进设备时快
configurations.configureEach { exclude(group = "org.jetbrains.kotlin") }

val probeApk: Configuration =
    configurations.create("probeApk") {
        isCanBeConsumed = true
        isCanBeResolved = false
    }

androidComponents {
    beforeVariants(selector().withBuildType("release")) { it.enable = false }
    onVariants { variant ->
        artifacts.add(probeApk.name, variant.artifacts.get(SingleArtifact.APK))
    }
}
