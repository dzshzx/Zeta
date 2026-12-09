pluginManagement {
    repositories {
        google {
            content {
                includeGroupByRegex("com\\.android.*")
                includeGroupByRegex("com\\.google.*")
                includeGroupByRegex("androidx.*")
            }
        }
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
    }
}

// 命令行构建只经 tools/gradle 起：它定 JDK 与 Android SDK、在几棵工作树之间排队并限内存。它设 ZETA_TOOLS_GRADLE=1；
// IDE 发起的构建（idea.active）不经它，放行。
if (
    providers.environmentVariable("ZETA_TOOLS_GRADLE").orNull != "1" &&
        providers.systemProperty("idea.active").orNull != "true"
) {
    throw GradleException("用 tools/gradle <任务> 构建（它定 JDK、SDK 并在工作树间排队），不直接运行 ./gradlew")
}

rootProject.name = "Zeta"

include(":app")

// 设备测试：Android 仪器测试，装成单独的测试包、在模拟器上测测试版（见 docs/testing.md「仪器测试」）
include(":devicetest")

// 设备测试用的探针应用（PhoneToolGapsTest 拿它试装卸和手势），APK 打进测试包
include(":devicetest:probe")
