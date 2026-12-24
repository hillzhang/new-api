# 天翼云（Ctyun）渠道适配与 Seedream 生图计费说明

## 1. 渠道说明

- **渠道编号**：`ChannelTypeCtyun = 62`（原 `ChannelTypeCtyunVideo = 62` 平滑升级，兼容所有存量天翼云视频渠道配置）
- **默认 Base URL**：`https://ai.ctaigw.cn`（代码已兼容填 `https://ai.ctaigw.cn` 或 `https://ai.ctaigw.cn/v1`）
- **支持能力**：
  - **常规中继（本目录 `relay/channel/ctyun/`）**：OpenAI 兼容接口及 Seedream 生图（`doubao-seedream-4.0`、`4.5`、`5.0-lite`、`5.0-pro`、`5.5`）
  - **异步任务（`relay/channel/task/ctyun/`）**：视频异步生成任务（Wanx、HappyHorse、HappyWan、MiniMax-H3 等）

---

## 2. Seedream 生图计费机制

在 [image.go](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/ctyun/image.go) 中，针对天翼云 Seedream 系列模型（以 `doubao-seedream-5.5` 为例）的**「输入图按张 + 输出图按张 + 261 万像素阶梯」**报价，做了如下双模式适配：

### 2.1 表达式计费模式（`tiered_expr`，推荐）

当后台模型定价模式设置为 **`表达式`** 时，[applySeedreamTieredExprUsage](file:///Users/hillzhang/github/project-newapi/new-api/relay/channel/ctyun/image.go#L118-L137) 会自动将生图维度映射为 `tiered_expr` 标准变量：

| 表达式变量 | 内部映射来源 | 实际业务含义 | 用途 |
| :--- | :--- | :--- | :--- |
| `len` | `PromptTokens` | 本次输出图片中的最大像素数（`width × height`，如 `3104x1312` → `4072448`） | 阶梯条件判断（如 `len <= 2610000`） |
| `img` | `PromptTokensDetails.ImageTokens` | `输入参考图张数 × 1,000,000`（解析请求 `image` / `images` 数组长度） | 计算输入图费用（`img * 输入图单价`） |
| `img_o` | `CompletionTokenDetails.ImageTokens` | `输出图片张数 × 1,000,000`（优先取 `usage.generated_images`，兜底取 `data.#`） | 计算输出图费用（`img_o * 输出图单价`） |

> **为什么 `img` 和 `img_o` 要乘以 `1,000,000`？**  
> 因为 `tiered_expr` 的系数默认单位是 `$/1M tokens`，结算时会对 `变量 × 单价` 自动除以 `1,000,000`。乘以 `1,000,000` 刚好抵消分母，使得在表达式里可以直接写**每张图的实际美元单价**（如 `img * 0.01` 即代表每张输入图 `$0.01`）。

### 2.2 普通按次 / 按 Token 模式（非 `tiered_expr`）

若后台未启用表达式计费，则沿用标准逻辑：
- 当模型使用固定按次定价（`UsePrice = true`）时，自动通过 `PriceData.AddOtherRatio("n", float64(outputCount))` 按输出图片张数乘以 `n` 倍率。
- 同步规范化 `usage.input_tokens` / `usage.output_tokens` 至 `PromptTokens` / `CompletionTokens`。

---

## 3. `doubao-seedream-5.5` 后台计费配置指南

### 官方阶梯报价（人民币）

| 分辨率阶梯 | 输入图单价 | 输出图单价 |
| :--- | :--- | :--- |
| **用量 ≤ 261 万像素**（`len <= 2610000`） | ¥ 0.05 / 张 | ¥ 0.13 / 张 |
| **用量 > 261 万像素**（`len > 2610000`） | ¥ 0.05 / 张 | ¥ 0.23 / 张 |

### 后台配置步骤

1. 进入管理后台 **模型定价** → 添加或编辑 `doubao-seedream-5.5`。
2. 计费模式切换为 **表达式**，编辑器模式选择 **表达式编辑器**。
3. 根据平台使用的汇率换算，填入以下对应表达式之一：

- **按 `1$ = ¥5` 折算**（`¥0.05→0.01`，`¥0.13→0.026`，`¥0.23→0.046`）：
  ```text
  len <= 2610000 ? tier("std", img * 0.01 + img_o * 0.026) : tier("hd", img * 0.01 + img_o * 0.046)
  ```
- **按 `1$ = ¥7` 折算**（`¥0.05÷7≈0.007143`，`¥0.13÷7≈0.018571`，`¥0.23÷7≈0.032857`）：
  ```text
  len <= 2610000 ? tier("std", img * 0.007143 + img_o * 0.018571) : tier("hd", img * 0.007143 + img_o * 0.032857)
  ```

### 结算算例（以 `1$ = ¥5` 为例，`QuotaPerUnit = 500,000`）

- **场景 A：2 张参考图生 1 张 `1024x1024`（1,048,576 像素 ≤ 261 万）**
  - 匹配 `std` 档：`2 × $0.01 + 1 × $0.026 = $0.046`（折合 `¥0.23`，`23,000` Quota）
- **场景 B：1 张参考图生 2 张 `3104x1312`（4,072,448 像素 > 261 万）**
  - 匹配 `hd` 档：`1 × $0.01 + 2 × $0.046 = $0.102`（折合 `¥0.51`，`51,000` Quota）
- **场景 C：纯文生图（0 张参考图）生 1 张 `3104x1312`**
  - 匹配 `hd` 档：`0 × $0.01 + 1 × $0.046 = $0.046`（折合 `¥0.23`，`23,000` Quota）

---

## 4. 使用注意事项

1. **使用日志 Token 数值说明**：由于复用了 `PromptTokens` 与 `ImageTokens` 传递像素数和缩放张数，使用日志中显示的 Token 数量会表现为像素值和 `× 1,000,000` 后的张数，属于预期行为，**实际扣费金额精确无误**。
2. **多图组图尺寸判定**：单次组图请求若返回多张不同分辨率图片，当前按整批最大像素 `maxPixels` 判定档位（同一次请求通常为相同分辨率）。
3. **流式生图（`stream: true`）**：当前精确阶梯计费覆盖非流式 `POST /v1/images/generations` 请求；流式响应走 `openai.OpenaiImageStreamHandler`。
4. **请勿在表达式中引用 `p` 或 `c`**：在 `doubao-seedream-5.5` 等生图表达式中只需使用 `len`、`img`、`img_o`，避免将像素值（`PromptTokens`）按文本 Token 再次计费。

