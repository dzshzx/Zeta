// 设备测试：Android 仪器测试（AndroidJUnitRunner + UiAutomator），在模拟器上测测试版 com.dzshzx.zeta.dev。
// 写法、跑法见 docs/testing.md「仪器测试」，入口是 tools/devicetest。
// 测试包自己给自己插桩（self-instrumenting，Macrobenchmark 的做法），跑在自己的进程里：测试版是另一个进程，测试可以 force-stop、
// 冷启动它而不把自己杀掉。测试代码不链接测试版的类，只经 shell、界面和文件跟它打交道。
plugins { alias(libs.plugins.android.test) }

android {
    namespace = "com.dzshzx.zeta.devicetest"
    compileSdk {
        version =
            release(libs.versions.android.compileSdk.get().toInt()) {
                minorApiLevel = libs.versions.android.compileSdkMinor.get().toInt()
            }
    }
    buildToolsVersion = "37.0.0"
    targetProjectPath = ":app"

    defaultConfig {
        minSdk = libs.versions.android.minSdk.get().toInt()
        targetSdk = 37
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_25
        targetCompatibility = JavaVersion.VERSION_25
    }

    experimentalProperties["android.experimental.self-instrumenting"] = true
}

androidComponents {
    // 只测测试版（debug）：正式版不装到模拟器上
    beforeVariants(selector().withBuildType("release")) { it.enable = false }
    onVariants { variant ->
        // 假 Claude 的脚本放进测试包的 assets，测试把它和剧本写进设备 Debian（FakeClaude）
        variant.sources.assets?.addStaticSourceDirectory(
            rootProject.layout.projectDirectory.dir("tools/fake-claude").asFile.path,
        )
    }
}

dependencies {
    implementation(libs.androidx.test.runner)
    implementation(libs.androidx.test.uiautomator)
    implementation(libs.junit)
}
