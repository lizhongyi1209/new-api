package controller

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAddTokenOutputStorageDefaultsToGlobalAcceleration(t *testing.T) {
	tests := []struct {
		name     string
		value    any
		include  bool
		expected string
	}{
		{name: "omitted defaults to global acceleration", expected: "r2"},
		{name: "follow the channel", include: true, value: "channel", expected: "channel"},
		{name: "domestic acceleration", include: true, value: "oss", expected: "oss"},
		{name: "passthrough", include: true, value: "passthrough", expected: "passthrough"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			configureTokenAutoGroupsTest(t, "5", `["default","vip"]`)
			user := setupTokenAutoGroupsControllerTest(t)
			request := baseAutoTokenRequest("storage-" + test.expected)
			if test.include {
				request["output_storage"] = test.value
			}
			ctx, recorder := newTokenAutoGroupsAuthenticatedContext(t, http.MethodPost, "/api/token/", request, user.Id)
			AddToken(ctx)
			response := decodeAPIResponse(t, recorder)
			require.True(t, response.Success, response.Message)

			var token model.Token
			require.NoError(t, model.DB.Where("name = ?", request["name"]).First(&token).Error)
			assert.Equal(t, test.expected, token.OutputStorage)
		})
	}
}

func TestTokenOutputStorageRejectsUnknownValues(t *testing.T) {
	configureTokenAutoGroupsTest(t, "5", `["default","vip"]`)
	user := setupTokenAutoGroupsControllerTest(t)
	request := baseAutoTokenRequest("storage-invalid")
	request["output_storage"] = "local_temp"
	ctx, recorder := newTokenAutoGroupsAuthenticatedContext(t, http.MethodPost, "/api/token/", request, user.Id)
	AddToken(ctx)
	response := decodeAPIResponse(t, recorder)
	assert.False(t, response.Success)
	var count int64
	require.NoError(t, model.DB.Model(&model.Token{}).Where("name = ?", "storage-invalid").Count(&count).Error)
	assert.Zero(t, count)
}

func TestUpdateTokenKeepsOutputStorageWhenOmitted(t *testing.T) {
	tests := []struct {
		name     string
		value    any
		include  bool
		expected string
	}{
		// An existing token without a choice keeps following the channel.
		{name: "omitted keeps the stored value", expected: ""},
		{name: "explicit choice is saved", include: true, value: "oss", expected: "oss"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			configureTokenAutoGroupsTest(t, "5", `["default","vip"]`)
			user := setupTokenAutoGroupsControllerTest(t)
			token := seedToken(t, model.DB, user.Id, "storage-update", "storage-update-key")

			request := baseAutoTokenRequest("storage-update")
			request["id"] = token.Id
			request["status"] = common.TokenStatusEnabled
			if test.include {
				request["output_storage"] = test.value
			}
			ctx, recorder := newTokenAutoGroupsAuthenticatedContext(t, http.MethodPut, "/api/token/", request, user.Id)
			UpdateToken(ctx)
			response := decodeAPIResponse(t, recorder)
			require.True(t, response.Success, response.Message)

			var updated model.Token
			require.NoError(t, model.DB.First(&updated, token.Id).Error)
			assert.Equal(t, test.expected, updated.OutputStorage)
		})
	}
}
