# 第三方组件

Zeta 本身按 Apache-2.0 授权（[LICENSE](LICENSE)、[NOTICE](NOTICE)），Copyright © 2026 dzshzx。APK 里还带着下面这些第三方组件，各自按它们的许可证分发。
应用里的「设置 › 关于 › 开源许可」列的是同一份，点开一项能看版权行和许可证全文；全文也在
[`app/src/main/assets/licenses/`](app/src/main/assets/licenses/)（Apache-2.0 是构建时从仓根 LICENSE 拷进去的）。

这份文件由单元测试 `ThirdPartyTest` 生成，不手改。依赖或条目变了以后测试会失败，照它的提示把 `app/build/THIRD_PARTY.md` 拷过来。

- 「随包的其他组件」是手写的条目，在 `app/src/main/kotlin/com/dzshzx/zeta/core/about/ThirdParty.kt`。
  测试核对它们和仓里的实际情况一致：仓根 `go.mod`、依赖白名单、`gradle/libs.versions.toml` 里的版本，字体文件里的版权和版本，登记的文件都还在。
- 「依赖库」由 [licensee](https://github.com/cashapp/licensee) 在构建时从运行时依赖生成，打进 APK 的 `assets/licenses/artifacts.json`。
  许可证的允许名单在 `app/build.gradle.kts`，不在名单里或认不出的构建失败；POM 只写了网址的许可证和补上的版权行在 `ThirdParty.kt`。

## 随包的其他组件

### JetBrains Mono NL

| 版本 | 许可证 | 上游 |
|---|---|---|
| 2.304 | OFL-1.1 | https://github.com/JetBrains/JetBrainsMono |

代码、命令和日志用的等宽字体（无连字版的 Regular、Bold），未修改。

    Copyright 2020 The JetBrains Mono NL Project Authors (https://github.com/JetBrains/JetBrainsMonoNL)

文件：

- `app/src/main/res/font/jetbrains_mono_regular.ttf`
- `app/src/main/res/font/jetbrains_mono_bold.ttf`

### KaTeX 字体

| 版本 | 许可证 | 上游 |
|---|---|---|
| 随 RaTeX 0.1.16 | OFL-1.1 | https://github.com/KaTeX/KaTeX |

RaTeX 0.1.16 排版公式所用的字体，随其 AAR 打包进 assets/fonts/（20 个 KaTeX_*.ttf），未修改。

    Copyright (c) 2009-2010, Design Science, Inc. (<www.mathjax.org>)
    Copyright (c) 2014-2018 Khan Academy (<www.khanacademy.org>),
    with Reserved Font Names KaTeX_AMS, KaTeX_Caligraphic, KaTeX_Fraktur, KaTeX_Main, KaTeX_Math, KaTeX_SansSerif, KaTeX_Script, KaTeX_Size1, KaTeX_Size2, KaTeX_Size3, KaTeX_Size4, KaTeX_Typewriter.

### Lucide

| 版本 | 许可证 | 上游 |
|---|---|---|
| 1.77.0 | ISC AND MIT | https://github.com/lucide-icons/lucide |

协同队伍和成员身份的图标（users-round、network、square-pen、telescope、clipboard-check、server、circle-user-round），线宽改成 Zeta 自己的。

    Copyright (c) 2026 Lucide Icons and Contributors
    Copyright (c) 2013-present Cole Bemis

文件：

- `app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/ZetaIcons.kt`

### Mermaid

| 版本 | 许可证 | 上游 |
|---|---|---|
| 13.0.0 | MIT | https://github.com/mermaid-js/mermaid |

离线渲染对话与文档中的 Mermaid 图表

    Copyright (c) 2014 - 2026 Knut Sveidqvist

文件：

- `app/src/main/assets/mermaid/mermaid.min.js`

### RaTeX 原生库里的 Rust 代码

| 版本 | 许可证 | 上游 |
|---|---|---|
| 随 RaTeX 0.1.16 | Apache-2.0 AND MIT AND Unicode-3.0 | https://github.com/erweixin/RaTeX/blob/v0.1.16/Cargo.lock |

RaTeX 的原生库 lib/arm64-v8a/libratex_ffi.so 静态链接的 Rust 标准库和 crate（RaTeX 自己的代码见「RaTeX Android」条目）。

| 部分 | 版本 | 许可证 | 版权行 |
|---|---|---|---|
| Rust 标准库（core、alloc、std，含 hashbrown、gimli、addr2line、miniz_oxide、rustc-demangle） | 1.100.0 | MIT OR Apache-2.0 |  |
| aho-corasick | 1.1.5 | Unlicense OR MIT | Copyright (c) 2015 Andrew Gallant |
| bit-set | 0.8.0 | Apache-2.0 OR MIT |  |
| bit-vec | 0.8.0 | Apache-2.0 OR MIT |  |
| bytes | 1.12.1 | MIT | Copyright (c) 2018 Carl Lerche |
| cesu8 | 1.1.0 | Apache-2.0 OR MIT |  |
| cfg-if | 1.0.5 | MIT OR Apache-2.0 |  |
| combine | 4.6.9 | MIT | Copyright (c) 2015 Markus Westerlind |
| fancy-regex | 0.20.0 | MIT | Copyright 2015 The Fancy Regex Authors. |
| itoa | 1.0.18 | MIT OR Apache-2.0 |  |
| jni | 0.21.1 | MIT OR Apache-2.0 |  |
| jni-sys | 0.3.1, 0.4.1 | MIT OR Apache-2.0 |  |
| log | 0.4.34 | MIT OR Apache-2.0 |  |
| memchr | 2.8.3 | Unlicense OR MIT | Copyright (c) 2015 Andrew Gallant |
| phf | 0.13.1 | MIT | Copyright (c) 2014-2022 Steven Fackler, Yuki Okushi |
| phf_shared | 0.13.1 | MIT | Copyright (c) 2014-2022 Steven Fackler, Yuki Okushi |
| regex | 1.13.1 | MIT OR Apache-2.0 |  |
| regex-automata | 0.4.18 | MIT OR Apache-2.0 |  |
| regex-lite | 0.1.9 | MIT OR Apache-2.0 |  |
| regex-syntax | 0.8.11 | MIT OR Apache-2.0 |  |
| serde | 1.0.229 | MIT OR Apache-2.0 |  |
| serde_core | 1.0.229 | MIT OR Apache-2.0 |  |
| serde_json | 1.0.154 | MIT OR Apache-2.0 |  |
| siphasher | 1.0.4 | MIT OR Apache-2.0 |  |
| thiserror | 1.0.69 | MIT OR Apache-2.0 |  |
| tinyvec | 1.13.3 | Zlib OR Apache-2.0 OR MIT |  |
| unicode-normalization | 0.1.26 | (MIT OR Apache-2.0) AND Unicode-3.0 |  |
| zmij | 1.0.23 | MIT | David Tolnay |

### Go 标准库与运行时

| 版本 | 许可证 | 上游 |
|---|---|---|
| 1.27.5 | BSD-3-Clause | https://go.dev/ |

zeta-helper 是 Go 程序，编译为 linux 的 arm64、amd64 两个版本，打包进 assets/zeta-helper/；共用中枢 zeta-hub 同样是 Go 程序，编译为 android/arm64 版本，打包进 lib/arm64-v8a/libzeta_hub.so。两者都静态链接 Go 标准库和运行时。

    Copyright 2009 The Go Authors.

### github.com/dustin/go-humanize

| 版本 | 许可证 | 上游 |
|---|---|---|
| v1.1.0 | MIT | https://github.com/dustin/go-humanize |

格式化可读大小的辅助库，modernc.org/libc 依赖，静态链接进 assets/zeta-helper/linux-arm64、linux-amd64。

    Copyright (c) 2005-2008  Dustin Sallings <dustin@spy.net>

### github.com/egoist/mygo

| 版本 | 许可证 | 上游 |
|---|---|---|
| v1.0.0-beta.13 | MIT | https://github.com/egoist/mygo |

zeta-helper 只链接其中的多语言包（i18n）和它的文字数据，按客户端的界面语言输出文字，静态链接进 assets/zeta-helper/linux-arm64、linux-amd64。

    Copyright (c) 2026 MyGo contributors

### github.com/google/uuid

| 版本 | 许可证 | 上游 |
|---|---|---|
| v1.6.0 | BSD-3-Clause | https://github.com/google/uuid |

UUID 生成库，modernc.org/libc 依赖，静态链接进 assets/zeta-helper/linux-arm64、linux-amd64。

    Copyright (c) 2009,2014 Google Inc. All rights reserved.

### github.com/klauspost/compress

| 版本 | 许可证 | 上游 |
|---|---|---|
| v1.20.5 | BSD-3-Clause | https://github.com/klauspost/compress |

压缩与解压库，zeta-helper 解压 Codex 的 .jsonl.zst 会话记录时用，静态链接进 assets/zeta-helper/linux-arm64、linux-amd64。

    Copyright (c) 2012 The Go Authors. All rights reserved.
    Copyright (c) 2019 Klaus Post. All rights reserved.

### github.com/pelletier/go-toml/v2

| 版本 | 许可证 | 上游 |
|---|---|---|
| v2.4.3 | MIT | https://github.com/pelletier/go-toml |

TOML 解析与序列化库，zeta-helper 读写 ~/.codex/config.toml 时用，静态链接进 assets/zeta-helper/linux-arm64、linux-amd64。

    Copyright (c) 2021 - 2023 Thomas Pelletier

### github.com/remyoudompheng/bigfft

| 版本 | 许可证 | 上游 |
|---|---|---|
| v0.0.0-20230129092748-24d4a6f8daec | BSD-3-Clause | https://github.com/remyoudompheng/bigfft |

大整数乘法库，modernc.org/sqlite 及其底层库依赖，静态链接进 assets/zeta-helper/linux-arm64、linux-amd64。

    Copyright (c) 2012 The Go Authors. All rights reserved.

### golang.org/x/image

| 版本 | 许可证 | 上游 |
|---|---|---|
| v0.48.0 | BSD-3-Clause | https://go.googlesource.com/image |

Go 团队维护的图像编解码与缩放库，zeta-helper（静态链接进 assets/zeta-helper/linux-arm64、linux-amd64）与 zeta-hub（静态链接进 lib/arm64-v8a/libzeta_hub.so）处理对话图片附件时用（BMP、WebP 与缩放）。

    Copyright 2009 The Go Authors.

### golang.org/x/sys

| 版本 | 许可证 | 上游 |
|---|---|---|
| v0.50.0 | BSD-3-Clause | https://go.googlesource.com/sys |

Go 团队维护的系统调用库，zeta-helper 链接的 SQLite 运行时与文件锁用，静态链接进 assets/zeta-helper/linux-arm64、linux-amd64。

    Copyright 2009 The Go Authors.

### golang.org/x/text

| 版本 | 许可证 | 上游 |
|---|---|---|
| v0.44.0 | BSD-3-Clause | https://go.googlesource.com/text |

Go 团队维护的文字编码库，zeta-helper 读 GB18030 文本时用，静态链接进 assets/zeta-helper/linux-arm64、linux-amd64。

    Copyright 2009 The Go Authors.

### modernc.org/libc

| 版本 | 许可证 | 上游 |
|---|---|---|
| v1.80.1 | BSD-3-Clause | https://gitlab.com/cznic/libc |

纯 Go 的 C 标准库实现，modernc.org/sqlite 依赖，静态链接进 assets/zeta-helper/linux-arm64、linux-amd64。

    Copyright (c) 2017 The Libc Authors. All rights reserved.

### modernc.org/mathutil

| 版本 | 许可证 | 上游 |
|---|---|---|
| v1.7.1 | BSD-3-Clause | https://gitlab.com/cznic/mathutil |

数值与位运算辅助库，modernc.org/sqlite 及其底层库依赖，静态链接进 assets/zeta-helper/linux-arm64、linux-amd64。

    Copyright (c) 2014 The mathutil Authors. All rights reserved.

### modernc.org/memory

| 版本 | 许可证 | 上游 |
|---|---|---|
| v1.12.1 | BSD-3-Clause | https://gitlab.com/cznic/memory |

纯 Go 内存分配器，modernc.org/sqlite 依赖，静态链接进 assets/zeta-helper/linux-arm64、linux-amd64。

    Copyright (c) 2017 The Memory Authors. All rights reserved.
    Copyright (c) 2009 The Go Authors. All rights reserved.
    Copyright (c) 2011, Evan Shaw <edsrzf@gmail.com>

### modernc.org/sqlite

| 版本 | 许可证 | 上游 |
|---|---|---|
| v1.64.0 | BSD-3-Clause | https://gitlab.com/cznic/sqlite |

纯 Go 实现的 SQLite 数据库引擎（不依赖 cgo），zeta-helper 存储与同步用量记录时用，静态链接进 assets/zeta-helper/linux-arm64、linux-amd64。

    Copyright (c) 2017 The Sqlite Authors. All rights reserved.

### github.com/thesyncim/gopus

| 版本 | 许可证 | 上游 |
|---|---|---|
| v0.2.11 | BSD-3-Clause | https://github.com/thesyncim/gopus |

纯 Go 实现的 Opus 编解码与 Ogg 容器库，zeta-hub 上传 DeepSeek 语音识别音频时压成 Ogg Opus，静态链接进 lib/arm64-v8a/libzeta_hub.so。

    Copyright (c) 2026, The gopus Authors

### golang.org/x/crypto

| 版本 | 许可证 | 上游 |
|---|---|---|
| v0.59.0 | BSD-3-Clause | https://go.googlesource.com/crypto |

Go 团队维护的加密库，zeta-hub 用它的 SSH 客户端直连远程主机（密钥交换、主机签名的核对、通道），静态链接进 lib/arm64-v8a/libzeta_hub.so。

    Copyright 2009 The Go Authors.

### golang.org/x/net

| 版本 | 许可证 | 上游 |
|---|---|---|
| v0.63.0 | BSD-3-Clause | https://go.googlesource.com/net |

Go 团队维护的网络库，zeta-hub 用它的 WebSocket 客户端连云端语音识别，静态链接进 lib/arm64-v8a/libzeta_hub.so。

    Copyright 2009 The Go Authors.

## 依赖库

| 组件 | 版本 | 许可证 | 构件 | 上游 |
|---|---|---|---|---|
| Activity | 1.13.0 | Apache-2.0 | `androidx.activity:activity` | https://cs.android.com/androidx/platform/frameworks/support |
| Activity Compose | 1.13.0 | Apache-2.0 | `androidx.activity:activity-compose` | https://cs.android.com/androidx/platform/frameworks/support |
| Activity Kotlin Extensions | 1.13.0 | Apache-2.0 | `androidx.activity:activity-ktx` | https://cs.android.com/androidx/platform/frameworks/support |
| Android App Startup Runtime | 1.1.1 | Apache-2.0 | `androidx.startup:startup-runtime` | https://cs.android.com/androidx/platform/frameworks/support |
| Android Arch-Common | 2.2.0 | Apache-2.0 | `androidx.arch.core:core-common` | https://cs.android.com/androidx/platform/frameworks/support |
| Android Arch-Runtime | 2.2.0 | Apache-2.0 | `androidx.arch.core:core-runtime` | https://cs.android.com/androidx/platform/frameworks/support |
| Android Graphics Path | 1.1.0 | Apache-2.0 | `androidx.graphics:graphics-path` | https://cs.android.com/androidx/platform/frameworks/support |
| Android Support Library Interpolators | 1.0.0 | Apache-2.0 | `androidx.interpolator:interpolator` | http://source.android.com |
| Android Tracing | 1.2.0 | Apache-2.0 | `androidx.tracing:tracing` | https://cs.android.com/androidx/platform/frameworks/support |
| AndroidSVG | 1.4 | Apache-2.0 | `com.caverock:androidsvg-aar` | https://github.com/BigBadaboom/androidsvg |
| AndroidX Autofill | 1.0.0 | Apache-2.0 | `androidx.autofill:autofill` | http://source.android.com |
| AndroidX Futures | 1.1.0 | Apache-2.0 | `androidx.concurrent:concurrent-futures` | http://source.android.com |
| androidx.core:core-viewtree | 1.0.0 | Apache-2.0 | `androidx.core:core-viewtree` | https://cs.android.com/androidx/platform/frameworks/support |
| androidx.customview:poolingcontainer | 1.0.0 | Apache-2.0 | `androidx.customview:customview-poolingcontainer` | https://cs.android.com/androidx/platform/frameworks/support |
| Annotation | 1.10.0 | Apache-2.0 | `androidx.annotation:annotation`<br>`androidx.annotation:annotation-jvm` | https://cs.android.com/androidx/platform/frameworks/support |
| Checker Qual | 3.33.0 | MIT | `org.checkerframework:checker-qual` | https://github.com/typetools/checker-framework.git |
| collections | 1.6.0 | Apache-2.0 | `androidx.collection:collection`<br>`androidx.collection:collection-jvm` | https://cs.android.com/androidx/platform/frameworks/support |
| Collections Kotlin Extensions | 1.6.0 | Apache-2.0 | `androidx.collection:collection-ktx` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Animation | 1.13.0 | Apache-2.0 | `androidx.compose.animation:animation`<br>`androidx.compose.animation:animation-android`<br>`org.jetbrains.compose.animation:animation`<br>`org.jetbrains.compose.animation:animation-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Animation Core | 1.13.0 | Apache-2.0 | `androidx.compose.animation:animation-core`<br>`androidx.compose.animation:animation-core-android`<br>`org.jetbrains.compose.animation:animation-core`<br>`org.jetbrains.compose.animation:animation-core-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Foundation | 1.13.0 | Apache-2.0 | `androidx.compose.foundation:foundation`<br>`androidx.compose.foundation:foundation-android`<br>`org.jetbrains.compose.foundation:foundation`<br>`org.jetbrains.compose.foundation:foundation-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Geometry | 1.13.0 | Apache-2.0 | `androidx.compose.ui:ui-geometry`<br>`androidx.compose.ui:ui-geometry-android`<br>`org.jetbrains.compose.ui:ui-geometry`<br>`org.jetbrains.compose.ui:ui-geometry-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Graphics | 1.13.0 | Apache-2.0 | `androidx.compose.ui:ui-graphics`<br>`androidx.compose.ui:ui-graphics-android`<br>`org.jetbrains.compose.ui:ui-graphics`<br>`org.jetbrains.compose.ui:ui-graphics-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Layouts | 1.13.0 | Apache-2.0 | `androidx.compose.foundation:foundation-layout`<br>`androidx.compose.foundation:foundation-layout-android`<br>`org.jetbrains.compose.foundation:foundation-layout`<br>`org.jetbrains.compose.foundation:foundation-layout-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Material 3 Window Size Class | 1.13.0 | Apache-2.0 | `org.jetbrains.compose.material3:material3-window-size-class`<br>`org.jetbrains.compose.material3:material3-window-size-class-android` | https://github.com/JetBrains/compose-multiplatform |
| Compose Material 3 Window Size Class | 1.5.0 | Apache-2.0 | `androidx.compose.material3:material3-window-size-class`<br>`androidx.compose.material3:material3-window-size-class-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Runtime | 1.13.0 | Apache-2.0 | `androidx.compose.runtime:runtime`<br>`androidx.compose.runtime:runtime-android`<br>`org.jetbrains.compose.runtime:runtime`<br>`org.jetbrains.compose.runtime:runtime-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Runtime Annotation | 1.13.0 | Apache-2.0 | `androidx.compose.runtime:runtime-annotation`<br>`androidx.compose.runtime:runtime-annotation-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Runtime Retain | 1.13.0 | Apache-2.0 | `androidx.compose.runtime:runtime-retain`<br>`androidx.compose.runtime:runtime-retain-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Saveable | 1.13.0 | Apache-2.0 | `androidx.compose.runtime:runtime-saveable`<br>`androidx.compose.runtime:runtime-saveable-android`<br>`org.jetbrains.compose.runtime:runtime-saveable`<br>`org.jetbrains.compose.runtime:runtime-saveable-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose UI | 1.13.0 | Apache-2.0 | `androidx.compose.ui:ui`<br>`androidx.compose.ui:ui-android`<br>`org.jetbrains.compose.ui:ui`<br>`org.jetbrains.compose.ui:ui-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose UI Text | 1.13.0 | Apache-2.0 | `androidx.compose.ui:ui-text`<br>`androidx.compose.ui:ui-text-android`<br>`org.jetbrains.compose.ui:ui-text`<br>`org.jetbrains.compose.ui:ui-text-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Unit | 1.13.0 | Apache-2.0 | `androidx.compose.ui:ui-unit`<br>`androidx.compose.ui:ui-unit-android`<br>`org.jetbrains.compose.ui:ui-unit`<br>`org.jetbrains.compose.ui:ui-unit-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Compose Util | 1.13.0 | Apache-2.0 | `androidx.compose.ui:ui-util`<br>`androidx.compose.ui:ui-util-android`<br>`org.jetbrains.compose.ui:ui-util`<br>`org.jetbrains.compose.ui:ui-util-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Core | 1.19.0 | Apache-2.0 | `androidx.core:core` | https://cs.android.com/androidx/platform/frameworks/support |
| Core Kotlin Extensions | 1.19.0 | Apache-2.0 | `androidx.core:core-ktx` | https://cs.android.com/androidx/platform/frameworks/support |
| Emoji2 | 1.7.0 | Apache-2.0 | `androidx.emoji2:emoji2` | https://cs.android.com/androidx/platform/frameworks/support |
| error-prone annotations | 2.18.0 | Apache-2.0 | `com.google.errorprone:error_prone_annotations` | https://github.com/google/error-prone |
| Experimental annotation | 1.4.1 | Apache-2.0 | `androidx.annotation:annotation-experimental` | https://cs.android.com/androidx/platform/frameworks/support |
| FindBugs-jsr305 | 3.0.2 | Apache-2.0 | `com.google.code.findbugs:jsr305` | https://code.google.com/p/jsr-305/ |
| Graphics Shapes | 1.1.0 | Apache-2.0 | `androidx.graphics:graphics-shapes`<br>`androidx.graphics:graphics-shapes-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Guava InternalFutureFailureAccess and InternalFutures | 1.0.1 | Apache-2.0 | `com.google.guava:failureaccess` | https://github.com/google/guava |
| Guava ListenableFuture only | 9999.0-empty-to-avoid-conflict-with-guava | Apache-2.0 | `com.google.guava:listenablefuture` | https://github.com/google/guava |
| Guava: Google Core Libraries for Java | 32.0.0-jre | Apache-2.0 | `com.google.guava:guava` | https://github.com/google/guava |
| Health Connect Client | 1.1.0 | Apache-2.0 | `androidx.health.connect:connect-client` | https://cs.android.com/androidx/platform/frameworks/support |
| Health Connect Client External Protobuf | 1.1.0 | BSD-3-Clause | `androidx.health.connect:connect-client-external-protobuf` | https://cs.android.com/androidx/platform/frameworks/support |
| Health Connect Client Proto | 1.1.0 | Apache-2.0 | `androidx.health.connect:connect-client-proto` | https://cs.android.com/androidx/platform/frameworks/support |
| J2ObjC Annotations | 2.8 | Apache-2.0 | `com.google.j2objc:j2objc-annotations` | https://github.com/google/j2objc |
| JetBrains Java Annotations | 23.0.0 | Apache-2.0 | `org.jetbrains:annotations` | https://github.com/JetBrains/java-annotations |
| JSpecify annotations | 1.0.0 | Apache-2.0 | `org.jspecify:jspecify` | https://github.com/jspecify/jspecify/ |
| Kotlin Stdlib | 2.5.0 | Apache-2.0 | `org.jetbrains.kotlin:kotlin-stdlib` | https://github.com/JetBrains/kotlin |
| kotlinx-coroutines-android | 1.11.0 | Apache-2.0 | `org.jetbrains.kotlinx:kotlinx-coroutines-android` | https://github.com/Kotlin/kotlinx.coroutines |
| kotlinx-coroutines-core | 1.11.0 | Apache-2.0 | `org.jetbrains.kotlinx:kotlinx-coroutines-core`<br>`org.jetbrains.kotlinx:kotlinx-coroutines-core-jvm` | https://github.com/Kotlin/kotlinx.coroutines |
| kotlinx-coroutines-guava | 1.11.0 | Apache-2.0 | `org.jetbrains.kotlinx:kotlinx-coroutines-guava` | https://github.com/Kotlin/kotlinx.coroutines |
| kotlinx-serialization-core | 1.13.0 | Apache-2.0 | `org.jetbrains.kotlinx:kotlinx-serialization-core`<br>`org.jetbrains.kotlinx:kotlinx-serialization-core-jvm` | https://github.com/Kotlin/kotlinx.serialization |
| kotlinx-serialization-json | 1.13.0 | Apache-2.0 | `org.jetbrains.kotlinx:kotlinx-serialization-json`<br>`org.jetbrains.kotlinx:kotlinx-serialization-json-jvm` | https://github.com/Kotlin/kotlinx.serialization |
| Lifecycle Kotlin Extensions | 2.11.1 | Apache-2.0 | `androidx.lifecycle:lifecycle-runtime-ktx`<br>`androidx.lifecycle:lifecycle-runtime-ktx-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Lifecycle LiveData Core | 2.11.1 | Apache-2.0 | `androidx.lifecycle:lifecycle-livedata-core` | https://cs.android.com/androidx/platform/frameworks/support |
| Lifecycle Process | 2.11.1 | Apache-2.0 | `androidx.lifecycle:lifecycle-process` | https://cs.android.com/androidx/platform/frameworks/support |
| Lifecycle Runtime | 2.11.0 | Apache-2.0 | `org.jetbrains.androidx.lifecycle:lifecycle-runtime`<br>`org.jetbrains.androidx.lifecycle:lifecycle-runtime-android` | https://github.com/JetBrains/compose-multiplatform |
| Lifecycle Runtime | 2.11.1 | Apache-2.0 | `androidx.lifecycle:lifecycle-runtime`<br>`androidx.lifecycle:lifecycle-runtime-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Lifecycle Runtime Compose | 2.11.0 | Apache-2.0 | `org.jetbrains.androidx.lifecycle:lifecycle-runtime-compose`<br>`org.jetbrains.androidx.lifecycle:lifecycle-runtime-compose-android` | https://github.com/JetBrains/compose-multiplatform |
| Lifecycle Runtime Compose | 2.11.1 | Apache-2.0 | `androidx.lifecycle:lifecycle-runtime-compose`<br>`androidx.lifecycle:lifecycle-runtime-compose-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Lifecycle ViewModel | 2.11.1 | Apache-2.0 | `androidx.lifecycle:lifecycle-viewmodel`<br>`androidx.lifecycle:lifecycle-viewmodel-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Lifecycle ViewModel Compose | 2.11.1 | Apache-2.0 | `androidx.lifecycle:lifecycle-viewmodel-compose`<br>`androidx.lifecycle:lifecycle-viewmodel-compose-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Lifecycle ViewModel Kotlin Extensions | 2.11.1 | Apache-2.0 | `androidx.lifecycle:lifecycle-viewmodel-ktx` | https://cs.android.com/androidx/platform/frameworks/support |
| Lifecycle ViewModel with SavedState | 2.11.1 | Apache-2.0 | `androidx.lifecycle:lifecycle-viewmodel-savedstate`<br>`androidx.lifecycle:lifecycle-viewmodel-savedstate-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Lifecycle-Common | 2.11.0 | Apache-2.0 | `org.jetbrains.androidx.lifecycle:lifecycle-common`<br>`org.jetbrains.androidx.lifecycle:lifecycle-common-jvm` | https://github.com/JetBrains/compose-multiplatform |
| Lifecycle-Common | 2.11.1 | Apache-2.0 | `androidx.lifecycle:lifecycle-common`<br>`androidx.lifecycle:lifecycle-common-jvm` | https://cs.android.com/androidx/platform/frameworks/support |
| markdown | 0.7.18 | Apache-2.0 | `org.jetbrains:markdown`<br>`org.jetbrains:markdown-jvm` | https://github.com/JetBrains/markdown |
| MaterialKolor | 6.1.0 | Apache-2.0 OR MIT | `com.materialkolor:material-color-utilities`<br>`com.materialkolor:material-color-utilities-android` | https://github.com/jordond/materialkolor |
| Miuix | 0.9.5-rc06 | Apache-2.0 | `top.yukonga.miuix.kmp:miuix-blur`<br>`top.yukonga.miuix.kmp:miuix-blur-android`<br>`top.yukonga.miuix.kmp:miuix-core`<br>`top.yukonga.miuix.kmp:miuix-core-android`<br>`top.yukonga.miuix.kmp:miuix-glass-android`<br>`top.yukonga.miuix.kmp:miuix-icons-symbol`<br>`top.yukonga.miuix.kmp:miuix-icons-symbol-android`<br>`top.yukonga.miuix.kmp:miuix-material`<br>`top.yukonga.miuix.kmp:miuix-material-android`<br>`top.yukonga.miuix.kmp:miuix-preference-android`<br>`top.yukonga.miuix.kmp:miuix-squircle`<br>`top.yukonga.miuix.kmp:miuix-squircle-android`<br>`top.yukonga.miuix.kmp:miuix-ui`<br>`top.yukonga.miuix.kmp:miuix-ui-android` | https://github.com/compose-miuix-ui/miuix |
| Navigation Event | 1.2.0 | Apache-2.0 | `androidx.navigationevent:navigationevent`<br>`androidx.navigationevent:navigationevent-android` | https://cs.android.com/androidx/platform/frameworks/support |
| NavigationEvent Compose | 1.2.0 | Apache-2.0 | `androidx.navigationevent:navigationevent-compose`<br>`androidx.navigationevent:navigationevent-compose-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Poko Annotations | 0.23.2 | Apache-2.0 | `dev.drewhamilton.poko:poko-annotations`<br>`dev.drewhamilton.poko:poko-annotations-jvm` | https://github.com/drewhamilton/Poko/tree/main |
| Profile Installer | 1.4.0 | Apache-2.0 | `androidx.profileinstaller:profileinstaller` | https://cs.android.com/androidx/platform/frameworks/support |
| RaTeX Android | 0.1.16 | MIT | `io.github.erweixin:ratex-android` | https://github.com/erweixin/RaTeX |
| Saved State | 1.3.6 | Apache-2.0 | `org.jetbrains.androidx.savedstate:savedstate` | https://github.com/JetBrains/compose-jb |
| Saved State | 1.5.0 | Apache-2.0 | `androidx.savedstate:savedstate`<br>`androidx.savedstate:savedstate-android` | https://cs.android.com/androidx/platform/frameworks/support |
| Saved State Compose | 1.3.6 | Apache-2.0 | `org.jetbrains.androidx.savedstate:savedstate-compose` | https://github.com/JetBrains/compose-jb |
| Saved State Compose | 1.5.0 | Apache-2.0 | `androidx.savedstate:savedstate-compose`<br>`androidx.savedstate:savedstate-compose-android` | https://cs.android.com/androidx/platform/frameworks/support |
| SavedState Kotlin Extensions | 1.5.0 | Apache-2.0 | `androidx.savedstate:savedstate-ktx` | https://cs.android.com/androidx/platform/frameworks/support |
| VersionedParcelable | 1.1.1 | Apache-2.0 | `androidx.versionedparcelable:versionedparcelable` | http://source.android.com |
| Webkit | 1.18.0 | Apache-2.0 | `androidx.webkit:webkit` | https://cs.android.com/androidx/platform/frameworks/support |
| WindowManager | 1.5.0 | Apache-2.0 | `androidx.window:window` | https://cs.android.com/androidx/platform/frameworks/support |
| WindowManager Core | 1.5.0 | Apache-2.0 | `androidx.window:window-core`<br>`androidx.window:window-core-android` | https://cs.android.com/androidx/platform/frameworks/support |

MIT、BSD、ISC 要求随包附上的版权行：

- Checker Qual：Copyright 2004-present by the Checker Framework developers
- Health Connect Client External Protobuf：Copyright 2008 Google Inc.
- MaterialKolor：Copyright (c) 2025 Jordon de Hoog
- RaTeX Android：Copyright (c) erweixin
