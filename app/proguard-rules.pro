# 正式版（release）的 R8 规则。清单里的组件、native 方法和各依赖自带的规则由 AGP 处理，这里只登记 R8 从代码里找不到的入口：
# 运行时按类名找的类。新增这类入口（app_process 起的辅助进程、按配置字符串反射的库）时在这里加。

# 只去掉用不到的代码，不改类名和方法名：崩溃堆栈、上报诊断的异常类名照原样可读，不用留每个版本的 mapping。
# 改名只能再省约 0.6 MB（13.5 → 12.9 MB）
-dontobfuscate
-keepattributes SourceFile,LineNumberTable

# root 辅助进程（VdHelper、ProviderHelper 等）：经 su 用 app_process 按类名起（DeviceShell.appProcessCommand），没有代码调它们的 main
-keepclasseswithmembers class com.dzshzx.zeta.** {
    public static void main(java.lang.String[]);
}

# LSPosed 按 resources/META-INF/xposed/java_init.list 里的类名加载模块
-keep class com.dzshzx.zeta.xposed.ZetaModule { <init>(); }

# 全应用 @Serializable 类（含 core/** 与 ui/** 中的协议模型、持久化 DTO、Compose 状态快照）及全部 KSerializer 子类：
# 保留伴生对象、$$serializer、object/sealed 类型的 serializer() 入口与自定义序列化器，避免 R8 裁掉反射与泛型序列化入口
-keep,includedescriptorclasses class com.dzshzx.zeta.**$$serializer { *; }
-keepclassmembers class com.dzshzx.zeta.** {
    *** Companion;
}
-keepclasseswithmembers class com.dzshzx.zeta.**$Companion {
    kotlinx.serialization.KSerializer serializer(...);
}
-keepclasseswithmembers class com.dzshzx.zeta.** {
    kotlinx.serialization.KSerializer serializer(...);
}
-keep,includedescriptorclasses class com.dzshzx.zeta.** implements kotlinx.serialization.KSerializer { *; }

# Shizuku 官方 AIDL 接口与 Parcelable 容器（moe.shizuku.* 独立包名，供跨进程反序列化与 Binder 调用）
-keep class moe.shizuku.api.BinderContainer { *; }
-keep class moe.shizuku.server.** { *; }
