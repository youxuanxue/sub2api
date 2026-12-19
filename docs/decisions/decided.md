# 已决定

按议题维护可复用的结论：每条给「决定 + 适用范围 + 必要理由」。不记对话原话、执行流水与一次性批复；改判只更新受影响范围，做与不做互换时移条并更新引用。被外部引用的条目保留日期标识。

## 数据层容量与连接数

- **cn-prod PostgreSQL cgroup 4 GiB**（2026-11-22）：主机内存充足、PG 贴近 3 GiB 上限且无 OOM。在线提高容器 cgroup，不改 PG 参数、不重启、不切流。
- **prod 数据机 4C16G**（2026-11-21）：`lhins-p43i2kxh`，PG 12G（`shared_buffers` 4GB、`effective_cache_size` 10GB、`maintenance_work_mem` 512MB、parallel 3/1、`max_connections=200`），profile `prod-4c16g`，补 PG cgroup anon 告警。cn-prod 不升配。
- **Redis 硬上限**（2026-11-21）：容器 `--memory` prod 1G / cn-prod 512MB；进程内 maxmemory 512mb / 256mb；重建必须带相同 `--memory`。SSOT `design-data-plane-split.md`。
- **cn-prod 数据机 4C8G**（2026-11-17）：`bundle_starter_mc_lg8_01`；`max_connections` 200→400。数据机停机升配是唯一必须单独审批的操作。
- **应用侧连接与闸门**（2026-11-17/18）：`DATABASE_MAX_OPEN_CONNS` 80 / idle 20；`GATEWAY_MAX_IN_FLIGHT_REQUESTS=480`；应用机规格下限 4C8G（已有 4C16G 保留，低于者升到 4C8G，Lighthouse 不支持原地降配）。SSOT `design-cn-prod-rolling-deploy.md`。
- **容量 operating point = 800**（2026-11-17/18）：修复 client `nofile` 后复测 400/800 成功率 100%，1200 为 0.916（主失败 455×503 overloaded_error）。更高并发不作为运营点。压测采样含入口机 CPU/load/连接数，owner `ops/observability/tpm_burst_lite_monitor.sh`。

## 发版与运维控制面

- **运维旁路与密钥收敛到腾讯云**（2026-11-18）：远程执行走 TAT，密钥与恢复材料放 COS 或主机 root-only 文件。不覆盖 Oregon 出口、供应商 AWS 协议、GHCR 镜像源。见 `design-tencent-ops-control-plane.md`。
- **cn-prod 镜像标准路径**（2026-11-17）：prod 上 `crane pull --format=legacy` → 上传北京 COS → 各应用机同城 COS warm → rolling。GHA→COS 与 `transport=ghcr` 仅作应急回退。见 `design-cn-image-cos.md`。
- **rolling drain 超时强排**（2026-11-17）：`in_flight` 等满 `DRAIN_MAX`（10 分钟）后，仅当 `/health=503` 且 `0 < in_flight ≤ 10` 才强排继续；未进 503 或 `in_flight > 10` 仍 abort（USR2 放回旧容器）。见 `design-cn-prod-rolling-deploy.md` §4。
- **对象归档新写只允许腾讯 COS**（2026-11-17）：ops 冷数据 promote/export、host-config 等不再落 AWS S3。不覆盖 Oregon 出口与供应商 AWS；pgBackRest / QA 既有契约不变。见 `design-cos-object-archive.md`。
- **入口证书离机备份为明文 tar.gz 进 COS**（2026-11-19）：上传仍走 SSE-AES256；不做操作员本机 RSA/age 二次加密，避免「私钥只在一台机器、机器损坏即无法恢复」的单点。门禁 = 桶/前缀的 CAM 权限。不打包应用机/数据机全量 `.env`。
- **COS 密钥单一来源**（2026-11-19…22）：host-config、pgBackRest、Managed Batch 共用数据机 `/etc/tokenkey/cos-backup.env`，不另建 CAM 子用户，不留同钥双文件。

## QA 采集与归档

- **用量默认记录上游 request id**（2026-12-08）：`usage_logs.upstream_request_id` 默认按平台候选响应头探测落库（如 OpenAI/NewAPI：`x-openai-request-id`→`x-oneapi-request-id`→`x-request-id`→`request-id`；Anthropic：`request-id` 优先）。账户 `extra.upstream_request_id_header` 仅作覆盖（只读指定头）；留空不再表示「不记录」。owner `upstream_request_id.go` + 中央计费 `RecordUsage`。
- **按用户关闭采集**（2026-11-18）：`users.qa_capture_enabled` 默认 true；false 时网关不持久化该用户请求/响应正文与 QA blob。Admin API 与用户编辑 UI 可改，站点级 `qa_capture.enabled` 可保持开启。
- **现网角色口径**（2026-12-02，覆盖 11-18 的 compute@tk.com 结论）：`role=admin` → false，其余未软删用户 → true；经 Admin API 写入以失效 auth cache。
- **false 同时抑制 ops_error_logs**（2026-11-21）：只针对能归因到用户的条目；平台级故障与未认证流量照常记录，否则运维会对真实事故失明。owner `handler/ops_error_logger_tk_qa_capture_optout.go`。
- **ops_error_logs 不落上游请求体**：写入面与读取面都已收敛；排查请求体改从未关闭采集用户的 QA capture 取。
- **image_storage 不是采集面**：异步图片任务的交付通道，不受 `qa_capture_enabled` 影响。关掉会让用户拿不到产出，或把 base64 落回 Redis。若要收紧图片留存，方向是按用户缩短对象生命周期。
- **QA 归档 SSOT = 本地 24h + 数据机 coordinator → node1**（2026-11-19）：不恢复 QA raw S3，不为此改 Hybrid / 桶策略。data-layer archive canary 不再迁腾讯、不再执行；库级保护以 COS pgBackRest full+WAL 为准。
- **retention 与备份错开**（2026-11-22）：retention 定时为 UTC `*:00/10/20/40/50`，避开备份 `*:30`；距备份不足 6 分钟或 lock 占用时 `BackupDeferred` → exit 0 不 page。备份 timer 无 next elapse 仍硬失败告警。已装 unit 不被 installer 覆盖，热修入口 `ops/observability/remediate-qa-retention-backup-defer.sh`（`APPLY=yes-qa-retention-backup-defer`）。

## 入口与可用性

- **prod 入口 WRR 1:1**（2026-11-18）：app-old / app-cand 对称分发；矩阵 `apps[].weight` 与线上 Caddyfile 同步。
- **多地域等效容灾表述**（2026-11-18）：美西 prod + 北京 cn-prod 双站点（库与控制面独立）+ 每站入口多应用机滚动，对外表述为「多地域等效容灾 + 站点内应用高可用」。站点内入口不做热备、故障靠重建，不否定上述表述。
- **美西 prod 拓扑**（2026-11-15）：入口机 + 双应用机 + 数据机；发版走滚动，不留节点内蓝绿；切流稳定后关旧机公网 80/443；脱离 LUKS 时超过 24h 的 `qa_blobs` 接受丢失。
- **LUKS 收尾**（2026-11-19）：明文根盘已接流、mapper 未挂载、`/health=200` 前提下，缩短原 ≥7 天观察窗，执行 X1–X4（载体销毁、解锁钥/操作员 vault 删除、unit 清理），接受失去 LUKS 回退路径。到期压测机直接销毁。

## 协议与网关兼容

- **可用率优先、不违背 KVV**（2026-11-20）：能网关兼容的尽量兼容（例如视频块改写为 Chat `video_url` 真转发，不学开源静默丢、也不用 400 压可用率）；但不放宽 orphan tool、空 function.name、非法采样、递归 schema、上下文截断。
- **`/v1/responses` 视频显式 400**（2026-11-20）：`input_video` / `video` / `video_url` 拒绝，文案对齐客户 PDF。Chat Completions / Messages 视频路径与 Volc `video_url` 改写不受影响。
- **无供给模型 404，supported=0 则 400**（2026-11-12）：`supported=0` → 400 `unsupported_request`；`supported>0` 且 `ready=0` 仍 429。不改协议 Plan。
- **手动停调度不进 Plan**（2026-11-12）：`Schedulable=false` 在 Plan 前排除；临时不可调度 / 限流 / 过载 / 配额仍进 Plan。
- **Gemini 截断冷却**（2026-11-13，外部引用锚点）：空前缀换号不计数；已写出正文 / 工具 / 媒体的截断，1 分钟内满 3 次才冷却，档位仍走 `anthropicCooldownTierLadder`；`INSUFFICIENT_G1_CREDITS` 立刻停调度 30 分钟。取代此前的 15 分钟窗口方案。
- **Gemini 原生请求体校验**（2026-11-12）：缺 `contents`，或顶层误带 `messages` / `max_tokens` / `input` / `store` → 本地 400；Antigravity 只接受 `inlineData`，拒绝 `gs://`；不改写成 Chat。
- **Antigravity 远程图代下转 inlineData**（2026-11-18）：公网 http(s) `fileUri` 由网关 SSRF-safe 下载后改写（单图 15MiB、单请求合计 32MiB、最多 8 张）；私网 / 元数据主机、非图片远程 URI、下载失败仍本地 400。官方 Gemini 账户仍透传 `fileUri`。
- **Gemini 协议转换放宽选号**（2026-11-12）：Chat→Gemini 直转；Messages→Gemini 保留图 / thought / tool_choice；Responses 先桥 Chat 再转；原生带图仍 identity。Antigravity OAuth 不声明原生 Chat / Responses / Messages。远程图 URL、strict、关并行、内置+function 混放仍拒。
- **Chat→Messages 对齐开源、剥离 OpenAI-only 字段**（2026-11-18）：请求顶层 `response_format`、legacy `functions[]` / `function_call`、root `reasoning` 改为准入，由转换器处理；assistant 消息级 `function_call` / `role=function` 历史仍 fail-closed。见 `protocol-routing-ssot.md`。
- **Volc Kimi 兼容族**（2026-11-17…20，前提均为直打证据 + 不违背 KVV）：丢弃 `refusal` / `summary_text`，丢弃 `type=text` 且 `text` 缺失或空串的 part；`type=file` 下缺/空 file 与非 PDF 本地 400，`video/*` → `video_url`，真 PDF 透传；thinking-off 下合法 temperature 归一到 0.6、thinking-on 归一到 1.0，非法值仍 400；丢弃夹在 `assistant.tool_calls` 与对应 `tool` 结果之间、无 `tool_calls` 的 assistant 文本。见 `volc-kimi-chat-compatibility.md`。
- **Kimi 两套 effort 与递归 schema 文案**（2026-11-14）：有 `thinking.effort` 且思考未关时以它覆盖 `reasoning_effort`；带工具 `parameters` 的递归 schema 400 文案补 `parameters schema`。
- **AG argon maxOutputTokens 只钳显式超大**（2026-11-17）：`gemini-4-argon*` 客户端显式设置大于 8192 才钳，未设字段不注入；合法域 clamp / 非法 budget 丢弃仍生效。
- **上游内容策略 403 不 SetError 账号**（2026-12-04）：tokensea/NewAPI 等返回「内容策略拒绝 / 请调整请求内容」类 403 视为请求级拒绝，不 `handleAuthError`、不 temp-unschedulable；跟进请求不得因空池变成 Unsupported model。owner `ratelimit_service_tk_content_policy_403.go`。

## 模型目录与映射

- **Grok OAuth 只保留 4.3 / 4.5 / 4.6 / 4.7**（2026-11-21）：mapping floor = 四个 identity + `xai/`、`grok/` 同名别名；`x-ai/`、`-latest`、imagine / 4.20 / build / code-fast 撤掉；Studio 撤 grok-imagine 呈现。官方 Fast 不进 mapping（public API 不可用）。
- **tokensea 独占只留 fable**（2026-12-02）：从供应源去掉可被 GPT / Kiro OAuth 承接的非 fable 模型（`gpt-5` / `gpt-5-mini` / `gpt-5.1` / `gpt-5.2` / `gpt-5.5`）并投影账号；保留 fable-5 / 5-1 / 5-2 与 OAuth 已能承接的 Claude / GPT 行。
- **tokensea/default 承接 gpt-6\***（2026-12-02）：identity `gpt-6.1-sol`、`gpt-6-sol`（及已有 `gpt-6-luna` / `gpt-6.1-terra`）；别名 `gpt-6→gpt-6-astra`、`gpt-6.1→gpt-6.1-sol`、`gpt-6-terra→gpt-6.1-terra`、`gpt-5.6→gpt-5.6-sol`；`purchase_ratio=0.05`。
- **account 139 分组**（2026-12-07，取代 2026-12-02 的双组）：`tokensea/default · 档位 1` 只挂 `GPT`(2)。供应源 Sync 只给 Anthropic `channel_type=14` 自动挂 `claude`，OpenAI 通道必须显式挂组。
- **account 139 Responses 能力**（2026-12-07）：上游 `agent.tokensea.ai` 直连 `/v1/responses`+tools 已 200/`function_call`；prod 共享 capability 从仅 `chat_completions` 补为 `chat_completions`+`responses`（139/140/219）。cn-prod 同形账号 258（source `tokensea/default`，GPT 组）同样补标并网关实测 200；anthropic 通道保持 `messages`，gemini 通道保持 `chat_completions`。newapi OpenAI 通道 protocol probe 优先用 `gpt-6.2-sol` 作 Responses 证人，避免 gpt-5.6-* 占满 6 模候选导致漏标。
- **Chat 声明用整形兑现 tools**（2026-12-08）：对 `gpt-6-sol`/`gpt-6-luna`/`gpt-6.2-sol`/`gpt-6.2-astra`，Chat 出站若带 function tools，把 `reasoning_effort`（及冲突的 nested effort）钉成 `none`，仍走 chat identity，不改 Plan 强制 Responses。`gpt-6.1-sol`/`terra` 仍要求 Responses。无 tools 时 `gpt-6.2` 继续拒绝 none/minimal。
- **image-oai-0.7 不可恢复仍补 GPT 组**（2026-12-02）：17 个 `gpt-api-or*` 上游实测均为 `credit_balance_exhausted`，不 clear-error、不改 schedulable，保留该供应源并追加 `GPT`。
- **NVIDIA Build 只留 kimi-k3.1-pro**（2026-11-19）：上游 kimi-k3 / glm-5.3 已 410 EOL，glm-5.3-flash 超时，kimi-k3.1-pro 直连 200。SSOT `nvidiaBuildModelTargets` + `tk_served_models.json` + bundle。
- **Gemini 裸名映射**：只给实测可访问的账号加，档位 wire 不上公开目录。Neon、Hydrogen 与 Helium 裸名 → medium（2026-11-20 / 11-13 / 12-19）；Argon / Carbon 裸名默认 high（2026-11-21 更新；显式档位按请求）。
- **Antigravity Claude 进 claude 组**（2026-11-14）：可调度 Ultra 与已 advertise Claude 5.5 的 Pro；裸名 → `-medium`，档位透传，`mixed_scheduling=true`，挂 `claude` + `Google-Antigravity`；其余账号与 SSOT floor 不动。
- **去掉 typed tokensea relay 地板**（2026-11-12）：删 openai / anthropic 上的 relay 识别、地板、目录与调度特例；`agent.tokensea.ai` 请求体剥离按 host 保留。

## 计费与 SLA

- **Kiro 缓存拆分**（2026-12-04，覆盖 2026-11-14 的 10%/90% 口径）：满 1024 才拆；读侧 50% `cache_read` / 50% 输入价；新写后缀满 1024 全记 `cache_creation`（未知 TTL 按 1 小时写入价）。只影响新结算。
- **正式 SLA 最终 429 计入分母、不计故障**（2026-11-25）：线网保证带 `Retry-After`；与最终 400 同口径。落库 `error_owner` 与运营 SLA（`error_count_sla`，含 routing 空池 429）不变。
- **TTFT 硬编码 visible**（2026-11-17）：用量「首内容」列与 AG / Gemini 原生流 `first_token_ms`；keepalive / 纯 thought 不计，无可见内容显示「—」，不做配置开关。
