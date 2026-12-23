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
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"
)

const (
	happyWanMaxTotalMedia  = 70
	happyWanMaxImages      = 50
	happyWanMaxVideos      = 10
	happyWanMaxAudios      = 10
	happyWanMinDurationSec = 2
	happyWanMaxDurationSec = 45
)

func isHappyWanModel(modelName string) bool {
	return strings.HasPrefix(modelName, "happywan")
}

func (a *TaskAdaptor) validateHappyWanSubmit(c *gin.Context, info *relaycommon.RelayInfo, req relaycommon.TaskSubmitReq, upstreamModel string) *taskdto.TaskError {
	ctyunReq, err := a.convertHappyWanRequest(upstreamModel, req)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	action := constant.TaskActionTextGenerate
	if len(ctyunReq.Input.Media) > 0 {
		action = constant.TaskActionGenerate
	}
	if info != nil {
		if info.TaskRelayInfo == nil {
			info.TaskRelayInfo = &relaycommon.TaskRelayInfo{}
		}
		info.Action = action
	}
	c.Set("task_request", req)
	return nil
}

func (a *TaskAdaptor) convertHappyWanRequest(upstreamModel string, req relaycommon.TaskSubmitReq) (*CtyunVideoRequest, error) {
	ctyunReq := &CtyunVideoRequest{
		Model: upstreamModel,
		Input: CtyunVideoInput{
			Prompt: req.Prompt,
		},
		Parameters: &CtyunVideoParameters{
			ReferenceTaskType: "auto",
			Resolution:        "1080P",
			Ratio:             "adaptive",
			Watermark:         false,
		},
	}

	if trimmedSize := strings.TrimSpace(req.Size); trimmedSize != "" {
		if strings.Contains(trimmedSize, ":") {
			ctyunReq.Parameters.Ratio = trimmedSize
		} else if strings.ContainsAny(trimmedSize, "*xX") {
			res, err := sizeToResolution(trimmedSize)
			if err != nil {
				return nil, err
			}
			ctyunReq.Parameters.Resolution = res
		} else {
			normRes := strings.ToUpper(trimmedSize)
			if !strings.HasSuffix(normRes, "P") {
				normRes += "P"
			}
			ctyunReq.Parameters.Resolution = normRes
		}
	}

	if req.Duration != 0 {
		ctyunReq.Parameters.Duration = req.Duration
	} else if req.Seconds != "" {
		seconds, err := strconv.Atoi(req.Seconds)
		if err != nil {
			return nil, errors.Wrap(err, "convert seconds to int failed")
		}
		ctyunReq.Parameters.Duration = seconds
	}

	appendMultimodal := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		if isVideoMediaURL(trimmed) {
			ctyunReq.Input.Media = append(ctyunReq.Input.Media, CtyunVideoMedia{Type: "reference_video", URL: trimmed})
		} else if isAudioMediaURL(trimmed) {
			ctyunReq.Input.Media = append(ctyunReq.Input.Media, CtyunVideoMedia{Type: "reference_audio", URL: trimmed})
		} else {
			ctyunReq.Input.Media = append(ctyunReq.Input.Media, CtyunVideoMedia{Type: "reference_image", URL: trimmed})
		}
	}
	appendMultimodal(req.Image)
	for _, img := range req.Images {
		appendMultimodal(img)
	}
	appendMultimodal(req.InputReference)

	if req.Metadata != nil {
		metadataBytes, err := common.Marshal(req.Metadata)
		if err != nil {
			return nil, errors.Wrap(err, "marshal metadata failed")
		}
		if err := common.Unmarshal(metadataBytes, ctyunReq); err != nil {
			return nil, errors.Wrap(err, "unmarshal metadata failed")
		}
	}

	if ctyunReq.Model != upstreamModel {
		return nil, errors.New("can't change model with metadata")
	}
	if ctyunReq.Parameters == nil {
		ctyunReq.Parameters = &CtyunVideoParameters{}
	}
	// 兼容 metadata.parameters.aspect_ratio 别名，转换为标准 ratio 后清空
	if aspect := strings.TrimSpace(ctyunReq.Parameters.AspectRatio); aspect != "" {
		if ctyunReq.Parameters.Ratio == "" || ctyunReq.Parameters.Ratio == "adaptive" {
			ctyunReq.Parameters.Ratio = aspect
		}
	}
	ctyunReq.Parameters.AspectRatio = ""
	// HappyWan 不使用 parameters.size，若通过 metadata 误传则清空并优先保证 resolution 大写格式
	if strings.TrimSpace(ctyunReq.Parameters.Size) != "" {
		if res, err := sizeToResolution(ctyunReq.Parameters.Size); err == nil {
			ctyunReq.Parameters.Resolution = res
		}
		ctyunReq.Parameters.Size = ""
	}
	if res := strings.ToUpper(strings.TrimSpace(ctyunReq.Parameters.Resolution)); res != "" {
		if !strings.HasSuffix(res, "P") {
			res += "P"
		}
		ctyunReq.Parameters.Resolution = res
	}
	// HappyWan 不支持 prompt_extend，确保不会因透传误开
	ctyunReq.Parameters.PromptExtend = false

	if err := validateHappyWanRequest(ctyunReq); err != nil {
		return nil, err
	}
	return ctyunReq, nil
}

func validateHappyWanRequest(ctyunReq *CtyunVideoRequest) error {
	if strings.TrimSpace(ctyunReq.Input.Prompt) == "" && len(ctyunReq.Input.Media) == 0 {
		return errors.New("prompt or media is required")
	}
	if len(ctyunReq.Input.Media) > happyWanMaxTotalMedia {
		return fmt.Errorf("media count %d exceeds max %d", len(ctyunReq.Input.Media), happyWanMaxTotalMedia)
	}

	var hasFrame, hasRef bool
	var imgCount, vidCount, audCount int
	for _, m := range ctyunReq.Input.Media {
		switch m.Type {
		case "first_frame", "last_frame":
			hasFrame = true
		case "reference_image":
			hasRef = true
			imgCount++
		case "reference_video":
			hasRef = true
			vidCount++
		case "reference_audio":
			hasRef = true
			audCount++
		}
	}
	if hasFrame && hasRef {
		return errors.New("first_frame/last_frame and reference_* cannot be mixed in the same request")
	}
	if imgCount > happyWanMaxImages {
		return fmt.Errorf("reference_image count %d exceeds max %d", imgCount, happyWanMaxImages)
	}
	if vidCount > happyWanMaxVideos {
		return fmt.Errorf("reference_video count %d exceeds max %d", vidCount, happyWanMaxVideos)
	}
	if audCount > happyWanMaxAudios {
		return fmt.Errorf("reference_audio count %d exceeds max %d", audCount, happyWanMaxAudios)
	}

	switch ctyunReq.Parameters.ReferenceTaskType {
	case "edit":
		ctyunReq.Parameters.Ratio = "adaptive"
		ctyunReq.Parameters.Duration = 0
		if vidCount == 0 {
			return errors.New("edit task requires reference_video input")
		}
	case "extend":
		ctyunReq.Parameters.Ratio = "adaptive"
		if vidCount == 0 {
			return errors.New("extend task requires reference_video input")
		}
	}

	if ctyunReq.Parameters.Duration == -1 {
		// 兼容阿里百炼 -1 自动时长语义：归零后由 omitempty 省略不传给天翼云上游
		ctyunReq.Parameters.Duration = 0
	}
	d := ctyunReq.Parameters.Duration
	if d != 0 && (d < happyWanMinDurationSec || d > happyWanMaxDurationSec) {
		return fmt.Errorf("duration must be 0 or between %d and %d", happyWanMinDurationSec, happyWanMaxDurationSec)
	}
	if ctyunReq.Parameters.Seed < 0 || ctyunReq.Parameters.Seed > 2147483647 {
		return fmt.Errorf("seed must be between 0 and 2147483647")
	}
	return nil
}

// estimateHappyWanPreConsumeSeconds 计算 HappyWan 预扣等效秒数：
// 未指定输出时长时按 5s 估算；当请求包含参考/源视频（reference_video）时额外叠加 +10s
// 保守输入视频预扣秒数，任务完成后由 AdjustBillingOnComplete 按实际 usage 多退少补。
func estimateHappyWanPreConsumeSeconds(ctyunReq *CtyunVideoRequest) float64 {
	outSec := float64(ctyunReq.Parameters.Duration)
	if outSec <= 0 {
		outSec = 5
	}
	hasVideoInput := false
	for _, m := range ctyunReq.Input.Media {
		if m.Type == "reference_video" {
			hasVideoInput = true
			break
		}
	}
	if hasVideoInput {
		outSec += 10
	}
	return math.Min(outSec, float64(relaycommon.MaxTaskDurationSeconds))
}

// adjustHappyWanBillingOnComplete 在 HappyWan 异步任务完成时，依据天翼云返回的 usage
// （实际计费时长 duration 或 input_video_duration+output_video_duration 与输出分辨率 SR）
// 对预扣额度进行精确多退少补；其余模型返回 0 保持预扣不变。
func (a *TaskAdaptor) adjustHappyWanBillingOnComplete(task *model.Task, _ *relaycommon.TaskInfo) int {
	if task == nil || task.Quota <= 0 || len(task.Data) == 0 {
		return 0
	}

	modelName := strings.TrimSpace(task.Properties.UpstreamModelName)
	if modelName == "" {
		modelName = strings.TrimSpace(task.Properties.OriginModelName)
	}
	if !isHappyWanModel(modelName) {
		return 0
	}

	var ctyunResp CtyunVideoResponse
	if err := common.Unmarshal(task.Data, &ctyunResp); err != nil || ctyunResp.Usage == nil {
		return 0
	}

	u := ctyunResp.Usage
	actualSeconds := u.Duration
	if actualSeconds <= 0 {
		actualSeconds = u.InputVideoDuration + u.OutputVideoDuration
	}
	if actualSeconds <= 0 {
		return 0
	}

	preSeconds := 5.0
	preResRatio := 1.0
	if bc := task.PrivateData.BillingContext; bc != nil && len(bc.OtherRatios) > 0 {
		if s, ok := bc.OtherRatios["seconds"]; ok && s > 0 {
			preSeconds = s
		}
		for k, v := range bc.OtherRatios {
			if strings.HasPrefix(k, "resolution-") && v > 0 {
				preResRatio = v
				break
			}
		}
	}

	actualResRatio := preResRatio
	if sr := int(u.SR); sr > 0 {
		resKey := fmt.Sprintf("%dP", sr)
		if ratios, err := ProcessCtyunOtherRatios(&CtyunVideoRequest{
			Model:      modelName,
			Parameters: &CtyunVideoParameters{Resolution: resKey},
		}); err == nil {
			if r, ok := ratios["resolution-"+resKey]; ok && r > 0 {
				actualResRatio = r
			}
		}
	}

	actualQuota := int(math.Round(float64(task.Quota) * (actualSeconds / preSeconds) * (actualResRatio / preResRatio)))
	if actualQuota <= 0 {
		actualQuota = 1
	}
	return actualQuota
}
