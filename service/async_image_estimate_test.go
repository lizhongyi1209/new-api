package service

import (
	"testing"

	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The reservation for an async image task runs the model's own expression
// over the estimated usage, so it lands near the price settlement will charge.
func TestEstimateAsyncImageUsageReservesNearTheSettledPrice(t *testing.T) {
	const gptImage = `tier("standard", p * 5 + cr * 1.25 + img * 8 + img_cr * 2 + c * 30)`
	const geminiImage = `tier("base", p * 2 + c * 12 + img_o * 120)`
	const perImage = `tier("image", fixed(0.3)) * image_count`
	// Seedream-style size tiers: before the upstream reports image output, the
	// reservation must take the conservative high-resolution branch.
	const sizeTiers = `(param("size") == "1K" || (img_o > 0 && img_o * 256 <= 2610000)) ? tier("standard", 300000.0) : tier("high_resolution", 600000.0)`

	tests := []struct {
		name           string
		expr           string
		model          string
		size           string
		imageCount     int
		references     int
		body           string
		wantCost       float64
		wantPrompt     int
		wantCompletion int
	}{
		{
			name: "gpt image edit with four references", expr: gptImage, imageCount: 1, references: 4,
			// 1000 text * 5 + 8000 image input * 8 + 2000 output * 30
			wantCost: 129000, wantPrompt: 9000, wantCompletion: 2000,
		},
		{
			name: "gpt image generation of two images", expr: gptImage, imageCount: 2,
			wantCost: 125000, wantPrompt: 1000, wantCompletion: 4000,
		},
		{
			name: "gemini image prices image input as prompt", expr: geminiImage, imageCount: 1, references: 1,
			// 3000 prompt * 2 + 2000 image output * 120
			wantCost: 246000, wantPrompt: 3000, wantCompletion: 2000,
		},
		{
			name: "gemini 8K output is reserved at the 8K token tier", expr: geminiImage, model: "gemini-nano-banana-3-sd", size: "8K", imageCount: 1,
			// 1000 prompt * 2 + 11340 image output * 120
			wantCost: 1362800, wantPrompt: 1000, wantCompletion: 11340,
		},
		{
			name: "gemini 4K output is reserved at the 4K token tier", expr: geminiImage, model: "gemini-3-pro-image", size: "4k", imageCount: 1,
			wantCost: 455600, wantPrompt: 1000, wantCompletion: 3780,
		},
		{
			name: "gemini 2K keeps the default estimate", expr: geminiImage, model: "gemini-3-pro-image", size: "2K", imageCount: 1,
			wantCost: 242000, wantPrompt: 1000, wantCompletion: 2000,
		},
		{
			name: "resolution tiers apply to gemini models only", expr: gptImage, model: "gpt-image-2", size: "4K", imageCount: 1,
			wantCost: 65000, wantPrompt: 1000, wantCompletion: 2000,
		},
		{
			name: "per image price scales with the count only", expr: perImage, imageCount: 3, references: 2,
			wantCost: 900000, wantPrompt: 5000, wantCompletion: 2000,
		},
		{
			name: "parameter priced expression keeps the text only estimate", expr: sizeTiers, imageCount: 1, references: 2,
			body: `{"size":"2K"}`, wantCost: 600000, wantPrompt: 1000, wantCompletion: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			estimate := EstimateAsyncImageUsage(tt.expr, tt.model, tt.size, tt.imageCount, tt.references)
			request := billingexpr.RequestInput{Body: []byte(tt.body)}
			if billingexpr.UsedVars(tt.expr)["image_count"] {
				request.ImageCount = &tt.imageCount
			}
			cost, _, err := billingexpr.RunExprWithRequest(tt.expr, estimate.Params, request)
			require.NoError(t, err)
			assert.InDelta(t, tt.wantCost, cost, 1e-6)
			assert.Equal(t, tt.wantPrompt, estimate.PromptTokens)
			assert.Equal(t, tt.wantCompletion, estimate.CompletionTokens)
		})
	}
}
