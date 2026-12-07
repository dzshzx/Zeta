# Debian 磁盘镜像共享与独占锁

目标：让所有进入 Debian 的入口在挂载期间持有磁盘镜像锁，根治维护流程卸载镜像时的竞争窗口，移除卸载等待中的循环停程序权宜做法。

## 进度

- [ ] 进 Debian 入口改为持有磁盘镜像锁，消除维护卸载竞争窗口（见「Debian 磁盘镜像共享与独占锁」）

## Debian 磁盘镜像共享与独占锁

- **现状**：`app/src/main/assets/zeta_image_android.sh` 维护镜像（检查、扩容、转换）时拿 9 号锁，但进 Debian 的入口（Zeta 重连核心、`debian.sh`）看到镜像已挂载就不拿锁、直接复制一份挂载进自己的命名空间，导致停程序与卸载镜像之间有程序挤入、镜像卸不干净。目前权宜做法是在卸载等待时每 250 ms 重新 `stop_debian`，并在镜像仍挂载时阻止 `do_mount` 挂出第二份（`DiskImageMaintainTest` 有并发测试覆盖），但竞争窗口仍在，最坏需等待多次 `stop_debian`。
- **做法**：让所有进 Debian 的入口在挂载期间持有共享锁（`flock -s`）或先检查维护标记，维护流程拿独占锁（`flock -x`），之后卸载等待不再需要循环停程序。
- **验收**：在模拟器上通过 `DiskImageMaintainTest` 及维护与重连并发场景验收，卸载一次完成、不再反复调用 `stop_debian`。
