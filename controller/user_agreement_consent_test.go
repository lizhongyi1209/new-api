package controller

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func requireUserAgreement(t *testing.T, version string) {
	t.Helper()
	legal := system_setting.GetLegalSettings()
	original := *legal
	legal.UserAgreement = "# Terms"
	legal.UserAgreementVersion = version
	t.Cleanup(func() { *legal = original })
}

func TestRegisterRequiresTheCurrentUserAgreementVersion(t *testing.T) {
	setupRegisterControllerTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.UserAgreementConsent{}))
	requireUserAgreement(t, "v2")
	inviter := model.User{Username: "inviter", AffCode: "joinme", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	require.NoError(t, model.DB.Create(&inviter).Error)

	for _, test := range []struct {
		name, agreement string
	}{
		{"no consent", ``},
		{"not accepted", `,"agreement_accepted":false,"agreement_version":"v2"`},
		{"outdated version", `,"agreement_accepted":true,"agreement_version":"v1"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := performRegisterRequest(t, `{"username":"new-user","password":"Cedar-harbor-2026!","aff_code":"joinme"`+test.agreement+`}`)
			assert.False(t, response.Success)
			assert.Equal(t, "Please read and agree to the latest user agreement first", response.Message)
			var count int64
			require.NoError(t, model.DB.Model(&model.User{}).Where("username = ?", "new-user").Count(&count).Error)
			assert.Zero(t, count)
		})
	}

	response := performRegisterRequest(t, `{"username":"new-user","password":"Cedar-harbor-2026!","aff_code":"joinme","agreement_accepted":true,"agreement_version":"v2"}`)
	require.True(t, response.Success, response.Message)
	var registered model.User
	require.NoError(t, model.DB.Where("username = ?", "new-user").First(&registered).Error)
	consent, err := model.GetLatestUserAgreementConsent(registered.Id)
	require.NoError(t, err)
	require.NotNil(t, consent)
	assert.Equal(t, "v2", consent.Version)
	assert.Equal(t, model.UserAgreementSourcePassword, consent.Source)
	assert.NotZero(t, consent.CreatedAt)
}

func TestOAuthRegistrationRequiresUserAgreementConsent(t *testing.T) {
	setupRegisterControllerTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.UserAgreementConsent{}))
	requireUserAgreement(t, "v2")
	inviter := model.User{Username: "inviter", AffCode: "joinme", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	require.NoError(t, model.DB.Create(&inviter).Error)
	provider := &oauth.GitHubProvider{}
	identity := &oauth.OAuthUser{ProviderUserID: "consent-test", Username: "consent-user"}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("GET", "/api/oauth/github", nil)

	// A sign-in without consent (the sign-in page) must not create an account.
	_, _, err := findOrCreateOAuthUser(ctx, provider, identity, &oauth.OAuthToken{}, "joinme", "")
	require.ErrorIs(t, err, errUserAgreementRequired)
	_, _, err = findOrCreateOAuthUser(ctx, provider, identity, &oauth.OAuthToken{}, "joinme", "v1")
	require.ErrorIs(t, err, errUserAgreementRequired)
	var count int64
	require.NoError(t, model.DB.Model(&model.User{}).Where("github_id = ?", identity.ProviderUserID).Count(&count).Error)
	assert.Zero(t, count)

	created, _, err := findOrCreateOAuthUser(ctx, provider, identity, &oauth.OAuthToken{}, "joinme", "v2")
	require.NoError(t, err)
	consent, err := model.GetLatestUserAgreementConsent(created.Id)
	require.NoError(t, err)
	require.NotNil(t, consent)
	assert.Equal(t, "v2", consent.Version)
	assert.Equal(t, "oauth:GitHub", consent.Source)

	// An existing account signs in without consent.
	existing, _, err := findOrCreateOAuthUser(ctx, provider, identity, &oauth.OAuthToken{}, "", "")
	require.NoError(t, err)
	assert.Equal(t, created.Id, existing.Id)
}
