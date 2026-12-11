import { registerPreset } from './engine/registry.mjs'

// 自由叠层封装：预设只声明「主题组合 + 主题缺省值」，
// 不携带任何生成逻辑，具体产物完全由被引用的主题原子负责。
// fresh-empty 已在 engine/registry.mjs 预注册，这里只登记新增两套。

registerPreset({
  name: 'showcase',
  description: '多实体完整演示态：多篇互引笔记、多面文档、收藏夹、PNG 素材与外部访问占位密钥',
  topics: ['knowledge-showcase', 'access-config'],
})

registerPreset({
  name: 'stress-vault',
  description: '大规模知识库压力态：展示数据之上按 --scale 叠加批量笔记与交叉引用',
  topics: ['knowledge-showcase', 'bulk-knowledge'],
})
