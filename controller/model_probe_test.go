package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validModelProbeRequest() modelProbeRequest {
	channel := 533
	return modelProbeRequest{
		Name:            "Pelican",
		Prompt:          "Draw a pelican riding a bicycle as SVG.",
		Targets:         []model.ModelProbeTarget{{Model: "gpt-6.3-astra", ChannelId: &channel, ReasoningEffort: "high"}},
		IntervalMinutes: 60,
		WindowStart:     "08:00",
		WindowEnd:       "00:00",
		Concurrency:     4,
		TimeoutSeconds:  600,
		MaxRetries:      1,
		RetentionDays:   7,
	}
}

func TestApplyModelProbeRequestStoresTargetsWithIds(t *testing.T) {
	probe := &model.ModelProbe{}
	require.NoError(t, applyModelProbeRequest(probe, validModelProbeRequest()))

	targets, err := probe.GetTargets()
	require.NoError(t, err)
	require.Len(t, targets, 1)
	assert.NotEmpty(t, targets[0].Id)
	assert.Equal(t, 533, *targets[0].ChannelId)
	assert.Equal(t, "high", targets[0].ReasoningEffort)
}

func TestApplyModelProbeRequestRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name   string
		modify func(request *modelProbeRequest)
	}{
		{name: "unknown reasoning effort", modify: func(request *modelProbeRequest) { request.Targets[0].ReasoningEffort = "extreme" }},
		{name: "no targets", modify: func(request *modelProbeRequest) { request.Targets = nil }},
		{name: "malformed start time", modify: func(request *modelProbeRequest) { request.WindowStart = "8am" }},
		{name: "interval below ten minutes", modify: func(request *modelProbeRequest) { request.IntervalMinutes = 5 }},
		{name: "timeout above thirty minutes", modify: func(request *modelProbeRequest) { request.TimeoutSeconds = 3600 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := validModelProbeRequest()
			tc.modify(&request)
			assert.Error(t, applyModelProbeRequest(&model.ModelProbe{}, request))
		})
	}
}
