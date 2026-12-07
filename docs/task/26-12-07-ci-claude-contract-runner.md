# 每日上游 claude 契约测试托管 runner 评估

目标：评估将 `.github/workflows/ci.yml` 中安装上游 `claude` 的每日契约测试迁至 GitHub 托管 runner 的可行性与耗时。

## 进度

- [ ] 评估每日上游 `claude` 契约测试迁至 GitHub 托管 runner 的可行性与耗时（见「每日上游 claude 契约测试托管评估」）

## 每日上游 claude 契约测试托管评估

- **现状**：`.github/workflows/ci.yml` 刻意每日安装 `latest` 版 Claude Code 以捕捉上游协议变化，目前在自托管 runner 上直接执行未校验哈希的 `https://claude.ai/install.sh`。
- **做法**：核实拆出独立 `ubuntu-latest` 托管 job（或整体迁至托管 runner）跑每日契约测试的可行性、鉴权/网络条件与耗时，向维护者汇报结果后由其决定是否迁移及具体改法。
- **验收**：形成可行性与耗时评估结论；若决定迁移，CI 定时任务在托管 runner 上正常通过。
