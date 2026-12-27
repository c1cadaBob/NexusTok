# 用户鉴权与登录会话

> 文档状态：代码事实基线
> 事实基线日期：2026-12-26
> 主要代码来源：`middleware/`、`service/auth_session.go`、`model/user_session.go`、`controller/`、`oauth/`
> 关联架构文档：[`docs/architecture/authentication-and-authorization.md`](architecture/authentication-and-authorization.md)、[`docs/architecture/system-overview.md`](architecture/system-overview.md)

面板鉴权采用短期 Access Token、HttpOnly Refresh Cookie 与服务端登录会话控制面的组合。面板请求不再依赖 Gin session，也不再要求 `New-Api-User` 请求头。

完整的请求限流、模型限流、并发保护和可配置项说明见[限流与并发保护](./rate-limiting.md)。

## 鉴权模型

- Access Token 是有效期 15 分钟的 JWT，只保存在浏览器内存中，通过 `Authorization: Bearer <token>` 发送。
- Refresh Token 是随机不透明值，有效期最长 30 天。浏览器只通过 `HttpOnly`、`SameSite=Strict` Cookie 持有它；服务端仅保存 HMAC 摘要，并在每次刷新时轮换。
- `nexustok_session_id` 是浏览器最近一次成功登录的 Session 定位 Cookie，`HttpOnly`、`Path=/`、`SameSite=Strict`，`Secure` 跟随 `SESSION_COOKIE_SECURE`。它只保存 SID，不能单独完成鉴权，也不保存 Refresh Secret。
- `new_api_has_session` 是 Refresh Cookie 的会话提示，值恒为 `1`，`Path=/`、非 `HttpOnly`，与 Refresh Cookie 同时写入、同时清除、同一过期时间。它只声明"曾签发过 Refresh Cookie"，不含任何凭据，也不参与任何鉴权判定；伪造它唯一的效果是自费一次注定失败的 refresh。它存在的原因是 Refresh Cookie 被 `HttpOnly` 和 `Path=/api/user/auth` 双重限制，`/` 上的页面无法判断自己是否匿名，否则每次冷启动都要发一次注定 401 的 refresh，而该请求只会占用独立的 `auth-refresh` IP 限流桶，不会消耗登录或注册额度。
- `user_sessions` 是登录会话控制面，记录设备、IP、登录方式、最后活跃时间、到期时间和撤销状态。数据库中的 Session 状态是最终权威；撤销传播速度取决于下文所述的 Redis 拓扑。
- 用户的密码、状态、角色或安全因子发生安全相关变化时，`auth_version` 会递增并使旧登录会话失效。订阅带来的分组升降级只刷新授权缓存，不会退出任何登录设备。
- Redis 缓存保存用户鉴权快照和登录会话快照。版本栅栏和撤销 tombstone 防止旧缓存重新授权；Session 快照使用跟随 `SYNC_FREQUENCY` 的短 TTL，缓存未命中或未启用 Redis 时回退到数据库校验。

`SESSION_SECRET` 用于派生 Access Token、Security Proof、Refresh Token 摘要和 AuthFlow 摘要的不同用途密钥。生产环境及多节点部署必须在所有节点配置相同的高强度随机值；更换该值会使现有登录、临时鉴权流程和 Security Proof 全部失效。

## 多节点 Redis 拓扑

多节点部署必须共用同一主数据库。登录 Session、账户级活跃 Session 上限和签发窗口计数都以数据库为权威，因此这些限制在应用节点间全局生效。Redis 中的 Session Hash（包含 `revoking`/`revoked` tombstone）只是缓存，其 TTL 为 Session 剩余寿命与有效 `SYNC_FREQUENCY` 中的较小值；`SYNC_FREQUENCY` 默认及非法值回退均为 `60` 秒。读取缓存不会续期，过期后会按 SID 回源数据库。延迟完成的 active 缓存回写只能使用其数据库观察窗口尚未消耗的 TTL，不能在撤销 tombstone 到期后重新启动一个完整缓存周期。

| Redis 部署方式 | Session 状态传播 | 限流语义 |
| --- | --- | --- |
| 所有节点共享 Redis | 正常撤销和版本发布通过同一缓存即时传播 | Redis 限流额度在所有节点间共享 |
| 每个节点使用独立 Redis | 最迟在该节点 Session 缓存 TTL 到期后回源收敛，即不超过有效 `SYNC_FREQUENCY`；版本轮换期间，新 Token 在持有旧缓存的节点上可能短暂返回 401 | 每个节点独立计数，集群总额度最坏约为单节点阈值乘以节点数 |
| 不使用 Redis | 每次 Session 校验直接读取数据库 | 使用各节点的内存限流器，额度同样按节点独立 |

`SYNC_FREQUENCY` 越大，独立 Redis 部署的陈旧窗口越长；值越小，每个活跃 SID 在每个节点上回源数据库的频率越高。默认配置下，持续活跃的 Session 每个节点最多约每 60 秒增加一次数据库主键点查。共享 Redis 时，撤销 tombstone 和版本发布仍保持即时传播。

所有节点必须使用相同的 `SESSION_SECRET`。当多个节点连接同一个 Redis 时，还必须使用相同的 `CRYPTO_SECRET`，否则节点生成的缓存键摘要不一致，无法正确共享缓存。上述保证只覆盖登录 Session 鉴权的有界陈旧语义；限流额度及其他 Redis 缓存仍会受到 Redis 拓扑影响，不能据此认为整个控制面与拓扑无关。

## 浏览器接口

登录成功后，密码登录、2FA、Passkey、OAuth、WeChat 和 Telegram 登录均返回统一数据：

```json
{
  "success": true,
  "data": {
    "access_token": "...",
    "token_type": "Bearer",
    "access_expires_at": 1730000000,
    "user": {},
    "session": {
      "sid": "...",
      "current": true,
      "login_method": "password",
      "ip": "...",
      "user_agent": "...",
      "created_at": 1730000000,
      "last_active_at": 1730000000,
      "expires_at": 1732592000
    }
  }
}
```

会话相关接口：

| 接口 | 鉴权 | 用途 |
| --- | --- | --- |
| `POST /api/user/auth/refresh` | Refresh Cookie；Secure 模式附加 Origin 校验 | 轮换 Refresh Token 并签发新的 Access Token |
| `POST /api/user/auth/logout` | Refresh Cookie；Secure 模式附加 Origin 校验，可同时携带 Bearer | 撤销当前登录会话并清除 Cookie |
| `GET /api/user/sessions` | Bearer | 查看当前鉴权版本的有效登录会话，当前会话优先，最多 100 条 |
| `DELETE /api/user/sessions/:sid` | Bearer | 撤销指定登录会话，包括当前会话 |
| `POST /api/user/sessions/revoke-others` | Bearer | 保留当前会话并撤销其他会话 |

客户端内存中已有会话时，应在 refresh/logout 请求中发送 `X-Auth-Session: <sid>`。Refresh Cookie 与该 SID 不一致时，两个端点都返回 `409 AUTH_SESSION_MISMATCH`，且不会轮换、撤销或清除任何会话；客户端先通过 refresh 清除本标签页的旧 SID、恢复 Cookie 当前对应的会话，再重试 logout。冷启动尚无内存会话时可以省略该请求头。

并发使用同一个 Refresh Token 时，服务端通过确定性轮换恢复同一个后继 Token，多个浏览器标签页不会因丢失“胜者”响应而被迫退出。最近一代 Refresh Token 在短暂容错窗口结束后再次出现会撤销对应会话；无法识别的更早代或随机 Token 只会被拒绝，不会允许攻击者凭猜测踢掉会话。

前端使用 Web Locks 串行化同一浏览器配置文件中的刷新，并通过 BroadcastChannel（不支持时回退到 `storage` 事件）仅同步会话标识和登录/退出事件；Access Token 与 Refresh Token 都不会通过跨标签页消息传递或持久化到 Web Storage。

前端将冷启动状态与登录状态分开管理。网络或服务端临时故障允许后续导航重试 refresh；服务端确认 Refresh Cookie 无效时才进入已完成的匿名状态。内存 SID 与 Cookie SID 不一致时，客户端清除旧内存身份并在不携带旧 SID 的情况下重试一次。

公开页面的冷启动会先读 `new_api_has_session`：提示不存在且内存中没有任何身份时跳过 refresh，直接按匿名渲染，且**不**把这次跳过记为已完成的匿名判定——跳过只是延后，不是服务端结论。会依据鉴权结果做跳转的位置（受保护路由与登录页）不看提示，内存为空时一律回源。因此提示缺失但 Refresh Cookie 有效的用户（该 Cookie 上线前建立的会话，或只清理了 `/` 站点数据的浏览器）会在公开页显示为匿名，并在进入上述任一位置时自动恢复登录态，不需要重新输入密码。提示因服务端撤销而过期时，那次 refresh 返回 401 并在同一响应里清除提示，浪费的请求只发生一次。

## 登录会话复用与凭据持久化

成功完成密码、OAuth、微信、Telegram、2FA 或 Passkey 登录后，服务端会读取同浏览器的 `nexustok_session_id`，优先尝试复用该 SID 对应的会话行。只有以下条件全部满足时才复用：

- SID 属于当前登录用户；
- 用户仍为启用状态，且会话的 `user_auth_version` 等于当前用户的 `auth_version`；
- Session 状态为 `active`、未撤销且未过期。

**变更前**：每次成功登录都插入新的 `user_sessions` 行，重复登录会同时消耗活跃 Session 上限和签发窗口，旧 Refresh Cookie 也不能帮助登录流程定位既有会话。
**变更后**：复用会在原 `user_sessions` 行内更新登录方式、IP、User-Agent、最后活跃时间和过期时间，保留原 `CreatedAt`，但轮换 SID、Refresh Secret 摘要和 Session Version。旧 SID 会写入撤销 tombstone，旧 SID 和旧 Refresh Token 均不可继续使用；复用不增加活跃 Session 数量，也不增加签发窗口计数。

SID 只用于定位候选会话，不能绕过密码、OAuth、2FA 或 Passkey 校验。SID 无效、跨用户、撤销、过期或鉴权版本不匹配时，回退到正常新建流程；新建仍受活跃 Session 上限和签发窗口限制。2FA/Passkey 的一次性 AuthFlow 消费与复用/新建会话在同一数据库事务中完成，若会话处理失败，AuthFlow 消费会回滚。

## Session 签发限额与保留策略

服务端在所有登录方式的统一 Session 签发出口执行两级账户限制：

- `USER_SESSION_ACTIVE_LIMIT`（默认 `50`）：单用户未过期且状态为 active 的 Session 上限。达到上限时新登录返回 `409 AUTH_SESSION_LIMIT`。
- `USER_SESSION_ISSUANCE_LIMIT`（默认 `100`）和 `USER_SESSION_ISSUANCE_WINDOW_SECONDS`（默认 `86400`）：统计窗口内该用户创建的所有 Session，包含已撤销和旧鉴权版本的记录。达到上限时返回 `429 AUTH_SESSION_ISSUANCE_LIMIT`。
- 创建 Session 前会在同一数据库事务中锁定对应用户行，串行化该用户的会话上限检查、清理和插入；SQLite 使用其单写者语义完成同样的串行化。计数或写入失败会拒绝签发，不会降级放行。

当账户达到活跃 Session 上限时，登录事务会先撤销同时满足以下条件的旧 Session：创建时间超过 2 小时、从未产生可识别的认证活动（`last_active_at <= created_at`）、仍未过期且状态为 active。撤销原因记录为 `inactive_login_cleanup`，并发布短期 Redis deny tombstone。两小时内创建的 Session，以及 `last_active_at` 已经推进过的 Session，不会被该清理回收。清理后仍达到上限时返回 `409 AUTH_SESSION_LIMIT`；签发窗口达到上限时仍返回 `429 AUTH_SESSION_ISSUANCE_LIMIT`。

升级时已经超过活跃上限的账户不会被自动下线或挤掉旧会话；限制只作用于后续的新 Session 签发。

`USER_SESSION_REVOKED_RETENTION_DAYS`（默认 `7`）控制 revoked 行的审计保留期。签发计数依赖窗口内的行仍存在，因此签发窗口不得超过 revoked 保留期。如果配置超出，启动时会记录告警并将实际窗口钳制到保留期，避免提前删除 revoked 行导致限流计数被低估。

定时清理即使发现 `expires_at` 已过期，也不会删除 `created_at` 仍落在实际签发窗口内的行；尚未达到 revoked 保留期的撤销记录同样会继续保留。这样在扩大配置窗口时，过期清理不会静默削弱签发计数或审计保留。

活跃数量会计入状态仍为 active 但 `user_auth_version` 已过期的异常残留行，而设备列表只展示当前鉴权版本。因此遇到 `AUTH_SESSION_LIMIT` 时，应优先在仍已登录的设备上执行“撤销其他会话”，该操作会同时清理不可见的旧版本 active 行；没有可用设备时可使用密码重置撤销所有会话。密码重置不会清空签发窗口计数。

仅 master 节点每小时分批删除过期 Session 和超过保留期的 revoked Session。`USER_SESSION_HOURLY_ALERT_THRESHOLD`（默认 `5000`）只在最近一小时全局签发量异常时记录告警，不会形成可被滥用的全站登录拒绝开关。

## Refresh/Logout 的 Origin 校验

refresh/logout 的 Origin 防护与 Refresh Cookie 的 Secure 模式绑定：

- 未配置 `SESSION_COOKIE_SECURE` 或显式设为 `false` 时，Refresh Cookie 可用于本地 HTTP，refresh/logout 的 OriginGuard 关闭，并且不得配置 `SESSION_COOKIE_TRUSTED_URL`。这使 `http://localhost` 上不同端口的 Rsbuild/Vite 开发代理可以正常转发请求。该模式仅用于可信的本地开发环境，不应暴露到公网。
- `SESSION_COOKIE_SECURE=true` 时，Refresh Cookie 仅通过 HTTPS 发送，同时启用严格 OriginGuard。`POST /api/user/auth/refresh` 和 `POST /api/user/auth/logout` 会校验浏览器的 `Origin`；缺少 `Origin` 时只接受合法的单一 `Referer` 作为回退。允许来源包括请求自身的精确 Origin，以及 `SESSION_COOKIE_TRUSTED_URL` 中配置的精确 Origin。

Secure 模式的 Origin 校验不信任客户端直接发送的 `X-Forwarded-Proto`。TLS 在反向代理终止时，应将面板的公开 HTTPS Origin 明确写入 `SESSION_COOKIE_TRUSTED_URL`。

`SESSION_COOKIE_TRUSTED_URL` 现在具有明确的新语义：它是 refresh/logout Cookie 端点的可信 Origin 列表，不是 CORS 白名单。配置规则如下：

- 仅在 `SESSION_COOKIE_SECURE=true` 时配置；多个值用英文逗号分隔。
- 每项必须是精确的 HTTPS Origin，例如 `https://panel.example.com` 或 `https://panel.example.com:8443`。
- 不接受通配符、路径、查询参数、用户信息或域名后缀匹配。
- 不会修改 relay、旧 billing dashboard、`/api/usage/token` 或 `/api/log/token` 的 CORS 行为。浏览器使用 `sk-` key 直连 relay 的场景保持不变。

本地 HTTP 开发示例（OriginGuard 关闭）：

```env
SESSION_SECRET=<local-random-value>
SESSION_COOKIE_SECURE=false
# SESSION_COOKIE_TRUSTED_URL 不得设置
```

生产 HTTPS 示例（OriginGuard 开启）：

```env
SESSION_SECRET=<high-entropy-random-value>
SESSION_COOKIE_SECURE=true
SESSION_COOKIE_TRUSTED_URL=https://panel.example.com,https://admin.example.com
```

该开关只控制面板 Refresh Cookie 和 refresh/logout 的 OriginGuard，不会修改 relay、旧 billing dashboard、`/api/usage/token` 或 `/api/log/token` 的 CORS 行为。

## 认证限流分桶

认证相关的关键请求不再全部共用单一的 `CT` IP 桶。仍然保留同一客户端 IP 的固定窗口限流，但按用途分为独立作用域：

| 作用域 | 请求范围 |
| --- | --- |
| `auth-login` | 密码登录、2FA、登录验证码和 Passkey 登录开始/完成 |
| `auth-register` | 用户注册 |
| `auth-refresh` | `POST /api/user/auth/refresh` |
| `auth-session` | 登录会话退出 |
| `auth-recovery` | 找回密码和重置密码 |
| `auth-oauth` | OAuth 状态、OAuth/微信/Telegram 登录入口及绑定流程 |

Redis 键格式为 `rateLimit:v2:ip:CT:<scope>:<client_ip>`。登录、注册和刷新请求因此不会互相消耗额度；无效或缺少 Refresh Cookie 的刷新请求仍然会先消耗 `auth-refresh` 桶，避免通过伪造刷新请求绕过防护。未拆分的其他关键业务继续使用兼容的 `rateLimit:v2:ip:CT:<client_ip>` 键。

登录、注册等防爆破请求使用 `CRITICAL_RATE_LIMIT` 和 `CRITICAL_RATE_LIMIT_DURATION`，默认是 `20 次 / 20 分钟`。会话刷新使用独立配置：

```env
AUTH_REFRESH_RATE_LIMIT=60
AUTH_REFRESH_RATE_LIMIT_DURATION=1200
```

默认值为 `60 次 / 20 分钟`。配置值为零、负数或无法解析时回退默认值，并记录启动告警。所有 Redis 和内存限流路径都使用相同的作用域规则；被拒绝时返回 `429` 和 `Retry-After`，并记录不包含凭据的限流告警。

## 可信代理与 IP 限流

Gin 默认会信任所有代理提供的客户端 IP 请求头。本项目改为兼顾常见反代拓扑和公网直连安全的三态配置：

- 未配置、空字符串或纯空白的 `TRUSTED_PROXIES` 默认信任 `127.0.0.0/8`、`::1`、`10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16` 和 `fc00::/7`，并输出启动告警。该默认值覆盖同机 Nginx、Docker Compose 和常见内网反代；公网直连地址不在列表中，其伪造的 `X-Forwarded-For` 会被忽略。
- `TRUSTED_PROXIES=none`（大小写不敏感且必须单独使用）启用严格直连模式，不信任任何代理，`ClientIP()` 只使用 TCP 直连地址。
- 其他非空值按英文逗号解析为代理 IP/CIDR，并完全替代默认列表。应填写反向代理自身的地址而不是客户端网段；非法 CIDR、空列表或将 `none` 与其他值混用都会阻止服务启动。

Gin 只在请求的直连来源属于可信代理时解析客户端 IP 请求头，并从转发链右侧向左寻找首个非可信地址。因此常见 Nginx `$proxy_add_x_forwarded_for` 链中的公网客户端地址会阻止更左侧的伪造前缀生效。默认信任私网的残余风险是：能够从同一私网直接访问应用的其他机器或容器仍可伪造这些请求头；需要消除此风险时应使用 `none` 或配置精确代理地址。

Redis 限流使用原子 Lua 固定窗口，替代旧的近似滑动窗口 List 实现。这是有意的语义变化：窗口边界两侧可分别打满一次，极短时间内通过量最高约为配置值的两倍。例如 `20 次/20 分钟` 在边界可通过约 40 次。Web 和 API 路由的默认全局 IP 限流均为 `10 次/60 秒`，分别由 `GLOBAL_WEB_RATE_LIMIT`、`GLOBAL_WEB_RATE_LIMIT_DURATION` 和 `GLOBAL_API_RATE_LIMIT`、`GLOBAL_API_RATE_LIMIT_DURATION` 覆盖。已通过后端验证的启用状态管理员和 Root 请求会跳过 API 全局 `GA` IP 桶，因此不会消耗 `rateLimit:v2:ip:GA:<client_ip>`；可豁免的凭据包括有效面板 Access Token、有效面板 PAT，以及旧 billing dashboard 使用的有效管理员 API Token。匿名请求、普通用户请求以及无效、过期、篡改或已撤销的管理员凭据仍受该桶限制。管理员凭据豁免只适用于全局 API 访问限流，不适用于登录、注册、刷新、会话退出、支付、敏感操作、上传下载、搜索或模型请求等专用安全/业务限流；这些认证关键请求仍遵循上文的用途分桶规则，不使用这两个全局默认值。帐户级 Session 上限和签发窗口继续控制数据库增长；如未来需要严格抑制边界突发，需单独迁移为 ZSET 滑动窗口。

登录、刷新、登录状态和初始化公开接口不会消耗全局 `GA` 桶，但仍受登录或刷新专用的 `CT:auth-login`、`CT:auth-refresh` 等用途桶保护。当前豁免包括 `/api/setup`、`/api/status`、`/api/uptime/status`、`/api/user/login`、`/api/user/login/encryption-key`、`/api/user/login/2fa`、登录验证/Passkey 登录流程和 `/api/user/auth/refresh`；注册、找回密码、OAuth 及其他普通匿名 API 不在该全局豁免范围内。Web `/static/` 和 `/assets/` 下的静态资源不会消耗 `GW`，而页面请求仍受 Web 全局限流保护，避免静态资源失败掩盖真正的页面限流。

用户级模型成功请求限流仍使用原有 Redis List 近似滑动窗口，但列表时间戳统一写为 UTC。滚动升级期间，旧节点写入的本地时间字符串和新节点写入的 UTC 字符串无法从格式上区分，可能在一个模型限流窗口内临时误放行或误拒绝。所有节点升级完成并经过一个完整窗口后会自然收敛；本次升级不会切换 Key 或主动删除现有列表。

开放注册仍会受 Critical IP 限流保护，但分布式 IP 多账号攻击不能仅靠 IP 限流阻止。公网开放注册的部署应同时启用 Turnstile 和邮箱验证；更强的设备或多维风控需作为独立安全项目设计。

## PAT 调用契约

`User.AccessToken`（面板 PAT）继续支持 `Authorization: Bearer <pat>`，也兼容原有的单值 `Authorization: <pat>`。`New-Api-User` 不再参与鉴权，外部脚本不需要再发送 Bearer 与用户 ID 双请求头。这是有意的调用契约简化；旧 PAT 本身无需重新生成。

PAT 不是浏览器登录会话，不能调用登录会话管理接口，也不能签发绑定具体登录会话的 Security Proof。

## 临时鉴权流程与二次验证

OAuth state、2FA pending、Passkey ceremony、Telegram bind 等临时状态存放在 `auth_flows`。客户端只持有随机 `flow_token`，数据库仅保存 HMAC 摘要；流程具有用途、provider、intent、用户和登录会话绑定，并且只能原子消费一次。OAuth 注册的 affiliate code 也随登录 AuthFlow 保存。

标准 OAuth 绑定回调由 popup 通过同源 `postMessage` 交给 opener；只有 opener 使用自身内存中的 Bearer 调用后端绑定接口。Telegram 绑定先由已登录前端创建绑定 AuthFlow，再让 widget 回调携带路径中的 `flow_token`，回调时会重新确认原登录会话仍有效。Telegram 的已签名 widget assertion 也会登记为一次性凭据，重复回放会被拒绝。

敏感操作使用有效期 5 分钟的 `X-Security-Proof`：

- `channel.key.read`：查看渠道密钥；
- `passkey.register`：注册 Passkey；
- `passkey.delete`：删除 Passkey。

Proof 同时绑定用户、登录会话、用户鉴权版本、会话版本和 scope，不能跨用户、跨会话或跨用途复用。

启用了 2FA 的用户注册 Passkey 时，register begin 与 finish 都必须携带有效的 `passkey.register` Proof；finish 会在消费一次性 AuthFlow 之前重新验证 Proof。未启用 2FA 的首次 Passkey 注册不要求该请求头。

## 升级注意事项

- 旧 `session` Cookie 不再使用；升级后现有面板登录会失效，用户需要重新登录。
- 升级后新登录会写入 `nexustok_session_id`。已有 Refresh Cookie 没有该定位 Cookie 时仍可正常 refresh；用户下一次成功登录后才开始享受同浏览器会话复用。
- 数据库迁移会新增 `user_sessions`、`auth_flows`、`external_identity_claims` 和 `users.auth_version`，并为已有用户初始化鉴权版本、回填 Telegram 账号唯一归属；若历史数据中同一 Telegram ID 已绑定多个用户，迁移会拒绝继续启动，需先消除歧义。
- 数据库迁移会为 Session 签发计数和分批清理新增索引；已有 `user_sessions` 很大时应为首次启动预留维护窗口。
- `user_sessions.previous_refresh_hash` 会从定长 `char(64)` 迁移为 `varchar(64)`。应用会兼容读取历史定长字段留下的空格填充；迁移后的目标结构必须保持幂等，连续启动不应反复执行列类型变更。
- 仅 master 节点定时清理过期登录会话、超过配置保留期的 revoked 会话和已过保留期的 AuthFlow。
- 未配置 `TRUSTED_PROXIES` 时会兼容信任回环和常见私网代理；使用公网负载均衡器、`100.64.0.0/10`、链路本地地址或自定义 CNI 网段的部署仍需显式配置。需要严格忽略所有转发头时设置为 `none`。
- Redis 限流从近似滑动窗口改为原子固定窗口，存在明确的边界双倍突发语义。
- 用户级模型成功请求限流的 UTC 时间戳在滚动升级期间存在一个窗口的混合格式过渡，期间可能临时误放行或误拒绝。
- 自建客户端应按新的 AuthBundle、`flow_token` 和 Security Proof 契约升级；PAT 客户端可直接移除 `New-Api-User`。

## 与架构文档的关系

本文保留鉴权接口、Cookie、AuthFlow、Session、Security Proof 和升级注意事项等详细契约；架构原理、凭据分层、Redis 拓扑和跨模块数据流见[`docs/architecture/authentication-and-authorization.md`](architecture/authentication-and-authorization.md)。两者出现行为差异时，必须以当前代码重新核对，并在架构偏差表中登记。

## 变更记录

| 日期 | 变更类型 | 变更前 | 变更后 | 影响范围 | 验证依据 |
| --- | --- | --- | --- | --- | --- |
| 2026-09-25 | 补充架构索引与元信息 | 已有详细鉴权契约没有统一事实基线和架构入口 | 增加事实基线、代码来源、架构分工和变更记录；保留原有详细规则 | 面板登录、Session、AuthFlow、Security Proof、Redis 拓扑 | `middleware/`、`service/auth_session.go`、`model/user_session.go` 静态核对 |
| 2026-09-27 | 登录会话复用与品牌默认值校准 | 每次成功登录都插入新 Session；默认活跃上限为 `5`；旧默认产品名可能覆盖代码默认值 | 同浏览器优先复用未过期且匹配用户/状态/鉴权版本的 Session，轮换 SID 和 Refresh Secret 摘要但保留 `CreatedAt`；默认活跃上限调整为 `50`；精确匹配历史默认名 `New API`/`NewAPI`/`newapi` 的配置迁移为 `NexusTok`，管理员自定义名称不变 | 登录、2FA、Passkey、OAuth、微信、Telegram、Session 限制、系统展示名称 | `model/user_session.go`、`model/login_verification.go`、`service/auth_session.go`、`model/frontend_option_migration.go`；SQLite/测试及三数据库矩阵 |

### 本次认证安全核对

本次变更按 OWASP [ASVS `5.0.0` V7 Session Management](https://github.com/OWASP/ASVS/blob/v5.0.0/5.0/en/0x16-V7-Session-Management.md) 的 `V7.1.2`（并发 Session 限制）、`V7.2.4`（认证及重新认证时生成新 Session Token 并终止当前 Token）和 `V7.4.1`（终止后的 Session 不得继续使用），以及 [Authentication Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html) 和 [Session Management Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html) 核对。已验证 HttpOnly、SameSite、Secure 跟随配置、认证后 SID/Refresh Secret 轮换、Refresh Secret 不落地、失败/过期/跨用户回退、旧 SID deny tombstone 和一次性 AuthFlow 的事务回滚。此记录不代表 NexusTok 已完成 OWASP 全量合规认证，其他认证能力仍需按适用条款分别验证。

## 2026-12-26 已删除账号的 API 令牌（已实现）

变更前，普通和只读 API 在令牌仍存在、所属用户已删除时都返回 500。

变更后，middleware/auth.go 的 TokenAuth 和 TokenAuthReadOnly 在用户缓存回源确认记录不存在时返回 401，响应与各自的无效令牌一致。禁用账号仍返回 403，存储故障仍返回 500。沿用删除后的鉴权版本发布、会话撤销和缓存失效机制。

## 2026-12-26 验证器动态码单次使用（已实现）

变更前，启用两步验证和登录分别校验动态码，允许相邻时间段，重复提交可再次成功。

变更后，model/twofa.go 的 consumeTOTP 用服务器当前 30 秒时间段条件更新 two_fas.last_used_step。启用、登录、敏感操作共享记录，同一时间段只允许一次成功。重复提交不增加失败次数，备用码不重置该记录。刚启用后请等验证器显示下一个码。

## 2026-12-26 密码提示、注册邮件与密码重置（已实现）

变更前，注册、初始化、用户管理与个人改密的提示不一致。公开接口同步判断邮箱归属和发信，注册与找回凭据只保存在发信节点的内存中。

变更后，四个表单按 Unicode 码点显示长度、易猜模式和确认状态，建议至少 15 个字符，服务端仍接受 8 至 128 个字符，不更改已有密码与二次验证。密码登录优先匹配用户名，再按去空格、转小写后的邮箱精确匹配唯一账号。注册和找回按各自开关受理，统一响应不表示已投递。仅最近签发且 SMTP 已接受的凭据可用，10 分钟有效。注册短码累计 5 次失败即失效；重置凭据绑定原账号与鉴权版本，事务内仅一次修改生效并提升版本，提交后刷新鉴权缓存、撤销会话。升级前内存中的旧码需要重新申请。

- `GET /api/verification` 和 `GET /api/reset_password` 仍接收 `email`，开启人机校验时还需 `turnstile`。无论后续操作成功与否，前端在提交时重建一次性验证控件。注册发信同时要求注册、密码注册和邮箱验证已启用。重置发信和提交均要求密码登录已启用。
- 找回邮件只投递到唯一启用账号保存的原地址。链接查询参数编码后做 HTML 转义，支持加号。客户端继续以 `POST /api/user/reset` 提交 `email`、`token`，成功时只在禁止缓存的响应中返回新随机密码。已有邮箱绑定更换仍要求会话、操作证明和适用的新旧地址验证，重发时复核站点限制。
- 强度提示在浏览器本地执行。服务端未引入常见密码拒绝清单或泄露密码库查询，不据此认定符合 ASVS 全部要求。

## 2026-12-26 渠道管理员可见范围

**变更前** 普通编辑和敏感写入已分开授权，但读取与保存响应未使用相同边界。

**变更后** 渠道配置先按读、写、操作权限控制入口，再按 `channel.sensitive_write` 控制敏感字段。普通编辑只提交路由字段。缺少相应路由权限时授权中间件返回 403，已获普通编辑权限但试改敏感字段时沿用业务失败响应。密钥明文仍走 Root 的独立安全验证入口。详见[渠道权限和接口](architecture/authentication-and-authorization.md)。

## 2026-12-27 微信与自定义 OAuth 错误提示

**变更前** 认证服务的错误原文可能出现在页面和管理接口。

**变更后** `GET /api/oauth/wechat` 与需要登录的 `POST /api/oauth/wechat/bind` 共用授权码校验。上游明确返回失败或空标识时提示“验证码错误或已过期”。连接异常使用通用网络提示。超级管理员获取 OIDC Discovery 配置失败时可按返回的阶段或 HTTP 状态码排查，不回显上游失败正文。原有限流、账号绑定和会话规则不变。

## 2026-12-27 多节点认证配置更新

**变更前** 登录提供商和管理员权限的本地缓存更新时机不同，管理员无法核对其他节点的状态。

**变更后** 在「系统信息」的实例列表中展开同步状态，检查系统设置、管理员权限和自定义 OAuth 提供商各自的已应用版本。保存成功后仍有传播时间。重载失败会重试，旧节点需要升级才会上报。已签发会话仍遵循原有效期和撤销规则。名称冲突、权限和诊断边界见[认证与授权](./architecture/authentication-and-authorization.md#2026-12-27-跨节点权限和登录配置刷新)。
