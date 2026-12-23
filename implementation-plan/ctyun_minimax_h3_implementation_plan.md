# 天翼云 MiniMax-H3 生视频 API 接入实施计划

本计划用于在现有天翼云视频渠道（`ChannelTypeCtyunVideo = 62`，[ctyun](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/task/ctyun/adaptor.go)）中接入天翼云 **MiniMax 生视频 API**（`MiniMax-H3`、`MiniMax-H3-Max` 及视频再生成、`H3-Context-IR` 结算支持），参考 MiniMax 官方 [hailuo](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/task/hailuo/adaptor.go) 适配器的 H3 实现，以及天翼云现有 [happywan.go](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/task/ctyun/happywan.go) 的分流与后结算模式。

## User Review Required

> [!IMPORTANT]
> **计费策略待确认（图片免费额度）**：
> MiniMax 官方 H3 规则为“前 5 张输入图片免费，超出部分按 0.20 元/张（再生成 0.15 元/张）计费”；天翼云本次报价截图仅标注“输入图片 ¥ 0.2”（再生成“输入图片 ¥ 0.15”），未明确是否包含前 5 张免费额度。
> 计划中将在 `ctyun/minimax_h3.go` 预留 `ctyunH3FreeImageCount` 常量/配置（默认先按 `0` 或跟随官方 `5`，待您确认后确定默认值）。

> [!NOTE]
> **复用现有天翼云渠道**：
> 本方案直接复用 `ChannelTypeCtyunVideo = 62`（网关 `https://ai.ctaigw.cn`），无需新增渠道类型或迁移现有天翼云渠道配置。由于天翼云 MiniMax-H3 走 `/v1/video_generation` 和 `/v1/query/video_generation/{task_id}`（而非 DashScope 兼容的 `/v1/services/aigc/...` 和 `/v1/tasks/{task_id}`），需同步在统一轮询入口 [task_polling.go](file:///Users/hillzhang/github/project-newapi/new-api/service/task_polling.go#L462-L465) 中向 `FetchTask` 补充传递 `model` 字段以实现准确路由。

---

## Proposed Changes

### 1. 任务轮询路由支持（基础设施）

#### [MODIFY] [task_polling.go](file:///Users/hillzhang/github/project-newapi/new-api/service/task_polling.go)
- 在 `updateVideoSingleTask` 调用 `adaptor.FetchTask` 时（[L462-L465](file:///Users/hillzhang/github/project-newapi/new-api/service/task_polling.go#L462-L465)），补充传入模型信息：
  ```go
  modelName := task.Properties.UpstreamModelName
  if modelName == "" {
      modelName = task.Properties.OriginModelName
  }
  resp, err := adaptor.FetchTask(baseURL, key, map[string]any{
      "task_id": task.GetUpstreamTaskID(),
      "action":  task.Action,
      "model":   modelName,
  }, proxy)
  ```
- 这样 `ctyun.FetchTask`（以及 `hailuo.FetchTask`）在后台轮询阶段都能准确识别模型并路由到正确的查询端点。

---

### 2. 天翼云渠道模型与常量扩展

#### [MODIFY] [constants.go](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/task/ctyun/constants.go)
- 在 `ModelList` 中新增：
  - `"MiniMax-H3"`
  - `"MiniMax-H3-Max"`
  - `"MiniMax-H3-Regeneration"`（虚拟模型，兼容直接指定再生成场景）
- 补充天翼云 MiniMax-H3 接口路径与状态常量（`POST /v1/video_generation`、`GET /v1/query/video_generation/{task_id}`、`queued`/`running`/`succeeded`/`failed`/`cancelled`）。

---

### 3. 天翼云 MiniMax-H3 独立模块

#### [NEW] [minimax_h3.go](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/task/ctyun/minimax_h3.go)
参考 [hailuo/models.go](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/task/hailuo/models.go) 与 [hailuo/adaptor.go](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/task/hailuo/adaptor.go) 的 H3 V2 逻辑，封装天翼云 H3 专用结构体与方法：
- **请求/响应结构体**：
  - `CtyunH3Request`：`model`、`content`（`text`/`image_url`/`video_url`/`audio_url`，支持 `role`）、`resolution`（`480P`/`768P`/`2K`）、`duration`（`4-15`）、`ratio`（`adaptive`/`21:9`/`16:9`/`4:3`/`1:1`/`3:4`/`9:16`）、`callback_url`、`aigc_watermark`。
  - `CtyunH3SubmitResp`：`{"task_id": "..."}` 及 `{"error": {"type","code","message"}}`。
  - `CtyunH3QueryResp`：`{"task": {id, model, status, created_at, updated_at, content{url, prompt}, resolution, duration, ratio, task_type, modality, usage, error}}`。
  - `CtyunH3Usage`：涵盖 `total_seconds`、`input_seconds`、`output_seconds`、`input_image_count`、`input_audio_seconds`、`total_tokens`、`prompt_tokens`、`completion_tokens`。
- **校验与转换 (`validateCtyunH3Submit` / `convertToCtyunH3Request`)**：
  - 支持标准 `/v1/videos` 参数（`prompt`、`image`、`images`、`input_reference`、`size`、`seconds`、`duration`、`metadata`）及直接传入 `content` 数组。
  - 按天翼云文档约束处理 `ratio`：纯文生视频禁止 `adaptive`（默认 `16:9`）；图生视频（`first_frame`/`last_frame`）强制 `adaptive`；多模态参考默认 `adaptive`，允许显式指定；图生与多模态参考角色不可混用。
  - 处理 `MiniMax-H3-Regeneration` 映射与 `2K` 固定分辨率。
- **预扣费 (`estimateCtyunH3Billing`)**：
  - 基于请求的 `duration`、`resolution`、输入图片数、输入参考视频秒数计算 `OtherRatios`（`seconds`、`resolution`、`extra_assets`），与 [model_ratio.go](file:///Users/hillzhang/github/project-newapi/new-api/setting/ratio_setting/model_ratio.go#L304-L309) 基准单价对齐。
- **精确后结算 (`adjustCtyunH3BillingOnComplete`)**：
  - 任务完成时读取 `task.usage`：
    - 常规视频生成/再生成：依据 `output_seconds`（输出单价）、`input_seconds`（输入视频单价）及 `input_image_count`（图片单价）计算实际费用，换算 `actualQuota` 多退少补。
    - `task_type == "h3_context_ir"`：依据 `prompt_tokens`（0.0058 元/千 tokens）与 `completion_tokens`（0.023 元/千 tokens）精确结算。

---

### 4. 主适配器分流集成

#### [MODIFY] [adaptor.go](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/task/ctyun/adaptor.go)
在现有 `TaskAdaptor` 各生命周期方法中加入 `isMiniMaxH3Model` 分流（不影响现有 Wan / HappyHorse / HappyWan 逻辑）：
- `ValidateRequestAndSetAction`：识别 H3 模型后走 `validateCtyunH3Submit`。
- `BuildRequestURL`：H3 模型返回 `fmt.Sprintf("%s/v1/video_generation", a.baseURL)`。
- `BuildRequestHeader`：H3 模型不设置 `X-DashScope-Async: enable`。
- `BuildRequestBody`：H3 模型序列化 `CtyunH3Request`。
- `DoResponse`：H3 模型解析 `CtyunH3SubmitResp` 并返回标准 `OpenAIVideo`。
- `FetchTask`：若 `body["model"]` 为 H3 模型，请求 `fmt.Sprintf("%s/v1/query/video_generation/%s", base, taskID)`。
- `ParseTaskResult` & `ConvertToOpenAIVideo`：优先尝试按 `{"task": {...}}`（H3 结构）解析，映射状态、视频 `content.url`（或 `h3_context_ir` 的 `content.prompt`）及 `usage` 元数据。
- `EstimateBilling`：H3 模型调用 `estimateCtyunH3Billing`。
- `AdjustBillingOnComplete`（目前在 [happywan.go](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/task/ctyun/happywan.go#L248)）：扩展为同时支持 `isHappyWanModel` 与 `isMiniMaxH3Model`。

---

### 5. 单测覆盖

#### [MODIFY] [adaptor_test.go](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/task/ctyun/adaptor_test.go)
新增天翼云 MiniMax-H3 测试用例：
1. `BuildRequestURL` 与 `BuildRequestHeader`：验证 `/v1/video_generation` 路径及不含 `X-DashScope-Async`。
2. `convertToCtyunH3Request`：覆盖文生视频（`ratio` 禁 `adaptive` 兜底 `16:9`）、首尾帧图生视频（`ratio` 强制 `adaptive`）、多模态参考（图片+视频+音频 `content` 组装）。
3. `FetchTask`：验证传入 `model: "MiniMax-H3"` 时请求 `/v1/query/video_generation/{task_id}`，原有模型仍请求 `/v1/tasks/{task_id}`。
4. `ParseTaskResult` & `ConvertToOpenAIVideo`：验证 `queued`/`running`/`succeeded`/`failed`、`task.content.url` 与 `h3_context_ir`（`content.prompt`）。
5. `EstimateBilling` & `AdjustBillingOnComplete`：验证 768P/2K 视频、参考视频、图片及 `h3_context_ir` token 计费的预扣与多退少补计算精度。

---

## Verification Plan

### Automated Tests
在实施完成后，运行天翼云与任务轮询相关单测：
```bash
cd /Users/hillzhang/github/project-newapi/new-api
go test ./relay/channel/task/ctyun/... ./service/... -run "Test.*Ctyun|Test.*H3|Test.*Task" -v
```
确保所有新增及现有测试全量通过，不引入回归。

