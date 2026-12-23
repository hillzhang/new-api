package ctyun

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"
)

const (
	ModelMiniMaxH3             = "MiniMax-H3"
	ModelMiniMaxH3Max          = "MiniMax-H3-Max"
	ModelMiniMaxH3Regeneration = "MiniMax-H3-Regeneration"

	ctyunH3SubmitEndpoint = "/v1/video_generation"
	ctyunH3QueryEndpoint  = "/v1/query/video_generation"

	ctyunH3StatusQueued    = "queued"
	ctyunH3StatusRunning   = "running"
	ctyunH3StatusSucceeded = "succeeded"
	ctyunH3StatusFailed    = "failed"
	ctyunH3StatusCancelled = "cancelled"

	ctyunH3TaskTypeGeneration   = "generation"
	ctyunH3TaskTypeContextIR    = "h3_context_ir"
	ctyunH3TaskTypeRegeneration = "regeneration"

	ctyunH3Res480P = "480P"
	ctyunH3Res768P = "768P"
	ctyunH3Res2K   = "2K"

	// H3-Context-IR 官方报价（元/千 tokens）
	ctyunH3ContextIRInputPricePer1K  = 0.0058
	ctyunH3ContextIROutputPricePer1K = 0.023
)

type ctyunH3PriceKey struct {
	is768p bool
	is2k   bool
}

var ctyunH3PriceTable = map[string]map[ctyunH3PriceKey]float64{
	ModelMiniMaxH3: {
		{}:           0.50,
		{is2k: true}: 0.80,
	},
	ModelMiniMaxH3Max: {
		{}:             0.33,
		{is768p: true}: 0.50,
	},
	ModelMiniMaxH3Regeneration: {
		{}: 0.30,
	},
}

// ctyunH3FreeImageCount 免费图片额度（与官方 H3 口径保持一致；若天翼云按首张起计费可改为 0）
var ctyunH3FreeImageCount = map[string]int{
	ModelMiniMaxH3:             5,
	ModelMiniMaxH3Max:          2,
	ModelMiniMaxH3Regeneration: 5,
}

var ctyunH3DefaultImagePrice = map[string]float64{
	ModelMiniMaxH3:             0.20,
	ModelMiniMaxH3Max:          0.50,
	ModelMiniMaxH3Regeneration: 0.15,
}

func isMiniMaxH3Model(modelName string) bool {
	switch strings.TrimSpace(modelName) {
	case ModelMiniMaxH3, ModelMiniMaxH3Max, ModelMiniMaxH3Regeneration:
		return true
	default:
		return false
	}
}

func getCtyunH3VideoInputPricePerSec(modelName, resolution string) float64 {
	res := strings.ToUpper(strings.TrimSpace(resolution))
	switch modelName {
	case ModelMiniMaxH3:
		if res == ctyunH3Res2K {
			return 0.80
		}
		return 0.50
	case ModelMiniMaxH3Max:
		if res == ctyunH3Res768P {
			return 0.97
		}
		return 0.37
	case ModelMiniMaxH3Regeneration:
		return 0.30
	default:
		return 0.50
	}
}

func getCtyunH3ResolutionRatio(modelName, resolution string) (float64, bool) {
	prices, ok := ctyunH3PriceTable[modelName]
	if !ok {
		return 1.0, false
	}
	basePrice, ok := prices[ctyunH3PriceKey{}]
	if !ok || basePrice <= 0 {
		return 1.0, false
	}
	res := strings.ToUpper(strings.TrimSpace(resolution))
	switch modelName {
	case ModelMiniMaxH3:
		if res == ctyunH3Res2K {
			if p, exists := prices[ctyunH3PriceKey{is2k: true}]; exists {
				return p / basePrice, true
			}
		}
		return 1.0, true
	case ModelMiniMaxH3Max:
		if res == ctyunH3Res768P {
			if p, exists := prices[ctyunH3PriceKey{is768p: true}]; exists {
				return p / basePrice, true
			}
		}
		return 1.0, true
	case ModelMiniMaxH3Regeneration:
		return 1.0, true
	default:
		return 1.0, false
	}
}

// --- 天翼云 MiniMax-H3 请求/响应结构 ---

type CtyunH3MediaURL struct {
	URL string `json:"url"`
}

type CtyunH3ContentItem struct {
	Type     string           `json:"type"` // text, image_url, video_url, audio_url
	Text     string           `json:"text,omitempty"`
	ImageURL *CtyunH3MediaURL `json:"image_url,omitempty"`
	VideoURL *CtyunH3MediaURL `json:"video_url,omitempty"`
	AudioURL *CtyunH3MediaURL `json:"audio_url,omitempty"`
	Role     string           `json:"role,omitempty"` // first_frame, last_frame, reference_image, reference_video, reference_audio, base_video
}

type CtyunH3Request struct {
	Model         string               `json:"model"`
	Content       []CtyunH3ContentItem `json:"content,omitempty"`
	SourceTaskID  string               `json:"source_task_id,omitempty"`
	Resolution    string               `json:"resolution"`
	Duration      int                  `json:"duration,omitempty"`
	Ratio         string               `json:"ratio,omitempty"`
	CallbackURL   string               `json:"callback_url,omitempty"`
	AigcWatermark *bool                `json:"aigc_watermark,omitempty"`
}

type CtyunH3SubmitResp struct {
	TaskID string      `json:"task_id"`
	Error  *CtyunError `json:"error,omitempty"`
}

type CtyunH3Content struct {
	URL    string `json:"url,omitempty"`
	Prompt string `json:"prompt,omitempty"`
}

type CtyunH3Usage struct {
	TotalSeconds      int `json:"total_seconds"`
	InputSeconds      int `json:"input_seconds"`
	OutputSeconds     int `json:"output_seconds"`
	InputImageCount   int `json:"input_image_count"`
	InputAudioSeconds int `json:"input_audio_seconds,omitempty"`
	TotalTokens       int `json:"total_tokens"`
	PromptTokens      int `json:"prompt_tokens"`
	CompletionTokens  int `json:"completion_tokens"`
}

type CtyunH3TaskError struct {
	Code    any    `json:"code"`
	Message string `json:"message"`
}

type CtyunH3TaskDetail struct {
	ID         string            `json:"id"`
	Model      string            `json:"model"`
	Status     string            `json:"status"`
	CreatedAt  int64             `json:"created_at"`
	UpdatedAt  int64             `json:"updated_at"`
	Content    CtyunH3Content    `json:"content"`
	Resolution string            `json:"resolution"`
	Duration   int               `json:"duration"`
	Ratio      string            `json:"ratio"`
	TaskType   string            `json:"task_type,omitempty"`
	Modality   string            `json:"modality,omitempty"`
	Usage      *CtyunH3Usage     `json:"usage,omitempty"`
	Error      *CtyunH3TaskError `json:"error,omitempty"`
}

type CtyunH3QueryResp struct {
	Task  *CtyunH3TaskDetail `json:"task,omitempty"`
	Error *CtyunH3TaskError  `json:"error,omitempty"`
}

func extractPromptFromRawContent(rawContent any) string {
	rawBytes, err := common.Marshal(rawContent)
	if err != nil {
		return ""
	}
	var items []CtyunH3ContentItem
	if err := common.Unmarshal(rawBytes, &items); err != nil {
		return ""
	}
	for _, item := range items {
		if item.Type == "text" && strings.TrimSpace(item.Text) != "" {
			return strings.TrimSpace(item.Text)
		}
	}
	return ""
}

func (a *TaskAdaptor) validateCtyunH3Submit(c *gin.Context, info *relaycommon.RelayInfo) *taskdto.TaskError {
	if info != nil && info.TaskRelayInfo == nil {
		info.TaskRelayInfo = &relaycommon.TaskRelayInfo{}
	}
	taskErr := relaycommon.ValidateBasicTaskRequest(c, info, constant.TaskActionGenerate)
	if taskErr != nil {
		if strings.Contains(taskErr.Message, "prompt is required") {
			var taskReq relaycommon.TaskSubmitReq
			if err := common.UnmarshalBodyReusable(c, &taskReq); err == nil {
				supplementCtyunH3MetadataFromRawBody(c, &taskReq)
				if taskReq.Model == "" && info != nil {
					taskReq.Model = info.OriginModelName
				}
				if rawContent, ok := taskReq.Metadata["content"]; ok && rawContent != nil {
					if p := extractPromptFromRawContent(rawContent); p != "" {
						taskReq.Prompt = p
					}
				}
				if taskReq.Prompt == "" {
					if stID, ok := taskReq.Metadata["source_task_id"].(string); ok && strings.TrimSpace(stID) != "" {
						taskReq.Prompt = "video regeneration"
					}
				}
				if taskReq.Prompt != "" {
					if info != nil {
						info.Action = constant.TaskActionGenerate
					}
					c.Set("task_request", taskReq)
					return nil
				}
			}
		}
		return taskErr
	}

	if taskReq, err := relaycommon.GetTaskRequest(c); err == nil {
		supplementCtyunH3MetadataFromRawBody(c, &taskReq)
		c.Set("task_request", taskReq)
	}
	return nil
}

func supplementCtyunH3MetadataFromRawBody(c *gin.Context, req *relaycommon.TaskSubmitReq) {
	var rawMap map[string]any
	if err := common.UnmarshalBodyReusable(c, &rawMap); err != nil || rawMap == nil {
		return
	}
	if req.Metadata == nil {
		req.Metadata = make(map[string]any)
	}
	for _, key := range []string{
		"content",
		"source_task_id",
		"base_video",
		"callback_url",
		"aigc_watermark",
		"ratio",
		"resolution",
		"first_frame_image",
		"last_frame_image",
		"reference_image",
		"reference_images",
		"reference_video",
		"reference_videos",
		"reference_audio",
		"reference_audios",
		"video_seconds",
		"input_video_seconds",
	} {
		if val, exists := rawMap[key]; exists && val != nil {
			if _, ok := req.Metadata[key]; !ok {
				req.Metadata[key] = val
			}
		}
	}
}

func defaultCtyunH3Resolution(modelName string) string {
	switch modelName {
	case ModelMiniMaxH3Max:
		return ctyunH3Res480P
	case ModelMiniMaxH3Regeneration:
		return ctyunH3Res2K
	default:
		return ctyunH3Res768P
	}
}

func parseCtyunH3Resolution(size, modelName string) string {
	s := strings.ToLower(strings.TrimSpace(size))
	s = strings.ReplaceAll(s, "×", "x")
	s = strings.ReplaceAll(s, "*", "x")

	if parts := strings.Split(s, "x"); len(parts) == 2 {
		w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
		h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
		if errW == nil && errH == nil && w > 0 && h > 0 {
			minDim := min(w, h)
			maxDim := max(w, h)
			if maxDim >= 2048 || minDim >= 1440 {
				return ctyunH3Res2K
			}
			if minDim >= 768 {
				return ctyunH3Res768P
			}
			if minDim >= 480 {
				return ctyunH3Res480P
			}
		}
	}

	switch {
	case strings.Contains(s, "2k") || strings.Contains(s, "2048") || strings.Contains(s, "2560"):
		return ctyunH3Res2K
	case strings.Contains(s, "768"):
		return ctyunH3Res768P
	case strings.Contains(s, "480"):
		return ctyunH3Res480P
	default:
		return defaultCtyunH3Resolution(modelName)
	}
}

func normalizeCtyunH3Resolution(res, modelName string) string {
	switch modelName {
	case ModelMiniMaxH3:
		if strings.EqualFold(res, ctyunH3Res2K) {
			return ctyunH3Res2K
		}
		return ctyunH3Res768P
	case ModelMiniMaxH3Max:
		if strings.EqualFold(res, ctyunH3Res768P) {
			return ctyunH3Res768P
		}
		return ctyunH3Res480P
	case ModelMiniMaxH3Regeneration:
		return ctyunH3Res2K
	default:
		return ctyunH3Res768P
	}
}

func parseCtyunH3RatioFromSize(size string) string {
	s := strings.ToLower(strings.TrimSpace(size))
	s = strings.ReplaceAll(s, "×", "x")
	s = strings.ReplaceAll(s, "*", "x")
	if parts := strings.Split(s, "x"); len(parts) == 2 {
		w, errW := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		h, errH := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if errW == nil && errH == nil && w > 0 && h > 0 {
			ratioVal := w / h
			switch {
			case math.Abs(ratioVal-1.0) < 0.05:
				return "1:1"
			case math.Abs(ratioVal-16.0/9.0) < 0.12:
				return "16:9"
			case math.Abs(ratioVal-9.0/16.0) < 0.12:
				return "9:16"
			case math.Abs(ratioVal-4.0/3.0) < 0.08:
				return "4:3"
			case math.Abs(ratioVal-3.0/4.0) < 0.08:
				return "3:4"
			case math.Abs(ratioVal-21.0/9.0) < 0.15:
				return "21:9"
			}
		}
	}
	for _, r := range []string{"21:9", "16:9", "9:16", "4:3", "3:4", "1:1"} {
		if strings.Contains(s, r) {
			return r
		}
	}
	return "16:9"
}

func appendCtyunH3MediaList(meta map[string]any, keys []string, mediaType, role string, content *[]CtyunH3ContentItem) {
	for _, key := range keys {
		v, ok := meta[key]
		if !ok || v == nil {
			continue
		}
		var urls []string
		switch val := v.(type) {
		case string:
			if strings.TrimSpace(val) != "" {
				urls = append(urls, strings.TrimSpace(val))
			}
		case []string:
			for _, item := range val {
				if strings.TrimSpace(item) != "" {
					urls = append(urls, strings.TrimSpace(item))
				}
			}
		case []any:
			for _, item := range val {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					urls = append(urls, strings.TrimSpace(s))
				}
			}
		}
		for _, u := range urls {
			item := CtyunH3ContentItem{Type: mediaType, Role: role}
			switch mediaType {
			case "image_url":
				item.ImageURL = &CtyunH3MediaURL{URL: u}
			case "video_url":
				item.VideoURL = &CtyunH3MediaURL{URL: u}
			case "audio_url":
				item.AudioURL = &CtyunH3MediaURL{URL: u}
			}
			*content = append(*content, item)
		}
	}
}

func (a *TaskAdaptor) convertToCtyunH3Request(info *relaycommon.RelayInfo, req relaycommon.TaskSubmitReq) (*CtyunH3Request, error) {
	upstreamModel := strings.TrimSpace(req.Model)
	if info != nil && info.IsModelMapped && info.UpstreamModelName != "" {
		upstreamModel = strings.TrimSpace(info.UpstreamModelName)
	}
	if upstreamModel == "" && info != nil {
		upstreamModel = strings.TrimSpace(info.OriginModelName)
	}

	// 1. duration (H3: 4~15s, H3-Max: 5~15s)
	duration := 5
	if req.Duration > 0 {
		duration = req.Duration
	} else if req.Seconds != "" {
		if s, err := strconv.Atoi(req.Seconds); err == nil && s > 0 {
			duration = s
		}
	}
	if upstreamModel == ModelMiniMaxH3Max {
		if duration < 5 {
			duration = 5
		}
	} else if duration < 4 {
		duration = 4
	}
	if duration > 15 {
		duration = 15
	}

	// 2. resolution
	resolution := defaultCtyunH3Resolution(upstreamModel)
	if req.Size != "" {
		resolution = parseCtyunH3Resolution(req.Size, upstreamModel)
	}
	if req.Metadata != nil {
		if res, ok := req.Metadata["resolution"].(string); ok && res != "" {
			resolution = parseCtyunH3Resolution(res, upstreamModel)
		}
	}
	resolution = normalizeCtyunH3Resolution(resolution, upstreamModel)

	// 3. content 数组（优先支持直接传入 content，否则从通用参数组装）
	var content []CtyunH3ContentItem
	if req.Metadata != nil {
		if rawContent, ok := req.Metadata["content"]; ok && rawContent != nil {
			if rawBytes, err := common.Marshal(rawContent); err == nil {
				var parsed []CtyunH3ContentItem
				if err := common.Unmarshal(rawBytes, &parsed); err == nil && len(parsed) > 0 {
					content = parsed
				}
			}
		}
	}

	hasText := false
	hasFrameImages := false
	hasReferenceMedia := false
	for _, item := range content {
		if item.Type == "text" && strings.TrimSpace(item.Text) != "" {
			hasText = true
		}
		if item.Role == "first_frame" || item.Role == "last_frame" {
			hasFrameImages = true
		}
		if strings.HasPrefix(item.Role, "reference_") {
			hasReferenceMedia = true
		}
	}

	if len(content) == 0 {
		promptText := strings.TrimSpace(req.Prompt)
		if promptText == "" {
			promptText = "generate video"
		}
		content = append(content, CtyunH3ContentItem{
			Type: "text",
			Text: promptText,
		})
		hasText = true

		firstFrame := strings.TrimSpace(req.Image)
		if len(req.Images) > 0 && firstFrame == "" {
			firstFrame = strings.TrimSpace(req.Images[0])
		}
		if req.Metadata != nil {
			if ff, ok := req.Metadata["first_frame_image"].(string); ok && strings.TrimSpace(ff) != "" {
				firstFrame = strings.TrimSpace(ff)
			}
		}
		if firstFrame != "" {
			hasFrameImages = true
			content = append(content, CtyunH3ContentItem{
				Type:     "image_url",
				ImageURL: &CtyunH3MediaURL{URL: firstFrame},
				Role:     "first_frame",
			})
		}

		var lastFrame string
		if len(req.Images) > 1 {
			lastFrame = strings.TrimSpace(req.Images[1])
		}
		if req.Metadata != nil {
			if lf, ok := req.Metadata["last_frame_image"].(string); ok && strings.TrimSpace(lf) != "" {
				lastFrame = strings.TrimSpace(lf)
			}
		}
		if lastFrame != "" {
			hasFrameImages = true
			content = append(content, CtyunH3ContentItem{
				Type:     "image_url",
				ImageURL: &CtyunH3MediaURL{URL: lastFrame},
				Role:     "last_frame",
			})
		}

		if !hasFrameImages && req.Metadata != nil {
			beforeLen := len(content)
			appendCtyunH3MediaList(req.Metadata, []string{"reference_image", "reference_images"}, "image_url", "reference_image", &content)
			appendCtyunH3MediaList(req.Metadata, []string{"reference_video", "reference_videos"}, "video_url", "reference_video", &content)
			appendCtyunH3MediaList(req.Metadata, []string{"reference_audio", "reference_audios"}, "audio_url", "reference_audio", &content)
			if len(content) > beforeLen {
				hasReferenceMedia = true
			}
		}
	} else if !hasText {
		promptText := strings.TrimSpace(req.Prompt)
		if promptText == "" {
			promptText = "generate video"
		}
		content = append([]CtyunH3ContentItem{{Type: "text", Text: promptText}}, content...)
	}

	if hasFrameImages && hasReferenceMedia {
		return nil, fmt.Errorf("image-to-video frame roles and multimodal reference roles cannot be mixed")
	}

	// 4. ratio 规则：
	// - 文生视频：不可为 adaptive，默认 16:9
	// - 图生视频（含 first_frame/last_frame）：强制 adaptive
	// - 多模态参考：默认 adaptive，可显式指定
	isPureText := len(content) == 1 && content[0].Type == "text"
	ratio := "adaptive"
	if isPureText {
		ratio = "16:9"
		if req.Size != "" {
			ratio = parseCtyunH3RatioFromSize(req.Size)
		}
	}
	if req.Metadata != nil {
		if r, ok := req.Metadata["ratio"].(string); ok && strings.TrimSpace(r) != "" {
			ratio = strings.TrimSpace(r)
		}
	}
	if isPureText && (ratio == "" || ratio == "adaptive") {
		ratio = "16:9"
	}
	if hasFrameImages {
		ratio = "adaptive"
	}

	outModel := upstreamModel
	if upstreamModel == ModelMiniMaxH3Regeneration {
		outModel = ModelMiniMaxH3
	}

	h3Req := &CtyunH3Request{
		Model:      outModel,
		Content:    content,
		Resolution: resolution,
		Duration:   duration,
		Ratio:      ratio,
	}

	if req.Metadata != nil {
		if stID, ok := req.Metadata["source_task_id"].(string); ok && strings.TrimSpace(stID) != "" {
			h3Req.SourceTaskID = strings.TrimSpace(stID)
		}
		if cb, ok := req.Metadata["callback_url"].(string); ok && strings.TrimSpace(cb) != "" {
			h3Req.CallbackURL = strings.TrimSpace(cb)
		}
		if wm, ok := req.Metadata["aigc_watermark"].(bool); ok {
			h3Req.AigcWatermark = &wm
		}
	}

	return h3Req, nil
}

func countCtyunH3RequestImages(req *relaycommon.TaskSubmitReq) int {
	if req == nil {
		return 0
	}
	if req.Metadata != nil {
		if rawContent, ok := req.Metadata["content"]; ok && rawContent != nil {
			if rawBytes, err := common.Marshal(rawContent); err == nil {
				var parsed []CtyunH3ContentItem
				if err := common.Unmarshal(rawBytes, &parsed); err == nil && len(parsed) > 0 {
					cnt := 0
					for _, item := range parsed {
						if item.Type == "image_url" && item.ImageURL != nil && strings.TrimSpace(item.ImageURL.URL) != "" {
							cnt++
						}
					}
					return cnt
				}
			}
		}
	}

	count := 0
	if strings.TrimSpace(req.Image) != "" {
		count++
	}
	count += len(req.Images)
	if req.Metadata != nil {
		if v, ok := req.Metadata["first_frame_image"].(string); ok && strings.TrimSpace(v) != "" && strings.TrimSpace(req.Image) == "" {
			count++
		}
		if v, ok := req.Metadata["last_frame_image"].(string); ok && strings.TrimSpace(v) != "" && len(req.Images) < 2 {
			count++
		}
		for _, key := range []string{"reference_image", "reference_images"} {
			if v, ok := req.Metadata[key]; ok {
				switch val := v.(type) {
				case string:
					if strings.TrimSpace(val) != "" {
						count++
					}
				case []string:
					count += len(val)
				case []any:
					count += len(val)
				}
			}
		}
	}
	return count
}

func extractCtyunH3InputVideoSeconds(req *relaycommon.TaskSubmitReq) int {
	if req == nil || req.Metadata == nil {
		return 0
	}
	for _, key := range []string{"video_seconds", "input_video_seconds"} {
		if v, ok := req.Metadata[key]; ok {
			switch n := v.(type) {
			case float64:
				return int(n)
			case int:
				return n
			case string:
				if s, err := strconv.Atoi(n); err == nil {
					return s
				}
			}
		}
	}
	return 0
}

func (a *TaskAdaptor) estimateCtyunH3Billing(info *relaycommon.RelayInfo, req relaycommon.TaskSubmitReq) map[string]float64 {
	modelName := strings.TrimSpace(info.UpstreamModelName)
	if modelName == "" {
		modelName = strings.TrimSpace(info.OriginModelName)
	}

	duration := 5
	if req.Duration > 0 {
		duration = req.Duration
	} else if req.Seconds != "" {
		if s, err := strconv.Atoi(req.Seconds); err == nil && s > 0 {
			duration = s
		}
	}
	duration = min(duration, relaycommon.MaxTaskDurationSeconds)

	resolution := defaultCtyunH3Resolution(modelName)
	if req.Size != "" {
		resolution = parseCtyunH3Resolution(req.Size, modelName)
	}
	if req.Metadata != nil {
		if res, ok := req.Metadata["resolution"].(string); ok && res != "" {
			resolution = parseCtyunH3Resolution(res, modelName)
		}
	}
	resolution = normalizeCtyunH3Resolution(resolution, modelName)

	resRatio, _ := getCtyunH3ResolutionRatio(modelName, resolution)
	basePrice := ctyunH3PriceTable[modelName][ctyunH3PriceKey{}]
	if basePrice <= 0 {
		basePrice = 0.50
	}
	baseVideoCost := basePrice * float64(duration) * resRatio

	imageCount := countCtyunH3RequestImages(&req)
	freeImages := ctyunH3FreeImageCount[modelName]
	extraImages := max(0, imageCount-freeImages)

	var extraImageCost float64
	if extraImages > 0 {
		imageModelName := fmt.Sprintf("%s-image", info.OriginModelName)
		imagePrice, ok := ratio_setting.GetModelPrice(imageModelName, false)
		if !ok || imagePrice <= 0 {
			imagePrice = ctyunH3DefaultImagePrice[modelName]
		}
		extraImageCost = float64(extraImages) * imagePrice
	}

	var inputVideoCost float64
	if inputVideoSec := extractCtyunH3InputVideoSeconds(&req); inputVideoSec > 0 {
		inputVideoCost = float64(inputVideoSec) * getCtyunH3VideoInputPricePerSec(modelName, resolution)
	}

	otherRatios := map[string]float64{
		"seconds": float64(duration),
	}
	if resRatio != 1.0 {
		otherRatios["resolution"] = resRatio
	}
	if (extraImageCost+inputVideoCost) > 0 && baseVideoCost > 0 {
		otherRatios["extra_assets"] = 1.0 + (extraImageCost+inputVideoCost)/baseVideoCost
	}
	return otherRatios
}

func (a *TaskAdaptor) adjustCtyunH3BillingOnComplete(task *model.Task) int {
	if task == nil || task.Quota <= 0 || len(task.Data) == 0 {
		return 0
	}
	var h3Resp CtyunH3QueryResp
	if err := common.Unmarshal(task.Data, &h3Resp); err != nil || h3Resp.Task == nil || h3Resp.Task.Usage == nil {
		return 0
	}

	modelName := strings.TrimSpace(task.Properties.UpstreamModelName)
	if modelName == "" {
		modelName = strings.TrimSpace(task.Properties.OriginModelName)
	}
	basePrice := ctyunH3PriceTable[modelName][ctyunH3PriceKey{}]
	if basePrice <= 0 {
		basePrice = 0.50
	}

	preOtherRatioProduct := 1.0
	if bc := task.PrivateData.BillingContext; bc != nil && len(bc.OtherRatios) > 0 {
		for _, v := range bc.OtherRatios {
			if v > 0 {
				preOtherRatioProduct *= v
			}
		}
	}
	if preOtherRatioProduct <= 0 {
		preOtherRatioProduct = 1.0
	}

	t := h3Resp.Task
	u := t.Usage
	var actualCostYuan float64

	if t.TaskType == ctyunH3TaskTypeContextIR {
		actualCostYuan = float64(u.PromptTokens)*(ctyunH3ContextIRInputPricePer1K/1000.0) +
			float64(u.CompletionTokens)*(ctyunH3ContextIROutputPricePer1K/1000.0)
	} else {
		billingModel := modelName
		if t.TaskType == ctyunH3TaskTypeRegeneration {
			billingModel = ModelMiniMaxH3Regeneration
		}

		res := normalizeCtyunH3Resolution(t.Resolution, billingModel)
		resRatio, _ := getCtyunH3ResolutionRatio(billingModel, res)
		outUnitPrice := ctyunH3PriceTable[billingModel][ctyunH3PriceKey{}] * resRatio

		outSec := u.OutputSeconds
		if outSec <= 0 {
			outSec = t.Duration
		}
		if outSec <= 0 && u.TotalSeconds > 0 {
			outSec = max(0, u.TotalSeconds-u.InputSeconds)
		}

		inVideoCost := float64(max(0, u.InputSeconds)) * getCtyunH3VideoInputPricePerSec(billingModel, res)

		freeImages := ctyunH3FreeImageCount[billingModel]
		chargeableImages := max(0, u.InputImageCount-freeImages)
		imgUnitPrice := ctyunH3DefaultImagePrice[billingModel]
		if billingModel == modelName {
			if p, ok := ratio_setting.GetModelPrice(fmt.Sprintf("%s-image", task.Properties.OriginModelName), false); ok && p > 0 {
				imgUnitPrice = p
			}
		}

		actualCostYuan = float64(max(0, outSec))*outUnitPrice + inVideoCost + float64(chargeableImages)*imgUnitPrice
	}

	if actualCostYuan <= 0 {
		return 0
	}

	actualRatioProduct := actualCostYuan / basePrice
	actualQuota := int(math.Round(float64(task.Quota) * (actualRatioProduct / preOtherRatioProduct)))
	if actualQuota <= 0 {
		actualQuota = 1
	}
	return actualQuota
}

func parseCtyunH3TaskResult(respBody []byte) (*relaycommon.TaskInfo, bool) {
	var h3Resp CtyunH3QueryResp
	if err := common.Unmarshal(respBody, &h3Resp); err != nil || h3Resp.Task == nil {
		return nil, false
	}

	t := h3Resp.Task
	taskResult := &relaycommon.TaskInfo{}
	switch t.Status {
	case ctyunH3StatusQueued:
		taskResult.Status = model.TaskStatusQueued
		taskResult.Progress = "10%"
	case ctyunH3StatusRunning:
		taskResult.Status = model.TaskStatusInProgress
		taskResult.Progress = "50%"
	case ctyunH3StatusSucceeded:
		taskResult.Status = model.TaskStatusSuccess
		taskResult.Progress = "100%"
		taskResult.Url = t.Content.URL
		if t.TaskType == ctyunH3TaskTypeContextIR && t.Usage != nil && t.Usage.TotalTokens > 0 {
			taskResult.TotalTokens = t.Usage.TotalTokens
		}
	case ctyunH3StatusFailed, ctyunH3StatusCancelled:
		taskResult.Status = model.TaskStatusFailure
		taskResult.Progress = "100%"
		if t.Error != nil && t.Error.Message != "" {
			taskResult.Reason = t.Error.Message
		} else if h3Resp.Error != nil && h3Resp.Error.Message != "" {
			taskResult.Reason = h3Resp.Error.Message
		} else {
			taskResult.Reason = "task failed"
		}
	default:
		taskResult.Status = model.TaskStatusInProgress
		taskResult.Progress = "30%"
	}
	return taskResult, true
}

func convertCtyunH3ToOpenAIVideo(task *model.Task) ([]byte, bool, error) {
	var h3Resp CtyunH3QueryResp
	if err := common.Unmarshal(task.Data, &h3Resp); err != nil || h3Resp.Task == nil {
		return nil, false, nil
	}

	t := h3Resp.Task
	openAIResp := task.ToOpenAIVideo()
	if t.Content.URL != "" {
		openAIResp.SetMetadata("url", t.Content.URL)
	}
	if t.Content.Prompt != "" {
		openAIResp.SetMetadata("prompt", t.Content.Prompt)
	}
	if t.TaskType != "" {
		openAIResp.SetMetadata("task_type", t.TaskType)
	}
	if t.Modality != "" {
		openAIResp.SetMetadata("modality", t.Modality)
	}
	if t.Usage != nil {
		openAIResp.SetMetadata("usage", t.Usage)
	}
	if (t.Status == ctyunH3StatusFailed || t.Status == ctyunH3StatusCancelled) && t.Error != nil {
		openAIResp.Error = &dto.OpenAIVideoError{
			Code:    fmt.Sprintf("%v", t.Error.Code),
			Message: t.Error.Message,
		}
	}

	jsonData, err := common.Marshal(openAIResp)
	if err != nil {
		return nil, true, errors.Wrap(err, "marshal openai video failed")
	}
	return jsonData, true, nil
}

func handleCtyunH3SubmitResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo, responseBody []byte) (taskID string, taskData []byte, taskErr *taskdto.TaskError) {
	var h3Resp CtyunH3SubmitResp
	if err := common.Unmarshal(responseBody, &h3Resp); err != nil {
		statusCode := http.StatusInternalServerError
		if resp != nil && resp.StatusCode >= 400 {
			statusCode = resp.StatusCode
		}
		taskErr = service.TaskErrorWrapper(errors.Wrapf(err, "body: %s", responseBody), "unmarshal_response_body_failed", statusCode)
		return
	}
	if h3Resp.Error != nil && (h3Resp.Error.Code != "" || h3Resp.Error.Message != "") {
		statusCode := http.StatusBadRequest
		if resp != nil && resp.StatusCode >= 400 {
			statusCode = resp.StatusCode
		}
		taskErr = service.TaskErrorWrapper(fmt.Errorf("%s: %s", h3Resp.Error.Code, h3Resp.Error.Message), "ctyun_h3_api_error", statusCode)
		return
	}
	if h3Resp.TaskID == "" {
		statusCode := http.StatusInternalServerError
		if resp != nil && resp.StatusCode >= 400 {
			statusCode = resp.StatusCode
		}
		taskErr = service.TaskErrorWrapper(fmt.Errorf("task_id is empty, body: %s", responseBody), "invalid_response", statusCode)
		return
	}

	openAIResp := dto.NewOpenAIVideo()
	openAIResp.ID = info.PublicTaskID
	openAIResp.TaskID = info.PublicTaskID
	openAIResp.Model = c.GetString("model")
	if openAIResp.Model == "" && info != nil {
		openAIResp.Model = info.OriginModelName
	}
	openAIResp.Status = dto.VideoStatusQueued
	openAIResp.CreatedAt = common.GetTimestamp()

	c.JSON(http.StatusOK, openAIResp)
	return h3Resp.TaskID, responseBody, nil
}

