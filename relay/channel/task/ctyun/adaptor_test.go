package ctyun

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func testRelayInfo() *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:    constant.ChannelTypeCtyunVideo,
			ChannelBaseUrl: "https://ai.ctaigw.cn",
			ApiKey:         "sk-test-ctyun-key",
		},
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"https://ai.ctaigw.cn", "https://ai.ctaigw.cn"},
		{"https://ai.ctaigw.cn/", "https://ai.ctaigw.cn"},
		{"https://ai.ctaigw.cn/v1", "https://ai.ctaigw.cn"},
		{"https://ai.ctaigw.cn/v1/", "https://ai.ctaigw.cn"},
		{"https://ai.ctaigw.cn///", "https://ai.ctaigw.cn"},
	}

	for _, tt := range tests {
		require.Equal(t, tt.expected, normalizeBaseURL(tt.input))
	}
}

func TestTaskAdaptorInitAndBuildRequestURL(t *testing.T) {
	adaptor := &TaskAdaptor{}
	info := testRelayInfo()
	info.ChannelBaseUrl = "https://ai.ctaigw.cn/v1/"
	adaptor.Init(info)

	url, err := adaptor.BuildRequestURL(info)
	require.NoError(t, err)
	require.Equal(t, "https://ai.ctaigw.cn/v1/services/aigc/video-generation/video-synthesis", url)
}

func TestTaskAdaptorBuildRequestHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	adaptor := &TaskAdaptor{}
	info := testRelayInfo()
	adaptor.Init(info)

	httpReq, err := http.NewRequest(http.MethodPost, "https://ai.ctaigw.cn/v1/services/aigc/video-generation/video-synthesis", nil)
	require.NoError(t, err)

	err = adaptor.BuildRequestHeader(c, httpReq, info)
	require.NoError(t, err)
	require.Equal(t, "Bearer sk-test-ctyun-key", httpReq.Header.Get("Authorization"))
	require.Equal(t, "application/json", httpReq.Header.Get("Content-Type"))
	require.Equal(t, "enable", httpReq.Header.Get("X-DashScope-Async"))
}

func TestTaskAdaptorConvertToCtyunRequestHappyHorseT2V(t *testing.T) {
	adaptor := &TaskAdaptor{}
	adaptor.Init(testRelayInfo())

	req := relaycommon.TaskSubmitReq{
		Model:    "happyhorse-1.1-t2v",
		Prompt:   "A running horse in cinematic sunlight",
		Size:     "1920*1080",
		Duration: 5,
		Metadata: map[string]interface{}{
			"parameters": map[string]interface{}{
				"audio": true,
			},
		},
	}

	ctyunReq, err := adaptor.convertToCtyunRequest(testRelayInfo(), req)
	require.NoError(t, err)
	require.Equal(t, "happyhorse-1.1-t2v", ctyunReq.Model)
	require.Equal(t, "A running horse in cinematic sunlight", ctyunReq.Input.Prompt)
	require.Equal(t, "1080P", ctyunReq.Parameters.Resolution)
	require.Equal(t, "16:9", ctyunReq.Parameters.Ratio)
	require.Equal(t, 5, ctyunReq.Parameters.Duration)
	require.NotNil(t, ctyunReq.Parameters.Audio)
	require.True(t, *ctyunReq.Parameters.Audio)
	require.Empty(t, ctyunReq.Input.Media)
}

func TestTaskAdaptorConvertToCtyunRequestHappyHorseI2V(t *testing.T) {
	adaptor := &TaskAdaptor{}
	adaptor.Init(testRelayInfo())

	req := relaycommon.TaskSubmitReq{
		Model:    "happyhorse-1.1-i2v",
		Prompt:   "Make this portrait smile and wink",
		Image:    "https://example.com/input.jpg",
		Duration: 5,
		Size:     "720p",
	}

	ctyunReq, err := adaptor.convertToCtyunRequest(testRelayInfo(), req)
	require.NoError(t, err)
	require.Equal(t, "happyhorse-1.1-i2v", ctyunReq.Model)
	require.Equal(t, "720P", ctyunReq.Parameters.Resolution)
	require.Equal(t, []CtyunVideoMedia{
		{Type: "first_frame", URL: "https://example.com/input.jpg"},
	}, ctyunReq.Input.Media)
}

func TestTaskAdaptorConvertToCtyunRequestHappyHorseR2V(t *testing.T) {
	adaptor := &TaskAdaptor{}
	adaptor.Init(testRelayInfo())

	req := relaycommon.TaskSubmitReq{
		Model:  "happyhorse-1.1-r2v",
		Prompt: "A dynamic video guided by reference frames",
		Images: []string{
			"https://example.com/ref1.jpg",
			"https://example.com/ref2.jpg",
		},
		Duration: 5,
		Size:     "16:9",
	}

	ctyunReq, err := adaptor.convertToCtyunRequest(testRelayInfo(), req)
	require.NoError(t, err)
	require.Equal(t, "happyhorse-1.1-r2v", ctyunReq.Model)
	require.Equal(t, "16:9", ctyunReq.Parameters.Ratio)
	require.Equal(t, []CtyunVideoMedia{
		{Type: "reference_image", URL: "https://example.com/ref1.jpg"},
		{Type: "reference_image", URL: "https://example.com/ref2.jpg"},
	}, ctyunReq.Input.Media)
}

func TestTaskAdaptorConvertToCtyunRequestWan27I2V(t *testing.T) {
	adaptor := &TaskAdaptor{}
	adaptor.Init(testRelayInfo())

	req := relaycommon.TaskSubmitReq{
		Model:    "wan2.7-i2v",
		Prompt:   "smooth transitions between frames",
		Images:   []string{"https://example.com/start.png", "https://example.com/end.png"},
		Duration: 5,
		Size:     "1280*720",
	}

	ctyunReq, err := adaptor.convertToCtyunRequest(testRelayInfo(), req)
	require.NoError(t, err)
	require.Equal(t, "wan2.7-i2v", ctyunReq.Model)
	require.Equal(t, "720P", ctyunReq.Parameters.Resolution)
	require.Equal(t, []CtyunVideoMedia{
		{Type: "first_frame", URL: "https://example.com/start.png"},
		{Type: "last_frame", URL: "https://example.com/end.png"},
	}, ctyunReq.Input.Media)
}

func TestProcessCtyunOtherRatiosHappyHorse11(t *testing.T) {
	req720p := &CtyunVideoRequest{
		Model: "happyhorse-1.1-t2v",
		Parameters: &CtyunVideoParameters{
			Resolution: "720P",
			Duration:   5,
		},
	}
	ratios, err := ProcessCtyunOtherRatios(req720p)
	require.NoError(t, err)
	require.Equal(t, 1.0, ratios["resolution-720P"])

	req1080p := &CtyunVideoRequest{
		Model: "happyhorse-1.1-t2v",
		Parameters: &CtyunVideoParameters{
			Resolution: "1080P",
			Duration:   5,
		},
	}
	ratios, err = ProcessCtyunOtherRatios(req1080p)
	require.NoError(t, err)
	expected1080pRatio := 1.2 / 0.9
	require.InDelta(t, expected1080pRatio, ratios["resolution-1080P"], 0.0001)
}

func TestProcessCtyunOtherRatiosHappyHorse10(t *testing.T) {
	req1080p := &CtyunVideoRequest{
		Model: "happyhorse-1.0-i2v",
		Parameters: &CtyunVideoParameters{
			Resolution: "1080P",
			Duration:   5,
		},
	}
	ratios, err := ProcessCtyunOtherRatios(req1080p)
	require.NoError(t, err)
	expected1080pRatio := 1.6 / 0.9
	require.InDelta(t, expected1080pRatio, ratios["resolution-1080P"], 0.0001)

	// Test happyhorse-1.0-i2v-20260618
	reqDated := &CtyunVideoRequest{
		Model: "happyhorse-1.0-i2v-20260618",
		Parameters: &CtyunVideoParameters{
			Resolution: "1080P",
			Duration:   5,
		},
	}
	ratios, err = ProcessCtyunOtherRatios(reqDated)
	require.NoError(t, err)
	require.InDelta(t, expected1080pRatio, ratios["resolution-1080P"], 0.0001)
}

func TestProcessCtyunOtherRatiosWan27(t *testing.T) {
	req1080p := &CtyunVideoRequest{
		Model: "wan2.7-t2v",
		Parameters: &CtyunVideoParameters{
			Resolution: "1080P",
			Duration:   5,
		},
	}
	ratios, err := ProcessCtyunOtherRatios(req1080p)
	require.NoError(t, err)
	expected1080pRatio := 1.0 / 0.6
	require.InDelta(t, expected1080pRatio, ratios["resolution-1080P"], 0.0001)
}

func TestProcessCtyunOtherRatiosZeroDurationSafety(t *testing.T) {
	adaptor := &TaskAdaptor{}
	adaptor.Init(testRelayInfo())

	// If metadata or user sets duration <= 0, convertToCtyunRequest clamps it to 5
	req := relaycommon.TaskSubmitReq{
		Model:    "happyhorse-1.1-t2v",
		Prompt:   "safely clamp duration",
		Duration: 0,
		Metadata: map[string]interface{}{
			"parameters": map[string]interface{}{
				"duration": 0,
			},
		},
	}

	ctyunReq, err := adaptor.convertToCtyunRequest(testRelayInfo(), req)
	require.NoError(t, err)
	require.Equal(t, 5, ctyunReq.Parameters.Duration)
}

func TestParseTaskResult(t *testing.T) {
	adaptor := &TaskAdaptor{}

	// PENDING
	pendingJSON := `{"output":{"task_id":"123","task_status":"PENDING"}}`
	res, err := adaptor.ParseTaskResult([]byte(pendingJSON))
	require.NoError(t, err)
	require.Equal(t, model.TaskStatusQueued, res.Status)

	// RUNNING
	runningJSON := `{"output":{"task_id":"123","task_status":"RUNNING"}}`
	res, err = adaptor.ParseTaskResult([]byte(runningJSON))
	require.NoError(t, err)
	require.Equal(t, model.TaskStatusInProgress, res.Status)

	// SUCCEEDED
	successJSON := `{"output":{"task_id":"123","task_status":"SUCCEEDED","video_url":"https://video.mp4"}}`
	res, err = adaptor.ParseTaskResult([]byte(successJSON))
	require.NoError(t, err)
	require.Equal(t, model.TaskStatusSuccess, res.Status)
	require.Equal(t, "https://video.mp4", res.Url)

	// FAILED
	failJSON := `{"output":{"task_id":"123","task_status":"FAILED","code":"ContentModerationViolated","message":"Sensitive content"}}`
	res, err = adaptor.ParseTaskResult([]byte(failJSON))
	require.NoError(t, err)
	require.Equal(t, model.TaskStatusFailure, res.Status)
	require.Contains(t, res.Reason, "ContentModerationViolated")
}

func TestHappyHorseVideoEditRequestAndBilling(t *testing.T) {
	adaptor := &TaskAdaptor{}
	adaptor.Init(testRelayInfo())

	req := relaycommon.TaskSubmitReq{
		Model:          "happyhorse-1.0-video-edit-20260618",
		Prompt:         "change background to cyberpunk city",
		InputReference: "https://example.com/source.mp4",
		Images:         []string{"https://example.com/ref1.png", "https://example.com/ref2.png"},
		Size:           "1080p",
		Duration:       6,
	}

	ctyunReq, err := adaptor.convertToCtyunRequest(testRelayInfo(), req)
	require.NoError(t, err)
	require.Len(t, ctyunReq.Input.Media, 3)
	require.Equal(t, CtyunVideoMedia{Type: "video", URL: "https://example.com/source.mp4"}, ctyunReq.Input.Media[0])
	require.Equal(t, CtyunVideoMedia{Type: "reference_image", URL: "https://example.com/ref1.png"}, ctyunReq.Input.Media[1])
	require.Equal(t, CtyunVideoMedia{Type: "reference_image", URL: "https://example.com/ref2.png"}, ctyunReq.Input.Media[2])
	require.Equal(t, "1080P", ctyunReq.Parameters.Resolution)

	ratios, err := ProcessCtyunOtherRatios(ctyunReq)
	require.NoError(t, err)
	require.InDelta(t, 1.6/0.9, ratios["resolution-1080P"], 0.0001)

	// Missing source video should fail
	_, err = adaptor.convertToCtyunRequest(testRelayInfo(), relaycommon.TaskSubmitReq{
		Model:  "happyhorse-1.0-video-edit-20260618",
		Prompt: "missing video",
	})
	require.Error(t, err)
}

func TestWanx21AndWan26BillingAndSize(t *testing.T) {
	adaptor := &TaskAdaptor{}
	adaptor.Init(testRelayInfo())

	// wan2.6-t2v with 720p maps to 1280*720
	req := relaycommon.TaskSubmitReq{
		Model:  "wan2.6-t2v",
		Prompt: "a running horse",
		Size:   "720p",
	}
	ctyunReq, err := adaptor.convertToCtyunRequest(testRelayInfo(), req)
	require.NoError(t, err)
	require.Equal(t, "1280*720", ctyunReq.Parameters.Size)

	// wanx2.1-i2v-plus 720P ratio should be 1.0 (not 2.0)
	ratios, err := ProcessCtyunOtherRatios(&CtyunVideoRequest{
		Model:      "wanx2.1-i2v-plus",
		Parameters: &CtyunVideoParameters{Resolution: "720P"},
	})
	require.NoError(t, err)
	require.InDelta(t, 1.0, ratios["resolution-720P"], 0.0001)

	// happyhorse-1.0-t2v-20260618 1080P ratio
	ratios, err = ProcessCtyunOtherRatios(&CtyunVideoRequest{
		Model:      "happyhorse-1.0-t2v-20260618",
		Parameters: &CtyunVideoParameters{Resolution: "1080P"},
	})
	require.NoError(t, err)
	require.InDelta(t, 1.6/0.9, ratios["resolution-1080P"], 0.0001)
}

func TestNewWanModelsConversionAndBilling(t *testing.T) {
	adaptor := &TaskAdaptor{}
	adaptor.Init(testRelayInfo())

	// 1. wan3.0-video multimodal + 1080P (4x)
	req30 := relaycommon.TaskSubmitReq{
		Model:          "wan3.0-video",
		Prompt:         "cinematic scene",
		Images:         []string{"https://example.com/a.png", "https://example.com/b.mp3"},
		InputReference: "https://example.com/ref.mp4",
		Size:           "1080p",
	}
	ctyun30, err := adaptor.convertToCtyunRequest(testRelayInfo(), req30)
	require.NoError(t, err)
	require.Len(t, ctyun30.Input.Media, 3)
	require.Equal(t, CtyunVideoMedia{Type: "reference_image", URL: "https://example.com/a.png"}, ctyun30.Input.Media[0])
	require.Equal(t, CtyunVideoMedia{Type: "reference_audio", URL: "https://example.com/b.mp3"}, ctyun30.Input.Media[1])
	require.Equal(t, CtyunVideoMedia{Type: "reference_video", URL: "https://example.com/ref.mp4"}, ctyun30.Input.Media[2])
	r30, err := ProcessCtyunOtherRatios(ctyun30)
	require.NoError(t, err)
	require.InDelta(t, 4.0, r30["resolution-1080P"], 0.0001)

	// 2. wan2.6-i2v-flash with audio=false -> 0.5x
	silent := false
	rFlash, err := ProcessCtyunOtherRatios(&CtyunVideoRequest{
		Model: "wan2.6-i2v-flash",
		Parameters: &CtyunVideoParameters{
			Resolution: "1080P",
			Audio:      &silent,
		},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.5/0.3, rFlash["resolution-1080P"], 0.0001)
	require.InDelta(t, 0.5, rFlash["audio"], 0.0001)

	// 3. wan2.2-kf2v-flash first & last frame
	ctyunKF, err := adaptor.convertToCtyunRequest(testRelayInfo(), relaycommon.TaskSubmitReq{
		Model:  "wan2.2-kf2v-flash",
		Prompt: "smooth transition",
		Images: []string{"https://example.com/f1.png", "https://example.com/f2.png"},
		Size:   "1080p",
	})
	require.NoError(t, err)
	require.Equal(t, "https://example.com/f1.png", ctyunKF.Input.FirstFrameURL)
	require.Equal(t, "https://example.com/f2.png", ctyunKF.Input.LastFrameURL)

	// 4. wan2.2-animate-mix image_url + video_url + image2video endpoint + results.video_url
	mixInfo := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelBaseUrl:    "https://ai.ctaigw.cn/v1",
			UpstreamModelName: "wan2.2-animate-mix",
		},
	}
	adaptor.Init(mixInfo)
	mixURL, err := adaptor.BuildRequestURL(mixInfo)
	require.NoError(t, err)
	require.Equal(t, "https://ai.ctaigw.cn/v1/services/aigc/image2video/video-synthesis", mixURL)

	ctyunMix, err := adaptor.convertToCtyunRequest(testRelayInfo(), relaycommon.TaskSubmitReq{
		Model:          "wan2.2-animate-mix",
		Prompt:         "swap character",
		Image:          "https://example.com/char.png",
		InputReference: "https://example.com/dance.mp4",
		Metadata: map[string]any{
			"parameters": map[string]any{"mode": "wan-pro"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, "https://example.com/char.png", ctyunMix.Input.ImageURL)
	require.Equal(t, "https://example.com/dance.mp4", ctyunMix.Input.VideoURL)
	require.Equal(t, "wan-pro", ctyunMix.Parameters.Mode)
	rMix, err := ProcessCtyunOtherRatios(ctyunMix)
	require.NoError(t, err)
	require.InDelta(t, 1.5, rMix["mode"], 0.0001)

	mixRes, err := adaptor.ParseTaskResult([]byte(`{"output":{"task_id":"t1","task_status":"SUCCEEDED","results":{"video_url":"https://example.com/out.mp4"}}}`))
	require.NoError(t, err)
	require.Equal(t, "https://example.com/out.mp4", mixRes.Url)

	// 5. wan2.6-r2v uses input.reference_urls and parameters.size
	ctyun26R2V, err := adaptor.convertToCtyunRequest(testRelayInfo(), relaycommon.TaskSubmitReq{
		Model:          "wan2.6-r2v",
		Prompt:         "character1 running",
		InputReference: "https://example.com/ref.mp4",
		Size:           "720p",
	})
	require.NoError(t, err)
	require.Equal(t, []string{"https://example.com/ref.mp4"}, ctyun26R2V.Input.ReferenceURLs)
	require.Equal(t, "1280*720", ctyun26R2V.Parameters.Size)
}

func TestCtyunHappyWanRequestAndValidation(t *testing.T) {
	adaptor := &TaskAdaptor{}
	info := testRelayInfo()

	// 1. 文生视频默认参数
	t2vReq, err := adaptor.convertToCtyunRequest(info, relaycommon.TaskSubmitReq{
		Model:  "happywan",
		Prompt: "春日森林，溪水缓缓流动",
	})
	require.NoError(t, err)
	require.Equal(t, "happywan", t2vReq.Model)
	require.Equal(t, "auto", t2vReq.Parameters.ReferenceTaskType)
	require.Equal(t, "1080P", t2vReq.Parameters.Resolution)
	require.Equal(t, "adaptive", t2vReq.Parameters.Ratio)
	require.Equal(t, 0, t2vReq.Parameters.Duration)
	require.False(t, t2vReq.Parameters.PromptExtend)
	require.Empty(t, t2vReq.Input.Media)

	// 1b. 兼容阿里习惯传入 duration = -1：自动归零省略；同时兼容 aspect_ratio / return_last_frame / output_format
	autoDurReq, err := adaptor.convertToCtyunRequest(info, relaycommon.TaskSubmitReq{
		Model:  "happywan",
		Prompt: "自动时长测试",
		Metadata: map[string]any{
			"parameters": map[string]any{
				"duration":          -1,
				"aspect_ratio":      "16:9",
				"return_last_frame": true,
				"output_format":     "mov",
			},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 0, autoDurReq.Parameters.Duration)
	require.Equal(t, "16:9", autoDurReq.Parameters.Ratio)
	require.Empty(t, autoDurReq.Parameters.AspectRatio)
	require.NotNil(t, autoDurReq.Parameters.ReturnLastFrame)
	require.True(t, *autoDurReq.Parameters.ReturnLastFrame)
	require.Equal(t, "mov", autoDurReq.Parameters.OutputFormat)

	// ConvertToOpenAIVideo 兼容透出 last_frame_url
	oaiBytes, err := adaptor.ConvertToOpenAIVideo(&model.Task{
		TaskID: "task-hw-lastframe",
		Data:   []byte(`{"output":{"task_id":"t1","task_status":"SUCCEEDED","video_url":"https://example.com/v.mp4","last_frame_url":"https://example.com/last.png"}}`),
		Properties: model.Properties{
			OriginModelName: "happywan",
		},
	})
	require.NoError(t, err)
	require.Contains(t, string(oaiBytes), `"last_frame_url":"https://example.com/last.png"`)

	// 2. 多模态参考素材自动归类（图片 + 音频 + 视频）
	r2vReq, err := adaptor.convertToCtyunRequest(info, relaycommon.TaskSubmitReq{
		Model:          "happywan",
		Prompt:         "参考图1人物搭配音频2说话",
		Image:          "https://example.com/char.png",
		Images:         []string{"https://example.com/voice.mp3"},
		InputReference: "https://example.com/motion.mp4",
		Size:           "720P",
		Duration:       8,
	})
	require.NoError(t, err)
	require.Equal(t, "720P", r2vReq.Parameters.Resolution)
	require.Equal(t, 8, r2vReq.Parameters.Duration)
	require.Equal(t, []CtyunVideoMedia{
		{Type: "reference_image", URL: "https://example.com/char.png"},
		{Type: "reference_audio", URL: "https://example.com/voice.mp3"},
		{Type: "reference_video", URL: "https://example.com/motion.mp4"},
	}, r2vReq.Input.Media)

	// 3. Metadata 覆盖首尾帧与参数
	kfReq, err := adaptor.convertToCtyunRequest(info, relaycommon.TaskSubmitReq{
		Model:  "happywan",
		Prompt: "从清晨过渡到黄昏",
		Metadata: map[string]any{
			"input": map[string]any{
				"media": []map[string]any{
					{"type": "first_frame", "url": "https://example.com/first.jpg"},
					{"type": "last_frame", "url": "https://example.com/last.jpg"},
				},
			},
			"parameters": map[string]any{
				"resolution":    "720p",
				"ratio":         "16:9",
				"audio":         false,
				"seed":          42,
				"watermark":     true,
				"prompt_extend": true, // 应被强制置回 false
			},
		},
	})
	require.NoError(t, err)
	require.Equal(t, []CtyunVideoMedia{
		{Type: "first_frame", URL: "https://example.com/first.jpg"},
		{Type: "last_frame", URL: "https://example.com/last.jpg"},
	}, kfReq.Input.Media)
	require.Equal(t, "720P", kfReq.Parameters.Resolution)
	require.Equal(t, "16:9", kfReq.Parameters.Ratio)
	require.NotNil(t, kfReq.Parameters.Audio)
	require.False(t, *kfReq.Parameters.Audio)
	require.Equal(t, 42, kfReq.Parameters.Seed)
	require.True(t, kfReq.Parameters.Watermark)
	require.False(t, kfReq.Parameters.PromptExtend)

	// 4. 非法请求校验
	_, err = adaptor.convertToCtyunRequest(info, relaycommon.TaskSubmitReq{Model: "happywan"})
	require.ErrorContains(t, err, "prompt or media is required")

	_, err = adaptor.convertToCtyunRequest(info, relaycommon.TaskSubmitReq{
		Model:    "happywan",
		Prompt:   "test",
		Duration: 50,
	})
	require.ErrorContains(t, err, "duration must be 0 or between 2 and 45")

	_, err = adaptor.convertToCtyunRequest(info, relaycommon.TaskSubmitReq{
		Model:  "happywan",
		Prompt: "test",
		Metadata: map[string]any{
			"input": map[string]any{
				"media": []map[string]any{
					{"type": "first_frame", "url": "https://example.com/f.jpg"},
					{"type": "reference_image", "url": "https://example.com/r.jpg"},
				},
			},
		},
	})
	require.ErrorContains(t, err, "cannot be mixed")

	_, err = adaptor.convertToCtyunRequest(info, relaycommon.TaskSubmitReq{
		Model:    "happywan",
		Prompt:   "test",
		Metadata: map[string]any{"model": "wan3.0-video"},
	})
	require.ErrorContains(t, err, "can't change model")

	_, err = adaptor.convertToCtyunRequest(info, relaycommon.TaskSubmitReq{
		Model:    "happywan",
		Prompt:   "test",
		Metadata: map[string]any{"parameters": map[string]any{"seed": -1}},
	})
	require.ErrorContains(t, err, "seed must be between 0 and 2147483647")
}

func TestCtyunHappyWanValidateSubmitAndBilling(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adaptor := &TaskAdaptor{}

	// 1. ValidateRequestAndSetAction: 文生视频 vs 带素材生成
	rec1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(rec1)
	c1.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", nil)
	c1.Request.Body = http.NoBody
	c1.Request.Header.Set("Content-Type", "application/json")
	info1 := testRelayInfo()
	err1 := adaptor.validateHappyWanSubmit(c1, info1, relaycommon.TaskSubmitReq{
		Model:  "happywan",
		Prompt: "a serene lake",
	}, "happywan")
	require.Nil(t, err1)
	require.Equal(t, constant.TaskActionTextGenerate, info1.Action)

	info2 := testRelayInfo()
	err2 := adaptor.validateHappyWanSubmit(c1, info2, relaycommon.TaskSubmitReq{
		Model:          "happywan",
		Prompt:         "extend video",
		InputReference: "https://example.com/source.mp4",
		Duration:       8,
	}, "happywan")
	require.Nil(t, err2)
	require.Equal(t, constant.TaskActionGenerate, info2.Action)

	// 2. ProcessCtyunOtherRatios + EstimateBilling（含参考视频 +10s 预扣）
	ratios480, err := ProcessCtyunOtherRatios(&CtyunVideoRequest{
		Model:      "happywan",
		Parameters: &CtyunVideoParameters{Resolution: "480P"},
	})
	require.NoError(t, err)
	require.Equal(t, 1.0, ratios480["resolution-480P"])

	ratios1080, err := ProcessCtyunOtherRatios(&CtyunVideoRequest{
		Model:      "happywan",
		Parameters: &CtyunVideoParameters{Resolution: "1080P"},
	})
	require.NoError(t, err)
	require.Equal(t, 4.0, ratios1080["resolution-1080P"])

	c1.Set("task_request", relaycommon.TaskSubmitReq{
		Model:          "happywan",
		Prompt:         "edit with video",
		InputReference: "https://example.com/source.mp4",
		Duration:       8,
		Size:           "720P",
	})
	est := adaptor.EstimateBilling(c1, info2)
	require.Equal(t, 18.0, est["seconds"])
	require.Equal(t, 2.0, est["resolution-720P"])

	// 3. AdjustBillingOnComplete: 按 usage.duration 与 usage.SR 精确多退少补
	task := &model.Task{
		Quota: 1000,
		Data:  []byte(`{"output":{"task_id":"t-hw","task_status":"SUCCEEDED"},"usage":{"video_count":1,"duration":9,"input_video_duration":3,"output_video_duration":6,"fps":24,"SR":1080,"ratio":"16:9"}}`),
		Properties: model.Properties{
			UpstreamModelName: "happywan",
		},
		PrivateData: model.TaskPrivateData{
			BillingContext: &model.TaskBillingContext{
				OtherRatios: map[string]float64{
					"seconds":         18,
					"resolution-720P": 2,
				},
			},
		},
	}
	// 1000 * (9 / 18) * (4 / 2) = 1000
	require.Equal(t, 1000, adaptor.AdjustBillingOnComplete(task, nil))

	taskRefund := &model.Task{
		Quota: 1800,
		Data:  []byte(`{"output":{"task_id":"t-hw2","task_status":"SUCCEEDED"},"usage":{"video_count":1,"duration":9,"SR":720}}`),
		Properties: model.Properties{
			UpstreamModelName: "happywan",
		},
		PrivateData: model.TaskPrivateData{
			BillingContext: &model.TaskBillingContext{
				OtherRatios: map[string]float64{
					"seconds":         18,
					"resolution-720P": 2,
				},
			},
		},
	}
	// 1800 * (9 / 18) * (2 / 2) = 900
	require.Equal(t, 900, adaptor.AdjustBillingOnComplete(taskRefund, nil))

	// 非 happywan 模型保持返回 0
	nonHWTask := &model.Task{
		Quota: 1000,
		Data:  []byte(`{"output":{"task_id":"t-wan","task_status":"SUCCEEDED"},"usage":{"duration":5,"SR":720}}`),
		Properties: model.Properties{
			UpstreamModelName: "wan3.0-video",
		},
	}
	require.Equal(t, 0, adaptor.AdjustBillingOnComplete(nonHWTask, nil))
}
