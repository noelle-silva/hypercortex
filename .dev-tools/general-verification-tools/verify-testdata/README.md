> 归属：[长期验证原子](../README.md)

# verify-testdata：测试数据生成器端到端验收

以真实 `eucli-inst` 隔离实例与真实编译的 `backend-go` 侧车，闭环验收 `eucli-testdata` 生成器产物；并用冻结异常样本反证侧车的启动期失败语义与生成器的安全回收能力。

## 用法

```powershell
node .dev-tools/general-verification-tools/verify-testdata/run.mjs
```

- 侧车现场编译到系统临时目录，绝不污染源码树；
- 所有租约、实例与临时目录都在 `finally` 中可靠回收；
- 退出码：全部通过 `0`，任一检查失败 `1`。

## 场景 A：托管租约全链路验收

1. `eucli-inst lease acquire --repo <仓库根> --name <租约名> --var backend_exe=<侧车>` 申请命名租约；
2. 向 `dirs.data` 灌入 `--preset showcase`，再以 `--append --topics custom-inject` 追加标记笔记、收藏夹与仓库名称；
3. `eucli-inst up` 拉起真实 `dev-web` 轻量托管实例（真实 Go 侧车 + Vite）；
4. 读取开发桥接端点并经真实 WebSocket RPC 核验：
   - `hypercortex.repos.list` / `hypercortex.repos.activate`：仓库名称与注入标记一致；
   - `hypercortex.notes.loadIndex`：展示笔记与注入笔记全部可读；
   - `hypercortex.favorites.tryLoad`：展示收藏夹与注入收藏夹共存；
   - `hypercortex.refs.loadIndex` / `hypercortex.search.query`：引用与搜索索引有效；
   - `hypercortex.assets.list` / `hypercortex.assets.readDataUrl`：素材清单可读，data URL 解码后与生成目录 PNG 逐字节一致（`89 50 4E 47 0D 0A 1A 0A` 魔数）；
   - `hypercortex.access.load`：读出确定性占位密钥，配置端口为 `0`；
   - `hypercortex.trash.list`：展示生成的回收站记录可读；
5. `eucli-inst down` 返回 `protectReport.clean === true`；
6. `eucli-inst lease release` 后 `eucli-inst ls --json` 不再包含该租约。

## 场景 B：冻结异常反证与安全回收

1. 生成 `corrupt-and-legacy` 全部变体；
2. 用真实侧车启动 `future-version`：必须以非零退出码显式失败，`stderr` 报出「数据目录版本 999 高于当前程序支持版本」；
3. 用真实侧车启动 `corrupt-migrations`：必须显式报错，且启动前后 `_migrations.json` 的损坏字节逐字节一致（不被静默覆盖）；
4. `eucli-testdata clean --json` 回收生成目录并断言 `removed === true`；
5. 对非生成器普通目录执行 `clean` 必须被拒绝，目录内普通文件保持不变。

## 单测

`run.test.mjs` 以 `node:test` 覆盖 `run.mjs` 导出的纯函数：JSON 输出解析、仓库 / 笔记索引 / 收藏夹 / 引用 / 搜索 / 附件 / 访问配置 / 回收站载荷断言、PNG 魔数与 data URL 回环、冻结样本反证文案，以及租约残留判定。

```powershell
node --test ".dev-tools/general-verification-tools/verify-testdata/**/*.test.mjs"
```
