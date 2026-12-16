# Android 安装验签与权限说明

## 安装与验签

- **SSH 直连**：从 [GitHub Releases](https://github.com/dzshzx/Zeta/releases) 或 [Obtainium](https://github.com/ImranR98/Obtainium) 安装 `Zeta-vX.Y.Z.apk` 后直接添加设备，无需 root。
- **本机环境与手机操作**：在 root 管理器授予 root 后按应用内引导初始化；HyperOS 数字助理与超级岛配置见 [数字助理与超级岛](assistant.md)。
- **校验与签名核对**：正式版支持直接覆盖升级，安装前建议核对哈希与 `Signer #1 certificate SHA-256 digest`（应为 `1b89b1ab1d2274b98847c466b19bbf51f9ef997cb08956d9ed4b4caa7fba2403`，与 [signing-certs.txt](../release/signing-certs.txt) 末尾一致）：

```bash
sha256sum -c Zeta-vX.Y.Z.apk.sha256
apksigner verify --print-certs Zeta-vX.Y.Z.apk
```

## 权限用途

| 权限 | 用途 |
|---|---|
| root | 本机 Debian 环境、后台虚拟屏及一键授予其余权限（仅连远程主机时不需要） |
| 无障碍服务 | 手机读屏与点按；经无障碍叠加层绘制顶部胶囊、边缘流光与结果卡片 |
| 通知 | 展示对话进度、等待确认与保活；通知上可直接允许/拒绝确认（HyperOS 配合 LSPosed 上超级岛） |
| 通知使用权 / 通知历史 | 通知触发定时任务；查询已划掉的通知（如验证码） |
| 后台运行 / 精确闹钟 / 自启动 | 息屏保活与定时任务准时触发 |
| 麦克风 / 健康数据（只读） | 按住说话；读取步数、睡眠、心率等汇总 |
| 后台弹出界面（HyperOS） | 从顶部胶囊点击回到 Zeta |
| 网络 | 连远程主机、下载本机环境、检查更新 |
