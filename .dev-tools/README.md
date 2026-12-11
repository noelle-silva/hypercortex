> 归属：[仓库总入口](../README.md)

# .dev-tools：开发工具与分支适配器

本目录存放仓库级长期开发工具与分支适配器配置，与产品源码分离。

## 现有内容

- `adapter.toml`（契约 4）：供 `eucli-cf` 在开分支时读取，按模板 `launch/launch.example.json` 渲染生成当前分支专用的 `launch/launch.local.json`（不进 Git）。配置项语义见 [launch/README.md](../launch/README.md)。
- [eucli-testdata](eucli-testdata/README.md)：纯 Node ESM 零第三方依赖的 `hypercortex` 测试数据生成器，产出仓库池、多面笔记、收藏夹、附件、回收站与外部访问配置的可复现数据目录。
- [general-verification-tools](general-verification-tools/README.md)：跨项目复用的长期验证原子（静态检查、密钥扫描、界面验收与测试数据端到端验收）。

<!-- edm-dep: .dev-tools/adapter.toml @ a8319309bf42 -->
