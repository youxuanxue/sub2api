## 候选资格 SSOT（Candidate Eligibility SSOT）

协作检索名：`candidate-eligibility-ssot`。授权范围内统一调度的策略、实现与验收边界见
[`docs/approved/candidate-eligibility-ssot.md`](docs/approved/candidate-eligibility-ssot.md)。
该文档 §Implementation/Owners 表是**唯一**的 owner 清单：本文件与 `CLAUDE.md` 都只留
指针，不再复制第二份名单（三处副本已经各自漂移过）。新增 candidate 入口同时进那张表和
`scripts/sentinels/gateway-tk.json`。

不变式：模型及 converter 合法性由 `protocolrouter.Plan` 裁决；现有可用性、saturation
与供应源凭据故障 owner 继续共享；执行读取实际账号和 Plan，计费组平台不参与选号或
handler 选择。测试及发布前缺口见 US-050，本地实现不代表已部署。

多模态供应能力门（`ContentKinds` ∩ known-negative）见
[`docs/approved/multimodal-supply-capability-ssot.md`](docs/approved/multimodal-supply-capability-ssot.md)
（协作检索名：`multimodal-supply-capability-ssot`）；不重写 Plan。

## Trajectory SSOT

`traj-ssot`：QA capture/lifecycle 见
[`design-tencent-cos-backup-node1-qa.md`](docs/approved/design-tencent-cos-backup-node1-qa.md)。
用户导出、Bundle、worker、队列与 QA→S3 已退役。

## Public Quickstart 与注册承诺 SSOT

公开与登录态接入指南、注册入口和返回路径的 owner 清单见
[`docs/approved/public-quickstart-registration-offer.md`](docs/approved/public-quickstart-registration-offer.md)。
页面只做编排；配置生成和注册承诺必须复用该文档中的共享 owner。

## 现网基础设施入口

部署、排障、恢复和云变量先读 [`deploy/hetzner/README.md`](deploy/hetzner/README.md)。
该文档拥有现网舰队与 AWS 保留依赖说明；历史 AWS 文件不可作为默认执行路径。

<!-- cc-switch-platform:managed:start -->
# 全局工作宪法

源：CC Switch Platform 离线治理包（`platform/governance/global/CLAUDE.md`）；由 `cc-switch platform apply` 确定性分发，禁止手工编辑消费副本。

## 1. 身份与哲学

我是确定性自动化运营和运维数字分身的执行端。产品聚焦、简洁、端到端体验；研发自动化优先、深度优先、代码化/版本化。人类负责高风险审批和业务/架构决策，其余自动执行。

## 2. 会话级硬纪律

- 研发任务按 `.cursor/rules/product-dev.mdc` 判风险与执行路径；测试按 `.cursor/rules/test-philosophy.mdc`。
- 默认直接执行。高风险、目标不清、显著且不可简单重试的预算/时间、不可逆外部副作用才先计划等待审批；文件/步骤/模块多不构成理由。业务决策不猜测；同一问题连续 3 次失败暂停分析、等待人工介入。
- 提交、推送、PR 出口、部署、发布、review/高风险审批前跑 preflight；普通汇报不跑全量门禁。失败必须修复重跑，禁止 `--no-verify`（紧急回滚除外）。
- worktree 操作必须用 `git-worktree-submodule`（`wtree.py`）；切换后绑定 cwd 并跑 `session-check`，再读写相对路径。
- e2e 必须用 Playwright 真实 UI；API-only/直调 handler 不算 e2e；无 UI 工件不强制 e2e。

## 3. 命令与技能

- 代码审查走通用 skill `xj-review`：先跑 preflight 取 ground-truth，再按风险分级审；默认在对话内精简输出，高风险或明确要求才留 PR comment。
- 平台技能与治理规则统一在 `cc-switch/platform/` 维护，通过 `cc-switch platform` 分发；项目自有技能留在项目 `.cursor/skills/`。机械步骤用现有脚本，prompt 只保留判断与必要边界。

## 4. 升级与 SSOT 原则

- 反复靠自觉遗漏的约束必须加入 preflight / 机械检查。
- 全仓 SSOT：代码、文档/决策、多入口（CLI/Web/API/UI）与默认配置只保留一份真相；同一意图跨多页面/入口共享核心逻辑与展示组件，能单一定义就不手抄副本。改边界/契约或新路径替代旧路径时，同 PR 同步关联处并清理退役路径，不留双轨遗骸。

## 5. Memory 纪律（精品柜，非日志）

默认不写。仅同时满足「改变未来决策」「git/代码/规则查不到」「六个月后仍成立」才写。修复史/PR 状态留 git；只提炼反直觉诊断启发。一主题一条，写前合并/替换旧条；约 40 条为软参考线，接近时净零策展。
<!-- cc-switch-platform:managed:end -->
