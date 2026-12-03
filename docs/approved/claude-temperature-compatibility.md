---
title: Claude temperature compatibility
status: approved
approved_by: "feng，2026-12-03 会话确认兼容语义并授权实施"
---

# Claude 请求的 temperature 兼容策略

目标是让明确禁止调温的 Claude 路由接受带合法数值 temperature 的请求，按上游默认采样执行。兼容范围为 Chat Completions、Responses 和 Messages。用户在不支持调温的模型上指定 0，将得到默认采样行为。

## 路由决策

| 实际目标 | 出站行为 |
|---|---|
| Anthropic 官方 Messages，最终 anthropic-version 自 2026-10-21 起 | 省略合法的数值 temperature |
| 较早的官方 API，模型属于官方采样锁定清单 | 省略 |
| 较早的官方 API，其他 Claude 型号 | 有效 thinking 开启时省略，关闭时透传 |
| Kiro 的 claude-sonnet-5-5 | 省略，依据为本次 271 对脱敏入站请求的成功对照和本地转换校验 |
| 其他供应端点 | 使用精确端点及模型的已知能力；未知时保留 |

官方模型边界以 Anthropic 的 thinking 文档为准。该页列出 Opus 4.7、4.8、5、5.5，Sonnet 5、5.5，Haiku 5.5，Fable 与 Mythos 5、5.1、5.2，以及 Mythos Preview。采用仓内模型身份归一化处理提供方前缀和日期后缀。官方 API 版本取实际出站头，计入账号覆盖。省略 temperature 只处理入站协议允许的数值，其他字段继续按现有规则校验。

参考： https://platform.claude.com/docs/en/build-with-claude/thinking

## 实现与验收

在 protocolrouter.Plan 按候选的最终模型、端点、协议和有效 thinking 决定有效请求体。执行、转换和发送前校验读取同一份投影；原始请求用于重试及审计。记录独立的调整原因。能保留采样意图的合法候选优先。调用其他供应商时，需以该端点的实测或契约登记能力。

回归验证覆盖三种入站协议、Kiro Chat 成功响应、原始重试体、账号级版本覆盖，以及官方 OAuth 出站构造期间的默认值处理。Kiro 的执行入口与候选排序复用同一份按请求缓存的投影。
