---
title: Kimi Chat 缓存写入计量
status: approved
approved_by: "产品负责人，2026-12-07 会话确认；2026-12-09 确认默认 TTL=5m 与 Msh 写入响应头；2026-12-09 确认结算挂在 Chat 结算路径（含协议转换）"
---

# Kimi Chat 缓存写入计量

## 接口与结算

范围为 cn-prod 已校准供应线路上的 kimi-k3.1-pro 和 kimi-k3。结算挂在 **Chat Completions 结算路径**（含 `/v1/chat/completions` 原生，以及 `/v1/messages`、`/v1/responses` 经协议转换落到同一 Chat 结算的路径）；不以客户入口协议名为边界。上游逐字段实测优先，显式数字 0 也算实测。Chat 形响应沿用 `usage.prompt_tokens_details.cached_tokens` 和 `cache_write_tokens`；经转换的 Messages / Responses 响应把同一写量映射到对应协议的缓存创建字段。流式在网关侧结算后交付（上游强制 include_usage，不依赖客户端 stream_options.include_usage）。来源仅进 ops log。日志以请求 ID 关联模型、线路、读写 token、估算版本及输入总量。

输入总量包含读写。对估算结算，普通输入 = 输入总量 − 缓存读 − 缓存写，同一 token 只进入一个计价桶。沿用客户原有倍率。Moonshot 官方人民币每百万 token 写价分别为 kimi-k3.1-pro 5m ¥13、1h ¥26，kimi-k3 5m ¥20、1h ¥40。省略 TTL、空字符串和 null 时默认按 **5m**（与 Moonshot 官方一致）。价目来源 https://platform.kimi.com/docs/pricing/chat 。失败、缺失输入量及超出校准范围的样本应保留原始计量。单独估算写量的逻辑必须与共享的全零 usage 兜底保持单次结算。

## 校准与验收

2026-12-07 在 cn-prod 同一供应账号分别为两个模型发起 5 组新系统前缀，每组 3 次、改变用户后缀。固定前缀长度为 300、900、1100、1650、2500 个单词。两款模型每组首轮实测读为 0，两次重复读分别为 256、768、1024、1536、2304。30 次直连均返回 200，只有实测 cache read。重复命中可用于验证之前可复用的前缀估算，上游实际物理写入量仍未知。

客户历史样本 #3 第 1–3 步实测读为 0、1024、1024；#4 第 9–11 步均实测读 1024。冷写验收需使用全新前缀。#3 第 4 步的 30m 处理、#4 的 5m/1h 切档与 explicit 只读、#5 的非法参数验证属于独立契约。#4 第 11 步关闭 usage 时应检查流的正常终止和服务端结算。#5 第 5–8 步回放均为冷读，第 9 步实测读 1024，推断只适用于原请求。组合断言随对应的原子断言调整。

追加 24 次长后缀对照，每轮更换约 610 词用户消息，两模型在 80、205、460、1100 词固定前缀时，重复确认的命中量均为 0、0、256、1024。460 词组总输入已超过 1100；按总输入向下取整会高估至少 768。候选算法仅对可识别前缀估 token，按 256 向下对齐，并从可复用量中减去实测读，下限为零。本次词表为短英文词，尚需针对实际 tokenizer、较长工具定义及多轮历史验证。

## 客户对账与验收

在已校准的 Kimi Chat 结算路径上，普通 JSON 和 SSE 最终 usage 使用同一组计量字段。Chat 客户读取 `prompt_tokens_details.cache_write_tokens` 和 `cached_tokens`；Messages / Responses 客户读取各自协议映射后的缓存读写字段，与计费侧 `CacheCreation*` 桶一致。用户用量 CSV 提供请求 ID、缓存读写量、5m/1h 写量和实扣。供应侧提供独立模板计数时透传 `prompt_tokens_details.template_cached_tokens`，未提供时省略。缺少写量计量依据时也保留字段缺失。

流式与非流式均返回两档写入响应头（请求 TTL 分桶，非供应侧物理锁定档）：

- `Msh-Usage-Cache-Write-Tokens-5m`
- `Msh-Usage-Cache-Write-Tokens-1h`

本次请求 TTL 为 `5m`（含默认）时写量进入 5m 头、1h 头为 0；TTL 为 `1h` 时相反；无写入时两头均为 0。两头在 WriteHeader 前落定，不依赖客户端 `stream_options.include_usage`。流式路径在 usage 结算前暂缓向客户端提交响应头（可超过常规 SSE pending 上限继续缓冲），禁止在未知写量时用 `0` 抢先落头——`0` 表示无写入而非 unknown。已完成结算的请求可以通过用量明细核对。命中率在有读量的样本中按缓存读量总和除以 prompt token 总和计算。验收用同一条线路和新的固定前缀，比较首次写入和重复命中的量，并逐笔核对各档写量；部分命中时可同时有新增写入。

`implicit` 为支持的使用方式。现有接口接受 `explicit` 的兼容写法，不提供只读保证。省略 TTL、空字符串和 null 对应 5m 写入计费档；5m、1h 使用对应价格，30m 和其他非法档位返回 400。计费默认值不提供供应侧物理保留时间保证。每百万 token 的 K3.1 Pro 基价为普通输入 ¥13、5m 写 ¥13、1h 写 ¥26、读 ¥1.30、输出 ¥68，账户实扣以用户用量明细为准。
