package constant

import "strings"

const (
	// KlingOfficialVideoPlugin serves Kling's official API on any upstream
	// that speaks it: Kling itself (AccessKey|SecretKey or a Bearer key) and
	// relays such as TokenMart (one Bearer key).
	KlingOfficialVideoPlugin = "kling-official-video"
	WanOfficialVideoPlugin   = "wan-official-video"
	// The TokenMart plugins serve the ServiceInference (type 60) channels.
	// The channel's built-in adaptor still validates the request and builds
	// the vendor body; the plugin sends it, polls and reports usage.
	TokenMartSeedancePlugin  = "tokenmart-seedance"
	TokenMartMiniMaxH3Plugin = "tokenmart-minimax-h3"
	TokenMartGrokVideoPlugin = "tokenmart-grok-video"
)

// OfficialVideoPluginAllowed limits an ordinary channel's explicit plugin
// binding to the provider contracts whose public routes it can normalize.
func OfficialVideoPluginAllowed(channelType int, name, key string) bool {
	switch channelType {
	case ChannelTypeKling:
		switch key {
		case KlingOfficialVideoPlugin:
			switch name {
			case "kling-v2-6", "kling-v3", "kling-v3-omni", "kling-3.0", "kling-3.0-omni", "kling-4.0", "kling-4.0-flash", KlingImage40Model:
				return true
			}
		}
	case ChannelTypeAli:
		return key == WanOfficialVideoPlugin && (name == "wan3.0-video" || name == "wan3.0-video-prime")
	case ChannelTypeServiceInferenceVideo:
		switch key {
		case TokenMartSeedancePlugin:
			// Only the v2 (-max) contract: older models upload their image
			// references as assets first, which only the built-in adaptor does.
			return strings.Contains(name, "seedance") && strings.HasSuffix(name, "-max")
		case TokenMartMiniMaxH3Plugin:
			switch name {
			case "minimax-h3", "minimax-h3-highspeed", "minimax-h3-lite", "minimax-h3-max", "minimax-h3-max-turbo":
				return true
			}
		case TokenMartGrokVideoPlugin:
			return name == "grok-imagine-video-1.5"
		}
	}
	return false
}

// IsTokenMartVideoPlugin reports a plugin serving ServiceInference channels.
func IsTokenMartVideoPlugin(platform TaskPlatform) bool {
	return platform == TokenMartSeedancePlugin || platform == TokenMartMiniMaxH3Plugin || platform == TokenMartGrokVideoPlugin
}

// PluginServesNativeChannel reports a video plugin that runs a model on an
// ordinary channel: a bound official plugin, or Omni Flash, which claims its
// models on OpenAI channels through the /v1/videos protocol route.
func PluginServesNativeChannel(channelType int, name, key string) bool {
	if OfficialVideoPluginAllowed(channelType, name, key) {
		return true
	}
	return channelType == ChannelTypeOpenAI && key == OmniFlashVideoPlugin && (strings.HasPrefix(name, "omni_flash_") || strings.HasPrefix(name, "omni_flash-"))
}

// KlingImage40Model is Kling Image 4.0. Kling names it kling-4.0 inside its
// image paths; the gateway keeps it apart from the kling-4.0 video model.
const KlingImage40Model = "kling-image-4.0"

func IsKlingOfficialVideoPlugin(platform TaskPlatform) bool {
	return platform == KlingOfficialVideoPlugin
}

func IsOfficialVideoPlugin(platform TaskPlatform) bool {
	return IsKlingOfficialVideoPlugin(platform) || platform == WanOfficialVideoPlugin || IsTokenMartVideoPlugin(platform)
}

// IsNativeChannelVideoPlugin reports a plugin whose tasks run on ordinary
// channels (see PluginServesNativeChannel) and poll with the plugin version
// that accepted them.
func IsNativeChannelVideoPlugin(platform TaskPlatform) bool {
	return IsOfficialVideoPlugin(platform) || platform == OmniFlashVideoPlugin
}

// OmniFlashVideoPlugin serves the omni_flash models on OpenAI-type channels.
const OmniFlashVideoPlugin = "omni-flash-video"

// HappyWanVideoPlugin serves HappyWan on a Task Plugin channel at the
// DashScope paths, answering queries with the provider's own task reply.
const HappyWanVideoPlugin = "happywan-video"

// SeedAudioPlugin serves Seed Audio 1.5 on a Task Plugin channel at the
// ModelArk synchronous audio path; its reply's files are moved into the
// request's result storage before the client receives them.
const SeedAudioPlugin = "tokenmart-seed-audio"

// PluginKeepsPollResponse reports an uploaded plugin whose public query
// renders the provider's latest poll response, as the built-in adaptor it
// replaced did or as its vendor-format query route does, so polling stores
// that response as the task data.
func PluginKeepsPollResponse(platform TaskPlatform) bool {
	return IsNativeChannelVideoPlugin(platform) || platform == HappyWanVideoPlugin
}
