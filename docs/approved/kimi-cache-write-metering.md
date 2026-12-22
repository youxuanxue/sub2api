---
title: Kimi Chat 缓存写入计量
status: approved
approved_by: "产品负责人，2026-12-07 会话确认；2026-12-09 确认默认 TTL=5m 与 Msh 写入响应头；2026-12-09 确认结算挂在 Chat 结算路径（含协议转换）；2026-12-10 确认写量按整段输入分块估算；2026-12-10 「缓存 TTL 的传递」一节待审（块级映射、非法值 400、不追溯、不预通知已在会话确认，PR merge 为准）；2026-12-22 确认流式响应头改用请求体预估写量立即落头，以消除假流式 P0；2026-12-22 确认流式预估采用 Kimi 校准估算器与同账号前缀 hint"
---

# Kimi Chat 缓存写入计量

## 接口与结算

范围为 cn-prod 已校准供应线路上的 kimi-k3.1-pro 和 kimi-k3。结算挂在 **Chat Completions 结算路径**（含 `/v1/chat/completions` 原生，以及 `/v1/messages`、`/v1/responses` 经协议转换落到同一 Chat 结算的路径）；不以客户入口协议名为边界。上游逐字段实测优先，显式数字 0 也算实测。客户可见的缓存字段只用 Moonshot 官方各协议字段（https://platform.kimi.com/docs/guide/context-caching ），不新增 TK 私有字段：

| 入口 | 缓存读 | 缓存写 |
|---|---|---|
| Chat | `usage.prompt_tokens_details.cached_tokens` | `usage.prompt_tokens_details.cache_write_tokens` |
| Responses | `usage.input_tokens_details.cached_tokens` | `usage.input_tokens_details.cache_write_tokens`（有写量计量时两字段均出现，全命中时写量为 `0` 而非省略，与 Chat 一致；不输出顶层 `cache_creation_input_tokens` 与 `cache_creation_tokens` 别名） |
| Messages | `usage.cache_read_input_tokens` | `usage.cache_creation_input_tokens`，及按请求 TTL 的 `usage.cache_creation.ephemeral_5m_input_tokens` / `ephemeral_1h_input_tokens`（两字段均出现，非本档为 0，流式在 `message_delta`） |

流式在网关侧结算后交付（上游强制 include_usage，不依赖客户端 stream_options.include_usage）。来源仅进 ops log。日志以请求 ID 关联模型、线路、读写 token、估算版本及输入总量。

输入总量包含读写。对估算结算，普通输入 = 输入总量 − 缓存读 − 缓存写，同一 token 只进入一个计价桶。沿用客户原有倍率。Moonshot 官方人民币每百万 token 写价分别为 kimi-k3.1-pro 5m ¥13、1h ¥26，kimi-k3 5m ¥20、1h ¥40。省略 TTL、空字符串和 null 时默认按 **5m**（与 Moonshot 官方一致）。价目来源 https://platform.kimi.com/docs/pricing/chat 。失败、缺失输入量及超出校准范围的样本应保留原始计量。单独估算写量的逻辑必须与共享的全零 usage 兜底保持单次结算。

## 校准与验收

2026-12-07 在 cn-prod 同一供应账号分别为两个模型发起 5 组新系统前缀，每组 3 次、改变用户后缀。固定前缀长度为 300、900、1100、1650、2500 个单词。两款模型每组首轮实测读为 0，两次重复读分别为 256、768、1024、1536、2304。30 次直连均返回 200，只有实测 cache read。重复命中只证明可复用量，上游实际物理写入量仍未知。

客户历史样本 #3 第 1–3 步实测读为 0、1024、1024；#4 第 9–11 步均实测读 1024。冷写验收需使用全新前缀。#3 第 4 步的 30m 处理、#4 的 5m/1h 切档与 explicit 只读、#5 的非法参数验证属于独立契约。#4 第 11 步关闭 usage 时应检查流的正常终止和服务端结算。#5 第 5–8 步回放均为冷读，第 9 步实测读 1024，推断只适用于原请求。组合断言随对应的原子断言调整。

追加 24 次长后缀对照，每轮更换约 610 词用户消息，两模型在 80、205、460、1100 词固定前缀时，重复确认的命中量均为 0、0、256、1024。460 词组总输入已超过 1100；按总输入向下取整会比**重复命中量**高估至少 768。（已废止，见下段）当时的候选算法仅对可识别 system 前缀估 token，按 256 向下对齐，并从可复用量中减去实测读，下限为零。

**2026-12-10 估算口径变更（产品负责人会话确认）**：上游只回报缓存读、不回报写时，写量 = `floor(prompt_tokens / 256) × 256 − cached_tokens`（下限 0），即整段输入按块估算，不再只认首条 `system` 前缀。依据 Moonshot 官方「缓存读、写、未缓存三者互斥，之和等于总输入；按块存储，不足一块不写入」（https://platform.kimi.com/docs/guide/context-caching ）。上段 768 的「高估」是相对后续轮次能重复命中的量；官方计的是本次写入量，变化的用户后缀同样被写入、只是之后不再命中，因此不再以重复命中量作为写量上限。客户无 system、整段内容在 user 消息里的请求此前恒记写 0、两头均为 0，与官方语义不符。影响：几乎每个冷请求都会计入写量；5m 档写价与普通输入同价（K3.1 Pro 均 ¥13、K3 均 ¥20），实扣基本不变；1h 档写价为 2 倍，带 1h 的请求实扣上升。不追溯历史账单。ops log 以 `estimate_version` 与 `prompt_tokens` 区分新旧口径。Messages 响应的 `usage.cache_creation` 分档仅在本次请求有写量计量时出现。

## 客户对账与验收

在已校准的 Kimi Chat 结算路径上，普通 JSON 和 SSE 最终 usage 使用同一组计量字段。Chat 客户读取 `prompt_tokens_details.cache_write_tokens` 和 `cached_tokens`；Messages / Responses 客户读取上表对应字段，与计费侧 `CacheCreation*` 桶一致。用户用量 CSV 提供请求 ID、缓存读写量、5m/1h 写量和实扣。供应侧提供独立模板计数时透传 `prompt_tokens_details.template_cached_tokens`，未提供时省略。缺少写量计量依据时也保留字段缺失。

流式与非流式均返回两档写入响应头（请求 TTL 分桶，非供应侧物理锁定档）：

- `Msh-Usage-Cache-Write-Tokens-5m`
- `Msh-Usage-Cache-Write-Tokens-1h`

本次请求 TTL 为 `5m`（含默认）时写量进入 5m 头、1h 头为 0；TTL 为 `1h` 时相反；无写入时两头均为 0。两头在 WriteHeader 前落定，不依赖客户端 `stream_options.include_usage`。

- **非流式**：usage 结算后按精确写量落头。
- **流式**：精确写量只能从流末尾 usage chunk 结算，而 HTTP 响应头必须在首个 SSE 字节前提交；为消除「整句憋完后一次性冲刷」的假流式 P0，流式响应头在首字节前按发往上游的 Chat 请求体预估写量落定，禁止在未知写量时用 `0` 抢先落头（`0` 表示无写入而非 unknown）。流式路径不得为等待 usage 结算而缓冲 SSE 内容。精确写量、分桶与账单仍由 usage chunk 结算，客户对账以 usage 字段与用量明细为准。

**流式预估口径（2026-12-22 校准确认）**：

1. **Kimi 专用输入估算器**：对发往上游的 Chat 请求体，非 CJK 文本沿用共享 `cl100k_base` 文本估算器，CJK/全角字符按 `0.56 token/rune`，加 chat template 固定开销 `68 + 15 × 消息数`，再加 `tokenestimate.KimiK3ImageInputTokens`（图片）。依据 2026-12-22 cn-prod 火山 Plan 线路 14 组受控直连实测（ASCII 散文、代码、JSON 工具、纯中文、中文标点、短提示、多轮对话），平均绝对误差由 43.0% 降至 5.7%。该估算器只服务流式 Msh 头，不改动网关全平台零 usage 兜底 owner。
2. **同账号同模型前缀 hint（快速近似）**：每次结算后按 `(account_id, model)` 在进程内记录上次请求的 64-rune 分块哈希（不存明文）与上次 `cached_tokens + cache_write_tokens`，按上次请求 TTL 过期（5m / 1h）。下次流式请求若公共前缀覆盖上次 ≥95% 且至少 512 runes，则以 `min(上次缓存覆盖量, 本次估算整块数 − 1 块)` 作为预测 `cached_tokens` 代入整段输入分块公式，至少保留 1 块写量余量，避免预测误差导致误报 `0`。首轮、换话题、跨账号/跨模型或 TTL 过期时回退 `cached_tokens=0` 的冷写上界；hint 不跨网关节点共享，未命中时同样回退冷写。
3. 流式响应头因此仍可能高于或低于最终精确写量；精确写量、分桶与账单始终由 usage chunk 结算。命中率在有读量的样本中按缓存读量总和除以 prompt token 总和计算。验收用同一条线路和新的固定前缀，比较首次写入和重复命中的量，并逐笔核对各档写量；部分命中时可同时有新增写入。

`implicit` 为支持的使用方式。现有接口接受 `explicit` 的兼容写法，不提供只读保证。省略 TTL、空字符串和 null 对应 5m 写入计费档；5m、1h 使用对应价格，30m 和其他非法档位返回 400。计费默认值不提供供应侧物理保留时间保证。每百万 token 的 K3.1 Pro 基价为普通输入 ¥13、5m 写 ¥13、1h 写 ¥26、读 ¥1.30、输出 ¥68，账户实扣以用户用量明细为准。

## 缓存 TTL 的传递（Messages / Responses 入口）

缓存时长与写入分档只读发往上游的 Chat 请求体 `prompt_cache_options.ttl`。Chat 入口原样带；Messages→Chat 不看 `cache_control`，Responses→Chat 的转换器丢了 `prompt_cache_options`，所以这两个入口的客户请求 1h 到不了上游，上游按 5m 缓存，计量也记 5m。服务端 TTL、实际缓存、usage 分档三者一致，缺陷在转换层丢了客户的显式请求。cn-prod 1.8.406 近 168h（`kimi-k3.1-pro`、写入>0）：`/v1/chat/completions` 314 条中 1h 档 190；`/v1/messages` 45 条、`/v1/responses` 28 条，1h 档均为 0。

**规则**：客户显式要求的缓存时长必须原样到达上游。

- Messages：顶层、`system`、`tools`、`messages` 中任一 `cache_control`（`type=ephemeral`）的 `ttl` 为 `1h`，上游 `prompt_cache_options.ttl=1h`；否则不发该字段。取最长，因为 Anthropic 要求长 TTL 断点排在短 TTL 之前，而 Kimi 只有请求级单一 TTL。
- Responses：客户的 `prompt_cache_options` 原样带入。
- TTL 取值与上文同一契约：缺省、空、`5m` 为 5m，`1h` 为 1h，其他值（`30m`、`1H`、非字符串）返回 400，不发上游。Messages 顶层与块级、Responses 带入后均校验；Responses 此前静默丢弃，非法值不报错，此后返回 400。
- 仅对计量资格内的请求生效（`newKimiCacheWriteMeter` 同一判定：cn-prod Volc 计划账号、`kimi-k3` / `kimi-k3.1-pro`），其他上游不新增字段。
- 整笔写入按所得 TTL 的价格结算（1h 为 5m 的 2 倍）。不追溯历史账单，不预通知客户。

**单一 owner**（每件事只在一处定义）：

| 事项 | owner |
|---|---|
| 客户在 Anthropic 请求里要求的缓存 TTL（取最长） | `apicompat`，基于带类型的 `AnthropicRequest`；服务层按原始字节改写 `cache_control` 的既有函数服务于 Anthropic 上游，不复用 |
| Kimi 合法 TTL 取值与默认值 | `kimi_cache_write_tk.go` 单点；`validateVolcKimiRequestLimits` 与计量器改为引用它（现状两处各自硬编码 `5m`/`1h`） |
| 把 TTL 写入发往上游的 Chat 体 | 服务层，转换后、发送前，限计量资格内；入口 `forwardAnthropicViaRawChatCompletions`、`forwardResponsesViaRawChatCompletions` |
| 字段丢弃契约（Plan 层） | `protocol-routing-ssot.md` 不变；该文已补一句 `prompt_cache_options` 不在丢弃清单，仅 Kimi TTL 由服务层带入 |
| 分档、`Msh-*` 头、价格 | 本文上文，不变 |

**与既有设计的边界（已核对）**

- 计量资格内的 Volc 计划账号被 `ShouldDispatchToNewAPIBridge` 显式排除，不走 NewAPI bridge，因此 bridge 里第二套 Messages→Chat 转换器 `anthropicToChatCompletionsBody` 不在范围，也不得为此修改。
- 账号级「缓存 TTL 强制覆写」与「未知 TTL 按 1h 结算」（`cache-creation-unknown-ttl-billing.md`）只作用于 Anthropic 网关路径；Kimi 路径显式写入 5m/1h 桶，二者无优先级冲突。
- 候选准入与 Plan 不变；非法 TTL 的 400 在转发阶段给出，与既有 `validateVolcKimiRequestLimits` 同一时机。
- 实现须同步 `scripts/sentinels/gateway-tk.json` 中 `kimi_cache_write_tk.go` 的 `must_contain`（现含 `ttl = "5m"`）并为新增 apicompat 函数补哨兵。

**验证**：`kimi_cache_ttl_carry_tk_test.go` 复用 `kimi_cache_write_tk_test.go` 的夹具，断言上游请求体、usage 分桶、响应头：

| 场景 | 期望 |
|---|---|
| Messages 顶层 `ttl:1h` | 上游 `ttl=1h`；1h 桶=写量，5m=0；头 `0`/写量 |
| Messages 仅 `system` 块 `1h`；顶层 5m + 块 1h | 同上 |
| Responses `prompt_cache_options.ttl=1h` | 同上 |
| Messages 缺省或 `5m` | 上游不带该字段；5m 桶 |
| Messages 顶层或块级 `30m`/`1H`/数字；Responses 同 | 400，上游无请求 |
| 非计量账号或其他模型带 1h | 上游体不新增 `prompt_cache_options` |
| Chat 入口 5m/1h | 既有 `TestKimiCacheWriteSettlement*` 原样通过 |

上线后在 cn-prod 用全新长前缀，对 Messages / Responses 各发一次 1h 与 5m，用 `usage_logs` 与 `kimi cache write metering` 日志的 `billing_ttl` 核对。只读，不开请求体调试日志。Web impact: none。

**未验证**：客户原始请求体是否带 `ttl:"1h"`（线上未保留请求体，结论来自代码路径、夹具复现与线上分档一致）；客户称 Responses 指定 1h 返回 1h 档，但 cn-prod 近 168h 无该入口的 1h 行，夹具也复现为 5m，需客户提供 request_id。
