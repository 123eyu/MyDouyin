# App 原生会话 + 纯 Go 零 WebView 接口打通说明（2026-12-30）

本文记录 MyDouyin / `opendy` 在无 WebView、无 Java、无 MSI 签名服务（可选）条件下跑通 App 搜索、作品列表、点赞、评论展开、发评论、发私信的验证结论和参数。**文档不含任何 Cookie、token、sessionid 或密钥值。**

> **重要结论（2026-12-30 实测，先读这段）**：读接口（匿名搜索/热搜/附近、登录态收件箱/评论/作品）可长期纯 HTTP 使用，不触发风控。**但写接口（点赞、评论、私信）不可用于生产**：外部 Go 客户端对某账号做一次写操作后，服务端即把该会话判为异常，之后同账号 cookie 从该客户端发来的请求一律按未登录处理（`status_code=8`）——换新鲜 cookie、对齐真实设备指纹都救不回来；真 App 自身不受影响、会话照常刷新。因此下表的写方法（`LikeAweme` / `LikeComment` / `PublishCommentApp` / `DeleteCommentApp` / `SendDirectMessageApp`）**暂不接入 MyDouyin，仅作协议与实现记录（archive）**，MyDouyin 的写仍走真 App / WebView 路径。下表中写接口「实测返回 `status_code=0` 成功」只代表该次请求的返回码，**不代表会话随后仍可用**。

## 1. 已在线实测通过的接口（正式 `opendy/sdk.Client` 方法）

| 能力 | SDK 方法 / 端点 | 关键验证参数与说明 |
|---|---|---|
| App 搜索 | `c.Search(ctx, kw, offset, count)`（`/aweme/v1/general/search/single/`） | 纯 Go `SignGET`，无 `verify_check` |
| 作者作品列表 | `c.UserPosts(ctx, secUID, cursor, count)`（`/aweme/v1/aweme/post/`） | 纯 Go `SignGET` |
| 展开一级评论 | `c.Comments(ctx, awemeID, cursor, count)`（`/aweme/v2/comment/list/`） | 纯 Go `SignGET`，实测 20 条 |
| 展开二级回复 | `c.CommentReplies(ctx, awemeID, commentID, cursor, count)`（`/aweme/v1/comment/list/reply/`） | query 用 `item_id`（视频 ID）和 `comment_id` |
| 视频点赞 / 取消赞 | `c.LikeAweme(ctx, awemeID, like)`（POST `/aweme/v1/commit/item/digg/`） | **必须 `channel_id=5200`**（`channel_id=0` 会返回 `status_code=0` 但不改真实点赞状态！）；`type=1` 赞、`type=0` 取消。响应里的 `is_digg` 字段不可靠，状态以 `/aweme/v1/aweme/detail/` 的 `user_digged` 为准 |
| 评论点赞 / 取消赞 | `c.LikeComment(ctx, awemeID, commentID, like)`（GET `/aweme/v1/comment/digg/`） | query `cid`、`aweme_id`、`channel_id=0`；**`digg_type=1` 赞、`2` 取消赞**（取消赞不能用 `0`） |
| 发评论 | `c.PublishCommentApp(ctx, AppCommentReq{...})`（POST `/aweme/v1/comment/publish/`） | 需先 `c.SetTicketGuard(...)`。纯 Go `SignPOST` + 本地纯 Go 计算的 TicketGuard REE 头。实测返回 `status_code=0, status_msg="评论成功"`。**只发一次，不重试也不跟随跳转**；结果不明时返回 `ErrWriteUnconfirmed`（见第 4 节末） |
| 删除评论 | `c.DeleteCommentApp(ctx, cid)`（POST `/aweme/v1/comment/delete/`） | 表单 `cid`、`channel_id=0`、`action=1`、`scenario=0`，本地纯 Go TicketGuard 头。实测 `status_code=0, msg="success"` |
| 拉私信会话列表 | `c.FetchIMConversations(ctx, cursor)`（Protobuf POST `https://imapi.snssdk.com/v1/message/get_message_by_init`，cmd=2043） | 纯 HTTP + App `sessionid` Cookie，无滑块验证。信封与发送不同（见第 3 节）。已退出的群不返回 |
| 发私信 | `c.SendDirectMessageApp(ctx, conv, text)`（Protobuf POST `https://imapi.snssdk.com/v1/message/send`，cmd=100） | **不需要 WebView，也不需要 TicketGuard！** 关键是 App 原生信封三要素（见第 3 节）。实测返回 `status_code=0` 和服务端真实 `ServerID` |

## 2. 会话绑定设备一致性（所有接口的前提）

App 原生 `sessionid` 绑定登录时设备的 `device_id`、`install_id` 和 `User-Agent` 机型。请求 URL 中的 `device_id`/`iid` 与 `sessionid` 所属设备不一致时，搜索/作品列表会出现空数据或 `verify_check`。

`model.Session` 新增可选字段（`omitempty`，向后兼容现有 `SessionStore` JSON）：
- `DeviceID`、`InstallID`、`DeviceType`、`UserAgent`

`opendy/sdk/client.go` 的 `prepareSigned`（所有签名请求共用）在这些字段非空时自动覆盖公共参数中的 `device_id`、`iid`、`device_type` 以及 HTTP `User-Agent` 和签名参数。Cookie 里的 `install_id` 跟随 `InstallID`；会话绑定了设备时，匿名设备的 `ttreq`、`store-region` 不再混进 Cookie，响应 Cookie 也不写回匿名设备档案。

未设置这些字段的普通/匿名会话，除版本号从 41.6.0 升到 41.7.0（及随之变化的签名）外，请求与之前一致。

仍来自匿名设备档案的参数：`device_brand`、`os_version`、`os_api`、`resolution`、`dpi`、`channel`、`cdid`、`openudid`。

## 3. 纯 HTTP 发私信（`im_wire.go`）精确信封参数

之前 `internal/dy` 的 `sendIM` 强制加载 `douyin.com` 网页执行 JS XHR，所以慢且频繁弹验证。App 原生 IM 直接走 HTTPS Protobuf：

- 域名：`https://imapi.snssdk.com`
- 路径：`/v1/message/send`
- HTTP 头：`Content-Type: application/x-protobuf`、`Cookie`（App 会话 Cookie 串）、`User-Agent`（App UA）、`X-Tt-Token`（App 会话 419 字符 Token）
- 外层信封 Protobuf 字段：
  - `1` (`cmd`) = `100`，`2` (`seq`) = 序列号，`3` (`sdk_version`) = `"1.1.3"`
  - **`4` (`token`) = App 会话的 `X-Tt-Token`（419 字符 token）**
  - `5` (`refer`) = `3`，`6` (`inbox_type`) = `0`，`7` (`build_number`) = `"0d50935:feat/pc-im-group"`
  - `8` = 子消息 `{ 100: <SendMessageBody> }`
  - `9` (`device_id`) = `"0"`，`11` (`device_platform`) = `"android"`，`14` (`version_code`) = `"410701"`
  - `15` 公共 headers KV：`session_aid="1128"`、`session_did=<会话绑定的 device_id>`、`app_name="aweme"`、`priority_region="cn"`、`user_agent=<App UA>`
  - **`18` (`auth_type`) = `4`**
  - **`21` (`biz`) = `"douyin"`，`22` (`access`) = `"douyin_main"`**
- 会话类型：群聊的 `conversation_type` 是 2，单聊是 1，取自会话信息的 `field 3`（`IMConversation.Group`）。
- `field 6` 目前固定为 `0`，没有使用会话自带的 `InboxType`。
- 拉会话列表（cmd=2043）用的是网页信封：`sdk_version="0.1.8"`、`token` 为空、`inbox_type=1`、`device_platform="douyin_pc"`、`version_code="360000"`、`biz="douyin_web"`、`access="web_sdk"`，`auth_type` 同为 `4`，`session_aid` 同为 `1128`。这套信封只用于读取，拿去发送会得到下面的 `8611`。
- 常见失败码对照：
  - 外层 `top_st=1` + `"invalid access param"`：`access` 与 `auth_type` 或信封参数不配套（例如 `access="sdk"` 不接受 `auth_type=4`）。
  - 外层 `top_st=0` 但内部回执 `check_code=8611`：使用了 `access="web_sdk"`（网页 `aid=6383` 身份）配 `aid=1128` 的 App 会话——改用 `access="douyin_main"` 后消失。
- 回复中 `SendMessageResponseBody`（在 `field 6` 内的 `cmd=100` 子消息里）：`field 1` 是服务端 `server_message_id`，`field 3` 为内部状态码（`4` 表示仅自己可见），`field 6` 为 JSON 检查回执。**有消息 ID 不等于发送成功**，还要看检查回执：`raw_check_code=1` 是仅自己可见，`status_code` 除 `0`、`8101`、`7174` 外都是失败。
- `SendDirectMessageApp` 的错误：`ErrNeedLogin`（登录失效）、`ErrVerifyRequired`（要验证）、`ErrMessageSelfVisible`（仅自己可见）、`ErrWriteUnconfirmed`（结果不明，先核对再决定是否重发），其余为抖音给出的拒绝原因。

## 4. 发评论所需的 TicketGuard 纯软件离线签名（`ticket_guard.go`）

`/aweme/v1/comment/publish/` 在网关层强制校验 TicketGuard 设备证明：不带 TicketGuard 时，即使带完整 Medusa 头也返回 **0 字节空响应**。发私信不需要它，只有高敏写接口需要。

### 本地纯软件计算原理（`req_sign_ree` 已验证与官方逐字节一致）

官方 TicketGuard SDK 支持纯软件 REE 模式，导出一次快照后可在任意机器离线计算：

- 签名消息：`"ticket=" + ticket + "&path=" + path + "&timestamp=" + timestampSec`（`timestamp` 为秒级整数，消息末尾无换行；`path` 仅为 URL 路径不含 query）
- `req_sign_ree`：以上面消息字节用 `HMAC-SHA256(key=Base64Decode(hmac_key))` 计算，结果做标准 Base64 编码
- `client-data` JSON（紧凑无空格）：
  ```json
  {"req_content":"ticket,path,timestamp","timestamp":1700000000,"ts_sign":"","ts_sign_ree":"<ts_sign_ree>","req_sign":"","req_sign_ree":"<req_sign_ree>"}
  ```
  再整体做标准 Base64 编码，放入请求头 `bd-ticket-guard-client-data`。
  官方快照里的 `ts_sign` 和 `req_sign` 有值，这里发空串，所以整个 `client-data` 与官方不同，只有 `req_sign_ree` 相同。
- **重要**：仅带 `client-data` 头不够！必须同时携带官方完整头包里的配套头（从 `X.1dcM.LIZLLL` 输出采集）：
  `bd-ticket-guard-version: 3`、`bd-ticket-guard-iteration-version: 3`、`bd-ticket-guard-ree-public-key`、`bd-ticket-guard-client-cert`、`bd-ticket-guard-key-sign`、`bd-ticket-guard-sec-ts`、`bd-ticket-guard-static-sign`、`bd-ticket-guard-static-ts-sign`、`bd-ticket-guard-request-tlb-group`、`bd-ticket-guard-display-os-version`、`token-tlb-tag`（`sttt|...`）、`session-tlb-tag`（`sttt|...`）、`sdk-version: 2`、`passport-sdk-version: 60856`、`x-tt-token-supplement`、`x-tt-passport-mfa-token`、`passport-sdk-settings`。
  这些随材料放在 `TicketGuardMaterial.StaticHeaders` 中保存；`Cookie` 与 `X-Tt-Token` 始终取当前 `Session` 的值；`User-Agent`、`Accept-Encoding` 和 `X-Gorgon` 一类签名头也不会被材料覆盖。
- `ticket` 与导出时的 `X-Tt-Token` 是同一个值。会话 token 刷新后，HMAC 仍按旧 `ticket` 计算，服务端是否接受未验证；被拒时重新导出材料。
- 发评论和删评论在断线、5xx、空响应或回包读不懂时返回 `ErrWriteUnconfirmed`，`Retryable` 对它返回 false。评论可能已经发出，先核对再决定是否重发。

## 5. 本地会话与材料文件位置（0600 权限，仅本机）

- App 会话 Cookie / `X-Tt-Token` / `device_id` / `install_id` / `UA`：`/tmp/app_native_session2.json`
  - 这个文件不能直接解码成 `model.Session`：UA 的键是 `ua`（结构体为 `user_agent`），也没有 `device_type`。要手动填 `UserAgent` 和 `DeviceType`，否则会退回匿名设备的 UA。
- TicketGuard 纯软件材料（对应 `sdk.TicketGuardMaterial` JSON）：`/tmp/app_ticketguard_material.json`
  - 字段名与 Go JSON tag 一致（`hmac_key_b64`、`ticket`、`ts_sign_ree`、`static_headers`），可直接 `json.Unmarshal` 后传给 `c.SetTicketGuard(...)`。

> 注意：`/tmp` 在 Mac 重启后会被清理。正式接入 MyDouyin 时，应通过现有加密存储（如 `securestore` 或会话 `SessionStore`）持久化保存会话与 TicketGuard 材料，不要硬编码到源码中，也不要 commit。

## 6. 有效期与到期续期方法

- 这类 App 原生 `sessionid` 会话约 **60 天**有效（不滑动续期）。纯软件 REE `ts_sign_ree` 通常随会话有效（若签名报 TicketGuard 拒绝则一并重新导出材料）。
- 本地 Mac ARM64 官方模拟器（`dyarm`，`emulator-5554`，Google API 34 `arm64-v8a`，装有官方抖音 41.7.0）仍保留运行且登录着测试账号。无窗口启动方式：
  `/tmp/run_mac_emu.py`（或 `/tmp/android-sdk-mac/emulator/emulator -avd dyarm -no-window -no-audio -no-boot-anim -gpu host -memory 4096 -port 5554 -no-snapshot`）。
- 到期后重新获取流程：
  1. `adb -s emulator-5554 root`；在 App 内短信登录官方 App（官方进程内直接登录不产生 WebView）。
  2. 从 `files/keva/repo/ttnetKevaCookieStorage` 与 `user_engagement_local_settings` 导出 App `Cookie`、`X-Tt-Token`（`token_shared_preference`）、绑定的 `did`/`installId` 和 UA。
  3. TicketGuard 材料：在本机运行临时 `frida-server`（Frida 16.7.19 android-arm64，客户端 `frida==16.7.19`），附加抖音主进程，通过 App 自身 `Context.getContentResolver()` 查询：
     - `content://com.ss.android.ugc.aweme.TicketGuardProvider/query_subprocess_sign_data` -> 取 `hmac_key`（注意在 App 进程内调用以通过 `Binder.getCallingUid()` 校验）
     - `content://com.ss.android.ugc.aweme.TokenObjectProvider/get_token_object` -> 取 `token` 与 `ts_sign` JSON 中的 `ts_sign_ree`
     - 再在 App 进程内通过 `Java.classFactory`（`loader` 设为 `TTTokenInterceptor` 的类加载器）加载 `X.1dcM`，取单例 `Q` 调用 `LIZLLL(url, path, "", ArrayList(), true, X.1ewN.valueOf('TTNET_INTERCEPTOR'))` 获取其 `LIZ` 字段返回的完整头 Map 作为 `static_headers`。
