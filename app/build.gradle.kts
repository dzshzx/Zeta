import java.io.InputStream
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.URI
import java.nio.file.AtomicMoveNotSupportedException
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.StandardCopyOption
import java.security.MessageDigest
import java.time.Duration
import java.util.HexFormat
import javax.inject.Inject
import org.gradle.api.tasks.testing.logging.TestExceptionFormat
import org.gradle.api.tasks.testing.logging.TestLogEvent

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
    alias(libs.plugins.licensee)
}

val commitCount: Int by rootProject.extra
val versionLabel: String by rootProject.extra

// 正式发版证书：release/signing-certs.txt 的最后一行（SHA-256，小写十六进制，见 docs/release.md「签名」）。
// 应用内检查更新只在本包是这张证书签的时候才查（core/update/UpdateTrust.kt），测试版和别人自己编的包不查
val releaseCert: String =
    providers
        .fileContents(rootProject.layout.projectDirectory.file("release/signing-certs.txt"))
        .asText
        .get()
        .lines()
        .map { it.trim() }
        .last { it.isNotEmpty() && !it.startsWith("#") }
        .also {
            require(Regex("[0-9a-f]{64}").matches(it)) {
                "release/signing-certs.txt 的最后一行不是证书的 SHA-256：$it"
            }
        }

android {
    namespace = "com.dzshzx.zeta"
    compileSdk {
        version =
            release(libs.versions.android.compileSdk.get().toInt()) {
                minorApiLevel = libs.versions.android.compileSdkMinor.get().toInt()
            }
    }

    buildToolsVersion = "37.0.0"

    defaultConfig {
        applicationId = "com.dzshzx.zeta"
        minSdk = libs.versions.android.minSdk.get().toInt()
        targetSdk = 37
        versionCode = commitCount
        versionName = versionLabel
        ndk {
            abiFilters += "arm64-v8a"
        }
        buildConfigField("String", "RELEASE_CERT_SHA256", "\"$releaseCert\"")
        // 只给测试用的入口只在测试版里打开：应用内更新的调试覆盖（core/update/UpdateTrust.kt，清单地址、信任的证书）、
        // 经设置调短计时器（core/TestTimers.kt）、开新对话和打开主机页的启动参数（MainActivity.wantsNewChat、
        // SettingsLink.accept）。正式版里这是常量 false，这些分支被 R8 去掉，别的应用发来也不认
        buildConfigField("boolean", "TEST_BUILD", "false")
        buildConfigField("String", "APP_NAME", "\"Zeta\"")
    }

    signingConfigs {
        // 测试版（debug）用调试密钥签名。工作站和手机 Debian 上是 ~/.android/zeta-debug.keystore：手机上装着的测试版
        // 是它签的，签名一致 pm install -r 才能覆盖安装，否则只能卸载重装、丢掉测试版的全部设置。
        // CI 上没有这个文件（它不进 CI），这时不改 storeFile，用 AGP 自己生成的默认调试密钥：检查只构建、不装机。
        // 路径按 JVM 的 user.home 取（来自 passwd，不看 HOME），和 AGP 找默认调试密钥的地方一样。
        getByName("debug") {
            val zetaDebugKey =
                file("${System.getProperty("user.home")}/.android/zeta-debug.keystore")
            if (zetaDebugKey.isFile) storeFile = zetaDebugKey
        }
    }

    buildTypes {
        // 正式版（用户日常用的，只在发版时由 .github/workflows/release.yml 构建）：R8 去掉用不到的代码和资源，不可调试。
        // R8 找不到的入口（按类名起的）登记在 proguard-rules.pro。
        // 这里不签名，出的是未签名的 Zeta-v<版本名>.apk：AGP 的签名配置不支持密钥轮换的 lineage，
        // 由 tools/release sign 用正式发版密钥加 release/lineage.bin 只签 APK 签名方案 v3（做法见 docs/release.md）。
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro",
            )
        }
        // debug 就是测试版：包名加 .dev，和正式版并存在手机上，开发测试只装它（tools/install.sh 装的就是它）；
        // 检查和单元测试也用它，装机的和测过的是同一份构建。不经 R8，图标在 src/debug/res 里换掉，名字用 resValue 给。
        // 环境变量 ZETA_R8=1 时改照正式版那样经 R8、不可调试（可调试的包 R8 会少做优化，就不像正式版了），用来在测试版上
        // 验 R8 去掉代码以后还能不能跑（什么时候跑见 AGENTS.md「构建、检查与测试」的「正式版与 R8」）
        debug {
            applicationIdSuffix = ".dev"
            resValue("string", "app_name", "Zeta 测试")
            buildConfigField("String", "APP_NAME", "\"Zeta 测试\"")
            resValue("string", "capture_tile", "截屏给 Zeta 测试")
            buildConfigField("boolean", "TEST_BUILD", "true")
            if (providers.environmentVariable("ZETA_R8").isPresent) {
                isDebuggable = false
                isMinifyEnabled = true
                isShrinkResources = true
                proguardFiles(
                    getDefaultProguardFile("proguard-android-optimize.txt"),
                    "proguard-rules.pro",
                )
            }
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_25
        targetCompatibility = JavaVersion.VERSION_25
    }

    buildFeatures {
        buildConfig = true
        resValues = true
        compose = true
    }

    androidResources {
        localeFilters += listOf("en", "b+zh+Hans")
    }

    // 原生库安装时解到 nativeLibraryDir（AGP 默认不解、留在 APK 里直接映射）：zeta-hub 是应用要执行的程序，得是一个文件。
    // 它们已经去掉了调试信息，不再交给 NDK 的 strip
    packaging {
        jniLibs {
            useLegacyPackaging = true
            keepDebugSymbols +=
                listOf(
                    "**/libzeta_hub.so",
                    "**/libzeta_hub_x86_64.so",
                )
        }
    }

    // 不往包里写 AGP 的依赖信息块（用 Google 的密钥加密的依赖清单，只给 Play 管理中心看）：Zeta 不上架 Play，
    // 别人也解不开、核对不了它
    dependenciesInfo {
        includeInApk = false
        includeInBundle = false
    }

    // JVM 单元测试里碰到 android.* 的调用返回默认值，不抛 “not mocked”；要真 Android 行为的放到手机上测。
    // Compose 界面测试跑在 Robolectric 里，要用到应用的资源（字体、字符串）。
    testOptions {
        unitTests.isReturnDefaultValues = true
        unitTests.isIncludeAndroidResources = true
    }
}

/**
 * 编一个 Go 程序：按 [targets] 各编一份，不用 cgo、去掉调试信息和构建号，同样的源码每次编出一样的字节。在 go.mod 所在的 [module] 里编 [pkg]。 在
 * Linux 一侧跑的（zeta-helper）编 linux 的 arm64、amd64 两份，输出 <outputDir>/<程序名>/linux-<架构>， 作为 assets
 * 打进包里，单元测试直接跑本机架构的那一份；应用自己起的 zeta-hub 编 android/arm64，当原生库打进包里，单元测试另编一份本机的。要有 PATH 上的 go。
 */
@CacheableTask
abstract class GoProgramTask : DefaultTask() {
    /** 编哪几份：GOOS/GOARCH → 输出文件（相对 [outputDir]）。 */
    @get:Input abstract val targets: MapProperty<String, String>

    /** 交给 go build 的包。 */
    @get:Input abstract val pkg: Property<String>

    /** go.mod 所在的目录，在这里编；决定编出什么的文件另由 [sources] 声明。 */
    @get:Internal abstract val module: DirectoryProperty

    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val sources: ConfigurableFileCollection

    @get:OutputDirectory abstract val outputDir: DirectoryProperty

    /** 编进程序的变量（-ldflags -X），比如 zeta-helper 的构建序号 main.build。 */
    @get:Input abstract val linkVars: MapProperty<String, String>

    /** 传给 go build 的构建标签（-tags）；为空时不传。 */
    @get:Input abstract val buildTags: ListProperty<String>

    /**
     * 各段按多少字节对齐（-ldflags -R）；0 是照 Go 的默认（arm64 64 KB，amd64 只有 4 KB）。打进 APK 的程序要至少 16 KB： Android 15
     * 起 16 KB 页的设备只认这样的原生库，可调试的包不满足时还会弹兼容性提示。
     */
    @get:Input abstract val segmentAlign: Property<Int>

    init {
        segmentAlign.convention(0)
        buildTags.convention(emptyList())
    }

    @get:Inject abstract val exec: ExecOperations

    @TaskAction
    fun build() {
        val out = outputDir.get().asFile
        out.deleteRecursively()
        val tags = buildTags.get()
        val ldflags = buildList {
            addAll(listOf("-s", "-w", "-buildid="))
            segmentAlign.get().takeIf { it > 0 }?.let { add("-R=$it") }
            linkVars.get().forEach { (name, value) -> add("-X=$name=$value") }
        }
            .joinToString(" ")
        for ((target, path) in targets.get()) {
            val (os, arch) = target.split("/")
            exec.exec {
                workingDir = module.get().asFile
                environment("CGO_ENABLED", "0")
                environment("GOOS", os)
                environment("GOARCH", arch)
                commandLine(
                    buildList {
                        addAll(listOf("go", "build", "-trimpath", "-buildvcs=false"))
                        if (tags.isNotEmpty()) addAll(listOf("-tags", tags.joinToString(" ")))
                        addAll(listOf("-ldflags=$ldflags", "-o", File(out, path).path, pkg.get()))
                    },
                )
            }
        }
    }
}

val rootGoMod = rootProject.layout.projectDirectory.files("go.mod", "go.sum")
val helperModule: Directory = rootProject.layout.projectDirectory.dir("helper")

/**
 * APK 里带的 Linux 程序，程序名 → 编它的任务：
 * - zeta-helper：仓根 helper/ 本身，Zeta 在 Linux 一侧读写会话记录、管理账号与统计用量用。
 */
val goPrograms: Map<String, TaskProvider<GoProgramTask>> =
    mapOf(
        "zeta-helper" to
            tasks.register<GoProgramTask>("zetaHelper") {
                pkg.set(".")
                module.set(helperModule)
                sources.from(
                    fileTree(helperModule) {
                        exclude(
                            "**/*_test.go",
                            "**/testdata/**",
                            "tests/**",
                            "go-deps-allowlist.txt",
                        )
                    },
                    rootGoMod,
                )
                linkVars.put("main.build", rootProject.extra["helperBuild"].toString())
            },
    )

goPrograms.forEach { (name, task) ->
    task.configure {
        targets.set(listOf("arm64", "amd64").associate { "linux/$it" to "$name/linux-$it" })
        outputDir.set(layout.buildDirectory.dir("generated/$name"))
        linkVars.convention(emptyMap())
    }
}

val clientModule: Directory = rootProject.layout.projectDirectory.dir("client")
val hubModule: Directory = rootProject.layout.projectDirectory.dir("hub")

/**
 * Go 共用中枢子进程 zeta-hub（仓根 hub/cmd/zeta-hub，见 core/hub/ZetaHubClient.kt）：带 no_embed_assets 构建标签，不内嵌
 * assets/gen（运行期直接读取从 APK assets 解出的外部目录）， 编成 android/arm64 当原生库 lib/arm64-v8a/libzeta_hub.so
 * 打进包里；测试版另编一份 linux/amd64 给 x86_64 模拟器用， zetaHubHost 编一份宿主机版给 JVM 单元测试真跑。
 */
fun GoProgramTask.configureZetaHub(
    target: String,
    path: String,
    dir: String,
    embedVersion: Boolean = false,
) {
    pkg.set("./cmd/zeta-hub")
    module.set(hubModule)
    buildTags.set(listOf("no_embed_assets"))
    sources.from(
        fileTree(hubModule) {
            exclude(
                "assets/gen/**",
                "assets/helperbin/gen/**",
                "testasset/**",
                "**/testdata/**",
                "**/*_test.go",
            )
        },
        fileTree(clientModule) { exclude("**/testdata/**", "**/*_test.go") },
        fileTree(helperModule) {
            // 仅保留 hub（及 client/windows 共用）依赖的共享子包，排除测试文件、纯宿主包与其余 internal 子包；
            // helper/sessionproto 传递依赖的 internal/fsutil 在下方单独纳入，避免漏掉变更检测。
            exclude(
                "*.go",
                "**/*_test.go",
                "go-deps-allowlist.txt",
                "**/testdata/**",
                "accounts/**",
                "acctlog/**",
                "agybridge/**",
                "agystore/**",
                "bridgekit/**",
                "claudecfg/**",
                "claudestore/**",
                "claudeswitch/**",
                "clilogin/**",
                "cmd/**",
                "codexbridge/**",
                "codexstore/**",
                "conv/**",
                "core/**",
                "hosttest/**",
                "internal/**",
                "occupancy/**",
                "reading/**",
                "switchcli/**",
                "tests/**",
                "usagestats/**",
            )
        },
        fileTree(helperModule.dir("internal/fsutil")) {
            exclude("**/*_test.go", "**/testdata/**")
        },
        rootGoMod,
    )
    targets.put(target, path)
    outputDir.set(layout.buildDirectory.dir("generated/$dir"))
    // 只有正式版变体写入版本到 hub/appversion（同 windows/installer/build.sh）：
    // 中枢靠它判断是不是正式版，定远程主机目录（hub/host 的 LinuxName：正式版 zeta，别的 zeta-dev）。
    // 测试版变体（zetaHubDebug、zetaHubEmulator）与单元测试（zetaHubHost）不写版本：即使在发版 tag
    // 提交上构建测试版，中枢也始终保持开发构建身份（zeta-dev），与 AppVariant 一致。
    linkVars.set(
        if (embedVersion) {
            mapOf(
                "github.com/dzshzx/Zeta/hub/appversion.versionName" to versionLabel,
                "github.com/dzshzx/Zeta/hub/appversion.versionCode" to commitCount.toString(),
            )
        } else {
            emptyMap()
        },
    )
    segmentAlign.set(65536)
}

val zetaHub =
    tasks.register<GoProgramTask>("zetaHub") {
        // 文件名同 ZetaHubClient.LIBRARY；要是 lib*.so，安装时才会被解出来
        configureZetaHub(
            "android/arm64",
            "arm64-v8a/libzeta_hub.so",
            "zeta-hub",
            embedVersion = true,
        )
    }

val zetaHubDebug =
    tasks.register<GoProgramTask>("zetaHubDebug") {
        configureZetaHub("android/arm64", "arm64-v8a/libzeta_hub.so", "zeta-hub-debug")
    }

val zetaHubEmulatorLibrary = "libzeta_hub_x86_64.so"
val zetaHubEmulator =
    tasks.register<GoProgramTask>("zetaHubEmulator") {
        configureZetaHub("linux/amd64", "arm64-v8a/$zetaHubEmulatorLibrary", "zeta-hub-emulator")
    }

tasks
    .matching { it.name == "mergeReleaseNativeLibs" }
    .configureEach {
        // 配置缓存不收引用脚本对象的 doLast：用到的值先取到局部变量里
        val merged = outputs.files
        val hubEmulator = zetaHubEmulatorLibrary
        val label = versionLabel
        doLast {
            val names = merged.asFileTree.files.map { it.name }.toSet()
            check("libzeta_hub.so" in names) {
                "正式版的原生库里没有 libzeta_hub.so：核对看错了地方，或者 zeta-hub 没打进去（$names）"
            }
            check(hubEmulator !in names) {
                "正式版的原生库里有 $hubEmulator：它只给测试版用（见 zetaHubEmulator）"
            }
            val hub = merged.asFileTree.files.first { it.name == "libzeta_hub.so" }
            check(String(hub.readBytes(), Charsets.ISO_8859_1).contains(label)) {
                "正式版的 libzeta_hub.so 里没有版本名 $label"
            }
        }
    }

val zetaHubHost =
    tasks.register<GoProgramTask>("zetaHubHost") {
        val arch =
            if (System.getProperty("os.arch") in listOf("aarch64", "arm64")) "arm64" else "amd64"
        configureZetaHub("linux/$arch", "zeta-hub", "zeta-hub-host")
    }

// Robolectric 的 Android 系统镜像（android-all，约 250 MB）交给 Gradle 下载，测试进程直接从 Gradle 缓存里离线取用：
// 测试进程不走 Gradle 的代理和镜像设置，自己去 Maven Central 下载在本机和手机上都不可靠。
val robolectricRuntime: Configuration by configurations.creating { isTransitive = false }
val noRootPath =
    file("src/test/no-root").absolutePath +
        File.pathSeparator +
        providers.environmentVariable("PATH").getOrElse("")

tasks.withType<Test>().configureEach {
    inputs
        .dir("src/main/assets")
        .withPropertyName("assetScripts")
        .withPathSensitivity(PathSensitivity.RELATIVE)
    inputs
        .file("../THIRD_PARTY.md")
        .withPropertyName("thirdPartyDoc")
        .withPathSensitivity(PathSensitivity.NONE)
    inputs.file("../go.mod").withPropertyName("rootGoMod").withPathSensitivity(PathSensitivity.NONE)
    inputs
        .file("../helper/go-deps-allowlist.txt")
        .withPropertyName("helperGoDepsAllowlist")
        .withPathSensitivity(PathSensitivity.NONE)
    inputs
        .file("../hub/go-deps-allowlist.txt")
        .withPropertyName("hubGoDepsAllowlist")
        .withPathSensitivity(PathSensitivity.NONE)
    inputs
        .files(
            fileTree("../client") { include("**/testdata/**") },
            fileTree("../helper") { include("**/testdata/**") },
            fileTree("../hub") { include("**/testdata/**") },
        )
        .withPropertyName("goTestdata")
        .withPathSensitivity(PathSensitivity.RELATIVE)
    goPrograms.forEach { (name, task) ->
        val dir = task.flatMap { it.outputDir }
        inputs.dir(dir).withPropertyName(task.name).withPathSensitivity(PathSensitivity.RELATIVE)
        jvmArgumentProviders.add(
            CommandLineArgumentProvider {
                listOf("-Dzeta.programs.$name=" + dir.get().asFile.resolve(name).path)
            },
        )
    }
    val zetaHubDir = zetaHubHost.flatMap { it.outputDir }
    inputs
        .dir(zetaHubDir)
        .withPropertyName("zetaHubHost")
        .withPathSensitivity(PathSensitivity.RELATIVE)
    jvmArgumentProviders.add(
        CommandLineArgumentProvider {
            listOf("-Dzeta.programs.zeta-hub=" + zetaHubDir.get().asFile.resolve("zeta-hub").path)
        },
    )
    val zetaFontsDir = zetaFonts.flatMap { it.outputDir }
    inputs
        .dir(zetaFontsDir)
        .withPropertyName("zetaFonts")
        .withPathSensitivity(PathSensitivity.RELATIVE)
    jvmArgumentProviders.add(
        CommandLineArgumentProvider {
            listOf(
                "-Dzeta.fonts.ttc=" + zetaFontsDir.get().asFile.resolve("fonts/ZetaSC-VF.ttc").path,
            )
        },
    )
    inputs
        .dir("../tools/fake-claude")
        .withPropertyName("fakeClaude")
        .withPathSensitivity(PathSensitivity.RELATIVE)
    val androidAll: FileCollection = robolectricRuntime
    inputs
        .files(androidAll)
        .withPropertyName("robolectricAndroidAll")
        .withNormalizer(ClasspathNormalizer::class.java)
    jvmArgumentProviders.add(
        CommandLineArgumentProvider {
            listOf("-Drobolectric.dependency.dir=" + androidAll.singleFile.parentFile)
        },
    )
    systemProperty("robolectric.offline", "true")
    // Robolectric 的原生运行时（SDK 37 资源、SQLite 与 NATIVE 图形测试）经 System.load 载入，JDK 25 不加这一项会在每次测试时打一段警告
    jvmArgs("--enable-native-access=ALL-UNNAMED")
    // 测试进程跑完一次测试就退出，按短命进程配：只用 C1 编译（省下 C2 的编译内存和一半代码缓存），用 Serial GC
    // （省下 G1 约 70M 的记账结构），malloc 分配区限到 2 个（glibc 默认按核数开，Robolectric 原生运行时的本地内存
    // 因此碎得厉害）。ComposeUiTest 默认走 LEGACY 后，单个工作进程峰值约 0.8G–1.0G
    jvmArgs("-XX:TieredStopAtLevel=1", "-XX:+UseSerialGC")
    environment("MALLOC_ARENA_MAX", "2")
    // 内存耗尽时测试进程直接退出、测试算失败；不加时 OutOfMemoryError 可能只打死某个后台协程（比如 Compose 的重组），测试照样通过
    jvmArgs("-XX:+ExitOnOutOfMemoryError")
    // 合入前检查（scripts/check.sh，没设 ZETA_GATE_FULL=1 时）传 -Pzeta.gate=fast：通过 JUnit 4 分类排除
    // RobolectricTests（含 ComposeUiTest 子类与全部 Robolectric 测试），仅跑纯 JVM 单元测试。
    // 全部 Robolectric 测试改由全量检查（每晚 CI、打开 --gate 的发版）覆盖。不传时全跑。
    // 声明 zeta.gate 输入属性，确保在 fast 与 full 间切换时自动失效重跑并清空旧 TEST-*.xml，同时保留连续 fast 的增量跳过。
    val gate = providers.gradleProperty("zeta.gate").orNull
    require(gate == null || gate == "fast") { "zeta.gate 只认 fast（现在是 $gate）" }
    inputs.property("zeta.gate", gate ?: "full")
    if (gate == "fast") {
        useJUnit { excludeCategories("com.dzshzx.zeta.RobolectricTests") }
    }
    environment("PATH", noRootPath)
    outputs.cacheIf("版本号随提交变，换个提交就不命中；本机的 jq、ssh 等命令行都没声明") { false }
    testLogging {
        events(TestLogEvent.FAILED, TestLogEvent.SKIPPED)
        exceptionFormat = TestExceptionFormat.FULL
        showExceptions = true
        showCauses = true
        showStackTraces = true
    }
    // 卡死的测试（比如在长页面上 performScrollTo）到点就失败，不把检查和构建名额一直挂着。
    // 不用 JUnit 的单用例超时：它把测试挪到别的线程跑，Robolectric 要求在主线程上
    timeout.set(Duration.ofMinutes(10))
    maxParallelForks = (Runtime.getRuntime().availableProcessors() / 4).coerceIn(1, 4)
}

androidComponents {
    onVariants { variant ->
        variant.androidResources.noCompress.add("ttc")
        variant.sources.kotlin?.addStaticSourceDirectory(file("src/shared/kotlin").path)
        goPrograms.values.forEach {
            variant.sources.assets?.addGeneratedSourceDirectory(it, GoProgramTask::outputDir)
        }
    }
    onVariants(selector().withBuildType("debug")) { variant ->
        // 测试版的原生库不压缩（安装时照样解出来，见 packaging）：压缩着时系统核对不了包里的库，每次冷启动都在真屏上弹
        // 「Android 应用兼容性」（只对可调试的包），说每个库 16 KB 对齐「未知错误」。正式版照旧压缩：不弹这个提示，
        // 不压缩的 .so 又过不了发版核对的 zipalign -P 16（AGP 解出式打包不按 16 KB 对齐包里的偏移，见 tools/release/apk.go）
        variant.androidResources.noCompress.add("so")
        variant.sources.jniLibs?.addGeneratedSourceDirectory(
            zetaHubDebug,
            GoProgramTask::outputDir,
        )
        variant.sources.jniLibs?.addGeneratedSourceDirectory(
            zetaHubEmulator,
            GoProgramTask::outputDir,
        )
    }
    onVariants(selector().withBuildType("release")) { variant ->
        variant.sources.jniLibs?.addGeneratedSourceDirectory(zetaHub, GoProgramTask::outputDir)
        variant.outputs.forEach { output ->
            output.outputFileName.set(output.versionName.map { "Zeta-v$it.apk" })
        }
    }
}

dependencies {
    implementation(libs.miuix.ui)
    implementation(libs.miuix.preference)
    implementation(libs.miuix.icons.symbol)
    implementation(libs.miuix.blur)
    implementation(libs.miuix.glass)
    implementation(libs.activity.compose)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.androidx.navigationevent)
    implementation(libs.intellij.markdown)
    implementation(libs.ratex.android)
    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.kotlinx.serialization.json)
    implementation(libs.health.connect.client)
    // Zeta 自带的 LSPosed 模块（xposed/：长按电源键、放行系统应用的工具服务）：接口由 LSPosed 在 system_server 里提供
    compileOnly(libs.libxposed.api)
    testImplementation(libs.junit)
    testImplementation(libs.apache.sshd.core)
    testImplementation(libs.bcprov)
    testImplementation(libs.robolectric)
    testImplementation(libs.compose.ui.test.junit4)
    testImplementation(libs.androidx.test.core)
    testImplementation(libs.icu4j)
    robolectricRuntime(libs.robolectric.android.all)
    constraints {
        // 测试代码不直接用 Espresso，ui-test 把它带进来时才抬版本；它自己带上新版以后这条就不起作用了
        testImplementation(libs.androidx.test.espresso.core) {
            because("Espresso 3.5 调的 InputManager.getInstance() 在 SDK 37 的 Robolectric 镜像里没有")
        }
    }
}

// 第三方许可证（见仓根 THIRD_PARTY.md）：licensee 从每个变体的运行时依赖（正式版就是 release 的）生成清单，
// 打进 assets 的 licenses/artifacts.json，设置「开源许可」页照它列。许可证只许下面这些，别的或认不出的构建失败。
// 都能和 Apache-2.0 的程序一起分发；不在 Maven 上的组件（字体、原生库里的代码、随包的 Go 程序和它们链接的模块）手写在 core/about/ThirdParty.kt。
licensee {
    listOf("Apache-2.0", "MIT", "BSD-3-Clause").forEach { allow(it) }
    // POM 只写了网址、认不出 SPDX 标识的：核对过网址上的全文，because 写它实际是哪种；ThirdParty.LICENSE_URLS 也要加上
    allowUrl("https://github.com/compose-miuix-ui/miuix/blob/main/LICENSE") {
        because("Apache-2.0")
    }
    allowUrl("https://github.com/jordond/materialkolor/blob/master/LICENSE") { because("MIT") }
    bundleAndroidAsset = true
    androidAssetReportPath = "licenses/artifacts.json"
}

/**
 * 把仓里别处的一个文件拷进 assets 的 [target]，仓里只放一份：
 * - zetaLicense：仓根的 LICENSE（Apache-2.0 全文）拷成 licenses/Apache-2.0.txt：设置「许可证」页显示它，以 Apache-2.0
 *   授权的依赖库也用这一份。
 */
@CacheableTask
abstract class AssetFileTask : DefaultTask() {
    @get:InputFile @get:PathSensitive(PathSensitivity.NONE) abstract val source: RegularFileProperty

    @get:Input abstract val target: Property<String>

    @get:OutputDirectory abstract val outputDir: DirectoryProperty

    @TaskAction
    fun copy() {
        val out = outputDir.get().asFile
        out.deleteRecursively()
        source.get().asFile.copyTo(File(out, target.get()))
    }
}

/**
 * 下载并校验跨端内置可变字体 ZetaSC-VF.ttc（与 hub/scripts/assets.sh 共用 ~/.cache/zeta-assets/ 缓存）， 写入 generated
 * assets 的 fonts/ZetaSC-VF.ttc 供 Android 加载 ttcIndex=0/1。
 */
@CacheableTask
abstract class ZetaFontsTask : DefaultTask() {
    @get:Input abstract val version: Property<String>

    @get:Input abstract val sha256: Property<String>

    @get:Internal abstract val cacheDir: DirectoryProperty

    @get:OutputDirectory abstract val outputDir: DirectoryProperty

    @TaskAction
    fun fetch() {
        val ver = version.get()
        val want = sha256.get()
        val cache = cacheDir.get().asFile.apply { mkdirs() }
        val cached = File(cache, "ZetaSC-VF-v$ver.ttc")
        val out = outputDir.get().asFile
        out.deleteRecursively()
        val dst = File(out, "fonts/ZetaSC-VF.ttc").apply { parentFile.mkdirs() }

        // 缓存命中时单遍拷贝并同步校验，校验不过再删缓存走下载；避免先算哈希再拷贝双倍读盘
        if (cached.isFile) {
            val tmpOut = Files.createTempFile(dst.parentFile.toPath(), "ZetaSC-VF-", ".part")
            try {
                val got =
                    cached.inputStream().use { input ->
                        Files.newOutputStream(tmpOut).use { output -> copyAndSha256(input, output) }
                    }
                if (got == want) {
                    moveAtomically(tmpOut, dst.toPath())
                    return
                }
                cached.delete()
            } finally {
                Files.deleteIfExists(tmpOut)
            }
        }

        val url = "https://github.com/dzshzx/zeta-fonts/releases/download/v$ver/ZetaSC-VF.ttc"
        val part = Files.createTempFile(cache.toPath(), "ZetaSC-VF-v$ver-", ".part")
        try {
            val conn =
                (URI(url).toURL().openConnection() as HttpURLConnection).apply {
                    connectTimeout = 30_000
                    readTimeout = 30_000
                    instanceFollowRedirects = true
                }
            val got =
                try {
                    val code = conn.responseCode
                    if (code !in 200..299) {
                        error("ZetaFontsTask: 下载 $url 返回 HTTP $code")
                    }
                    conn.inputStream.use { input ->
                        Files.newOutputStream(part).use { output -> copyAndSha256(input, output) }
                    }
                } finally {
                    conn.disconnect()
                }
            if (got != want) {
                error("ZetaFontsTask: 下载的 $url 校验不匹配（得到 $got，期望 $want）")
            }
            moveAtomically(part, cached.toPath())
        } finally {
            Files.deleteIfExists(part)
        }
        Files.copy(cached.toPath(), dst.toPath(), StandardCopyOption.REPLACE_EXISTING)
    }

    private fun copyAndSha256(input: InputStream, output: OutputStream): String {
        val md = MessageDigest.getInstance("SHA-256")
        val buf = ByteArray(1 shl 16)
        while (true) {
            val n = input.read(buf)
            if (n <= 0) break
            md.update(buf, 0, n)
            output.write(buf, 0, n)
        }
        return HexFormat.of().formatHex(md.digest())
    }

    private fun moveAtomically(src: Path, dst: Path) {
        try {
            Files.move(
                src,
                dst,
                StandardCopyOption.REPLACE_EXISTING,
                StandardCopyOption.ATOMIC_MOVE,
            )
        } catch (_: AtomicMoveNotSupportedException) {
            Files.move(src, dst, StandardCopyOption.REPLACE_EXISTING)
        }
    }
}

val zetaFonts =
    tasks.register<ZetaFontsTask>("zetaFonts") {
        version.set(libs.versions.zeta.fonts)
        sha256.set(libs.versions.zetaFontsSha256)
        val xdg = providers.environmentVariable("XDG_CACHE_HOME").orNull?.takeIf { it.isNotBlank() }
        val baseCache =
            if (xdg != null) File(xdg) else File(System.getProperty("user.home"), ".cache")
        cacheDir.set(File(baseCache, "zeta-assets"))
        outputDir.set(layout.buildDirectory.dir("generated/zeta-fonts"))
    }

val assetFiles: List<TaskProvider<AssetFileTask>> =
    listOf(
        tasks.register<AssetFileTask>("zetaLicense") {
            source.set(rootProject.layout.projectDirectory.file("LICENSE"))
            target.set("licenses/Apache-2.0.txt")
            outputDir.set(layout.buildDirectory.dir("generated/zeta-license"))
        },
    )

androidComponents {
    onVariants { variant ->
        assetFiles.forEach {
            variant.sources.assets?.addGeneratedSourceDirectory(it, AssetFileTask::outputDir)
        }
        variant.sources.assets?.addGeneratedSourceDirectory(zetaFonts, ZetaFontsTask::outputDir)
    }
}

/**
 * 文字表（docs/i18n.md）放进包里：[catalogs] 的每个目录里的 <语言>.json 放成 Java 资源 locales/<名字>/<语言>.json， Catalog
 * 经类加载器读。两份文字表的文件同名（zh-Hans.json、en.json），所以按名字分目录放，不能把两个目录直接设成资源目录。用 Java 资源而不用 assets：读它不要
 * Context，不带 Robolectric 的单元测试里也读得到（类路径上有）。
 */
abstract class CatalogResourcesTask : DefaultTask() {
    /** 名字 → 文字表目录（只取其中的 .json；Go 代码等别的文件不放进去）。 */
    @get:Internal abstract val catalogs: MapProperty<String, Directory>

    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val files: ConfigurableFileCollection

    /** 核心编进来的工具描述（helper/harnessdef/harnesses.json），放在包的根上，`Harnesses` 启动时同步读。 */
    @get:InputFile
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val harnesses: RegularFileProperty

    @get:OutputDirectory abstract val outputDir: DirectoryProperty

    @TaskAction
    fun copy() {
        val out = outputDir.get().asFile
        out.deleteRecursively()
        harnesses.get().asFile.copyTo(File(out, "harnesses.json"))
        for ((name, dir) in catalogs.get()) {
            val json = dir.asFile.listFiles { f -> f.name.endsWith(".json") }.orEmpty()
            check(json.isNotEmpty()) { "文字表目录 $dir 里没有 .json" }
            json.forEach { it.copyTo(File(out, "locales/$name/${it.name}")) }
        }
    }
}

val catalogResources =
    tasks.register<CatalogResourcesTask>("catalogResources") {
        catalogs.put("core", helperModule.dir("locales"))
        catalogs.put("app", layout.projectDirectory.dir("src/main/locales"))
        files.from(catalogs.map { dirs -> dirs.values.map { fileTree(it) { include("*.json") } } })
        harnesses.set(helperModule.file("harnessdef/harnesses.json"))
        outputDir.set(layout.buildDirectory.dir("generated/catalogs"))
    }

androidComponents {
    onVariants { variant ->
        variant.sources.resources?.addGeneratedSourceDirectory(
            catalogResources,
            CatalogResourcesTask::outputDir,
        )
    }
}
