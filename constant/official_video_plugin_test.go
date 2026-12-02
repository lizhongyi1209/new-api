package constant

import "testing"

func TestOfficialVideoPluginAllowed(t *testing.T) {
	tests := []struct {
		channelType int
		model, key  string
		want        bool
	}{
		{ChannelTypeKling, "kling-4.0", KlingOfficialVideoPlugin, true},
		{ChannelTypeKling, "kling-v3", KlingOfficialVideoPlugin, true},
		{ChannelTypeKling, "kling-4.0-flash", TokenMartKlingPlugin, true},
		{ChannelTypeKling, "kling-3.0", TokenMartKlingPlugin, true},
		{ChannelTypeKling, "kling-v3", TokenMartKlingPlugin, false},
		{ChannelTypeKling, KlingImage40Model, TokenMartKlingPlugin, true},
		{ChannelTypeKling, KlingImage40Model, KlingOfficialVideoPlugin, false},
		{ChannelTypeKling, "kling-4.0", WanOfficialVideoPlugin, false},
		{ChannelTypeKling, "kling-4.0", "", false},
		{ChannelTypeAli, "kling-4.0", TokenMartKlingPlugin, false},
		{ChannelTypeAli, "wan3.0-video", WanOfficialVideoPlugin, true},
		{ChannelTypeServiceInferenceVideo, "doubao-seedance-2-0-mini-260615-max", TokenMartSeedancePlugin, true},
		{ChannelTypeServiceInferenceVideo, "dreamina-seedance-2-0-260128-df", TokenMartSeedancePlugin, false},
		{ChannelTypeServiceInferenceVideo, "minimax-h3-lite", TokenMartMiniMaxH3Plugin, true},
		{ChannelTypeServiceInferenceVideo, "minimax-h3-lite", TokenMartSeedancePlugin, false},
		{ChannelTypeServiceInferenceVideo, "grok-imagine-video-1.5", TokenMartGrokVideoPlugin, true},
		{ChannelTypeDoubaoVideo, "doubao-seedance-2-0-mini-260615-max", TokenMartSeedancePlugin, false},
	}
	for _, test := range tests {
		if got := OfficialVideoPluginAllowed(test.channelType, test.model, test.key); got != test.want {
			t.Errorf("OfficialVideoPluginAllowed(%d, %q, %q) = %v, want %v", test.channelType, test.model, test.key, got, test.want)
		}
	}
	if !PluginServesNativeChannel(ChannelTypeOpenAI, "omni_flash_10s", OmniFlashVideoPlugin) || PluginServesNativeChannel(ChannelTypeOpenAI, "sora-2", OmniFlashVideoPlugin) {
		t.Fatal("omni-flash-video serves only the omni_flash models on OpenAI channels")
	}
	if !IsOfficialVideoPlugin(TokenMartKlingPlugin) || !IsKlingOfficialVideoPlugin(TokenMartKlingPlugin) || IsKlingOfficialVideoPlugin(WanOfficialVideoPlugin) {
		t.Fatal("tokenmart-kling must be an official Kling video plugin")
	}
}
