package service

import (
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// Usage assumed for an asynchronous image task before the upstream reports
// its real usage. Settlement replaces the reservation with the actual charge,
// so these only need to keep the reservation near the final price, slightly
// above it for typical requests. Recent gpt-image tasks report roughly 1,300
// to 1,500 input tokens per reference image and 400 to 3,000 output tokens per
// image; Gemini image models report 1,120 to 2,000 output tokens per image.
const (
	asyncImageEstimatedTextTokens           = 1000
	asyncImageEstimatedTokensPerReference   = 2000
	asyncImageEstimatedOutputTokensPerImage = 2000
)

// AsyncImageUsageEstimate is the usage an async image submission reserves
// against, in the token variables of its billing expression.
type AsyncImageUsageEstimate struct {
	Params           billingexpr.TokenParams
	PromptTokens     int
	CompletionTokens int
}

// EstimateAsyncImageUsage estimates the usage of an async image task with
// imageCount outputs and references input images. Expressions that read
// request parameters define their own reservation from those parameters (for
// example Seedream's size tiers) and keep the text-only estimate, so their
// conditions on image output tokens still select the conservative branch.
// Expressions priced per image through image_count already scale with the
// count, so output tokens are estimated for one image only.
func EstimateAsyncImageUsage(exprStr string, imageCount int, references int) AsyncImageUsageEstimate {
	usedVars := billingexpr.UsedVars(exprStr)
	usage := &dto.Usage{PromptTokens: asyncImageEstimatedTextTokens}
	if !usedVars["param"] {
		outputImages := max(imageCount, 1)
		if usedVars["image_count"] {
			outputImages = 1
		}
		imageInputTokens := max(references, 0) * asyncImageEstimatedTokensPerReference
		outputTokens := outputImages * asyncImageEstimatedOutputTokensPerImage
		usage.PromptTokens += imageInputTokens
		usage.PromptTokensDetails.ImageTokens = imageInputTokens
		usage.CompletionTokens = outputTokens
		usage.CompletionTokenDetails.ImageTokens = outputTokens
	}
	return AsyncImageUsageEstimate{
		Params:           BuildTieredTokenParams(usage, false, usedVars),
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
	}
}
