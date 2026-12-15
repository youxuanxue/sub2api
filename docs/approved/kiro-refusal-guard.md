---
title: Kiro 内容拒绝保护
status: approved
approved_by: "feng (conversation approval, 2026-12-15, implementation only)"
created: 2026-12-15
---

# Kiro 内容拒绝保护

只限制发生拒绝的 Key 和规范化请求模型对应的 Kiro 候选，不改账号健康、授权、计费或 `protocolrouter.Plan`。

## 调度与计数

Messages、Chat Completions、Responses 选取账号前检查共享 Redis。
命中任一冷却标记即复用 `WithKiroContentFilterBypass`，优先于会话恢复；
混合组只可使用原授权内的其他候选。仅因保护无可选供应时返回 400
`invalid_request_error`，明确暂时限制，不把其他调度错误改为内容拒绝。
Redis 故障沿用原行为并记录异常。

每个入站请求在回退前至多记录一个 Kiro 结果，按完成顺序计算。
仅计成功和 `KiroContentFilteredError`，忽略模型受限、429、5xx、鉴权错误、
本地拦截和其他供应源结果。使用服务端请求 ID 去重，不存提示词。

- Key ID + 模型：最近 60 秒至少 20 次，拒绝占比至少 80%，冷却 300 秒。
  仅首次进入冷却的节点通过现有飞书通道通知，包含 Key ID、模型、拒绝数和总数。
- 上述范围 + 明确会话 ID 的摘要：最近 60 秒连续 3 次拒绝，冷却 300 秒，
  仅记日志。成功清除连续计数。无明确会话则只应用 Key 规则。
- 共享 Redis Lua 原子更新，滚动窗口为 `(now-60s, now]`。冷却中不续期，
  不因迟到成功提前解除；不取消已经发出的请求。

## 验证

在 backend 运行 `go test -tags unit ./internal/repository ./internal/service ./internal/handler -run 'KiroRefusal|KiroContentFilter|KiroSessionRecovery'`。
覆盖三个入口的纯组及混合组、错误分类、Redis 降级、并发告警去重及模拟飞书投递。
