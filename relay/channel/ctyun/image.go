package ctyun

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const (
	seedreamHighResPixelThreshold int64 = 2_610_000
	billingExprTokenScale               = 1_000_000
	ctxKeyInputImageCount               = "ctyun_seedream_input_image_count"
	ctxKeyMaxOutputPixels               = "ctyun_seedream_max_output_pixels"
)

func countInputImages(raw json.RawMessage) int {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		count := 0
		for _, item := range list {
			if strings.TrimSpace(item) != "" {
				count++
			}
		}
		return count
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		if strings.TrimSpace(single) != "" {
			return 1
		}
	}
	return 0
}

func parsePixelCount(sizeStr string) int64 {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(sizeStr)), "x")
	if len(parts) != 2 {
		return 0
	}
	w, err1 := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	h, err2 := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

func convertCtyunImageRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.ImageRequest) (any, error) {
	if c != nil {
		inputCount := countInputImages(request.Image)
		if inputCount == 0 {
			inputCount = countInputImages(request.Images)
		}
		c.Set(ctxKeyInputImageCount, inputCount)
	}

	converted, err := (&openai.Adaptor{}).ConvertImageRequest(c, info, request)
	if err != nil {
		return nil, err
	}

	// dto.ImageRequest.MarshalJSON omits Extra fields; merge them back for JSON
	// image generation/edit requests so Seedream parameters (e.g.
	// sequential_image_generation, optimize_prompt_options, tools) are preserved.
	if req, ok := converted.(dto.ImageRequest); ok && (info == nil || info.RelayMode != relayconstant.RelayModeImagesEdits || len(req.Extra) > 0) {
		baseBytes, err := common.Marshal(req)
		if err != nil {
			return nil, err
		}
		var merged map[string]json.RawMessage
		if err := common.Unmarshal(baseBytes, &merged); err != nil {
			return nil, err
		}
		for k, v := range req.Extra {
			if _, exists := merged[k]; !exists {
				merged[k] = v
			}
		}
		return merged, nil
	}

	return converted, nil
}

func ctyunImageHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}

	var usageResp dto.SimpleResponse
	if err := common.Unmarshal(responseBody, &usageResp); err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	if oaiError := usageResp.GetOpenAIError(); oaiError != nil && oaiError.Type != "" {
		return nil, types.WithOpenAIError(*oaiError, resp.StatusCode)
	}

	outputCount := gjson.GetBytes(responseBody, "usage.generated_images").Int()
	if outputCount <= 0 {
		outputCount = gjson.GetBytes(responseBody, "data.#").Int()
	}

	var maxPixels int64
	for _, item := range gjson.GetBytes(responseBody, "data").Array() {
		if px := parsePixelCount(item.Get("size").String()); px > maxPixels {
			maxPixels = px
		}
	}
	if c != nil && maxPixels > 0 {
		c.Set(ctxKeyMaxOutputPixels, maxPixels)
	}

	service.IOCopyBytesGracefully(c, resp, responseBody)

	if isTieredExprBilling(info) {
		inputCount := 0
		if c != nil {
			inputCount = c.GetInt(ctxKeyInputImageCount)
		}
		applySeedreamTieredExprUsage(&usageResp.Usage, inputCount, int(outputCount), maxPixels)
		return &usageResp.Usage, nil
	}

	if info != nil && info.PriceData.UsePrice && outputCount > 0 && outputCount <= int64(dto.MaxImageN) {
		info.PriceData.AddOtherRatio("n", float64(outputCount))
	}

	if usageResp.Usage.InputTokens != 0 && usageResp.Usage.PromptTokens == 0 {
		usageResp.Usage.PromptTokens = usageResp.Usage.InputTokens
	}
	if usageResp.Usage.OutputTokens != 0 && usageResp.Usage.CompletionTokens == 0 {
		usageResp.Usage.CompletionTokens = usageResp.Usage.OutputTokens
	}
	if usageResp.Usage.TotalTokens == 0 {
		usageResp.Usage.TotalTokens = usageResp.Usage.PromptTokens + usageResp.Usage.CompletionTokens
	}

	return &usageResp.Usage, nil
}

func isTieredExprBilling(info *relaycommon.RelayInfo) bool {
	return info != nil && info.TieredBillingSnapshot != nil && info.TieredBillingSnapshot.BillingMode == "tiered_expr"
}

// applySeedreamTieredExprUsage maps Seedream image billing dimensions onto
// standard tiered_expr variables:
//   - len (PromptTokens) = max output image pixel count (for <= 2610000 tiering)
//   - img (PromptTokensDetails.ImageTokens) = input image count * 1_000_000
//   - img_o (CompletionTokenDetails.ImageTokens) = output image count * 1_000_000
func applySeedreamTieredExprUsage(usage *dto.Usage, inputCount, outputCount int, maxPixels int64) {
	if usage == nil {
		return
	}
	if outputCount < 0 {
		outputCount = 0
	}
	if inputCount < 0 {
		inputCount = 0
	}
	if maxPixels <= 0 {
		maxPixels = 1
	}

	usage.PromptTokens = int(maxPixels)
	usage.PromptTokensDetails.ImageTokens = inputCount * billingExprTokenScale
	usage.CompletionTokenDetails.ImageTokens = outputCount * billingExprTokenScale
	usage.CompletionTokens = outputCount * billingExprTokenScale
	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
}
