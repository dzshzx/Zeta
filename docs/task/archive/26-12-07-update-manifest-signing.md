# 自更新清单 Ed25519 数字签名与下载源收紧

目标：为 Windows 与 Android 自更新清单 `update.json` 补齐 Ed25519 数字签名校验，并将两端安装包下载地址统一收紧至官方 GitHub Release 下载前缀。

## 进度

- [x] Windows 与 Android 自更新清单增加数字签名并收紧正式包下载源（见「自更新清单数字签名与下载源收紧」）

维护者定的三项：保留 gh-proxy 回退（清单验过签，从哪取都一样）；只有桌面版验签（手机版装前核对 APK 签名证书，已挡住被换的包）；MSI 代码签名到正式对外推广时再做。所以下载地址不另收紧，签名已经覆盖。做法与换钥匙见 `docs/release.md`「更新清单的签名」。

## 自更新清单数字签名与下载源收紧

- **现状**：`windows/internal/update/fetch.go` 在直连 GitHub 失败后会自动回退到 `https://gh-proxy.com/` 拉取 `update.json` 与 MSI，`windows/internal/update/manifest.go` 不校验清单签名且 `msiUrl` 仅校验 `^https?://`，MSI 本身无代码签名；若第三方代理被劫持或网络层诱导回退，攻击者可替换清单与安装包并在用户点击更新后执行恶意 MSI。Android 的 `app/src/main/kotlin/com/dzshzx/zeta/core/update/UpdateManifest.kt` 校验安装包 `url` 时同样允许 `http://`（用于本地测试覆盖）。
- **做法**：
  - 开工前先由维护者确认三项：验签落地前是否保留 `gh-proxy.com` 回退、是否与 Android 共用验签机制、以及是否评估 MSI 代码签名。
  - 在 `.github/workflows/release.yml` 的 `sign` 任务中用独立 Ed25519 私钥对 `update.json` 签名，桌面端（及按确认结果包含 Android）内置公钥验签。
  - 两端校验清单内安装包下载地址（`url`、`msiUrl`）时统一收紧为 `https://github.com/dzshzx/Zeta/releases/download/`（仅在测试覆盖开关下放行 `http://`，正式版清单地址继续固定为 `LatestURL` / `LATEST_URL`）。
- **验收**：单元测试覆盖有效签名通过、篡改清单/伪造签名拒绝、非官方下载源拒绝以及测试开关放行；发版流程生成的 `update.json` 签名校验通过。
