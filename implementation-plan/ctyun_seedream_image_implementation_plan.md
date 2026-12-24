# 天翼云（Ctyun）渠道统一化改造 & Seedream 生图接入 Implementation Plan

## 1. 目标与背景

1. **渠道类型统一（`ChannelTypeCtyunVideo` → `ChannelTypeCtyun`）**
   - 将现有天翼云视频渠道（`ChannelTypeCtyunVideo = 62`）升级为通用的天翼云渠道 `ChannelTypeCtyun = 62`，保留编号 `62` 不变，实现**数据库零迁移**兼容存量视频渠道。
   - 新增常规请求适配器 [new-api/relay/channel/ctyun/](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel)（承接 `/v1/images/generations`、`/v1/images/edits` 及后续天翼云文本/对话接口），与现有异步视频适配器 [new-api/relay/channel/task/ctyun/](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/task/ctyun) 共同挂载到 `62` 号渠道类型下。
2. **接入天翼云 Seedream 生图 API**
   - 基于 [Seedream生图API.pdf](file:///Users/hillzhang/github/project-newapi/api-doc/天翼图片/Seedream生图API.pdf)，支持 `doubao-seedream-4.0`、`doubao-seedream-4.5`、`doubao-seedream-5.0-lite`、`doubao-seedream-5.0-pro` 及 `doubao-seedream-5.5` 等模型。
   - 支持天翼云扩展参数透传（`image` 参考图数组、`sequential_image_generation`、`sequential_image_generation_options`、`optimize_prompt_options`、`tools`、`output_format`、`watermark`、`stream`），并支持按 **输出图张数 + 输入图张数 + 261 万像素阶梯** 精准计费。

---

## 2. 涉及文件与改造清单

### 2.1 渠道常量与路由注册（`new-api`）

| 文件 | 改动说明 |
| :--- | :--- |
| [new-api/constant/channel.go](file:///Users/hillzhang/github/project-newapi/new-api/constant/channel.go) | 将 `ChannelTypeCtyunVideo = 62` 重命名为 `ChannelTypeCtyun = 62`；`ChannelTypeNames[62]` 改为 `"Ctyun"` |
| [new-api/constant/api_type.go](file:///Users/hillzhang/github/project-newapi/new-api/constant/api_type.go) | 在 `APITypeDummy` 之前新增 `APITypeCtyun` |
| [new-api/common/api_type.go](file:///Users/hillzhang/github/project-newapi/new-api/common/api_type.go) | 在 `ChannelType2APIType` 中新增 `case constant.ChannelTypeCtyun: apiType = constant.APITypeCtyun` |
| [new-api/relay/relay_adaptor.go](file:///Users/hillzhang/github/project-newapi/new-api/relay/relay_adaptor.go) | 1. `GetAdaptor`: 新增 `case constant.APITypeCtyun: return &ctyun.Adaptor{}`<br>2. `GetTaskAdaptor`: 将 `ChannelTypeCtyunVideo` 同步更新为 `ChannelTypeCtyun` |
| [new-api/controller/channel-test.go](file:///Users/hillzhang/github/project-newapi/new-api/controller/channel-test.go) | 调整 `ChannelTypeCtyun` 的测试判断逻辑（仅跳过视频类模型或改为支持文本/生图测试） |

> 注：同时需全局检索 `ChannelTypeCtyunVideo` 引用（含测试文件）并统一更新为 `ChannelTypeCtyun`；`ChannelTypeCtyunDoubaoVideo = 63` 保持不变。

---

### 2.2 新增天翼云常规适配器（`new-api/relay/channel/ctyun/`）

采用**内嵌委托 `openai.Adaptor`** 的模式，复用标准 OpenAI 文本/对话/Responses 能力，重点扩展 URL 规范化与 Seedream 生图：

1. **`new-api/relay/channel/ctyun/constants.go`**
   - 维护天翼云常规模型列表 `ModelList`（包含 `doubao-seedream-4.0`、`doubao-seedream-4.5`、`doubao-seedream-5.0-lite`、`doubao-seedream-5.0-pro`、`doubao-seedream-5.5` 等）。
2. **`new-api/relay/channel/ctyun/adaptor.go`**
   - 嵌入 `openai.Adaptor` 作为基础能力。
   - `GetChannelName()` 返回 `"ctyun"`。
   - `GetRequestURL(info)`: 规范化 Base URL（同时兼容 `https://ai.ctaigw.cn` 与 `https://ai.ctaigw.cn/v1`，避免拼出 `/v1/v1/images/generations`）。
   - `ConvertImageRequest(c, info, request)`: 委托给 `image.go` 处理。
   - `DoResponse(c, resp, info)`: 当 `info.RelayMode` 为生图模式时走 `ctyunImageHandler`，其余模式复用 `openai.Adaptor.DoResponse`。
3. **`new-api/relay/channel/ctyun/image.go`**
   - **请求处理 (`convertCtyunImageRequest`)**：
     - 保持 `dto.ImageRequest` 结构（含 `Extra` 中的 `sequential_image_generation`、`sequential_image_generation_options`、`optimize_prompt_options`、`tools`、`output_format`、`watermark` 等）原样 JSON 序列化透传。
     - 若模型为 `doubao-seedream-4.0` / `4.5`，可按文档限制做保护性校验或透传。
     - 统计输入参考图张数（解析 `request.Image` 为 `[]string` 或单 `string` 的数量 `inputCount`），记录到 `info` 上下文供结算使用。
   - **响应处理 (`ctyunImageHandler`)**：
     - **非流式**：读取响应体，校验 `error` 字段；解析 `data` 数组中每张图片的 `size`（如 `"3104x1312"`）计算像素数 `width * height`，统计：
       - 总输出张数（优先取 `usage.generated_images`，兜底取 `data.#`）
       - 是否超过 261 万像素（`2,610,000`）的档位判定
       - `usage.tool_usage.web_search` 调用次数（如适用）
     - **流式（`stream: true`）**：复用/适配 SSE 透传逻辑，从结束事件或各 `chunk` 中提取 `usage` 与最终图片信息完成计费。
     - 回写标准响应给客户端，并通过 `info.PriceData.AddOtherRatio(...)` 或表达式变量把**输入图张数 + 输出图像素阶梯**传递给计费模块。

---

### 2.3 计费方案（对齐 `doubao-seedream-5.5` 等阶梯报价）

以截图中的 `doubao-seedream-5.5` 为例（`<= 261万像素` vs `> 261万像素`，且 `输入图 ¥0.05/张` + `输出图 ¥0.23/张`）：

- **推荐方案（表达式计费 + 适配器注入变量）**：
  - 在生图结算时向表达式上下文注入/复用图像相关变量（例如输入图数量、输出图数量、输出像素数或高/标清张数），后台直接配置表达式公式（无需为每个型号硬编码单价，后续 4.0 / 4.5 / 5.0-lite / 5.5 调价只需改后台配置）。
- **过渡方案（固定按次 + `n` 倍率）**：
  - 复用现有 `openai.OpenaiImageHandler` 的 `n` 倍率逻辑，先按平均每张输出图单价扣费，暂不区分输入图数量与 261 万像素阶梯。

---

### 2.4 前端文案同步（`new-api` & `new-api-mg`）

| 仓库 | 改动说明 |
| :--- | :--- |
| `new-api` 前端 | 将渠道类型 `62` 的显示名称从 `天翼云视频` 更新为 `天翼云 (Ctyun)` |
| [new-api-mg/frontend/src/constants/channelTypes.tsx](file:///Users/hillzhang/github/project-newapi/new-api-mg/frontend/src/constants/channelTypes.tsx) | 将渠道类型 `62` 的显示名称同步更新为 `天翼云 (Ctyun)` |
| [docs/models/](file:///Users/hillzhang/github/project-newapi/docs/models) & [docs/api_examples/](file:///Users/hillzhang/github/project-newapi/docs/api_examples) | 补充 Seedream 4.0 / 4.5 / 5.0-lite / 5.0-pro / 5.5 的接口示例与后台导入 JSON |

---

## 3. 验证计划

1. **单元测试（`go test`）**：
   - `new-api/relay/channel/ctyun/adaptor_test.go`：覆盖 Base URL 规范化（带 `/v1` 与不带 `/v1`）、`ConvertImageRequest` 对 `image` 数组及扩展字段透传、响应 `data[].size` 像素计算与张数统计、`ChannelType2APIType(62)` 映射测试。
   - `go test ./relay/channel/ctyun/... ./relay/channel/task/ctyun/... ./common/...` 全量通过。
2. **集成联调**：
   - 在后台将 `62` 号天翼云渠道配置填入 `doubao-seedream-4.5` / `5.5` 模型，分别测试：
     - 纯文生图（`POST /v1/images/generations`）
     - 图生图（传入 `image: ["..."]`）
     - 组图（`sequential_image_generation: "auto"`）与流式（`stream: true`）
     - 核对日志扣费金额是否与输入图张数、261 万像素阶梯一致。

