# PROJECT_MAP.md — Agent Feature Entry Index

This file is the first-stop navigation index for existing features. It records stable entry points and cross-layer call paths so agents can avoid repeating broad repository searches.

## Required lookup workflow

1. Before locating, inspecting, debugging, or changing an existing feature, search this file by the user's terminology and the aliases listed below.
2. Open the listed route/controller/service/relay/frontend/test files that match the task, then verify the map against the current implementation.
3. Use `rg` only when the feature is absent, ambiguous, or the mapped paths are stale.
4. When a stable feature entry point is added or moved, update this map in the same change. Keep entries concise and point to source files instead of duplicating implementation details.

## Reseller ledger

Aliases: 经销商中心, 分销管理, 直推客户, 白色账本, `/reseller`.

- Independent portal and login: `web/src/routes/reseller/`, `web/src/features/reseller/`; reuses the existing encrypted login, MFA, session refresh, usage log details and table components.
- Authenticated, permission-gated, direct-referral-only read APIs: `router/api-router.go`, `controller/reseller.go`, `model/reseller.go`. Root manages reseller access; ordinary reseller grants do not grant site administration. Authorization is rechecked for each request. Historical balances and markup profit remain explicitly estimated.
- Reseller pricing matrix: `GET /api/reseller/pricing` projects every enabled model and usable group into official versus reseller cost prices; the cost multiplier comes from the authenticated reseller user's group override, and the displayed discount is an estimate from the two current multipliers.
- Permission persistence/migration: `model.ResellerAccess`, `model/main.go`; regression coverage: `controller/reseller_test.go` and `web/src/features/reseller/__tests__/`.

## Architecture shortcuts

| Layer | Primary location |
| --- | --- |
| HTTP routes | `router/` |
| Request handlers | `controller/` |
| Business and storage logic | `service/` |
| Database access | `model/` |
| Provider response/request adaptation | `relay/` and `relay/channel/` |
| Shared request/response settings | `dto/` |
| Default frontend | `web/src/` |
| Production configuration and release | `Dockerfile`, `docker-compose.yml`, `.github/workflows/ci.yml`, `scripts/deploy-production.sh` |

## Task plugins and marketplace

Aliases: 任务插件, 插件市场, 插件广场, 插件上传, 插件版本, 插件沙箱, 任务日志制品, 图片制品, 视频预览, `/api/plugin/task`, `/task-plugins`.

- Root-only plugin management routes: `router/api-router.go`; handlers: `controller/task_plugin.go`; persistence and migration: `model/task_plugin.go`, `model/main.go`; settings and runtime switch: `setting/task_plugin.go`, `model/option.go`, `common/init.go`.
- Plugin execution foundation: `pkg/jsplugin/`, independently buildable `relaykit/`, built-in plugin sources under `plugins/`, and task adaptor `relay/channel/task/jsplugin/`; the master switch is controlled by `TASK_PLUGIN_ENABLED` and the persisted `TaskPluginEnabled` option, with the current code fallback set to enabled. Generic submission/read/artifact routes: `router/task-router.go`; submit preparation: `middleware/task_plugin_submit.go`; submission and billing handoff: `relay/relay_task.go`, `controller/relay.go`; context-aware polling: `service/task_polling.go`. Build checks pass; end-to-end plugin execution remains unverified.
- Default frontend page and marketplace: `web/src/routes/_authenticated/task-plugins/index.tsx`, `features/task-plugins/`, `hooks/use-sidebar-data.ts` under `web/src/`.
- Plugin channel binding: `controller/channel.go` checks the `task_plugin.bind` permission and registry metadata; `web/src/features/channels/components/drawers/channel-mutate-drawer.tsx` selects a plugin, while `features/channels/lib/channel-form.ts` persists its key in channel `setting` JSON. Local channel type 62 avoids the existing 61 collision.
- Built-in Hailuo, Vidu, Google Veo, and Vertex video plugins support binding to New API upstream channels in `plugins/tasks/{hailuo,vidu,google,vertex-ai}/plugin.js`; route and gateway regressions live in `plugins/builtin_plugins_test.go` and provider-specific `plugins/*responses_test.go`.
- Legacy Gemini and Vertex realtime task lookups apply channel header overrides through `relay/channel/api_request.go`; the shared task fetch client strips credentials on cross-origin redirects and rejects cross-origin body replay. Coverage: `relay/channel/api_request_test.go` and `relay/relay_task_test.go`.
- Task provenance and narrow plugin view: `model/task.go`, `dto/task_plugin.go`, `service/task_plugin_audit.go`, `service/task_plugin_view.go`, `controller/relay.go`, and `service/task_billing.go`. Plugin-safe channel selection: `service/channel_select.go`, `model/channel_cache.go`, `model/ability.go`, `middleware/distributor.go`. Artifact access and media proxy: `controller/task.go`, `controller/video_proxy.go`, `middleware/task_artifact_access.go`, `service/task_artifact_access.go`; ordinary image result projection and legacy video action recognition also live in `controller/task.go`, with regressions in `controller/task_generic_test.go`. Public address and access limits: `setting/system_setting/system_setting_old.go`, `setting/system_setting/task_artifact.go`.
- Task usage pricing: `setting/billing_setting/task_plugin_pricing.go` stores expressions by plugin key and model name in the existing options table; `model/task_plugin_pricing.go`, `controller/model_pricing_config.go`, and `router/api-router.go` validate and save them through versioned `PATCH /api/option/task_plugin_pricing`. Ordinary model prices remain in `model/model_pricing_config.go`; non-task saves reject schema-less `u(...)` expressions, while supported native video models expose and validate their own usage schemas (see Native video usage expressions). `model/pricing.go` exposes public provider variants and an ordinary-channel marker for shared model names. `relay/helper/billing_expr_request.go` freezes referenced scalar request conditions; `relay/relay_task.go` reserves quota using the selected plugin's expression; `service/task_polling.go` settles completion facts from the frozen snapshot. Default frontend editor/matrix: `web/src/features/system-settings/models/task-plugin-pricing-editor.tsx`, `task-usage-pricing-editor.tsx`, `task-pricing-matrix.tsx`; public model detail and examples: `web/src/features/pricing/components/model-details.tsx`, `lib/task-expr.ts`; log display: `web/src/features/usage-logs/components/dialogs/details-dialog.tsx`. Task artifact preview/download: `web/src/features/usage-logs/components/task-artifacts.tsx` via `GET /api/task/:task_id/artifacts`, with attachment response in `controller/task.go` and `controller/video_proxy.go`. Focused storage/billing tests: `model/task_plugin_pricing_test.go`, `pkg/billingexpr/task_usage_settle_test.go`; end-to-end execution remains unverified.

Kling 2.6/3/4.0/Flash and Wan 3.0 customer price cards and grouped retail quotes use `model/video_retail.go`, `controller/pricing.go`, and `web/src/features/pricing/components/retail-video-prices.tsx`. Customer usage log filtering is in `model/log.go`. Operator pricing continues to use the versioned model pricing API.

## Native video usage expressions

Aliases: 原生视频表达式计费, Seedance 定价, 视频价格矩阵, native video billing, TokenMart, Kling credits, Gemini Omni tokens, Omni Flash 1.2, `omni_flash-1.2`.

- `omni_flash_*` / `omni_flash-*` models (OpenAI-compatible channel, `POST /v1/videos` passthrough in `relay/channel/task/sora/adaptor.go`) use the `omni_flash` meter: `seconds`, `resolution`, `operation` (edit when `video_url` or `source_video_url` is present), priced per call in a visual operation × resolution matrix. Public docs: `docs/api-site/pages/omni-flash.html`.

- Native model/adaptor usage schemas and bounded estimates/completion facts: `pkg/videoexpr/schema.go`, `usage.go`; native adaptor handoff: `relay/channel/task/taskcommon/helpers.go`.
- Mapped native models, admin snapshot/save validation, and public pricing metadata: `model/native_video_pricing.go`, `model/model_pricing_config.go`, `model/pricing.go`; existing versioned model-pricing routes: `controller/model_pricing_config.go`, `router/api-router.go`.
- Submission reserves from `u(...)` and freezes the meter/expression/request conditions in `relay/relay_task.go`, `relay/task_expression_billing.go`, `relay/helper/billing_expr_request.go`, and `pkg/billingexpr/types.go`; polling overlays authoritative completion quantities and settles in `service/task_polling.go` / `service/task_billing.go`. Seedance can fall back to a frozen legacy price when expression execution fails; other legacy pricing and plugin-scoped pricing retain their paths.
- Frontend reuses `web/src/features/system-settings/models/model-pricing-sheet.tsx`, `task-usage-pricing-editor.tsx`, and `task-pricing-matrix.tsx`; the admin panel forwards usage examples from `web/src/features/model-pricing/model-pricing-panel.tsx`.
- Scope, configuration examples, and local validation: `docs/native-video-expression-pricing.md`; regressions: `pkg/videoexpr/usage_test.go`, `model/native_video_pricing_test.go`, `relay/native_video_expression_test.go`, `relay/helper/native_video_request_test.go`, `service/native_video_billing_test.go`.

## Kling 4.0 video generation

Aliases: Kling 4.0, 可灵 4.0, Kling 4.0 Flash, kling-official-video (O1KEY 可灵（官方格式）; absorbed tokenmart-kling / kling-official-plugin), TokenMart 可灵, 可灵根路径, Kling 4.0 文生视频, Kling 4.0 图生视频, Kling 4.0 Omni, `/kling/omni-video/kling-4.0`, `/kling/tasks`.

- Public submission and task lookup routes: `router/video-router.go`; official-body conversion: `middleware/kling_adapter.go`; model routing, validation, upstream submission and `/tasks` polling: `relay/channel/task/kling/adaptor.go`, `video40.go`.
- Unified task API routes (`/{text-to-video|image-to-video|omni-video}/{model}`, `GET/POST /tasks`) are registered at the root and under `/kling` in `router/video-router.go`. Kling 3.0 Motion Control is also served at the root `/motion-control/kling-3.0` (official envelope, listed by `/tasks` through `model.Kling40TaskActions`; the envelope choice is `kling.UsesKlingOfficialEnvelope`), and elements/voices at both `/v1/general/*` and `/kling/v1/general/*`. Public docs use only the root paths (`docs/api-site/pages/kling-3.html`, `kling-4.html`, `image-kling.html`); route parsing `unifiedKlingRoute` in `relay/channel/task/kling/video40.go`, Kling 3.0 text/image validation in `video30.go`. A Kling channel may bind `kling-official-video` (direct Kling) or `kling-official-plugin` (unified-API-only upstreams such as TokenMart, `deploy/task-plugins/kling-official-plugin/` with `prices.json`); the allowed pairs are `constant.OfficialVideoPluginAllowed`.
- Kling 4.0/Flash task plugin and operator prices: `deploy/task-plugins/kling-official-video/` (one plugin for every upstream of the official API: Kling with AK|SK or a Bearer key, TokenMart with a Bearer key; bound on a Kling channel; also serves Image 4.0) and `deploy/task-plugins/official-video-prices.json`. Native expression usage and the Kling 4.0 duration meter: `pkg/videoexpr/schema.go`, `usage.go`; task settlement: `service/task_polling.go`; model ratio: `setting/ratio_setting/model_ratio.go`; public task projection: `controller/relay.go`, `relay/relay_task.go`. Video artifact recognition: `controller/task.go` and both frontend task-log action lists.
- Downstream contract and examples: `docs/kling-4-video.md`, public API page `docs/api-site/pages/kling-4.html`; focused coverage: `relay/channel/task/kling/video40_test.go`, `middleware/kling_adapter_test.go`, `pkg/videoexpr/usage_test.go`.

## Channel health-check scheduling

Aliases: 渠道自动检测, 仅检测自动禁用渠道, 检测并发, auto_ban_only, channel_test_concurrency.

- Monitor mode/concurrency defaults and bounds: `setting/operation_setting/monitor_setting.go`; option write validation: `model/option.go`.
- Scheduled/manual task dispatch, channel selection, bounded worker pool and health-result handling: `controller/channel-test.go`; existing task runner: `controller/system_task_handlers.go` and `service/system_task.go`.
- Settings UI: `web/src/features/system-settings/models/routing-reliability-section.tsx`, with page defaults in `features/system-settings/models/index.tsx` and registry mapping in `features/system-settings/models/section-registry.tsx`.

## Channel priority drag ordering

Aliases: 渠道拖拽排序, 渠道优先级, drag mode, priority tiers.

- API route and handler: `router/channel-router.go`, `controller/channel_priority.go`; priority planning, conflict checks, and persistence: `model/channel_priority.go`.
- Frontend table, controls, guide, and reorder hooks: `web/src/features/channels/components/channels-table.tsx`, `channel-priority-controls.tsx`, `channel-priority-guide.tsx`, `web/src/features/channels/hooks/use-channel-priority-drag.ts`, `use-channel-priority-order.ts`. API calls: `web/src/features/channels/api.ts`.
- Regressions: `model/channel_priority_test.go`, `web/src/features/channels/components/__tests__/priority-order.test.tsx`, `priority-guide.test.tsx`.

## Email delivery and notification preferences

Aliases: Resend, SMTP, 邮件服务商, 通知开关, 余额提醒, 渠道通知.

- Provider selection and delivery: `common/email.go`, `common/email_resend.go`; option defaults and validation: `model/option.go`, `controller/option.go`; admin UI: `web/src/features/system-settings/integrations/email-settings-section.tsx` and `email-settings-schema.ts`.
- User preferences and localized delivery: `relaykit/dto/user_settings.go`, `dto/user_settings.go`, `controller/user.go`, `service/user_notify.go`, `service/quota.go`, `service/account_security.go`; user UI: `web/src/features/profile/components/tabs/notification-tab.tsx`.
- Regressions: `controller/email_delivery_test.go`, `service/user_notify_test.go`, `web/src/features/system-settings/integrations/__tests__/email-settings-section.test.tsx`.

## Qwen multimodal embeddings

Aliases: qwen3-vl-embedding, 通义多模态向量, DashScope vision embedding.

- Aliyun native embedding conversion and response usage: `relay/channel/ali/embedding.go`, `relay/channel/ali/adaptor.go`, `relay/channel/ali/dto.go`; shared embedding input: `relaykit/dto/embedding.go`.
- Regression: `relay/channel/ali/adaptor_test.go`.

## User request monitoring

Aliases: 用户请求监控, 生图请求监控, user request monitor, per-user task watch.

- Read-only user-scoped task lifecycle and usage-log watcher: `scripts/monitor-user-requests.py`; persistent systemd template: `deploy/newapi-user-request-monitor@.service`. It records task IDs, status, model, channel, timing summary, failure reason, and usage-log metadata without prompts, media, or credentials. Runtime output is under ignored `.request-monitor/`.

## Request body audit snapshots

Aliases: 请求体记录, 请求参数快照, request body audit, request snapshot.

- Bounded request capture and Base64/media/credential filtering: `relay/common/request_audit.go`; capture is attached to relay, task, async-image, and Midjourney submission paths in `controller/relay.go`, `controller/generate_image.go`, `relay/relay_task.go`, and `controller/relay.go`.
- Administrator-only log projection: `service/log_info_generate.go`, `service/relay_error.go`, `service/task_billing.go`, `service/async_image.go`, and `relay/mjproxy_handler.go`. Query and retention limits: `docs/operations/request-body-audit.md`.

## Global channel retry policy

Aliases: 最大重试, 重试设置, RetryTimes, Max Retries, `/api/channel/ops`, `/api/option/request_policy`.

- Channel-list badge: `web/src/features/channels/index.tsx`; editable routing policy: `web/src/features/system-settings/request-policies/routing-section.tsx`, `routing-form.ts`, `api.ts`.
- Read routes and handlers: `router/channel-router.go` / `controller/channel.go` for the badge, `router/api-router.go` / `controller/request_policy.go` for the settings page.
- Persisted option, runtime snapshot, and database reload: `model/request_policy.go`, `model/option.go`; relay retry loop: `controller/relay.go`. Regression: `model/request_policy_test.go`.

## Model-name exclusions and affinity templates

Aliases: 模型名排除, thinking 后缀白名单, re: 模型规则, Codex 亲和性模板.

- Exact and `re:` model-name exclusions, plus real model IDs ending in effort words: `setting/model_setting/global.go`; OpenAI suffix guard: `setting/reasoning/suffix.go`. Settings copy: `web/src/features/system-settings/models/global-settings-card.tsx`.
- Codex CLI header pass-through templates: `setting/operation_setting/channel_affinity_setting.go` and `web/src/features/system-settings/general/channel-affinity/constants.ts`; saved rules remain persisted through existing option keys.

## Frontend request failures, public documents, and legacy console addresses

Aliases: 请求失败, 业务失败, 提示去重, 公共文档缓存, ETag, 旧地址兼容, `/console`.

- Error payload/cause traversal, cancellation, safe messages and business-success guard: `web/src/lib/server-error-message.ts`; per-error notification ownership: `web/src/lib/handle-server-error.ts`. Authentication error mappings and safe presentations remain compatible with `lib/secure-verification.ts`.
- Shared query/mutation error policy: `web/src/lib/query-client.ts`, initialized by `web/src/main.tsx`; Axios transport retains its raw response contract in `web/src/lib/http-client.ts`. Ordinary request failures are notified at the final query or local caller boundary; 401 keeps the existing session-expiry presentation. Batch coverage and later payment/security boundaries are recorded in `docs/reviews/ui-batch-3b-validation-2026-09-14.md`.
- Public document routes: `router/api-router.go`; handlers: `controller/misc.go`; content revalidation and response envelope: `controller/revalidated_response.go`; weak validators: `common/etag.go`. Only notice, about, home content, user agreement and privacy policy participate. Frontend callers: `lib/api.ts`, `features/about/api.ts`, `features/legal/api.ts` (the public home page was removed 2026-12-16: `web/src/routes/index.tsx` redirects `/` to `/sign-in` or `/dashboard`); private requests retain no-store.
- Legacy non-login addresses: `web/src/lib/legacy-route.ts`, applied before route loading in `web/src/routes/__root.tsx`; query parameters and fragments are preserved. Login migration belongs to the security batch.
- Fresh edit-detail guards: `web/src/features/channels/components/drawers/channel-mutate-drawer.tsx`, `web/src/features/users/components/users-mutate-drawer.tsx`; display-target isolation: `web/src/features/usage-logs/components/dialogs/user-info-dialog.tsx`; unavailable permission catalogs remain distinct from successful empty catalogs in `features/users/api.ts`. Settings saves reject business failures in `features/system-settings/hooks/use-update-option.ts`. Optional diagnostics can suppress both query error notification and 500 redirect with query meta.
- Focused regression entry points: `controller/revalidated_response_test.go`, `web/src/lib/server-error-message.test.ts`, `web/src/lib/__tests__/server-error-notifications.test.ts`.

## Playground requests, message editing, and overview guide

Aliases: 在线测试, 停止生成, 流式回复, 消息编辑, 未保存提醒, 概览向导, `/playground`, `/dashboard/overview`.

- Frontend routes: `web/src/routes/_authenticated/playground/index.tsx`, `routes/_authenticated/dashboard/$section.tsx`; feature entries: `features/playground/index.tsx`, `features/dashboard/index.tsx` under `web/src/`.
- Existing server path: `POST /pg/chat/completions` in `router/relay-router.go`, guarded by UserAuth and Distribute; `controller/playground.go` builds user/temporary-token context and calls `controller/relay.go`. Provider and billing behavior stays in the existing relay/service chain.
- Request generation and buffered-message isolation: `web/src/features/playground/hooks/use-chat-handler.ts`; asynchronous SSE lifecycle: `hooks/use-stream-request.ts` under that feature. Stopping preserves buffered text, while superseded/unmounted requests cannot update the current reply. Credential refresh timing belongs to the security batch.
- Edit discard confirmation and dirty-refresh warning: `features/playground/components/message/playground-message-editor.tsx` under `web/src/`, using the shared ConfirmDialog. This does not guard all router navigation.
- Shared streaming text presentation: `web/src/components/ai-elements/response-fade.ts`, `response.tsx`, `response-renderer.tsx`, `response-renderer-inline.tsx`, `reasoning.tsx`, and the dedicated block in `styles/index.css`; body and reasoning parser IDs stay separate.
- Overview guide and header action: `web/src/features/dashboard/components/overview/overview-dashboard.tsx`; existing onboarding state remains in the dashboard hooks.
- Focused regressions: `features/playground/hooks/use-stream-request.test.ts`, `use-chat-handler.test.ts`, `components/message/__tests__/playground-message-editor.test.tsx` under `web/src/`. Evidence: `docs/reviews/ui-batch-3c-validation-2026-09-14.md`.

## Account security, verification, and audit logs

Aliases: 安全与访问, 登录会话, 统一验证, Passkey 验证, 2FA 验证, 访问令牌, 操作审计, Telegram OAuth, `/api/verify`, `/api/audit`.

- Security routes and authorization: `router/api-router.go`, `middleware/auth.go`, `middleware/audit.go`, `service/authz/`.
- Unified sensitive-operation proof flow: `controller/secure_verification.go`, `middleware/secure_verification.go`, `service/security_verification.go`, `service/auth_token.go`.
- Login verification and session lifecycle: `controller/login_verification.go`, `controller/auth_session.go`, `service/auth_session.go`, `model/user_session.go`.
- Password login encryption switch/key endpoint: `controller/user.go`, `controller/misc.go`; crypto and single-slot persistence: `common/password_crypto.go`, `model/password_crypto.go`; both migration paths register `LoginEncryptionKey` in `model/main.go`. Frontend wiring: `web/src/features/auth/api.ts`, `features/auth/lib/password-encryption.ts`, `features/auth/sign-in/components/user-auth-form.tsx` under that frontend. Session-result guards: `routes/(auth)/sign-in.tsx`, `routes/_authenticated/route.tsx`; signup verification consumption: `features/auth/hooks/use-email-verification.ts`, `features/auth/sign-up/components/sign-up-form.tsx`; shared expiry/stale callback isolation: `components/turnstile.tsx`. Acceptance: `docs/reviews/ui-batch-6a-validation-2026-09-14.md`.
- Access-token lifecycle and audits: `controller/access_token.go`, `controller/audit.go`, `middleware/audit.go`, `model/audit_log.go`, `model/user.go`.
- Account password policy/hash, email/binding operations, and Telegram OAuth: `common/account_password.go`, `controller/user.go`, `controller/email_binding.go`, `controller/custom_oauth.go`, `model/account_security.go`, `oauth/telegram.go`.
- GitHub OAuth stable numeric ID and legacy binding guard: `oauth/github.go`, `controller/oauth.go`, `model/user.go`; regression: `controller/oauth_legacy_binding_test.go`. Browser-bound OAuth flow and session checks: `controller/oauth_browser_binding_test.go`.
- Frontend entry points: `web/src/features/security/`, `web/src/features/auth/secure-verification/`, `web/src/features/usage-logs/audit/`.

## Passkey domains, enrollment and verification

Aliases: 多域名 Passkey, 兼容域名, RP ID, RPID, WebAuthn, 域名删除确认.

- Routes: `router/api-router.go`; main login/enrollment/step-up/status/reset: `controller/passkey.go`; additional login verification: `controller/login_verification.go`. Both login paths must be considered for domain selection.
- WebAuthn configuration and origin/RP resolution: `service/passkey/service.go`; challenge/security transaction payload and consumption: `service/passkey/session.go`; user adapter: `service/passkey/user.go`.
- Credential storage and registration/assertion/auth-version updates: `model/passkey.go`; nullable `rp_id` binds new registrations and learns legacy bindings only after valid signatures. Both migration paths register its model in `model/main.go`. Domain settings snapshots: `setting/system_setting/passkey.go`; selected-transaction WebAuthn configuration: `service/passkey/service.go`.
- Root domain preview/confirmation endpoint `PUT /api/option/passkey/domains`: `controller/option.go`; transaction, impact count, stale confirmation and credential-write serialization: `model/passkey_option.go`; ordinary/bulk option and cache loading integration: `model/option.go`. Domain audit excludes confirmation/credential values: `controller/audit.go`; focused contract tests: `controller/passkey_domains_test.go`.
- Default frontend: `web/src/features/system-settings/auth/passkey-section.tsx`, `features/auth/passkey/`, `features/auth/sign-in/components/user-auth-form.tsx`, `features/auth/secure-verification/`, `features/security/components/passkey-card.tsx`, and `lib/passkey.ts` under that frontend.
- Multi-domain implementation scope: `docs/reviews/ui-batch-6c-scope-2026-09-14.md`; backend/isolated SQLite progress: `docs/reviews/ui-batch-6c-backend-progress-2026-09-14.md`. Completed frontend and focused three-database/local runtime acceptance: `docs/reviews/ui-batch-6c-validation-2026-09-14.md`; final isolated candidate is 127.0.0.1:3356, with nullable legacy credential migration and confirmed domain removal. Production is not deployed.

## OAuth access policies and Chat credential imports

Aliases: OAuth 策略模板, 信任等级, 组织或角色, 拒绝提示, OAuth 浏览器绑定, Chat 配置链接, AQBot, `{aqbotConfig}`, `/chat2link`.

- Root-only provider configuration routes: `router/api-router.go`; CRUD and safe response projection: `controller/custom_oauth.go`; existing policy storage/validation: `model/custom_oauth_provider.go`. Trusted provider userinfo evaluation, missing/invalid numeric field rejection, and denial-message rendering: `oauth/generic.go`; regression: `oauth/access_policy_templates_test.go`.
- Login state creation/callbacks: `controller/oauth.go`. Login flows persist a browser-cookie binding hash inside the existing auth-flow payload and reject missing/mismatched cookies before provider requests; bind/verify retain authenticated session/proof checks. Secure mode applies `middleware/auth_origin.go` to state creation and uses a host-only HttpOnly browser cookie; configuration is in `common/session_cookie.go`. Focused contracts: `controller/oauth_browser_binding_test.go`, `controller/auth_flow_test.go`, `controller/telegram_test.go`.
- OAuth policy and denial-message examples: `web/src/features/system-settings/auth/custom-oauth/components/access-policy-templates.ts`, applied by `provider-form-dialog.tsx` in that directory. Login initialization errors: `web/src/features/auth/hooks/use-oauth-login.ts`; callback route: `web/src/routes/oauth/$provider.tsx`.
- Chat placeholders and existing client import protocols: `web/src/features/chat/lib/chat-links.ts`. Credential retrieval with in-flight user/session guards: `features/chat/hooks/use-active-chat-key.ts`; keyless Chat2Link navigation: `routes/_authenticated/chat2link.tsx`; explicit sidebar external-link actions: `components/layout/components/chat-presets-item.tsx`, all under that frontend.
- Playground fresh authentication: `web/src/features/playground/hooks/use-stream-request.ts`, `features/playground/api.ts`. Non-stream generation uses the existing single-use authorization preflight and cannot be replayed by 401 refresh. Frontend regressions: Chat `chat2link.test.tsx`, `lib/chat-links.test.ts`, `hooks/use-active-chat-key.test.tsx`; Playground `api-auth.test.ts`, `hooks/use-stream-auth.test.ts`; auth `hooks/use-oauth-login.test.ts`.

- Local validation and risk boundaries: `docs/reviews/ui-batch-6b-validation-2026-09-14.md`.

## Embedded frontend and build artifacts

Aliases: 内嵌前端, 单一前端, 静态资源, HTML/JS 哈希.

- Build configuration/entry template: `web/rsbuild.config.ts`, `web/index.html`; generated production assets: `web/dist/`. Go embeds the single bundle in `main.go`; static serving: `router/web-router.go`.
- `Dockerfile` runs the root `web/` build and copies `web/dist/` into the Go stage. `theme.frontend` no longer switches runtime bundles.
- Verify that generated HTML entry scripts/styles exist before embedding; a successful build exit alone does not prove generated files were updated.

## Model, vendor, and conflict-aware pricing management

Aliases: 模型管理, 厂商管理, 模型可见性, 元数据同步, 定价冲突, pricing sync, vendor merge, `/api/models`, `/api/vendors`, `/api/option/model_pricing`.

- Routes and controllers: `router/api-router.go`, `controller/model_meta.go`, `controller/model_sync.go`, `controller/model_pricing_config.go`, `controller/vendor_meta.go`, `controller/ratio_sync.go`.
- Storage, optimistic versions, and cross-database mutations: `model/model_meta.go`, `model/model_metadata_sync.go`, `model/model_pricing_config.go`, `model/vendor_management.go`.
- Frontend model/vendor workflows: `web/src/features/models/`, `web/src/features/model-pricing/`, `web/src/features/system-settings/models/upstream-ratio-sync.tsx`.

## Group pricing and special ratio rules

Aliases: 分组定价, 特殊倍率, 闪电快速设置, 分组内按模型倍率, GroupGroupRatio, GroupRatio, GroupModelRatio, UserUsableGroups.

- Active frontend form and visual editor: `web/src/features/system-settings/models/group-ratio-form.tsx`, `web/src/features/system-settings/models/group-ratio-visual-editor.tsx`; the lightning quick-add dialog is `web/src/features/system-settings/models/group-quick-add-dialog.tsx` and batches selectable target groups into `GroupGroupRatio` overrides. Focused UI coverage: `web/src/features/system-settings/models/__tests__/group-ratio-quick-add.test.tsx`.
- Option persistence and effective ratios: `model/option.go`, `setting/ratio_setting/group_ratio.go`.
- Per-model group ratios (`GroupModelRatio` option, `{group: {model or prefix*: ratio}}`): the single billing rule is `ResolveGroupRatio` in `setting/ratio_setting/group_model_ratio.go` (a model rule replaces the group ratio; a user special ratio keeps its proportion), reached through `HandleGroupRatio` in `relay/helper/price.go` and the realtime path in `service/quota.go`. Display: `controller/pricing.go` (`group_model_ratios` per model), `controller/reseller.go`; log fields `group_default_ratio`/`group_model_ratio` from `service/log_info_generate.go` and `service/task_billing.go`. Editor (group tree with a model picker fed by admin `GET /api/group/models` in `controller/group.go`): `web/src/features/system-settings/models/group-model-ratio-settings.tsx` on the Group Pricing page. Tests: `setting/ratio_setting/group_model_ratio_test.go`, `relay/helper/group_model_ratio_test.go`, `controller/pricing_group_model_ratio_test.go`.
- Per-user group ratios (用户专属倍率): table `user_group_ratios` in `model/user_group_ratio.go` (loaded with the options), resolver `ResolveUserGroupRatio` in `setting/ratio_setting/user_group_ratio.go` (user + group + model → user + group → existing rules; final, not scaled), root APIs `/api/option/user_group_ratio` (list, save, `preview`) in `controller/user_group_ratio.go`. Editor: `web/src/features/system-settings/models/user-group-ratio-settings.tsx` (third tab of Group Pricing, `group-pricing-tabs.tsx`); user drawer card `web/src/features/users/components/user-special-prices-card.tsx`. Tests: `setting/ratio_setting/user_group_ratio_test.go`, `model/user_group_ratio_test.go`, `controller/user_group_ratio_test.go`.

## Pricing input currency and readonly time conditions

Aliases: 定价输入币种, USD 换算, 当前时段预览, 时间条件, 定价编辑滚动, `/api/option/model_pricing`.

- Existing administrator pricing route/controller and versioned storage: `router/api-router.go`, `controller/model_pricing_config.go`, `model/model_pricing_config.go`; frontend save contract: `web/src/features/model-pricing/api.ts`, `pricing.ts`.
- USD-owned inputs, display-currency selection and browser preference: `web/src/features/model-pricing/currency.ts`, `pricing-amount-input.tsx`, `pricing-currency-selector.tsx`, `web/src/stores/pricing-preferences-store.ts`. Editor and shared scroll/footer: `web/src/features/system-settings/models/model-pricing-sheet.tsx`, `model-pricing-inputs.tsx`, `tiered-pricing-editor.tsx`; legacy local video prices remain supported.
- Readonly bounded AST and condition descriptions: `web/src/features/pricing/lib/billing-expression/`; backend capability guard lives in `parser.ts`. Supported time branches are adapted in `lib/time-price.ts` and used by `lib/dynamic-price.ts`, model cards/price/cache cells, details and the editor preview. Complex unsupported expressions retain their source.
- Shared visible-page minute clock: `web/src/features/pricing/hooks/use-billing-time.ts`; enabled explicitly on current-time previews and never on historical log breakdowns. Backend time functions and frozen billing contracts remain in `pkg/billingexpr/run.go`, `types.go`, `expr.md`.
- Focused save/precision and time-boundary regressions: `web/src/features/model-pricing/__tests__/editor-currency.test.tsx`, `__tests__/pricing.test.ts`, `web/src/features/pricing/lib/__tests__/time-rule-expr.test.ts`.

## Per-request expressions and image cache billing

Aliases: fixed(), 按次表达式, 混合计费, img_cr, 图片缓存计费, request_rules, billing_tokens.

- Expression validation, reserved identifiers and request-rule tracing: `pkg/billingexpr/compile.go`, `fixed.go`, `run.go`; additive snapshot/unit fields and quota conversion: `types.go`, `settle.go`. Design contract: `pkg/billingexpr/expr.md`.
- Administrator draft preview/conversion: `POST /api/option/model_pricing/preview` and `/convert` in `router/api-router.go`, `controller/model_pricing_config.go`, `model/model_pricing_config.go`, `model/model_pricing_conversion.go`; legacy image request multipliers: `model/legacy_dalle_pricing.go`. Drafts are detached and readonly; explicit saves retain optimistic versions. Detached completion defaults share `setting/ratio_setting/model_ratio.go:ResolveCompletionRatio`.
- Default frontend condition documents/source-span serialization: `web/src/features/pricing/lib/billing-expression/visual.ts`; conditional editor and request simulation: `features/system-settings/models/tiered-pricing-editor.tsx`, `visual-billing-document-editor.tsx`, `visual-condition-tree.tsx`, `request-simulation.tsx` under that frontend. Currency-owned prices reuse `features/model-pricing/pricing-amount-input.tsx`; conversion confirmation and live preview: `features/model-pricing/pricing-conversion-dialog.tsx`, `api.ts`, `features/system-settings/models/model-pricing-sheet.tsx`. The capability guard enables fixed/img_cr and continues blocking usage pricing. Focused contracts: `model/model_pricing_conversion_test.go`, frontend `billing-expression/visual.test.ts`; local acceptance: `docs/reviews/ui-batch-5b2-validation-2026-09-14.md`.
- Existing pricing save route/controller/storage: `router/api-router.go`, `controller/model_pricing_config.go`, `model/model_pricing_config.go`; expression save validation: `setting/billing_setting/tiered_billing.go`. Usage-derived `u(...)` pricing remains blocked until a configured usage schema is implemented.
- Pre-consume and frozen request input: `relay/helper/price.go`, `billing_expr_request.go`; retry/image reservation: `service/image_billing.go`, `tiered_settle.go`; synchronous text/audio settlement: `service/text_quota.go`, `quota.go`; shared unit/cache log metadata: `service/log_info_generate.go`.
- Cache detail DTO and presence-preserving copies: `dto/openai_response.go`; image/Responses normalization: `relay/channel/openai/relay_image.go`, `relay_responses.go`, `relay_responses_compact.go`. Explicit `img_cr` separates only validated overlap; legacy expressions retain their previous normalization.
- Async submission/frozen scalar projection: `controller/async_image.go`, `controller/generate_image.go`; typed OpenAI cache extraction and worker settlement: `service/task_billing.go`, `generate_image.go`, `async_image.go`. New task snapshots record units/quantities and use shared opt-in token normalization; historical snapshots retain their task normalization. Referenced literal non-credential headers are frozen into snapshots; dynamic/credential header expressions are rejected before async pre-consume. Native Gemini freezes canonical generation settings and validates shared output-token/count bounds. Gemini workers share modality/cache extraction. Audio request-unit/zero-usage settlement and ordinary/streaming/compact Responses output details are verified. Task saturation emits request-correlated warnings; `model/log.go` merges admin metadata in completion/quota/other updates so audit markers survive. Batch 5B-1 is locally complete; editor/detail integration remains in 5B-2/3. Focused new regressions: `pkg/billingexpr/fixed_test.go`, `service/tiered_image_cache_test.go`, `setting/billing_setting/tiered_billing_test.go`, `relay/channel/openai/image_cache_usage_test.go`, `service/tiered_async_billing_test.go`, `controller/async_billing_headers_test.go`, `service/tiered_gemini_usage_test.go`, `service/tiered_audio_billing_test.go`; non-admin saturation projection: `model/log_format_test.go`. Current evidence: `docs/reviews/ui-batch-5b1-progress-2026-09-14.md`, `ui-batch-5b1-async-progress-2026-09-14.md`, `ui-batch-5b1-gemini-progress-2026-09-14.md` and final acceptance `ui-batch-5b1-validation-2026-09-14.md` in the same directory.

## Model square and hourly performance health

Aliases: 模型广场, 模型价格, 24 小时健康条, 零价, `/pricing`, `/api/perf-metrics/summary`.

- Catalog route and price data: `router/api-router.go`, `controller/pricing.go`, `model/pricing.go`; default frontend: `web/src/features/pricing/index.tsx`, `components/model-card.tsx`, `components/pricing-toolbar.tsx`, `lib/price.ts` under that feature. Explicit zero prices remain distinct from missing values; unit/recharge switches affect display only.
- Task-plugin catalog metadata and independently priced provider variants come from the active `pkg/jsplugin` routing generation in `model/pricing.go`; `features/pricing/components/model-details.tsx` lets users switch between ordinary-channel and plugin prices when a model name is shared. `features/pricing/lib/filters.ts` and `components/pricing-sidebar.tsx` include plugin variants in the task-billing filter while keeping shared models in their ordinary token/request category. Plugin task execution has not had end-to-end acceptance.
- Fixed/image unit and image-cache prices share `features/pricing/lib/billing-expr.ts`, `billing-expression/display.ts`, `structure.ts`, `dynamic-price.ts`, `time-price.ts` and `components/dynamic-pricing-breakdown.tsx` under the default frontend. Historical log snapshots/normalized counts are read by `features/usage-logs/types.ts`, `lib/format.ts`, `components/dialogs/details-dialog.tsx`; no current-time recalculation is enabled in logs. Built-in expression fallback and legacy-zero/explicit-mode precedence: `setting/billing_setting/builtin_billing.go`, `tiered_billing.go`, `setting/ratio_setting/model_ratio.go`; admin readonly exposure: `controller/option.go`. Local acceptance: `docs/reviews/ui-batch-5b3-validation-2026-09-14.md`; focused contracts: `setting/billing_setting/builtin_billing_test.go`, frontend `features/pricing/lib/dynamic-price.test.ts`, `features/usage-logs/lib/format.test.ts`.
- Public/user performance authorization and active-group filtering: `router/api-router.go`, `controller/perf_metrics.go`; aggregation and storage: `pkg/perf_metrics/metrics.go`, `pkg/perf_metrics/types.go`, `model/perf_metric.go`, `setting/perf_metrics_setting/config.go`.
- Summary adds `recent_success_series` with 24 hourly timestamps and nullable success rates, plus server snapshot/window timestamps. Minute buckets are weighted by request count, the last bar is the current partial hour, and existing summary/three-sample fields remain unchanged. Request counts remain private.
- Frontend API/types: `web/src/features/performance-metrics/`; health display and shared polling: `web/src/features/pricing/components/model-perf-badge.tsx`, `components/model-card-grid.tsx`. Older backends without hourly series show gray bars rather than synthesizing data.
- Regression entry points: `pkg/perf_metrics/metrics_test.go`, `web/src/features/pricing/__tests__/model-cards.test.tsx`.

## Advanced-custom route splitting and management routes

Aliases: 高级自定义渠道, 路由分流, client model matching, 模型列表路由, 余额查询路由, `/v1/models`, `/v1/dashboard/billing/credit_grants`.

- Route schema, model/regex matching, fallback ordering, and validation: `dto/channel_settings.go`.
- Relay route selection and management request construction: `relay/channel/advancedcustom/adaptor.go`.
- Upstream model discovery and balance queries: `controller/channel_upstream_update.go`, `controller/channel-billing.go`.
- Visual editor: `web/src/features/channels/components/dialogs/advanced-custom-editor-dialog.tsx`, `web/src/features/channels/lib/advanced-custom.ts`.

## Channel form drafts and model discovery

Aliases: 渠道创建/编辑, 草稿模型发现, 内联选模, 分类选模, `/api/channel/fetch_models`.

- Default frontend form/save path: `web/src/features/channels/components/drawers/channel-mutate-drawer.tsx`, `hooks/use-channel-mutate-form.ts`, `lib/channel-form.ts` under that feature. Local provider numbers are authoritative in `constants.ts`; AdvancedCustom helpers re-export its number 59, while TencentVideo remains 58.
- Provider selection and configuration pages: `components/drawers/channel-provider-picker.tsx`, `components/drawers/channel-configuration.tsx`, `lib/channel-configuration.ts` under that feature; existing local types remain selectable, and configuration drafts stay mounted while switching pages or opening the provider picker. Validation switches to the owning page before focusing the field. Shared provider logo: `components/channel-type-logo.tsx`.
- Inline selection: `web/src/features/channels/components/channel-model-discovery.tsx`, `components/upstream-model-selection.tsx`, `lib/model-categories.ts` under that feature; changes update the form only. Connection changes/close invalidate and abort browser discovery without discarding selected models.
- Authorization: `router/channel-router.go`; unsaved POST discovery retains ChannelSensitiveWrite, saved GET discovery retains ChannelOperate. Frontend transport: `web/src/features/channels/api.ts`.
- Provider-specific address hints: read-authorized `GET /api/channel/default_base_urls` in `router/channel-router.go` / `controller/channel.go` returns current `constant.ChannelBaseURLs` without empty entries. Default frontend uses placeholders only and falls back locally on failure. Regression: `controller/channel_defaults_test.go`, `router/channel_router_test.go`.
- Vertex API-key mode stores its optional Google project in `settings.vertex_project_id`; the DTO is `relaykit/dto/channel_settings.go`, request URL/header handling is in `relay/channel/vertex/adaptor.go`, and the form mapping is in `web/src/features/channels/lib/channel-form.ts`.
- Mapping direction/help and visual/JSON drafts: `web/src/features/channels/components/model-mapping-editor.tsx`; its controlled-value feedback preserves unfinished rows, while external resets replace the mapping. Regression: `components/model-mapping-editor.test.tsx`, `components/drawers/channel-configuration.test.tsx` under the channel feature.
- POST preview builder: `controller/channel_model_preview.go`; handler `controller/channel.go`; shared model-list routing/HTTP behavior `controller/channel_upstream_update.go`. Draft optional fields distinguish omitted from explicit empty values; detached previews retain unknown settings, use enabled saved keys without advancing polling, and cannot refresh saved Codex credentials.
- Regression entries: `controller/channel_model_preview_test.go`, `web/src/features/channels/components/__tests__/upstream-model-selection.test.tsx`, `web/src/features/channels/lib/__tests__/channel-type-options.test.ts`.

## Redemption-code bulk operations

Aliases: 批量删除兑换码, 导出兑换码, redemption export.

- API and persistence: `router/api-router.go`, `controller/redemption.go`, `model/redemption.go`.
- Frontend selection, deletion, and export: `web/src/features/redemption-codes/components/data-table-bulk-actions.tsx`, `web/src/features/redemption-codes/components/redemptions-export-dialog.tsx`.

## Shared status query and usage-log group filtering

Aliases: 状态请求去重, status dedup, 日志分组筛选, log group filter.

- Shared cached status query and consumers: `web/src/lib/status-query.ts`, `web/src/hooks/use-status.ts`, `web/src/hooks/use-system-config.ts`.
- Group-aware log query and filter UI: `model/log.go`, `controller/log.go`, `web/src/features/usage-logs/components/common-logs-filter-bar.tsx`.
- Usage-log exports: routes in `router/api-router.go`; shared filtering and NDJSON streaming in `controller/log.go` and `model/log.go`; per-user concurrency locking in `service/log_export.go`; limits in `setting/operation_setting/log_setting.go`. The frontend converts the stream to localized CSV through `web/src/features/usage-logs/components/dialogs/export-logs-dialog.tsx` and `web/src/features/usage-logs/lib/export.ts`; administrators configure export access and maximum ranges in `web/src/features/system-settings/maintenance/log-settings-section.tsx`.

## System updates, quota details, and mobile filters

Aliases: 更新提醒, 忽略版本, GitHub 发布详情, 额度弹层, 手机筛选折叠.

- Administrator update entry and maintenance page: `web/src/features/system-update/`, `web/src/components/layout/components/app-header.tsx`, `public-header.tsx` in that directory, and `web/src/features/system-settings/maintenance/update-checker-section.tsx`. Reads public GitHub releases; custom version comparison remains unknown, ignore preferences are browser-local and isolated by user ID.
- Shared quota popover and user/key values: `web/src/components/quota-details-popover.tsx`, `web/src/features/users/components/user-quota-cell.tsx`, `web/src/features/keys/components/api-key-quota-cell.tsx`.
- Shared mobile filter panel: `web/src/components/data-table/toolbar/mobile-filter-panel.tsx`; consumers: channel table toolbar and `web/src/features/usage-logs/components/logs-filter-toolbar.tsx`.
- Structured task details: `web/src/features/usage-logs/components/dialogs/task-detail-dialog.tsx`, `web/src/features/usage-logs/api.ts`; self views use task-list fields only, administrator views additionally call existing `GET /api/task/:task_id/audit` in `router/api-router.go` / `controller/task.go`.
- Administrator task-log list: `web/src/features/usage-logs/api.ts` calls `GET /api/task/`; `router/api-router.go` registers both `/api/task/` and `/api/task` (for cached clients) with `AdminAuth`, handled by `controller.GetAllTask` in `controller/task.go`. Self list uses `GET /api/task/self`.
- Existing default/classic theme switching: `web/src/features/system-settings/general/system-info-section.tsx`, `setting/system_setting/theme.go`, `model/option.go`, `router/web-router.go`, `common/embed-file-system.go`; persists `theme.frontend` and selects the corresponding embedded assets. Default-frontend UI changes do not automatically port features to classic.

## Shared table visibility, compact pagination, and drawer popups

Aliases: 列显隐刷新, 手机紧凑分页, 抽屉内选择器, portal container.

- Table-row visibility: `web/src/components/data-table/core/data-table-row.tsx` captures visible column IDs before the memo comparison, so stable TanStack rows update when columns are hidden/restored. Regression: `data-table-row.test.tsx` in that directory.
- Compact pagination: `web/src/components/data-table/core/pagination.tsx`; `layout/data-table-page.tsx` exposes optional `compactPagination`; mobile common logs opt in at `features/usage-logs/components/usage-logs-table.tsx` under `web/src/`. Default pagination remains unchanged. Regression: `core/pagination.test.tsx` under the data-table directory.
- Drawer popup scope: `web/src/components/ui/portal-container.ts`, `drawer.tsx`, `select.tsx`, `combobox.tsx`. Vaul drawer content supplies its container to nested floating controls; existing outside-drawer/mobile compatibility remains. Regression: `ui/__tests__/portal-container.test.tsx` and `combobox.test.tsx` under `web/src/components/`.
- Common-log mobile summaries and inspect dialogs: `web/src/features/usage-logs/components/common-log-mobile-card.tsx`, composed by `usage-logs-mobile-card.tsx`. Uses existing model/timing badges, Dialog and CopyButton. Cards retain identity by log ID; hiding metadata also closes its selected detail. Existing task/drawing details stay separate. Regression: `common-log-mobile-card.test.tsx`.
- Log scope and column preferences: `web/src/features/usage-logs/components/usage-logs-provider.tsx` resolves self/admin/root; `usage-logs-table.tsx` separates query cache, placeholder data and local column preferences by category/access. Backend permissions remain in `router/api-router.go` and `controller/log.go`. Regression: `usage-logs-table.test.tsx`.

## Activity time and API-key mobile details

Aliases: 活动时间, 最近使用, 最近登录, 密钥手机卡片, 继承用户分组, 模型/IP 限制详情.

- Shared timestamp/activity rendering: `web/src/components/activity-time-cell.tsx`; key wrapper: `features/keys/components/api-key-timestamp-cell.tsx`; desktop consumers: `features/keys/components/api-keys-columns.tsx` and `features/users/components/users-columns.tsx` under `web/src/`. Nonpositive timestamps render a dash; key activity is relative, user activity is absolute. Regression: `components/activity-time-cell.test.tsx`.
- Key mobile cards: `web/src/features/keys/components/api-keys-table.tsx`; restriction details reuse `api-keys-cells.tsx` with click popovers on mobile and hover details on desktop. Disclosure/copy still uses the original ApiKeyCell and API-key provider. Regression: `components/__tests__/api-key-restrictions.test.tsx` under that feature.
- Inherited group display: `web/src/features/keys/components/api-key-group-cell.tsx`, shared `components/group-badge.tsx` and `components/data-table/core/truncated-cell.tsx` under `web/src/`. Empty/whitespace group displays inherited user group without an explicit multiplier; automatic-group animation remains. Regression: `api-key-group-cell.test.tsx` in the feature's component test directory.

## User bill page

Aliases: 账单, 每日消费, 消费构成, 用户账单, `/wallet/bill`, `/api/data/self/bill`.

- Frontend: page `web/src/features/wallet/bill-page.tsx` at route `web/src/routes/_authenticated/wallet/bill.tsx` (sidebar entry under Personal in `web/src/hooks/use-sidebar-data.ts`; visibility shares the wallet's `topup` module in `use-sidebar-config.ts`); content in `web/src/features/wallet/components/bill/` (summary cards, daily chart, breakdown by model/API key/group, per-day ledger), helpers `web/src/features/wallet/lib/bill.ts`. Old `/wallet?tab=bill` links redirect in `web/src/routes/_authenticated/wallet/index.tsx`.
- Backend: `GET /api/data/self/bill` in `router/api-router.go` (access-token scope in `middleware/access_token_routes.go`) → `controller/user_bill.go` → `model.GetUserBillQuotaData` in `model/usedata.go`. Reads only the hourly `quota_data` summary, never `logs`. Net amount = `quota - refund_quota`.
- Summary upkeep in `model/log.go`: consume logs record input/output tokens; refund logs add `refund_quota` without counting a request; `adjustQuotaDataForLog` writes settlement and completion-token corrections into the original request's hour.
- Regressions: `controller/user_bill_test.go`, `model/usedata_bill_test.go`, `web/src/features/wallet/lib/__tests__/bill.test.ts`.

## Wallet redemption code shop

Aliases: 购买兑换码, 兑换码商店, 充值链接, TopUpLink.

- Frontend: `web/src/features/wallet/components/redemption-shop-panel.tsx` (desktop embeds the configured shop through `embedded-shop-frame.tsx`: sandboxed iframe, zoom 50-100%, full screen, "open in new window" fallback; phones open it in a new tab; invoice notice; redeem card with clipboard paste). Chosen in `features/wallet/index.tsx`.
- It replaces the top-up card when the existing `TopUpLink` option (系统设置 › 充值链接, `web/src/features/system-settings/general/quota-settings-section.tsx`) is non-empty and no online payment (Epay/Stripe/Creem/Waffo) is enabled; it reaches the page as `topup_link` from `GET /api/user/topup/info` in `controller/topup.go`. Redemption reuses `hooks/use-redemption.ts` and `POST /api/user/topup`.

## Wallet order history and subscription preference

Aliases: 钱包, 订单搜索, 充值记录, 订阅偏好, 仅订阅, 订阅优先, `/wallet`.

- Wallet entry: `web/src/features/wallet/index.tsx`; order requests/lifecycle: `hooks/use-billing-history.ts`, `api.ts` and `components/dialogs/billing-history-dialog.tsx` under that feature. The existing shared `web/src/hooks/use-debounce.ts` combines search drafts; request generations isolate old search/page responses and unmounts. Admin completion refreshes the current search.
- Existing server authorization/routes: `router/api-router.go`; self/all order reads and admin completion: `controller/topup.go`; storage: `model/topup.go`. Search/UI changes do not change crediting or database schema.
- Subscription preference display: `web/src/features/wallet/components/subscription-plans-card.tsx`; transport: `features/subscriptions/api.ts`; server preference persistence: `controller/subscription.go`. Actual funding semantics remain in `service/billing_session.go`: subscription_only does not fall back to the wallet, while subscription_first uses the wallet when there is no active subscription.
- Waffo quote/confirmation: `web/src/features/wallet/api.ts`, `hooks/use-payment.ts`, `hooks/use-waffo-payment.ts`, `lib/payment.ts`, `index.tsx`, `components/dialogs/payment-confirm-dialog.tsx` under that feature. The existing `/api/user/waffo/amount` and `/api/user/waffo/pay` routes in `router/api-router.go` call `controller/topup_waffo.go`; method indices remain server-validated. Wallet confirmation keeps an amount/method snapshot, rejects obsolete selections, and locks repeated submissions; existing quote-error/concurrency protection remains.
- Focused regression: `web/src/features/wallet/hooks/use-payment.test.ts`; earlier acceptance records: `docs/reviews/ui-batch-4a-validation-2026-09-14.md`, `ui-batch-4b-validation-2026-09-14.md` in the same directory.

## Image quantity validation and billing reservation

Aliases: 图片数量, 图片预扣费, image_count, parameters.n, image reservation, 图像重试退款.

- Public routes: `/v1/images/generations`, `/v1/images/edits` in `router/relay-router.go`; dispatch: `controller/relay.go`.
- Request quantities and provider parameter validation: `dto/openai_image.go`, `relay/helper/valid_request.go`.
- Final outbound quantity, overrides and retry preparation: `relay/image_handler.go`; Ali forwarding: `relay/channel/ali/image.go`, `relay/channel/ali/image_wan.go`.
- Sub2API multipart image-edit compatibility reuses the OpenAI form conversion while retaining Sub2API routing and authentication: `relay/channel/sub2api/adaptor.go`; regression: `relay/channel/sub2api/adaptor_test.go`.
- Temporary GPT Image diagnostics: `service/gpt_image_edit_error_capture.go` records bounded, redacted upstream multipart/JSON parameter snapshots for `gpt-image-og` 4xx errors under the administrator error log, gated by `GPT_IMAGE_PARAM_CAPTURE_UNTIL` in `docker-compose.yml`; error handling entry: `service/relay_error.go`, outbound JSON snapshot setup: `relay/image_handler.go`, snapshot redaction: `relay/common/upstream_audit.go`; operations and query: `docs/operations/gpt-image-og-monitoring.md`.
- Per-attempt reservation: `service/image_billing.go`; atomic wallet reservation and full refunds: `service/billing_session.go`, `service/funding_source.go`.
- Expression quantity input and settlement: `relay/helper/billing_expr_request.go`, `pkg/billingexpr/`, `service/tiered_settle.go`.
- Contract tests: `relay/image_billing_test.go`, `relay/helper/openai_image_request_test.go`, `service/tiered_settle_test.go`.

## Dashboard image generation (removed)

Aliases: 后台图片生成, 图片生成, `/generation/images`, `/pg/images`.

- Removed on 2026-12-01 at the operator's request: the dashboard page, sidebar module, and every `/pg/images/*` route are gone. Image generation remains available through the API (`/v1/images/*`, `POST /async/v1/generateImage`). Historical tasks may still carry `model.Task.PrivateData.ImageGallery*` fields; `controller/async_image.go` keeps reading them so old task lookups stay intact.
- Styling foundation: `web/package.json`, `web/rsbuild.config.ts`, `web/src/styles/index.css`, and existing Base UI/shadcn components in `web/src/components/ui/`.

## Image output strategy

Aliases: 图片输出策略, 媒体输出策略, 视频输出策略, image output strategy, media output strategy, 图片落盘, 视频存储, 本机临时图片, temporary image, CF 图片, Cloudflare 图片, ESA 图片, `/tmp/output`, `/async/v1/generateImage`.

### Behavior contract

- Channel `settings` JSON key: `image_output_strategy` (legacy name; applies to generated images and completed videos).
- Accepted values are `oss`, `r2`, legacy `local_temp`, `local_temp_cf`, `local_temp_esa`, and `passthrough`.
- The channel editor offers `passthrough`, `oss`, and `r2`. It does not offer local URL strategies for new selection; existing local values remain visible as legacy settings and are retained until the administrator chooses another strategy. An unset value behaves like `passthrough`. Explicit `oss` stores durable image/video outputs under the OSS bucket's `output/` prefix. Explicit `r2` also applies to both media types while preserving its provider-specific object prefixes; local temporary strategies remain image-only for legacy configurations.
- `local_temp_cf` stores the response image locally and returns `https://cf-api.o1key.com/tmp/output/<uuid>.<ext>`.
- `local_temp_esa` stores the same way and returns `https://api.o1key.cn/tmp/output/<uuid>.<ext>`.
- Legacy `local_temp` remains valid for compatibility. It uses `TEMP_STORAGE_PUBLIC_BASE_URL`, then `LOCAL_PUBLIC_BASE_URL`, then the Cloudflare domain.
- An unset strategy and explicit `passthrough` both preserve upstream image/video output. The explicit synchronous image query `?image_format=url` retains its compatibility R2 rewrite.
- Explicit CF/ESA strategies select their fixed public domain independently of the configurable legacy base URL.
- Files live under `${TEMP_STORAGE_DIR:-tmp}/output`; production Compose defaults the root to `/data/tmp`. Each file is available for 24 hours, expired reads return not found, and the cleanup task removes expired files.
- The strategy applies to OpenAI-compatible image JSON/stream responses, Gemini inline-image responses, and the unified asynchronous `POST /async/v1/generateImage` result path.
- Plugin task artifact links use the separate `TaskPublicAddress` option (`setting/system_setting/system_setting_old.go`, `model/option.go`, `controller/option.go`, `service/task_artifact_access.go`, and the site settings form). It falls back to `ServerAddress` and does not override `settings.image_output_strategy`. The task artifact serving route is still under development.

### Token result storage

- Each API key has a result-storage choice in `model.Token.OutputStorage` (`model/token.go`, cached in `model/token_cache.go`): empty or `channel` follows the channel, `r2` (global acceleration), `oss` (domestic acceleration), `passthrough`. New keys default to `r2` in `controller/token.go`; existing keys keep the empty value. Editor: `web/src/features/keys/components/api-keys-mutate-drawer.tsx`, form mapping `web/src/features/keys/lib/api-key-form.ts`.
- The choice overrides the channel strategy (`relaykit/dto.EffectiveImageOutputStrategy`): synchronous relays in `relay/common/relay_info.go` (`InitChannelMeta`, from `ContextKeyTokenOutputStorage` set in `middleware/auth.go`); tasks freeze it at submission in `task.PrivateData.OutputStorage` (`controller/relay.go`, `controller/generate_image.go`, `controller/async_image.go`) and apply it in `buildGenerateImageRelayInfo`, `ProcessAsyncGeminiTask` and `ApplyVideoOutputStrategy`. An explicit `response_format: b64_json` on `/v1/images/*` keeps base64 against a token storage choice (`relay/image_handler.go`).
- Batch edit: `POST /api/token/batch/group` (`UpdateTokenBatchGroup` in `controller/token.go`, `model.BatchUpdateTokens`) changes the group and/or `output_storage` of up to 100 own keys; omitted fields stay. UI: `web/src/features/keys/components/api-keys-batch-edit-dialog.tsx` from the bulk-action bar, chunked by 100. Test: `TestUpdateTokenBatchGroupChangesOnlyTheRequestedFields`.
- Regression coverage: `controller/token_output_storage_test.go`, `relay/common/relay_info_test.go`, `service/token_output_storage_test.go`, `web/src/features/keys/lib/__tests__/auto-group-form.test.ts`.

### Entry points

| Concern | Source entry |
| --- | --- |
| Strategy constants, validation, temporary/storage classification | `dto/channel_settings.go` |
| Provider selection, object-storage upload, and CF/ESA domain dispatch | `service/storage.go` |
| Fetching an upstream result URL before re-hosting (images, videos, Seed Audio): header timeout and low-speed detection with Range resume on a new connection, `output_download_attempts` in timing; env `OUTPUT_DOWNLOAD_*` documented on `CurrentOutputDownloadPolicy` | `service/output_download.go` (tests `service/output_download_test.go`); callers `service/image.go`, `cacheVideoOutput` in `service/storage.go`, `service/seed_audio_output.go` |
| Completed video output-strategy application in background polling | `service/task_polling.go` |
| Completed Gemini/Vertex video output-strategy application during real-time lookup | `relay/relay_task.go` |
| Stored video output URL preference for the public content proxy | `controller/video_proxy.go`, `controller/video_proxy_gemini.go` |
| Local file validation, atomic write, URL construction, 24-hour expiry and deletion | `service/temporary_image.go` |
| Periodic expiry cleanup | `service/temporary_image_cleanup_task.go` |
| Public `GET`/`HEAD /tmp/output/:filename` route | `router/main.go` |
| Temporary image response and cache headers | `controller/temporary_image.go` |
| OpenAI-compatible JSON and stream rewriting | `relay/channel/openai/relay_image.go` |
| Gemini inline-data rewriting | `relay/channel/gemini/relay-gemini-native.go` |
| Unified async image route | `router/relay-router.go` |
| Unified async image request controller | `controller/generate_image.go` |
| Async result conversion and output-strategy application | `service/generate_image.go` |
| Channel editor strategy control | `web/src/features/channels/components/drawers/channel-mutate-drawer.tsx` |
| Channel form parses and saves strategy in `settings` JSON | `web/src/features/channels/lib/channel-form.ts` |
| Public base URL and persistent storage defaults | `docker-compose.yml` |

### Regression coverage

- `dto/channel_settings_test.go`
- `service/temporary_image_test.go`
- `service/storage_video_test.go`
- `controller/temporary_image_test.go`
- `relay/channel/openai/relay_image_temporary_storage_test.go`
- `relay/channel/gemini/relay_gemini_temporary_storage_test.go`
- `service/generate_image_test.go`

When changing this feature, preserve legacy `local_temp`, verify both explicit domains, cover stream and non-stream response paths, and keep the 24-hour expiry behavior fail-closed.

## Unified image `fileData` input

Aliases: fileData 输入, Gemini fileData, 生图输入优化, Base64 转临时 URL, `/async/v1/generateImage` 参考图, GPT Image 2.5, Sunburst, Flare.

### Behavior contract

- `/async/v1/generateImage` accepts legacy string items plus explicit `inlineData` and `fileData` objects in `images`.
- `/async/v1/generateImage` uses `service.ResolveImageRoute`: after trimming and lowercasing, model names starting with `gemini` or `nano-banana` use native Gemini JSON on Gemini/Vertex channels. Other channel types retain the OpenAI image path. Submission entries: `controller/generate_image.go`, `controller/async_image.go`; regression coverage: `service/generate_image_test.go`.
- Models whose names start with `gpt-image` accept optional `background` values `auto` and `transparent`; Banana/Gemini image models reject the parameter. Transparent output requires `png` or `webp`, and the option is forwarded through both OpenAI image generations and edits requests.
- `/async/v1/generateImage`, `/v1/images/generations`, and `/v1/images/edits` accept the optional `moderation` values `auto` and `low` only for model names starting with `gpt-image`; the field is forwarded through OpenAI image generation JSON and edit multipart requests.
- `/async/v1/generateImage` accepts `quality=xhigh|max` for GPT Image 2.5 Sunburst and Flare model names, including their `-sp` and `-sd` aliases; earlier models reject those values.
- Channel `settings` JSON key `gemini_file_data_enabled` defaults to `false` and is only an upstream capability declaration. Gemini and Vertex channel editors expose it under Other Settings.
- With the setting disabled, Gemini reference URLs are downloaded and sent as `inlineData`, preserving the legacy behavior.
- With the setting enabled, explicit `fileData` URLs and legacy image URLs with a recognized image extension are sent upstream unchanged as `fileData`; legacy URLs without a recognized image extension are downloaded and sent as `inlineData`. Inline/Base64 images are uploaded to R2 under `tmp/input/` before their R2 public URL is sent as `fileData`. This is independent of the channel's image output strategy and the default temporary-upload provider.
- Downloaded URL content is MIME-checked, including explicit `fileData` when the setting is disabled. R2 upload failures for inline/Base64 inputs fall back to `inlineData` only when the resulting Gemini request remains within the 20 MiB upstream limit. The gateway reads its own R2 `tmp/input/` image URLs through the R2 SDK; other image URL downloads retry HTTP 522/525 at most three times without waiting.
- Input preparation logs contain input source classes plus format/timing/size summaries and never include Base64 payloads or signed URL query parameters. R2 SDK fetch logs report result and duration without object keys.

### Entry points

| Concern | Source entry |
| --- | --- |
| Mixed string/object input DTO | `dto/generate_image.go` |
| Input validation, route dispatch, and fallback body limit | `service/generate_image.go` |
| Gemini `inlineData`/`fileData` preparation and timing summary | `service/async_image.go` |
| Submission-time channel capability selection and input preparation log | `controller/generate_image.go` |
| Channel capability setting | `dto/channel_settings.go` |
| Validated R2 `tmp/input/` storage for Gemini fileData; default temporary uploads retain their own provider selection | `service/temporary_upload.go`, `service/storage.go` |
| Channel editor option and form persistence | `web/src/features/channels/components/drawers/channel-mutate-drawer.tsx`, `web/src/features/channels/lib/channel-form.ts` |
| Public API documentation | Source: one file per page in `docs/api-site/pages/` (`index.html` is the overview), page order in `docs/api-site/site.json`, shared styles and scripts in `docs/api-site/assets/`; `docs/api-site/build.py` renders each page as HTML and Markdown plus `llms.txt` / `llms-full.txt` (format notes: `docs/api-site/README.md`); served directly by Nginx, not embedded in Go or Docker; publish with `scripts/deploy-api-doc.sh`; Nginx locations: `deploy/nginx/api-doc-locations.conf`; public routes: `/docs/`, `/docs/<page>`, `/docs/<page>.md`, `/docs/llms.txt`, `/docs/llms-full.txt`, `/docs/download`; old `/docs/api-doc#<anchor>` links redirect to the overview, which forwards them to the right page |
| Operations and troubleshooting | `docs/operations/generate-image-filedata.md`, `docs/operations/generate-image-observability.md` |

### Regression coverage

- `dto/generate_image_test.go`
- `service/generate_image_file_data_test.go`
- `controller/generate_image_test.go`
- `dto/channel_settings_test.go`

## Asynchronous image task recovery and retries

Aliases: 异步生图重启续跑, 任务中断重跑, 换渠道重试, image task recovery, `image_replay`, `/async/v1/generateImage`, `/async/v1beta/models`.

- Each `generate_image` (except Midjourney) and `async_image` task keeps a replay copy of its request in `task.PrivateData.ImageReplay` (`model/task.go`): inline references move to R2 `tmp/input/` at submission (`service.BuildGenerateImageReplayRequest`, called from `controller/generate_image.go`; the Gemini-native body is kept as-is up to 4 MiB in `controller/async_image.go`). The copy is cleared when the task becomes terminal.
- A run is claimed with a status CAS (`beginImageTaskRun` in `service/generate_image_recovery.go`), recording the runner node and process start time. `StartImageTaskRecovery` (master only, every 30 seconds, `main.go`) dispatches queued tasks nobody started and requeues `IN_PROGRESS` tasks whose runner is gone according to the system instance registry; a task runs at most twice, then fails with a full refund. The 30-minute timeout sweep stays as the outer bound.
- Retries follow the admin retry settings (`common.RetryTimes`, automatic retry status codes) and switch channels within the group selected at submission (`nextGenerateImageChannel`, `doGenerateImageRequestWithStatusRetry` in `service/generate_image.go`); the Gemini-native entry retries on its own channel.
- A 200 response without an image counts as zero delivered images and is refunded in full (`imageUpstreamUsageDetail`).
- `POST /async/v1/images/generations` was removed on 2026-12-01 (no calls since 2026-09-11); `GET /async/v1/tasks/:id` still serves its `unified_image` history.
- Regression coverage: `service/generate_image_recovery_test.go`.

## Image tasks v2 (`/v2/images`)

Aliases: 异步生图 v2, 新版生图接口, `/v2/images`, `/v2/image/models`, Idempotency-Key, image.task.

- Routes: `router/relay-router.go` — `POST /v2/images` (with `Distribute()`), `GET /v2/images/:id`, `GET /v2/images?ids=` (up to 50), `GET /v2/image/models`. Handlers and request/response mapping: `controller/image_task_v2.go`; DTOs: `dto/image_task_v2.go`.
- A v2 request maps onto `dto.GenerateImageRequest` and runs through the same validation, billing, replay and worker as `/async/v1/generateImage` (`submitGenerateImageTask` in `controller/generate_image.go`), so prices and execution match v1. Unknown members at any level answer 400 `unknown_parameter`; provider options sit under `provider_options.{gemini|openai|seedream}` and must match the model family.
- Nano Banana 3 operations follow Google's documented requests (aliases 放大, SVG 分层, 图层拆分, 物体分割, 遮罩编辑, UPSCALE, SVG_LAYERING, imageMetadata): `task` values `upscale` / `svg_layering` become `imageConfig.task`, `layer_decomposition` / `segmentation` become Google's prompts (`buildGeminiNativeImageRequest`, `PrepareGenerateImageGeminiNative` in `service/async_image.go`); rules in `validateGenerateImageTask` and `validateGenerateImageGeminiMask` (`service/generate_image.go`). A mask is the `images[]` entry with `reference_type: mask`, its base image `base_image`; both are sent with `imageMetadata.referenceType`. `output.format` → `generationConfig.responseFormat.image.mimeType` (layer decomposition defaults to PNG); `provider_options.gemini.search_types` → `googleSearch.searchTypes` (`ApplyGenerateImageGoogleSearchTool`). Retries of a task request stay on their channel (`nextGenerateImageChannel`). The native relay keeps `imageMetadata` (`relaykit/dto/gemini.go`) and stores upstream fileData image links (`relay/channel/gemini/relay-gemini-native.go`). Regression coverage: `service/generate_image_task_test.go`, `controller/image_task_v2_test.go`, `relay/channel/gemini/relay_gemini_temporary_storage_test.go`.
- Idempotency: `model/image_task_idempotency.go` (table `image_task_idempotencies`, 24-hour keys, cleared by the image task recovery loop). Echoed `metadata` and the requested count live in `task.PrivateData.ImageAPI`.
- The task object maps statuses to `queued` / `running` / `succeeded` / `failed` and failures to stable `error.code` values with `retryable`; it never exposes upstream ids, channels or quota. The model list reuses `tokenVisibleModelNames` (`controller/model.go`) and the per-family capability table in `imageModelCapability`.
- Regression coverage: `controller/image_task_v2_test.go`.

## Seedream unified asynchronous image generation

Aliases: Seedream 5.0 Pro, Seedream 5.5, Seedream 5.0 Flash, `dola-seedream-5-0-pro-260628-ep`, `dola-seedream-5-5-261028-ep`, `dola-seedream-5-0-flash-260915-ep`, `/async/v1/generateImage`, Seedream 图生图, TokenMart image.

- Every `dola-seedream*` model routes through the Seedream request path (`isSeedreamModelName` in `service/generate_image.go`); 5.0 Pro-only validation and `layer_decomposition` stay behind `isSeedream5ProModelName`.

- The public endpoint is the existing unified asynchronous task API. The gateway creates a local task, calls the upstream synchronous image endpoint in its worker, and returns the result through `/async/v1/tasks/:id`.
- Both text-to-image and image-to-image use upstream `POST /v1/images/generations` with JSON. Public `images` is mapped to the upstream singular `image` array without downloading URL references or switching to OpenAI multipart edits.
- `layer_decomposition: true` requires exactly one input image, is forwarded as a top-level upstream field, and preserves layer metadata (`z_index`, `bounding_box`, `name`, `description`) in asynchronous task results.
- Seedream request validation, model routing, worker dispatch, and result settlement: `service/generate_image.go`, `service/async_image.go`.
- Public DTO conversion and request-aware billing projection: `dto/generate_image.go`, `dto/async_image.go`, `controller/generate_image.go`.
- Async tiered settlement preserves the compact request body in `model.TaskBillingContext` and evaluates it in `service/task_billing.go`; image payloads and URLs are never stored in the billing snapshot.
- Public examples and parameter reference: `docs/api-site/pages/image-seedream.html`.
- Regression coverage: `service/generate_image_test.go`, `controller/generate_image_test.go`, `service/task_billing_test.go`.

## MiniMax H3 image generation

Aliases: MiniMax-H3-Image, MiniMax-H3-Image-Highspeed, H3 生图, TokenMart MiniMax 图片, `provider_options.minimax`.

- Served on `/v2/images` and `/async/v1/generateImage` (family `minimax` in `controller/image_task_v2.go`) and synchronously on `/v1/images/generations` / `/v1/images/edits` through an OpenAI-type channel (TokenMart `https://model.service-inference.ai`).
- Validation, resolution/size mapping and the upstream body (`area`, `size`, `aspect_ratio`, `images[].image_url`, `aigc_watermark`, `disable_prompt_enhanced`): `service/generate_image_minimax.go`; worker branch in `processGenerateImageOpenAI` (`service/generate_image.go`), which posts references to the JSON edits endpoint.
- Streaming sync calls emit `*.partial_succeeded` per image and an image-less `*.completed` summary; counting lives in `OpenaiImageStreamHandler` (`relay/channel/openai/relay_image.go`).
- Priced by token expressions (RMB per 1M tokens); public docs `docs/api-site/pages/image-minimax.html`. Regression coverage: `service/generate_image_minimax_test.go`, `controller/image_task_v2_test.go`, `relay/channel/openai/image_stream_test.go`.

## Tencent VOD Midjourney image generation

Aliases: MJ, Midjourney, 腾讯云 MJ, VOD 生图, `mj-v8.2`, `/async/v1/generateImage`, VOD AIGC, `CreateAigcImageTask`, `DescribeTaskDetail`.

- Only `POST /async/v1/generateImage` serves these models. There is no synchronous `/v1/images/generations` path: one upstream task takes 60-100 seconds, which an in-request image call cannot hold.
- Client model names start with `mj-`; the upstream `ModelName` is always `MJ` and `ModelVersion` comes from the suffix (`mj-v8.2` -> `v8.2`).
- VOD client, TC3-HMAC-SHA256 signing, response-envelope unwrapping, and result/usage types: `pkg/tencentvod/`. Base64 reference images must use `gateway.vod-qcloud.com`; text-to-image and every query use `vod.tencentcloudapi.com` (`SubmitHost`).
- Submission, polling, result mapping, and the restart-resume sweep: `service/generate_image_vodmj.go`. Dispatch is registered in `imageRoutes` (`service/generate_image.go`) as action `vodMJGenerate`, gated on channel type 67 so a normal channel that declares the same model name is never routed here.
- Channel requirements: type 67 (`ChannelTypeTencentVodMJ`), key in `SecretId|SecretKey` form, and `tencent_vod_sub_app_id` in the channel settings. Only image generation is advertised for this channel type (`common/endpoint_type.go`).
- Billing is per task, not per image: one task always returns four images for a single charge. The price tier (1k or 2k) is decided by the prompt's `--hd` flag and is only known from the upstream `Output.Usage.SpecificationUsages` entry (`MJv8.2_1k` / `MJv8.2_2k`). `OutputConfig.Resolution` is accepted and echoed by the API but has no effect on the MJ tier, so it is never used for pricing. Settlement exposes the reported tier to the billing expression as `_upstream_resolution_tier` in `service/task_billing.go`.
- Upstream facts pinned by tests: `CreateTime`/`FinishTime` live on the outer `DescribeTaskDetail` object, not inside `AigcImageTask`; `FileType` is empty so the format comes from the URL suffix; there is no request parameter for image count. Regression coverage: `pkg/tencentvod/client_test.go`, `service/generate_image_vodmj_test.go`.

## Site announcements

Aliases: 站点公告, 系统公告, 公告, 时间线, announcements, timeline, 公告弹窗, 未读红点.

- The administrator's timeline announcements (`status.announcements`, edited in the existing settings) are shown at `/announcements` (`web/src/routes/_authenticated/announcements/index.tsx`, page `web/src/features/announcements/index.tsx`) under the sidebar "General" group (`hooks/use-sidebar-data.ts`). The header bell and its Notice tab were removed.
- Read state: `features/announcements/use-site-announcements.ts` over the persisted browser store `stores/notification-store.ts` (keys compatible with the old bell). Opening the page marks all read.
- Unread popup on arrival: `features/announcements/components/announcement-popup.tsx`, mounted in `components/layout/components/authenticated-layout.tsx`; "Close" hides it for the browser session until a newer announcement. Sidebar red dot: `dot` on nav items (`components/layout/types.ts`, `nav-group.tsx`), fed by `SidebarBadges.siteAnnouncements` in `hooks/use-sidebar-view.ts`.
- Test: `features/announcements/__tests__/use-site-announcements.test.ts`.

## Request timing observability (log details)

Aliases: 请求耗时分析, 分段耗时, 日志耗时, Responses 耗时, 首字耗时, 上游耗时, 转存耗时, SSE 耗时, `/v1/responses`, responses timing, video timing.

### Behavior contract

- Every synchronous relay (Responses, chat/completions, Claude, Gemini, images, embeddings, audio, rerank) records `other.admin_info.responses_timing`. The key keeps its historical name. Handlers send through `doTimedUpstreamRequest` / `doTimedUpstreamResponse` in `relay/responses_timing.go`; the Responses handler keeps its own equivalent wiring.
- Synchronous image re-hosting adds `output_download_ms` / `output_upload_ms` / `output_bytes` / `output_storage` via `relaycommon.RecordOutputStorageTiming` (`relay/channel/openai/relay_image.go`, `relay/channel/gemini/relay-gemini-native.go`). `total_ms` is stamped in `service/log_info_generate.go`.
- Unified async images keep `admin_info.generate_image_timing` (`service/generate_image.go`), now with `output_storage`.
- Video tasks record `task.PrivateData.VideoTiming` at submission (`controller/relay.go` `newVideoTaskTiming`, upstream submit time from `relay.TaskUpstreamSubmitMsKey`), result-ready time and storage transfer in `ApplyVideoOutputStrategy` (`service/task_polling.go`, transfer figures from `service.WithVideoOutputTransfer`), and copy it to `admin_info.video_timing` in `FinalizeTaskConsumptionLog`.
- Admin-only display, in seconds: `web/src/features/usage-logs/lib/request-timing.ts` (record → stages) and `components/dialogs/request-timing-section.tsx`, shown by `details-dialog.tsx`. Tests: `lib/__tests__/request-timing.test.ts`, `relay/responses_timing_test.go`, `service/storage_video_test.go`.
- The audit contains aggregate durations and byte counts only. Request/response bodies, URLs, credentials, and other user content are never stored.
- Client request receipt, local preparation, upstream connection/request write/header wait/response read, first SSE, and server-side downstream writes are measured separately.
- `upstream_total_ms` covers each upstream attempt from dispatch through the last upstream body read and is accumulated across channel retries.
- Downstream write timing measures server-side writes and flushes. It cannot prove when a proxy or the final client received the last byte.
- Timing data is nested under `admin_info`, so non-admin usage-log responses continue to strip it.

### Entry points

| Concern | Source entry |
| --- | --- |
| Route and relay dispatch | `router/relay-router.go`, `controller/relay.go` |
| Request conversion and timing lifecycle | `relay/responses_handler.go`, `relay/responses_timing.go` |
| Audit schema and retry-persistent relay state | `relay/common/responses_timing.go`, `relay/common/relay_info.go` |
| Shared upstream HTTP trace attachment | `relay/channel/api_request.go` |
| Usage-log admin metadata | `service/log_info_generate.go` |
| Admin usage-log column and detail table | `web/src/features/usage-logs/components/columns/common-logs-columns.tsx`, `web/src/features/usage-logs/components/dialogs/details-dialog.tsx` |

## Asset and material upload

Aliases: 素材上传, 文件上传, 上传素材, asset upload, element image upload, presign, R2 upload, local upload, Seedance asset, 上传管理.

There are several distinct upload flows. Identify the required contract before editing:

| Flow | HTTP/UI entry | Backend and frontend source entries |
| --- | --- | --- |
| Authenticated temporary attachment upload | `POST /v1/o1key/uploads`; legacy local files: `GET`/`HEAD /tmp/input/:filename` | Route: `router/relay-router.go`; multipart controller and public response: `controller/temporary_upload.go`; content validation, 20 MiB bound, OSS/R2 upload, object cleanup, and legacy local reads: `service/temporary_upload.go`, `service/temporary_image_cleanup_task.go`, `service/storage.go`; downstream integration guide: `docs/api-site/pages/temporary-upload.html`; contract tests: `service/temporary_upload_test.go`, `controller/temporary_upload_test.go`, `router/temporary_upload_router_test.go` |
| Authenticated object-storage upload | `POST /v1/storage/presign` | Route: `router/relay-router.go`; validation/controller: `controller/storage.go`; host-based R2/OSS presign selection: `service/storage.go` |
| Explicit OSS-compatible presign | `POST /v1/storage/oss/presign` | `router/relay-router.go`, `controller/storage.go`, `service/storage.go` |
| Legacy direct object upload | `POST /v1/storage/local/upload?object_key=uploads/...` | `router/relay-router.go`, `controller/storage.go`, `service/storage.go`; new files are written to OSS under `uploads/oss/` (R2 when OSS is administratively disabled). Existing local files remain served by `router/main.go` at `/upload/*` until removed. |
| Kling/Tencent element reference-image upload | `POST /api/element/kling/upload` and `POST /kling/v1/general/upload` | Routes: `router/api-router.go`, `router/video-router.go`; multipart validation/compression/upload: `controller/aigc_element.go`; image compression: `service/image_resize.go`; final storage dispatch: `service/storage.go` |
| Seedance unified asset creation from a public URL | `POST /v1/seedance/assets` with `type=hc`, `type=df`, `type=doubao`, or `type=dreamina`; status: `GET /v1/seedance/assets/:asset_id?type=...`; HC uses `/v1/sd/assets*`, DF uses `/v1/sd-5/assets*`, Doubao MAX uses `/v2/db-sd-max/assets*`, Dreamina MAX uses `/v2/sd-max/assets*`; those native proxies are also exposed. Asset creation selects the type-60 channel that serves the same model family as video generation | Routes: `router/video-router.go`; stable request dispatcher, upstream proxy, and channel selection: `controller/seedance_asset_proxy.go`, `controller/seedance_asset_channel.go`; model-based automatic conversion: `relay/channel/task/serviceinference/adaptor.go`; downstream integration guide: `docs/seedance-downstream-integration.md` |
| ServiceInference automatic image-to-asset conversion during video relay | No separate client upload endpoint; public image URLs in the generation request are converted automatically | `relay/channel/task/serviceinference/adaptor.go`; channel asset settings: `dto/channel_settings.go` |
| Admin upload inventory and cleanup | Frontend `/upload-management`; APIs under `/api/upload-management/*` | Route/API: `router/api-router.go`, `controller/upload.go`; frontend route: `web/src/routes/_authenticated/upload-management/index.tsx`; UI/API client: `web/src/features/upload-management/` |

Important boundaries:

- `POST /v1/o1key/uploads` accepts one `multipart/form-data` field named `file` and rejects additional file parts with HTTP 400. It supports PNG/JPEG/WebP images, MP3/WAV/M4A audio, MP4/MOV video, and PDF/TXT/MD documents up to 20 MiB, and stores new inputs in R2 under the `tmp/input/` prefix. The response URL uses `R2_PUBLIC_BASE_URL`, independent of the request host. The gateway reads its own R2 temporary image URLs directly through the R2 SDK. Object cleanup is scheduled after 24 hours; public caches may outlive that time. Existing OSS and legacy local URLs retain their previous read paths until expiry.
- Temporary attachments use UUID filenames and content-based type checks. Executable, archive-only, HTML, SVG, and extension/content mismatches are rejected. New non-media objects use `Content-Disposition: attachment`; legacy local non-media responses retain `nosniff` and a restrictive content security policy.
- Presign endpoints create short-lived upload authorization; the client still uploads the bytes to the returned upload URL.
- Browser uploads to Aliyun OSS require bucket CORS to allow `PUT` and the signed request headers. The `o1key-client` bucket uses `AllowedOrigins=*`, `AllowedMethods=PUT,GET,HEAD`, `AllowedHeaders=*`, and a 300-second preflight cache; presigned URLs remain required for writes.
- `UploadAigcElementImage` is a multipart convenience endpoint for element reference images and is not the generic presign API.
- `POST /v1/seedance/assets` accepts an already public HTTPS URL and creates an upstream asset; it does not receive raw multipart file bytes.
- Upload management lists and deletes legacy local upload inventory; it is not the object-upload entry point or an OSS inventory.
- Storage provider routing, size/type validation, authentication, HMAC/origin checks, and public URL behavior are separate contracts. Trace the complete route → controller → service chain before changing one of them.

## MiniMax H3 video generation

Aliases: MiniMax H3, H3 Highspeed, H3 Lite, H3 Max, H3 Max Turbo, MiniMax-H3, MiniMax-H3-Highspeed, MiniMax-H3-Lite, MiniMax-H3-Max, minimax-h3-max-turbo, 海螺 H3, 尾帧视频, 多模态参考视频.

- Downstream submission uses `POST /v1/video/generations`; task lookup uses `GET /v1/videos/:task_id`.
- `MiniMax-H3` supports 768P/2K, 4-15 second T2V, first-frame/last-frame I2V, and multimodal reference generation. Reference inputs allow up to 9 images, 3 videos, and 3 audios, with at most 12 mixed media files in total.
- TokenMart `MiniMax-H3-Highspeed` and `MiniMax-H3-Lite` use the same downstream contract with 480P/768P and 4-15 seconds; Lite requires a concrete ratio for reference inputs. Both use the native CNY precharge/completion settlement in `relay/channel/task/serviceinference/minimax_h3.go`: Highspeed 480P/768P costs CNY 0.26/0.40 per output or reference-video second, Lite 0.16/0.26; the first five images are free and extra images cost CNY 0.20/0.13 respectively. Default ratios only enable this native billing path in `setting/ratio_setting/model_ratio.go`; model recognition is in `relay/channel/task/serviceinference/constants.go`, with lifecycle/validation regressions in its `adaptor_test.go`.
- `MiniMax-H3-Max` supports 480P/768P, 5-15 second T2V and first-frame/last-frame I2V only. It does not accept multimodal reference image, video, or audio inputs.
- TokenMart `minimax-h3-max-turbo` supports 480P/768P/1080P with the same output-only usage dimensions, and exposes `seconds` plus `resolution` for expression billing.
- Both models use MiniMax V2 create/query endpoints. Query usage preserves output seconds, reference-video seconds, input-audio seconds, image count, and token fields.
- H3 billing uses the official CNY output/input rates and settles from returned usage. H3 Max charges output only; its input images are free.
- Provider model lists and endpoints: `relay/channel/task/hailuo/constants.go`, `relay/channel/minimax/constants.go`.
- Request validation, V2 response parsing, and public response conversion: `relay/channel/task/hailuo/v2.go`, `relay/channel/task/hailuo/adaptor.go`.
- Submit estimation and completion settlement: `relay/channel/task/hailuo/billing.go`; base ratio enablement: `setting/ratio_setting/model_ratio.go`.
- TokenMart/type-60 transport keeps the same downstream MiniMax request contract while mapping model IDs to `minimax-h3` / `minimax-h3-max` / `minimax-h3-max-turbo`, submitting and polling through `/v1/video/*`, and bypassing Seedance asset conversion. H3/H3 Max legacy prices settle from MiniMax's RMB per-second/image prices through the configured USD/RMB conversion; H3 Max Turbo uses its configured usage expression: `relay/channel/task/serviceinference/adaptor.go`, `relay/channel/task/serviceinference/minimax_h3.go`, `pkg/videoexpr/schema.go`.
- Public downstream reference: `docs/api-site/pages/minimax-h3.html`.
- Regression coverage: `relay/channel/task/hailuo/v2_test.go`, `relay/channel/task/serviceinference/adaptor_test.go`.

## Wan 3.0 video generation

Aliases: 万相 3.0, Wan 3.0, wan3.0-video, wan3.0-video-prime, 百炼视频, DashScope video-synthesis, TokenMart 百炼格式.

- Downstream submission uses `POST /v1/video/generations` (prompt, `resolution`, `duration`, `image`/`images`, plus `metadata.input.media` and `metadata.parameters`); lookup uses `GET /v1/video/generations/:task_id` and returns the public OpenAI-style video object.
- Channel type 17 (Ali) speaks the DashScope protocol (`/api/v1/services/aigc/video-generation/video-synthesis`, `/api/v1/tasks/:id`); TokenMart's official-format endpoint `https://model.service-inference.ai` works as its base URL.
- Request conversion, wan3.0 validation (duration -1 or 2-30, 480P/720P/1080P, media types/counts, frame vs reference exclusivity), default 1080P, outbound-request usage estimate, and public response conversion: `relay/channel/task/ali/adaptor.go`, `constants.go`.
- `wan_3_0` usage meter (output + reference-video seconds at the output resolution; automatic duration reserves 30 seconds) and completion facts from `usage.output_video_duration`/`input_video_duration`/`SR`: `pkg/videoexpr/schema.go`, `usage.go`. Pricing must use a task usage expression; legacy per-second prices have no wan3.0 resolution ratio.
- Wan task plugin: `deploy/task-plugins/wan-official-video/`. Incomplete completion usage remains pending, including tasks pinned to the earlier plugin and native fallback; `service/task_polling.go` applies the guard and existing timeout refund. Customer price/log privacy: `model/video_retail.go`, `model/log.go`, `controller/ratio_config.go`. Fractional duration receipts remain readable by native polling and the public result presenter in `relay/channel/task/ali/adaptor.go`.
- Public lookup contract for Ali tasks: `relay/relay_task.go` (`videoFetchByIDRespBodyBuilder`).
- Public downstream reference: `docs/api-site/pages/wan3.html`; upstream TokenMart reference copy: `docs/wan-dashscope.md`.
- Regression coverage: `relay/channel/task/ali/wan30_test.go`, `pkg/videoexpr/usage_test.go`, `relay/relay_task_test.go`.

## HappyWan video generation

Aliases: HappyWan, happywan, happywan-prime, 阿里 HappyWan, Wan 4.0, happywan-video, 百炼官方格式视频, `/api/v1/services/aigc/video-generation/video-synthesis`, `/api/v1/tasks/:task_id`.

- Served entirely by the uploaded task plugin `deploy/task-plugins/happywan-video/plugin.js` on a type-62 Task Plugin channel (`setting.task_plugin_key = happywan-video`, TokenMart base URL `https://model.service-inference.ai`). No Go adaptor: the plugin declares the DashScope native routes, validates the official limits locally (400 `InvalidParameter`, no task, no charge), and its presenters answer in DashScope's own envelopes, passing the provider's `video_url` / `last_frame_url` through.
- Billing: usage schema `output_seconds` + `input_seconds` (reference video) by `resolution`; automatic duration (-1) and any reference video reserve 45 seconds; completion settles on `usage.output_video_duration` / `input_video_duration` / `SR`, and a succeeded task stays in progress until that usage arrives. CNY expressions: `deploy/task-plugins/official-video-prices.json` (`happywan`, `happywan-prime`).
- Checks: `node deploy/task-plugins/happywan-video/verify.mjs`; price/usage cases in `plugins/official_video_plugin_test.go`.
- Public reference draft: `docs/api-site/pages/video-happywan.html`.

## Seed Audio 1.5 audio generation

Aliases: Seed Audio, Seed-Audio-1.5, dola-seed-audio-1-5-261128, 音频生成, 文生音频, 视频配音, 视频翻配, 音频分轨, tokenmart-seed-audio, `/api/v3/contents/generations`.

- Served by the uploaded task plugin `deploy/task-plugins/tokenmart-seed-audio/plugin.js` on a type-62 Task Plugin channel (`setting.task_plugin_key = tokenmart-seed-audio`, TokenMart base URL `https://model.service-inference.ai`, path `/api/v3/contents/generations`, no `/v1`). The upstream is synchronous: the route declares `retainResult: false` and `parseSubmitResponse` returns an immediate SUCCESS, so there is no task to query. The plugin forwards Ark's body unchanged and answers in Ark's envelope with the gateway task id as `id`; upstream 4xx errors keep Ark's `code` (TokenMart's `upstream_code`), `message` and `param`.
- Billing: usage schema `seconds` by `task` (`t2a`, `reference`, `reference_video`, `dubbing`, `separate`, derived from the content roles; a reference video makes the video scene). Reserves 360 s (separation 2160 s) and settles on `usage.duration_ms` (separation: the sum of all tracks). CNY expression: `deploy/task-plugins/official-video-prices.json` (`dola-seed-audio-1-5-261128`).
- Result storage: `service.StoreSeedAudioOutputs` (`service/seed_audio_output.go`), called from `relay/relay_task.go` for `constant.SeedAudioPlugin`, moves every audio, subtitle and dubbed-video link into the request's R2/OSS storage (token 结果存储, else channel strategy); a storage failure keeps the vendor links.
- Checks: `router/seed_audio_plugin_e2e_test.go`, `service/seed_audio_output_test.go`, usage cases in `plugins/official_video_plugin_test.go`.

## Seedance video generation

Aliases: Seedance 视频, Seedance task, 查询视频任务, `/v1/video/generations`, TokenMartSeedance, ServiceInference video, Seedance MAX, `/v2/video/generate`.

- Downstream submission uses `POST /v1/video/generations`; task lookup uses `GET /v1/video/generations/:task_id` with the public `task_...` ID returned at submission.
- ServiceInference tasks use the public OpenAI-style video object for both submission and lookup. Query states are `queued`, `in_progress`, `completed`, and `failed`; completed results expose URLs and usage under `metadata`, plus a top-level `result_url` compatibility alias for legacy clients, and must not expose internal task, channel, user, group, or quota fields.
- Seedance HC public model names retain their mapping to the corresponding `dreamina-*-max` upstream names. The four `doubao-seedance-*-max` models are additionally exposed as direct public models on the same type-60 channel without model mapping.
- Dreamina MAX and Doubao MAX are classified separately but both currently submit and poll through the upstream `/v2/video/*` endpoints. Other ServiceInference models retain `/v1/video/*` behavior.
- MAX v2 media URLs are forwarded unchanged so the upstream task performs preparation. Doubao MAX and Dreamina MAX share the full documented request contract, including watermark, seed, last-frame, callback, expiry, and 2.5 output-format/reference-mode fields. Optional values preserve explicit zero/false and remain omitted when absent. `aspect_ratio` is normalized after model mapping, and only MAX v2 permits the automatic `duration: -1` sentinel; native and metadata-derived durations retain the shared upper bound. The upstream `preparing` state is normalized to public `in_progress` while preserved as `metadata.upstream_status`; the complete `prep` object is preserved as `metadata.prep`.
- The default channel-editor preset exposes the four HC names plus four directly callable Doubao MAX names and preserves the existing HC-to-Dreamina-MAX mapping.
- Route and relay-mode selection: `router/video-router.go`, `middleware/distributor.go`.
- Task submission/query response dispatch: `controller/relay.go`, `relay/relay_task.go`.
- ServiceInference request conversion, upstream polling, result parsing, and public video conversion: `relay/channel/task/serviceinference/adaptor.go`.
- Missing-asset recovery only (fixed maximum of three recreations per task): `controller/seedance_asset_proxy.go` retains user-scoped creation sources for 24 hours in `model/seedance_asset_recovery.go`; `relay/channel/task/serviceinference/asset_recovery.go` freezes the private replay request, recreates the missing asset, waits for readiness, and resubmits on the original channel. `service/seedance_asset_recovery.go` runs before terminal failure/refund in `service/task_polling.go`, retaining the public task ID and original quota reservation. Recovery revisions reject concurrent/stale polls; terminal transitions erase private replay data. Historical/unknown sources and other failure types retain normal failure handling. Regression entries: `controller/seedance_asset_recovery_test.go`, `service/seedance_asset_recovery_test.go`, `model/seedance_asset_recovery_test.go`.
- Channel-editor HC-to-MAX defaults: `web/src/features/channels/lib/channel-type-config.ts`, `web/src/features/channels/lib/channel-form.ts`, `web/src/features/channels/components/drawers/channel-mutate-drawer.tsx`.
- Downstream reference and examples: `docs/api-site/pages/seedance.html`, `docs/seedance-downstream-integration.md`.
- The separate AIGAS SD 2 and SD 2.5 offering uses the versioned task plugin in `deploy/task-plugins/aigas-seedance/plugin.js`. Its public POST and GET routes are under `/v1/videos`, with per-second billing on the selected model. See `docs/api-site/pages/sd-video.html`.
- Response, parameter forwarding, and mapping contract coverage: `relay/channel/task/serviceinference/adaptor_test.go`, `relay/channel/task/serviceinference/seedance_max_test.go`, `web/src/features/channels/lib/__tests__/channel-type-options.test.ts`.

## Model probes

Aliases: 模型巡检, 智力测试, 降智检测, pelican test, model probes.

- Admin page `/model-probes` (super admin): route `web/src/routes/_authenticated/model-probes/index.tsx`, page `web/src/features/model-probes/index.tsx`, API client `features/model-probes/api.ts`, sidebar entry in `web/src/hooks/use-sidebar-data.ts`. Targets editor (model search, channel by model, reasoning effort): `features/model-probes/components/probe-target-list.tsx`.
- Generated HTML plays in a sandboxed `srcdoc` iframe with a no-network CSP: `features/model-probes/components/probe-frame.tsx`. Hourly strip grouping: `features/model-probes/lib/runs.ts`.
- Backend: routes `/api/model_probes/*` and `/api/model_probe_runs/:run_id/output` in `router/api-router.go` (RootAuth), handlers and validation `controller/model_probe.go`, storage `model/model_probe.go` (tables `model_probes`, `model_probe_runs`).
- Scheduler and runner: `service/model_probe.go` (30 s tick, round claimed by compare-and-set on `last_round_at`, requests go through the server's own `/v1/responses` with an internal root token per group named `模型巡检-<group>`, channel pinned as `sk-<key>-<channel>`; cost summed from consume logs by request id). Schedule math `service/model_probe_schedule.go`; stream parsing and HTML extraction `service/model_probe_stream.go`.
- Tests: `service/model_probe_schedule_test.go`, `service/model_probe_stream_test.go`, `controller/model_probe_test.go`, `web/src/features/model-probes/__tests__/runs.test.ts`.
