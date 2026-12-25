# Brus 开发约定

- 修改前阅读 README 和对应架构文档。保持 ai、agent 可脱离数据库运行，桌面仅依赖 client 接口。
- 外部工作放在事务之外。提交新状态时同步记录事件，给每个新增工具明确的恢复策略和权限测试。
- 新存储版本需要迁移与重启测试。不得把令牌、环境变量或模型凭据写入日志。
- 提交前执行 gofmt、make test race build。离线测试无需模型密钥。更新 涉及的协议文档。
- 桌面 UI 改动前先读 `desktop/AGENTS.md` 和 `components/README.md`，一律优先组合 `components/*` 原生组件与 `theme.Colors`/`s.Palette` 令牌；参考截图只对齐信息架构与交互流程，不得在 `desktop/components/` 按截图复刻通用按钮、标签页、搜索框、卡片或写死色值。
