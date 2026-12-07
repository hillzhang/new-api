package ali

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/require"
)

func testRelayInfo() *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{},
	}
}

func TestConvertToAliRequestWan27I2VBuildsMediaFromImage(t *testing.T) {
	adaptor := &TaskAdaptor{}
	req := relaycommon.TaskSubmitReq{
		Model:    "wan2.7-i2v",
		Prompt:   "animate the first frame",
		Image:    "https://example.com/first.png",
		Size:     "720p",
		Duration: 10,
	}

	aliReq, err := adaptor.convertToAliRequest(testRelayInfo(), req)

	require.NoError(t, err)
	require.Equal(t, "wan2.7-i2v", aliReq.Model)
	require.Equal(t, "720P", aliReq.Parameters.Resolution)
	require.Equal(t, 10, aliReq.Parameters.Duration)
	require.Equal(t, []AliVideoMedia{
		{Type: "first_frame", URL: "https://example.com/first.png"},
	}, aliReq.Input.Media)
	require.Empty(t, aliReq.Input.ImgURL)

	body, err := common.Marshal(aliReq)
	require.NoError(t, err)
	require.Contains(t, string(body), `"media"`)
	require.NotContains(t, string(body), `"img_url"`)
}

func TestConvertToAliRequestWan27I2VBuildsFirstAndLastFrameFromImages(t *testing.T) {
	adaptor := &TaskAdaptor{}
	req := relaycommon.TaskSubmitReq{
		Model:  "wan2.7-i2v",
		Prompt: "interpolate between frames",
		Images: []string{
			"https://example.com/first.png",
			"https://example.com/last.png",
		},
	}

	aliReq, err := adaptor.convertToAliRequest(testRelayInfo(), req)

	require.NoError(t, err)
	require.Equal(t, []AliVideoMedia{
		{Type: "first_frame", URL: "https://example.com/first.png"},
		{Type: "last_frame", URL: "https://example.com/last.png"},
	}, aliReq.Input.Media)
}

func TestConvertToAliRequestWan27I2VPrefersImageBeforeImagesAndInputReference(t *testing.T) {
	adaptor := &TaskAdaptor{}
	req := relaycommon.TaskSubmitReq{
		Model:          "wan2.7-i2v",
		Prompt:         "use the direct image",
		Image:          " https://example.com/direct.png ",
		Images:         []string{"https://example.com/images-first.png", " https://example.com/images-last.png "},
		InputReference: "https://example.com/input-reference.png",
	}

	aliReq, err := adaptor.convertToAliRequest(testRelayInfo(), req)

	require.NoError(t, err)
	require.Equal(t, []AliVideoMedia{
		{Type: "first_frame", URL: "https://example.com/direct.png"},
		{Type: "last_frame", URL: "https://example.com/images-last.png"},
	}, aliReq.Input.Media)
}

func TestConvertToAliRequestWan27I2VFallsBackToFirstNonEmptyImage(t *testing.T) {
	adaptor := &TaskAdaptor{}
	req := relaycommon.TaskSubmitReq{
		Model:  "wan2.7-i2v",
		Prompt: "skip blank images",
		Image:  " ",
		Images: []string{
			" ",
			" https://example.com/first.png ",
			" https://example.com/last.png ",
		},
		InputReference: "https://example.com/input-reference.png",
	}

	aliReq, err := adaptor.convertToAliRequest(testRelayInfo(), req)

	require.NoError(t, err)
	require.Equal(t, []AliVideoMedia{
		{Type: "first_frame", URL: "https://example.com/first.png"},
		{Type: "last_frame", URL: "https://example.com/last.png"},
	}, aliReq.Input.Media)
}

func TestConvertToAliRequestWan27I2VKeepsExplicitMetadataMedia(t *testing.T) {
	adaptor := &TaskAdaptor{}
	req := relaycommon.TaskSubmitReq{
		Model:          "wan2.7-i2v",
		Prompt:         "continue the clip",
		Image:          "https://example.com/direct.png",
		Images:         []string{"https://example.com/images-first.png", "https://example.com/images-last.png"},
		InputReference: "https://example.com/input-reference.png",
		Metadata: map[string]interface{}{
			"input": map[string]interface{}{
				"media": []interface{}{
					map[string]interface{}{
						"type": "first_clip",
						"url":  "https://example.com/input.mp4",
					},
				},
			},
		},
	}

	aliReq, err := adaptor.convertToAliRequest(testRelayInfo(), req)

	require.NoError(t, err)
	require.Equal(t, []AliVideoMedia{
		{Type: "first_clip", URL: "https://example.com/input.mp4"},
	}, aliReq.Input.Media)
	require.Empty(t, aliReq.Input.ImgURL)

	body, err := common.Marshal(aliReq)
	require.NoError(t, err)
	require.Contains(t, string(body), `"media"`)
	require.NotContains(t, string(body), `"img_url"`)
}

func TestConvertToAliRequestWan27I2VRequiresMedia(t *testing.T) {
	adaptor := &TaskAdaptor{}
	req := relaycommon.TaskSubmitReq{
		Model:  "wan2.7-i2v",
		Prompt: "animate without a frame",
	}

	_, err := adaptor.convertToAliRequest(testRelayInfo(), req)

	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "requires image"))
}

func TestConvertToAliRequestWan25I2VKeepsLegacyImgURL(t *testing.T) {
	adaptor := &TaskAdaptor{}
	req := relaycommon.TaskSubmitReq{
		Model:  "wan2.5-i2v-preview",
		Prompt: "animate the first frame",
		Image:  "https://example.com/first.png",
	}

	aliReq, err := adaptor.convertToAliRequest(testRelayInfo(), req)

	require.NoError(t, err)
	require.Equal(t, "https://example.com/first.png", aliReq.Input.ImgURL)
	require.Empty(t, aliReq.Input.Media)

	body, err := common.Marshal(aliReq)
	require.NoError(t, err)
	require.Contains(t, string(body), `"img_url"`)
	require.NotContains(t, string(body), `"media"`)
}

func TestProcessAliOtherRatios(t *testing.T) {
	tests := []struct {
		name       string
		model      string
		resolution string
		wantKey    string
		wantRatio  float64
	}{
		{
			name:       "wan2.7-i2v 720P",
			model:      "wan2.7-i2v",
			resolution: "720P",
			wantKey:    "resolution-720P",
			wantRatio:  1,
		},
		{
			name:       "wan2.7-i2v 1080P",
			model:      "wan2.7-i2v",
			resolution: "1080P",
			wantKey:    "resolution-1080P",
			wantRatio:  1 / 0.6,
		},
		{
			name:       "wan2.7-t2v 1080P",
			model:      "wan2.7-t2v",
			resolution: "1080P",
			wantKey:    "resolution-1080P",
			wantRatio:  1 / 0.6,
		},
		{
			name:       "wan2.6-t2v 1080P",
			model:      "wan2.6-t2v",
			resolution: "1080P",
			wantKey:    "resolution-1080P",
			wantRatio:  1 / 0.6,
		},
		{
			name:       "wan2.2-i2v-flash 1080P",
			model:      "wan2.2-i2v-flash",
			resolution: "1080P",
			wantKey:    "resolution-1080P",
			wantRatio:  4.8,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ratios, err := ProcessAliOtherRatios(&AliVideoRequest{
				Model: tt.model,
				Parameters: &AliVideoParameters{
					Resolution: tt.resolution,
				},
			})
			require.NoError(t, err)
			require.InDelta(t, tt.wantRatio, ratios[tt.wantKey], 1e-6)
		})
	}
}

func TestTaskAliNormalizeBaseURLAndMappedT2V(t *testing.T) {
	adaptor := &TaskAdaptor{}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelBaseUrl:    "https://dashscope.aliyuncs.com/compatible-mode/v1/",
			UpstreamModelName: "wan2.6-t2v",
			IsModelMapped:     true,
		},
	}
	adaptor.Init(info)
	url, err := adaptor.BuildRequestURL(info)
	require.NoError(t, err)
	require.Equal(t, "https://dashscope.aliyuncs.com/api/v1/services/aigc/video-generation/video-synthesis", url)

	aliReq, err := adaptor.convertToAliRequest(info, relaycommon.TaskSubmitReq{
		Model:  "custom-video",
		Prompt: "a cat",
	})
	require.NoError(t, err)
	require.Equal(t, "wan2.6-t2v", aliReq.Model)
	require.Equal(t, "1280*720", aliReq.Parameters.Size)
}

func TestTaskAliHappyHorseConversionAndBilling(t *testing.T) {
	adaptor := &TaskAdaptor{}
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}}

	// 1. happyhorse-1.1-t2v 480P (0.45 / 0.9 = 0.5x)
	reqT2V, err := adaptor.convertToAliRequest(info, relaycommon.TaskSubmitReq{
		Model:   "happyhorse-1.1-t2v",
		Prompt:  "a running horse",
		Size:    "480P",
		Seconds: "6",
	})
	require.NoError(t, err)
	require.Equal(t, "480P", reqT2V.Parameters.Resolution)
	require.Equal(t, "16:9", reqT2V.Parameters.Ratio)
	require.Equal(t, 6, reqT2V.Parameters.Duration)
	ratios480, err := ProcessAliOtherRatios(reqT2V)
	require.NoError(t, err)
	require.InDelta(t, 0.5, ratios480["resolution-480P"], 1e-6)

	// 2. happyhorse-1.1-i2v 1080P (1.2 / 0.9)
	reqI2V, err := adaptor.convertToAliRequest(info, relaycommon.TaskSubmitReq{
		Model: "happyhorse-1.1-i2v",
		Image: "https://example.com/first.png",
		Size:  "1080P",
	})
	require.NoError(t, err)
	require.Equal(t, []AliVideoMedia{{Type: "first_frame", URL: "https://example.com/first.png"}}, reqI2V.Input.Media)
	require.Empty(t, reqI2V.Input.ImgURL)
	ratios1080, err := ProcessAliOtherRatios(reqI2V)
	require.NoError(t, err)
	require.InDelta(t, 1.2/0.9, ratios1080["resolution-1080P"], 1e-6)

	// 3. happyhorse-1.0-video-edit (no default duration, 1080P = 1.6 / 0.9)
	reqEdit, err := adaptor.convertToAliRequest(info, relaycommon.TaskSubmitReq{
		Model:          "happyhorse-1.0-video-edit",
		Prompt:         "change style",
		InputReference: "https://example.com/src.mp4",
		Images:         []string{"https://example.com/ref.png"},
		Size:           "1080P",
	})
	require.NoError(t, err)
	require.Equal(t, 0, reqEdit.Parameters.Duration)
	require.Equal(t, []AliVideoMedia{
		{Type: "video", URL: "https://example.com/src.mp4"},
		{Type: "reference_image", URL: "https://example.com/ref.png"},
	}, reqEdit.Input.Media)
	ratiosEdit, err := ProcessAliOtherRatios(reqEdit)
	require.NoError(t, err)
	require.InDelta(t, 1.6/0.9, ratiosEdit["resolution-1080P"], 1e-6)
}

func TestTaskAliWan30ConversionAndBilling(t *testing.T) {
	adaptor := &TaskAdaptor{}
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}}

	// 1. wan3.0-video multimodal + 1080P (4x)
	reqWan30, err := adaptor.convertToAliRequest(info, relaycommon.TaskSubmitReq{
		Model:          "wan3.0-video",
		Prompt:         "a cinematic scene",
		Image:          "https://example.com/ref.png",
		InputReference: "https://example.com/ref.mp4",
		Images:         []string{"https://example.com/voice.mp3"},
		Size:           "1080P",
		Seconds:        "8",
	})
	require.NoError(t, err)
	require.Equal(t, "1080P", reqWan30.Parameters.Resolution)
	require.Equal(t, 8, reqWan30.Parameters.Duration)
	require.Equal(t, []AliVideoMedia{
		{Type: "reference_image", URL: "https://example.com/ref.png"},
		{Type: "reference_audio", URL: "https://example.com/voice.mp3"},
		{Type: "reference_video", URL: "https://example.com/ref.mp4"},
	}, reqWan30.Input.Media)
	ratios1080, err := ProcessAliOtherRatios(reqWan30)
	require.NoError(t, err)
	require.InDelta(t, 4.0, ratios1080["resolution-1080P"], 1e-6)

	// 2. wan3.0-video-prime 480P (1x) + 16:9 ratio
	reqPrime, err := adaptor.convertToAliRequest(info, relaycommon.TaskSubmitReq{
		Model:  "wan3.0-video-prime",
		Prompt: "a mountain sunrise",
		Size:   "16:9",
	})
	require.NoError(t, err)
	require.Equal(t, "720P", reqPrime.Parameters.Resolution)
	require.Equal(t, "16:9", reqPrime.Parameters.Ratio)
	require.Equal(t, 5, reqPrime.Parameters.Duration)
	ratios720, err := ProcessAliOtherRatios(reqPrime)
	require.NoError(t, err)
	require.InDelta(t, 2.0, ratios720["resolution-720P"], 1e-6)
}
