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

rootProject.name = "Zeta"

include(":app")

// 设备测试：Android 仪器测试，装成单独的测试包、在模拟器上测测试版（见 docs/testing.md「仪器测试」）
include(":devicetest")

// 设备测试用的探针应用（PhoneToolGapsTest 拿它试装卸和手势），APK 打进测试包
include(":devicetest:probe")
