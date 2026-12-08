package ali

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

func isHappyWanPrime(modelName string) bool {
	return strings.HasPrefix(modelName, "happywan-prime")
}

func (a *TaskAdaptor) validateHappyWanSubmit(c *gin.Context, info *relaycommon.RelayInfo, req relaycommon.TaskSubmitReq, upstreamModel string) *taskdto.TaskError {
	aliReq, err := a.convertHappyWanRequest(upstreamModel, req)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	action := constant.TaskActionTextGenerate
	if len(aliReq.Input.Media) > 0 {
		action = constant.TaskActionGenerate
	}
	info.Action = action
	c.Set("task_request", req)
	return nil
}

func (a *TaskAdaptor) convertHappyWanRequest(upstreamModel string, req relaycommon.TaskSubmitReq) (*AliVideoRequest, error) {
	aliReq := &AliVideoRequest{
		Model: upstreamModel,
		Input: AliVideoInput{
			Prompt: req.Prompt,
		},
		Parameters: &AliVideoParameters{
			ReferenceTaskType: "auto",
			Resolution:        "1080P",
			Ratio:             "adaptive",
			Duration:          -1,
			Watermark:         false,
		},
	}

	if trimmedSize := strings.TrimSpace(req.Size); trimmedSize != "" {
		if strings.Contains(trimmedSize, ":") {
			aliReq.Parameters.Ratio = trimmedSize
		} else if strings.Contains(trimmedSize, "*") {
			res, err := sizeToResolution(trimmedSize)
			if err != nil {
				return nil, err
			}
			aliReq.Parameters.Resolution = res
		} else {
			normRes := strings.ToUpper(trimmedSize)
			if !strings.HasSuffix(normRes, "P") {
				normRes += "P"
			}
			aliReq.Parameters.Resolution = normRes
		}
	}

	if req.Duration != 0 {
		aliReq.Parameters.Duration = req.Duration
	} else if req.Seconds != "" {
		seconds, err := strconv.Atoi(req.Seconds)
		if err != nil {
			return nil, errors.Wrap(err, "convert seconds to int failed")
		}
		aliReq.Parameters.Duration = seconds
	}

	appendMultimodal := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		if isVideoMediaURL(trimmed) {
			aliReq.Input.Media = append(aliReq.Input.Media, AliVideoMedia{Type: "reference_video", URL: trimmed})
		} else if isAudioMediaURL(trimmed) {
			aliReq.Input.Media = append(aliReq.Input.Media, AliVideoMedia{Type: "reference_audio", URL: trimmed})
		} else {
			aliReq.Input.Media = append(aliReq.Input.Media, AliVideoMedia{Type: "reference_image", URL: trimmed})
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
		if err := common.Unmarshal(metadataBytes, aliReq); err != nil {
			return nil, errors.Wrap(err, "unmarshal metadata failed")
		}
	}

	if aliReq.Model != upstreamModel {
		return nil, errors.New("can't change model with metadata")
	}
	if aliReq.Parameters.Ratio == "" && aliReq.Parameters.AspectRatio != "" {
		aliReq.Parameters.Ratio = aliReq.Parameters.AspectRatio
	}
	aliReq.Parameters.AspectRatio = ""
	// HappyWan 不支持 prompt_extend，确保不会因透传误开
	aliReq.Parameters.PromptExtend = false

	if err := validateHappyWanRequest(aliReq); err != nil {
		return nil, err
	}
	return aliReq, nil
}

func validateHappyWanRequest(aliReq *AliVideoRequest) error {
	if strings.TrimSpace(aliReq.Input.Prompt) == "" && len(aliReq.Input.Media) == 0 {
		return errors.New("prompt or media is required")
	}
	if len(aliReq.Input.Media) > happyWanMaxTotalMedia {
		return fmt.Errorf("media count %d exceeds max %d", len(aliReq.Input.Media), happyWanMaxTotalMedia)
	}

	var hasFrame, hasRef bool
	var imgCount, vidCount, audCount int
	for _, m := range aliReq.Input.Media {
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

	switch aliReq.Parameters.ReferenceTaskType {
	case "edit":
		aliReq.Parameters.Ratio = "adaptive"
		aliReq.Parameters.Duration = -1
		if vidCount == 0 {
			return errors.New("edit task requires reference_video input")
		}
	case "extend":
		aliReq.Parameters.Ratio = "adaptive"
		if vidCount == 0 {
			return errors.New("extend task requires reference_video input")
		}
	}

	d := aliReq.Parameters.Duration
	if d != -1 && (d < happyWanMinDurationSec || d > happyWanMaxDurationSec) {
		return fmt.Errorf("duration must be -1 or between %d and %d", happyWanMinDurationSec, happyWanMaxDurationSec)
	}
	return nil
}

// estimateHappyWanPreConsumeSeconds 计算 HappyWan 预扣等效秒数：
// 当请求包含参考/源视频（reference_video）时，额外叠加保守输入视频预扣秒数（按 10s 输入折算：
// happywan +10s、happywan-prime +6s），任务完成后由 AdjustBillingOnComplete 按实际 usage 多退少补。
func estimateHappyWanPreConsumeSeconds(aliReq *AliVideoRequest) float64 {
	outSec := float64(aliReq.Parameters.Duration)
	if outSec <= 0 {
		outSec = 5
	}
	hasVideoInput := false
	for _, m := range aliReq.Input.Media {
		if m.Type == "reference_video" {
			hasVideoInput = true
			break
		}
	}
	if hasVideoInput {
		if isHappyWanPrime(aliReq.Model) {
			outSec += 6
		} else {
			outSec += 10
		}
	}
	return math.Min(outSec, float64(relaycommon.MaxTaskDurationSeconds))
}

// AdjustBillingOnComplete 在 HappyWan 异步任务完成时，依据百炼返回的 usage
// （实际输入视频时长、输出视频时长与输出分辨率 SR）对预扣额度进行精确多退少补。
func (a *TaskAdaptor) AdjustBillingOnComplete(task *model.Task, _ *relaycommon.TaskInfo) int {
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

	var aliResp AliVideoResponse
	if err := common.Unmarshal(task.Data, &aliResp); err != nil || aliResp.Usage == nil {
		return 0
	}

	u := aliResp.Usage
	var actualSeconds float64
	if isHappyWanPrime(modelName) {
		// happywan-prime：输入单价为输出单价的 0.6 倍 (0.27/0.45, 0.54/0.90, 1.08/1.80)
		if u.InputVideoDuration > 0 || u.OutputVideoDuration > 0 {
			actualSeconds = 0.6*u.InputVideoDuration + u.OutputVideoDuration
		} else {
			actualSeconds = u.Duration
		}
	} else {
		// happywan：输入单价与输出单价 1:1 同价，usage.duration 即为总计费秒数
		if u.Duration > 0 {
			actualSeconds = u.Duration
		} else {
			actualSeconds = u.InputVideoDuration + u.OutputVideoDuration
		}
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
		if ratios, err := ProcessAliOtherRatios(&AliVideoRequest{
			Model:      modelName,
			Parameters: &AliVideoParameters{Resolution: resKey},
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

