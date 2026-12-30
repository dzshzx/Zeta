import groovy.json.JsonGenerator
import groovy.json.JsonSlurper
import java.io.ByteArrayOutputStream
import java.security.KeyStore
import java.security.MessageDigest
import java.time.Duration
import javax.inject.Inject
import org.gradle.api.GradleException
import org.gradle.api.provider.ValueSource
import org.gradle.api.provider.ValueSourceParameters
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
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        ndk {
            abiFilters += "arm64-v8a"
        }
        buildConfigField("String", "RELEASE_CERT_SHA256", "\"$releaseCert\"")
        buildConfigField("int", "XPOSED_REV", "2")
        buildConfigField("String", "MODULE_CERT_SHA256", "\"$releaseCert\"")
        // 只给测试用的入口只在测试版里打开：应用内更新的调试覆盖（core/update/UpdateTrust.kt，清单地址、信任的证书）、
        // 经设置调短计时器（core/TestTimers.kt）、开新对话和打开主机页的启动参数（MainActivity.wantsNewChat、
        // SettingsLink.accept）。正式版里这是常量 false，这些分支被 R8 去掉，别的应用发来也不认
        buildConfigField("boolean", "TEST_BUILD", "false")
        buildConfigField("String", "APP_NAME", "\"Zeta\"")
    }

    signingConfigs {
        // 测试版（debug）用调试密钥签名。工作站上是 ~/.android/zeta-debug.keystore：手机上装着的测试版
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
        // 检查和单元测试也用它，装机的和测过的是同一份构建。默认同正式版开启 R8 裁剪优化并关闭 debuggable，
        // 保证测试版与正式版在混淆、内联与 ART 编译路径上完全一致；仅在显式设 ZETA_DEBUGGABLE=1 时保留可调试未裁剪构建供挂载调试器。
        debug {
            val debugCertSha256 = runCatching {
                val ksFile =
                    signingConfigs.getByName("debug").storeFile?.takeIf { it.isFile }
                        ?: file("${System.getProperty("user.home")}/.android/debug.keystore")
                if (!ksFile.isFile) {
                    ""
                } else {
                    val ks = KeyStore.getInstance(ksFile, "android".toCharArray())
                    val certBytes = ks.getCertificate("androiddebugkey")?.encoded
                    if (certBytes == null) {
                        ""
                    } else {
                        MessageDigest.getInstance("SHA-256").digest(certBytes).joinToString("") {
                            "%02x".format(it)
                        }
                    }
                }
            }
                .getOrDefault("")
            buildConfigField("String", "MODULE_CERT_SHA256", "\"$debugCertSha256\"")
            applicationIdSuffix = ".dev"
            resValue("string", "app_name", "Zeta 测试")
            buildConfigField("String", "APP_NAME", "\"Zeta 测试\"")
            buildConfigField("boolean", "TEST_BUILD", "true")
            if (providers.environmentVariable("ZETA_DEBUGGABLE").orNull != "1") {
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
        aidl = true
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

composeCompiler {
    stabilityConfigurationFiles.add(layout.projectDirectory.file("compose_compiler_config.conf"))
    if (providers.gradleProperty("zeta.composeMetrics").orNull == "true") {
        val dir = layout.buildDirectory.dir("compose-metrics")
        reportsDestination.set(dir)
        metricsDestination.set(dir)
    }
}

/**
 * 编一个 Go 程序：按 [targets] 各编一份，不用 cgo、去掉调试信息和构建号，同样的源码每次编出一样的字节。在 go.mod 所在的 [module] 里编 [pkg]。
 * 应用自己起的 zeta-hub 编 android/arm64，当原生库打进包里，单元测试另编一份本机的；Linux 一侧跑的 zeta-helper 改由 [HelperBuildTask]
 * 调 tools/build-helper.sh 编译。要有 PATH 上的 go。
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

/**
 * 经仓根 tools/build-helper.sh 编译 Linux 侧 zeta-helper（arm64 与 amd64 两份），与桌面版 tools/assets.sh
 * 共用同一份编译配方。输出 <outputDir>/zeta-helper/linux-<架构>，作为 assets 打进包里，单元测试直接跑本机架构的那一份。
 */
@CacheableTask
abstract class HelperBuildTask : DefaultTask() {
    /** 编译脚本 tools/build-helper.sh。 */
    @get:InputFile @get:PathSensitive(PathSensitivity.NONE) abstract val script: RegularFileProperty

    /** 决定编出什么的源码文件（helper/ 排除测试与 testdata、仓根 go.mod/go.sum）。 */
    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val sources: ConfigurableFileCollection

    /** 编进 main.build 的构建序号。 */
    @get:Input abstract val buildId: Property<String>

    @get:OutputDirectory abstract val outputDir: DirectoryProperty

    @get:Inject abstract val exec: ExecOperations

    @TaskAction
    fun build() {
        val out = outputDir.get().asFile
        out.deleteRecursively()
        exec.exec {
            commandLine(
                "bash",
                script.get().asFile.path,
                "--build",
                buildId.get(),
                "--",
                out.path,
            )
        }
    }
}

val rootGoMod = rootProject.layout.projectDirectory.files("go.mod", "go.sum")
val helperModule: Directory = rootProject.layout.projectDirectory.dir("helper")
val helperBuildScript = rootProject.layout.projectDirectory.file("tools/build-helper.sh")

/** APK 里带的 Linux 程序 zeta-helper：仓根 helper/ 本身，Zeta 在 Linux 一侧读写会话记录、管理账号与统计用量用。 */
val zetaHelper =
    tasks.register<HelperBuildTask>("zetaHelper") {
        script.set(helperBuildScript)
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
        buildId.set(rootProject.extra["helperBuild"].toString())
        outputDir.set(layout.buildDirectory.dir("generated/zeta-helper"))
    }

/**
 * 按目标平台（`GOOS`/`GOARCH`）与构建标签经 `go list -deps` 推导主仓（`go.mod` 本模块）包目录清单： 取代手写 `exclude(...)`
 * 列表，新增或重命名 `helper/` 子包时自动纳入增量构建输入，并兼容 Gradle 配置缓存。
 */
abstract class GoMainDepsDirs : ValueSource<List<String>, GoMainDepsDirs.Params> {
    interface Params : ValueSourceParameters {
        val moduleDir: DirectoryProperty
        val pkg: Property<String>
        val goos: Property<String>
        val goarch: Property<String>
        val buildTags: ListProperty<String>
    }

    @get:Inject abstract val execOperations: ExecOperations

    override fun obtain(): List<String> {
        val stdout = ByteArrayOutputStream()
        val stderr = ByteArrayOutputStream()
        val tags = parameters.buildTags.get()
        val result = execOperations.exec {
            workingDir = parameters.moduleDir.get().asFile
            environment("CGO_ENABLED", "0")
            environment("GOOS", parameters.goos.get())
            environment("GOARCH", parameters.goarch.get())
            commandLine(
                buildList {
                    addAll(listOf("go", "list", "-deps"))
                    if (tags.isNotEmpty()) addAll(listOf("-tags", tags.joinToString(",")))
                    addAll(
                        listOf(
                            "-f",
                            "{{if and .Module .Module.Main}}{{.Dir}}{{end}}",
                            parameters.pkg.get(),
                        ),
                    )
                },
            )
            standardOutput = stdout
            errorOutput = stderr
            isIgnoreExitValue = true
        }
        if (result.exitValue != 0) {
            throw GradleException(
                "go list -deps（${parameters.goos.get()}/${parameters.goarch.get()} ${parameters.pkg.get()}）失败（exit=${result.exitValue}）：${stderr.toString(Charsets.UTF_8).trim()}",
            )
        }
        val dirs =
            stdout
                .toString(Charsets.UTF_8)
                .lineSequence()
                .map { it.trim() }
                .filter { it.isNotEmpty() }
                .distinct()
                .sorted()
                .toList()
        if (dirs.isEmpty()) {
            throw GradleException(
                "go list -deps 未返回任何主仓包目录（${parameters.goos.get()}/${parameters.goarch.get()} ${parameters.pkg.get()}）",
            )
        }
        return dirs
    }
}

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
    val (goos, goarch) = target.split("/")
    val depDirs =
        providers
            .of(GoMainDepsDirs::class.java) {
                parameters.moduleDir.set(hubModule)
                parameters.pkg.set("./cmd/zeta-hub")
                parameters.goos.set(goos)
                parameters.goarch.set(goarch)
                parameters.buildTags.set(listOf("no_embed_assets"))
            }
            .get()
    pkg.set("./cmd/zeta-hub")
    module.set(hubModule)
    buildTags.set(listOf("no_embed_assets"))
    sources.from(
        depDirs.map { pkgDir ->
            fileTree(pkgDir) {
                include("*")
                exclude("*_test.go", "gen/**", "go-deps-allowlist.txt")
            }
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
        val isPlaceholderVersion = rootProject.extra["placeholderVersion"] as Boolean
        doLast {
            check(!isPlaceholderVersion) { "正式版构建不能带 -Pzeta.placeholderVersion=1" }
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
        .file("../helper/core/server.go")
        .withPropertyName("coreProtocolSource")
        .withPathSensitivity(PathSensitivity.NONE)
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
    val zetaHelperDir = zetaHelper.flatMap { it.outputDir }
    inputs
        .dir(zetaHelperDir)
        .withPropertyName("zetaHelper")
        .withPathSensitivity(PathSensitivity.RELATIVE)
    jvmArgumentProviders.add(
        CommandLineArgumentProvider {
            listOf(
                "-Dzeta.programs.zeta-helper=" +
                    zetaHelperDir.get().asFile.resolve("zeta-helper").path,
            )
        },
    )
    val zetaHubDir = zetaHubHost.flatMap { it.outputDir }
    inputs
        .dir(zetaHubDir)
        .withPropertyName("zetaHubHost")
        .withPathSensitivity(PathSensitivity.RELATIVE)
    inputs
        .dir("../tools/fake-agy")
        .withPropertyName("fakeAgy")
        .withPathSensitivity(PathSensitivity.RELATIVE)
    jvmArgumentProviders.add(
        CommandLineArgumentProvider {
            listOf("-Dzeta.programs.zeta-hub=" + zetaHubDir.get().asFile.resolve("zeta-hub").path)
        },
    )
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
        variant.sources.kotlin?.addStaticSourceDirectory(file("src/shared/kotlin").path)
        variant.sources.assets?.addGeneratedSourceDirectory(
            zetaHelper,
            HelperBuildTask::outputDir,
        )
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
    implementation(libs.activity.compose)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.androidx.navigationevent)
    implementation(libs.androidx.webkit)
    implementation(libs.androidx.window)
    implementation(libs.intellij.markdown)
    implementation(libs.ratex.android)
    implementation(libs.androidsvg.aar)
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
    androidTestImplementation(libs.junit)
    androidTestImplementation(libs.androidx.test.runner)
    androidTestImplementation(libs.androidx.test.core)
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

val assetFiles: List<TaskProvider<AssetFileTask>> =
    listOf(
        tasks.register<AssetFileTask>("zetaLicense") {
            source.set(rootProject.layout.projectDirectory.file("LICENSE"))
            target.set("licenses/Apache-2.0.txt")
            outputDir.set(layout.buildDirectory.dir("generated/zeta-license"))
        },
        tasks.register<AssetFileTask>("zetaSwarmDash") {
            source.set(rootProject.layout.projectDirectory.file("hub/assets/swarmdash/index.html"))
            target.set("swarmdash/index.html")
            outputDir.set(layout.buildDirectory.dir("generated/zeta-swarmdash"))
        },
    )

androidComponents {
    onVariants { variant ->
        assetFiles.forEach {
            variant.sources.assets?.addGeneratedSourceDirectory(it, AssetFileTask::outputDir)
        }
    }
}

/**
 * 把文字表（docs/i18n.md）放成 Java 资源 locales/<名字>/<语言>.json。构建时去掉 ARB 的翻译说明，手机首次取字时只解码键和消息。
 * 按名字分目录避免两份文字表的同名文件冲突。用 Java 资源可以经类加载器读取，不需要 Context，纯 JVM 单元测试也能用。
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

    /** 跨端共享的子代理头像定义（helper/agentavatar/agent_avatars.json），放在包的根上，`AgentAvatar` 首次显示时同步读。 */
    @get:InputFile
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val agentAvatars: RegularFileProperty

    @get:OutputDirectory abstract val outputDir: DirectoryProperty

    @TaskAction
    fun copy() {
        val out = outputDir.get().asFile
        out.deleteRecursively()
        harnesses.get().asFile.copyTo(File(out, "harnesses.json"))
        agentAvatars.get().asFile.copyTo(File(out, "agent_avatars.json"))
        val generator = JsonGenerator.Options().disableUnicodeEscaping().build()
        for ((name, dir) in catalogs.get()) {
            val json = dir.asFile.listFiles { f -> f.name.endsWith(".json") }.orEmpty()
            check(json.isNotEmpty()) { "文字表目录 $dir 里没有 .json" }
            val target = out.resolve("locales/$name").apply { mkdirs() }
            for (file in json) {
                val arb = JsonSlurper().parse(file, "UTF-8") as Map<*, *>
                val messages = arb.filterKeys { it is String && !it.startsWith('@') }
                for ((key, value) in messages) {
                    check(value is String) { "$file 里 $key 的值不是字符串" }
                }
                target.resolve(file.name).writeText(generator.toJson(messages))
            }
        }
    }
}

val catalogResources =
    tasks.register<CatalogResourcesTask>("catalogResources") {
        catalogs.put("core", helperModule.dir("locales"))
        catalogs.put("app", layout.projectDirectory.dir("src/main/locales"))
        files.from(catalogs.map { dirs -> dirs.values.map { fileTree(it) { include("*.json") } } })
        harnesses.set(helperModule.file("harnessdef/harnesses.json"))
        agentAvatars.set(helperModule.file("agentavatar/agent_avatars.json"))
        outputDir.set(layout.buildDirectory.dir("generated/catalogs"))
    }

// CatalogTest 对照原始 ARB 核对包里的每条消息。
tasks.withType<Test>().configureEach {
    inputs
        .files(catalogResources.map { it.files })
        .withPropertyName("catalogSources")
        .withPathSensitivity(PathSensitivity.RELATIVE)
}

androidComponents {
    onVariants { variant ->
        variant.sources.resources?.addGeneratedSourceDirectory(
            catalogResources,
            CatalogResourcesTask::outputDir,
        )
    }
}

/**
 * 构建期经 helper/cmd/ktlocales 从 app/src/main/locales/zh-Hans.json 与 helper/locales/zh-Hans.json 生成
 * Kotlin 强类型取字代码（Strings.gen.kt、CoreStrings.gen.kt），输出到 build 目录，不签入 Git。
 */
@CacheableTask
abstract class GenerateKtLocalesTask : DefaultTask() {
    /** 仓根（go.mod 所在目录），仅用于确定命令工作目录与 -root 参数；实际缓存输入由下方文件属性声明。 */
    @get:Internal abstract val repoRoot: DirectoryProperty

    @get:InputFile
    @get:PathSensitive(PathSensitivity.NONE)
    abstract val appLocale: RegularFileProperty

    @get:InputFile
    @get:PathSensitive(PathSensitivity.NONE)
    abstract val helperLocale: RegularFileProperty

    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val generatorSources: ConfigurableFileCollection

    @get:OutputDirectory abstract val outputDir: DirectoryProperty

    @get:Inject abstract val exec: ExecOperations

    @TaskAction
    fun generate() {
        val out = outputDir.get().asFile
        out.deleteRecursively()
        val pkgDir = out.resolve("com/dzshzx/zeta/i18n")
        pkgDir.mkdirs()
        exec.exec {
            workingDir = repoRoot.get().asFile
            environment("CGO_ENABLED", "0")
            commandLine(
                "go",
                "run",
                "./helper/cmd/ktlocales",
                "-root",
                repoRoot.get().asFile.path,
                "-out",
                pkgDir.path,
            )
        }
    }
}

val generateKtLocales =
    tasks.register<GenerateKtLocalesTask>("generateKtLocales") {
        repoRoot.set(rootProject.layout.projectDirectory)
        appLocale.set(layout.projectDirectory.file("src/main/locales/zh-Hans.json"))
        helperLocale.set(helperModule.file("locales/zh-Hans.json"))
        generatorSources.from(
            fileTree(helperModule.dir("cmd/ktlocales")) {
                include("*.go")
                exclude("*_test.go")
            },
            rootGoMod,
        )
        outputDir.set(layout.buildDirectory.dir("generated/source/ktlocales"))
    }

androidComponents {
    onVariants { variant ->
        variant.sources.kotlin?.addGeneratedSourceDirectory(
            generateKtLocales,
            GenerateKtLocalesTask::outputDir,
        )
    }
}

/**
 * 校验全 `app/`（`src/main/kotlin` 与 `src/shared/kotlin`）全部 `@Serializable` 类型与 `KSerializer` 实现均被
 * `app/proguard-rules.pro` 显式 `-keep` 覆盖；缺失任一条覆盖规则即令构建失败，避免正式版 R8 裁剪导致序列化反射崩溃。
 */
@CacheableTask
abstract class VerifyProguardSerializableTask : DefaultTask() {
    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val kotlinSources: ConfigurableFileCollection

    @get:InputFile
    @get:PathSensitive(PathSensitivity.NONE)
    abstract val proguardFile: RegularFileProperty

    @get:OutputFile abstract val reportFile: RegularFileProperty

    private enum class SerializableKind {
        CLASS,
        OBJECT,
        SEALED_OR_INTERFACE,
    }

    private data class SerializableEntry(
        val fqcn: String,
        val kind: SerializableKind,
        val customSerializer: String?,
        val sourcePath: String,
    )

    private data class ProguardKeepRule(
        val directive: String,
        val classPattern: Regex,
        val superInterface: String?,
        val body: String,
    )

    @TaskAction
    fun verify() {
        val rules = parseProguardRules(proguardFile.get().asFile.readText(Charsets.UTF_8))
        val serializables = ArrayList<SerializableEntry>()
        val serializers = LinkedHashMap<String, String>()

        val files = kotlinSources.files.filter { it.isFile && it.extension == "kt" }.sorted()
        for (ktFile in files) {
            scanKotlinFile(ktFile, serializables, serializers)
        }
        if (serializables.isEmpty()) {
            throw GradleException("verifyProguardSerializableRules 未扫描到任何 @Serializable 类型，请检查扫描规则")
        }
        if (serializers.isEmpty()) {
            throw GradleException("verifyProguardSerializableRules 未扫描到任何 KSerializer 实现，请检查扫描规则")
        }

        val failures = ArrayList<String>()
        for (entry in serializables.sortedBy { it.fqcn }) {
            if (entry.customSerializer != null) {
                if (!isSerializerKept(entry.customSerializer, rules)) {
                    failures +=
                        "${entry.fqcn}（${entry.sourcePath}）：自定义序列化器 ${entry.customSerializer} 未被 proguard-rules.pro 覆盖"
                }
                continue
            }
            when (entry.kind) {
                SerializableKind.OBJECT -> {
                    if (!isObjectSerializerKept(entry.fqcn, rules)) {
                        failures +=
                            "${entry.fqcn}（${entry.sourcePath}）：@Serializable object 的 serializer() 入口未被 proguard-rules.pro 覆盖"
                    }
                }
                SerializableKind.SEALED_OR_INTERFACE -> {
                    if (!isCompanionFieldKept(entry.fqcn, rules)) {
                        failures +=
                            "${entry.fqcn}（${entry.sourcePath}）：Companion 字段未被 proguard-rules.pro 覆盖"
                    }
                    if (!isCompanionSerializerKept(entry.fqcn, rules)) {
                        failures +=
                            "${entry.fqcn}（${entry.sourcePath}）：Companion.serializer(...) 未被 proguard-rules.pro 覆盖"
                    }
                }
                SerializableKind.CLASS -> {
                    if (!isGeneratedSerializerKept(entry.fqcn, rules)) {
                        failures +=
                            "${entry.fqcn}（${entry.sourcePath}）：\$\$serializer 未被 proguard-rules.pro 覆盖"
                    }
                    if (!isCompanionFieldKept(entry.fqcn, rules)) {
                        failures +=
                            "${entry.fqcn}（${entry.sourcePath}）：Companion 字段未被 proguard-rules.pro 覆盖"
                    }
                    if (!isCompanionSerializerKept(entry.fqcn, rules)) {
                        failures +=
                            "${entry.fqcn}（${entry.sourcePath}）：Companion.serializer(...) 未被 proguard-rules.pro 覆盖"
                    }
                }
            }
        }
        for ((fqcn, sourcePath) in serializers.toSortedMap()) {
            if (!isSerializerKept(fqcn, rules)) {
                failures += "$fqcn（$sourcePath）：KSerializer 子类未被 proguard-rules.pro 覆盖"
            }
        }
        if (failures.isNotEmpty()) {
            throw GradleException(
                "proguard-rules.pro 缺少以下 @Serializable / KSerializer 保护规则：\n" +
                    failures.joinToString("\n") { "  - $it" },
            )
        }

        val report = reportFile.get().asFile
        report.parentFile.mkdirs()
        report.writeText(
            buildString {
                appendLine("# Verified @Serializable types (${serializables.size})")
                for (entry in serializables.sortedBy { it.fqcn }) {
                    appendLine("${entry.kind.name} ${entry.fqcn}")
                }
                appendLine("# Verified KSerializer implementations (${serializers.size})")
                for (fqcn in serializers.keys.sorted()) {
                    appendLine("KSERIALIZER $fqcn")
                }
            },
            Charsets.UTF_8,
        )
    }

    private fun isGeneratedSerializerKept(fqcn: String, rules: List<ProguardKeepRule>): Boolean =
        rules.any {
            it.directive == "-keep" &&
                it.superInterface == null &&
                it.classPattern.matches("${fqcn}\$\$serializer")
        }

    private fun isCompanionFieldKept(fqcn: String, rules: List<ProguardKeepRule>): Boolean =
        rules.any {
            (it.directive == "-keepclassmembers" || it.directive == "-keep") &&
                it.superInterface == null &&
                it.classPattern.matches(fqcn) &&
                Regex("""\bCompanion\b""").containsMatchIn(it.body)
        }

    private fun isCompanionSerializerKept(fqcn: String, rules: List<ProguardKeepRule>): Boolean =
        rules.any {
            (it.directive == "-keepclasseswithmembers" || it.directive == "-keep") &&
                it.superInterface == null &&
                it.classPattern.matches("${fqcn}\$Companion") &&
                Regex("""kotlinx\.serialization\.KSerializer\s+serializer\s*\(""")
                    .containsMatchIn(it.body)
        }

    private fun isObjectSerializerKept(fqcn: String, rules: List<ProguardKeepRule>): Boolean =
        rules.any {
            (it.directive == "-keepclasseswithmembers" || it.directive == "-keep") &&
                it.superInterface == null &&
                it.classPattern.matches(fqcn) &&
                Regex("""kotlinx\.serialization\.KSerializer\s+serializer\s*\(""")
                    .containsMatchIn(it.body)
        }

    private fun isSerializerKept(fqcn: String, rules: List<ProguardKeepRule>): Boolean = rules.any {
        it.directive == "-keep" &&
            it.classPattern.matches(fqcn) &&
            (it.superInterface == null || it.superInterface == "kotlinx.serialization.KSerializer")
    }

    private fun parseProguardRules(content: String): List<ProguardKeepRule> {
        val cleaned =
            content
                .lineSequence()
                .map { line ->
                    val hash = line.indexOf('#')
                    if (hash >= 0) line.substring(0, hash) else line
                }
                .joinToString("\n")
        val ruleRegex =
            Regex(
                """(-keepclasseswithmembers|-keepclassmembers|-keep)(?:,[A-Za-z0-9_,]+)?\s+(?:public\s+|final\s+|abstract\s+)*(?:class|interface|enum)\s+([^\s{]+)(?:\s+(?:extends|implements)\s+([^\s{]+))?\s*(?:\{([^}]*)\})?""",
            )
        return ruleRegex
            .findAll(cleaned)
            .map { m ->
                ProguardKeepRule(
                    directive = m.groupValues[1],
                    classPattern = proguardPatternToRegex(m.groupValues[2]),
                    superInterface = m.groupValues[3].takeIf { it.isNotEmpty() },
                    body = m.groupValues[4],
                )
            }
            .toList()
    }

    private fun proguardPatternToRegex(pattern: String): Regex {
        val sb = StringBuilder("^")
        var i = 0
        while (i < pattern.length) {
            when {
                pattern.startsWith("**", i) -> {
                    sb.append(".*")
                    i += 2
                }
                pattern[i] == '*' -> {
                    sb.append("[^.]*")
                    i++
                }
                pattern[i] == '?' -> {
                    sb.append("[^.]")
                    i++
                }
                pattern[i] in ".+$^()[]{}|\\" -> {
                    sb.append('\\').append(pattern[i])
                    i++
                }
                else -> {
                    sb.append(pattern[i])
                    i++
                }
            }
        }
        sb.append('$')
        return Regex(sb.toString())
    }

    private data class ScopeFrame(val name: String?, val depth: Int)

    private fun scanKotlinFile(
        file: File,
        serializables: MutableList<SerializableEntry>,
        serializers: MutableMap<String, String>,
    ) {
        val raw = file.readText(Charsets.UTF_8)
        val stripped = stripCommentsAndStrings(raw)
        val pkg =
            Regex("""(?m)^\s*package\s+([A-Za-z0-9_.]+)""").find(stripped)?.groupValues?.get(1)
                ?: ""
        val imports =
            Regex("""(?m)^\s*import\s+([A-Za-z0-9_.]+)(?:\s+as\s+([A-Za-z0-9_]+))?""")
                .findAll(stripped)
                .associate { m ->
                    val fq = m.groupValues[1]
                    val alias = m.groupValues[2].ifEmpty { fq.substringAfterLast('.') }
                    alias to fq
                }

        fun resolveType(name: String): String =
            when {
                '.' in name -> name
                name in imports -> imports.getValue(name)
                pkg.isNotEmpty() -> "$pkg.$name"
                else -> name
            }

        val typeHeaderRegex =
            Regex(
                """(?:^|[\s;{}])((?:@\w+(?:\([^)]*\))?\s*)*)((?:(?:public|private|internal|protected|sealed|data|enum|inner|value|open|abstract|final|companion)\s+)*)(class|interface|object)\b(?:\s+([A-Za-z_][A-Za-z0-9_]*))?""",
            )
        val scopes = ArrayDeque<ScopeFrame>()
        var depth = 0
        var i = 0
        val n = stripped.length
        while (i < n) {
            val ch = stripped[i]
            if (ch == '{') {
                depth++
                i++
                continue
            }
            if (ch == '}') {
                while (scopes.isNotEmpty() && scopes.last().depth >= depth) {
                    scopes.removeLast()
                }
                depth = (depth - 1).coerceAtLeast(0)
                i++
                continue
            }
            val match = typeHeaderRegex.matchAt(stripped, i)
            if (match != null) {
                val annotations = match.groupValues[1]
                val modifiers = match.groupValues[2]
                val keyword = match.groupValues[3]
                val rawName = match.groupValues[4]
                val isCompanion =
                    Regex("""\bcompanion\b""").containsMatchIn(modifiers) && keyword == "object"
                val typeName =
                    when {
                        rawName.isNotEmpty() -> rawName
                        isCompanion -> "Companion"
                        else -> null
                    }
                if (typeName != null) {
                    val enclosing = scopes.mapNotNull { it.name }
                    val localName = (enclosing + typeName).joinToString("$")
                    val fqcn = if (pkg.isNotEmpty()) "$pkg.$localName" else localName

                    // 读取声明头至 `{` 或换行结束前的继承子句（检测 KSerializer 实现）
                    val headerEnd = findDeclarationHeaderEnd(stripped, match.range.last + 1)
                    val headerTail = stripped.substring(match.range.last + 1, headerEnd)
                    val opensBody = headerEnd < n && stripped[headerEnd] == '{'
                    if (opensBody) {
                        scopes.addLast(ScopeFrame(typeName, depth + 1))
                    }

                    val serializableMatch =
                        Regex(
                                """@Serializable(?:\s*\(\s*with\s*=\s*([A-Za-z0-9_.]+)::class\s*\))?""",
                            )
                            .find(annotations)
                    if (serializableMatch != null) {
                        val custom =
                            serializableMatch.groupValues[1]
                                .takeIf { it.isNotEmpty() }
                                ?.let(::resolveType)
                        val kind =
                            when {
                                keyword == "object" -> SerializableKind.OBJECT
                                keyword == "interface" ||
                                    Regex("""\bsealed\b""").containsMatchIn(modifiers) ->
                                    SerializableKind.SEALED_OR_INTERFACE
                                else -> SerializableKind.CLASS
                            }
                        serializables += SerializableEntry(fqcn, kind, custom, file.name)
                    }
                    if (Regex(""":[^={]*\bKSerializer\s*<""").containsMatchIn(headerTail)) {
                        serializers[fqcn] = file.name
                    }
                    i = match.range.last + 1
                    continue
                }
            }
            i++
        }
    }

    private fun findDeclarationHeaderEnd(src: String, start: Int): Int {
        var idx = start
        var paren = 0
        var angle = 0
        while (idx < src.length) {
            when (src[idx]) {
                '(' -> paren++
                ')' -> paren = (paren - 1).coerceAtLeast(0)
                '<' -> angle++
                '>' -> angle = (angle - 1).coerceAtLeast(0)
                '{' -> if (paren == 0 && angle == 0) return idx
                '\n' -> {
                    if (paren == 0 && angle == 0) {
                        // 允许冒号后换行接超类（如 `: \n KSerializer<...>`）
                        val trimmedPrev = src.substring(start, idx).trimEnd()
                        if (!trimmedPrev.endsWith(":") && !trimmedPrev.endsWith(",")) {
                            val nextNonSpace =
                                (idx + 1 until src.length).firstOrNull { !src[it].isWhitespace() }
                            if (nextNonSpace == null || src[nextNonSpace] !in setOf(':', '{')) {
                                return idx
                            }
                        }
                    }
                }
            }
            idx++
        }
        return src.length
    }

    private fun stripCommentsAndStrings(src: String): String {
        val out = StringBuilder(src.length)
        var i = 0
        val n = src.length
        while (i < n) {
            when {
                src.startsWith("//", i) -> {
                    while (i < n && src[i] != '\n') i++
                }
                src.startsWith("/*", i) -> {
                    i += 2
                    var nest = 1
                    while (i < n && nest > 0) {
                        when {
                            src.startsWith("/*", i) -> {
                                nest++
                                i += 2
                            }
                            src.startsWith("*/", i) -> {
                                nest--
                                i += 2
                            }
                            src[i] == '\n' -> {
                                out.append('\n')
                                i++
                            }
                            else -> i++
                        }
                    }
                }
                src.startsWith("\"\"\"", i) -> {
                    out.append(' ')
                    i += 3
                    while (i < n && !src.startsWith("\"\"\"", i)) {
                        if (src[i] == '\n') out.append('\n')
                        i++
                    }
                    i = (i + 3).coerceAtMost(n)
                }
                src[i] == '"' -> {
                    out.append(' ')
                    i++
                    while (i < n && src[i] != '"') {
                        if (src[i] == '\\' && i + 1 < n) i += 2 else i++
                    }
                    i = (i + 1).coerceAtMost(n)
                }
                src[i] == '\'' -> {
                    out.append(' ')
                    i++
                    while (i < n && src[i] != '\'') {
                        if (src[i] == '\\' && i + 1 < n) i += 2 else i++
                    }
                    i = (i + 1).coerceAtMost(n)
                }
                else -> {
                    out.append(src[i])
                    i++
                }
            }
        }
        return out.toString()
    }
}

val verifyProguardSerializableRules =
    tasks.register<VerifyProguardSerializableTask>("verifyProguardSerializableRules") {
        kotlinSources.from(
            fileTree("src/main/kotlin") { include("**/*.kt") },
            fileTree("src/shared/kotlin") { include("**/*.kt") },
            generateKtLocales
                .flatMap { it.outputDir }
                .map { it.asFileTree.matching { include("**/*.kt") } },
        )
        proguardFile.set(layout.projectDirectory.file("proguard-rules.pro"))
        reportFile.set(
            layout.buildDirectory.file("generated/proguard-check/serializable-coverage.txt"),
        )
    }

tasks.named("check") { dependsOn(verifyProguardSerializableRules) }

tasks.withType<Test>().configureEach { dependsOn(verifyProguardSerializableRules) }
