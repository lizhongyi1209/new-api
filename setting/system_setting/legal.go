package system_setting

import (
	"strings"

	"github.com/QuantumNous/new-api/setting/config"
)

// DefaultUserAgreementVersion is the agreement version new sign-ups accept
// until an administrator publishes another one.
const DefaultUserAgreementVersion = "2026-12-16"

type LegalSettings struct {
	UserAgreement string `json:"user_agreement"`
	PrivacyPolicy string `json:"privacy_policy"`
	// UserAgreementVersion is the version a new account must accept; change it
	// whenever the agreement text changes materially.
	UserAgreementVersion string `json:"user_agreement_version"`
	// UserAgreementDraft marks the agreement as an unreviewed draft on the
	// sign-up pages.
	UserAgreementDraft bool `json:"user_agreement_draft"`
	// SourceCodeURL is the public repository of this site's modified source
	// (AGPLv3). The sign-in footer hides the link while it is empty.
	SourceCodeURL string `json:"source_code_url"`
}

var defaultLegalSettings = LegalSettings{
	UserAgreement:        "",
	PrivacyPolicy:        "",
	UserAgreementVersion: DefaultUserAgreementVersion,
}

func init() {
	config.GlobalConfig.Register("legal", &defaultLegalSettings)
}

func GetLegalSettings() *LegalSettings {
	return &defaultLegalSettings
}

// UserAgreementRequired reports whether new accounts must accept the user
// agreement: only while one is configured.
func (s *LegalSettings) UserAgreementRequired() bool {
	return strings.TrimSpace(s.UserAgreement) != ""
}

// CurrentUserAgreementVersion returns the version new accounts must accept.
func (s *LegalSettings) CurrentUserAgreementVersion() string {
	version := strings.TrimSpace(s.UserAgreementVersion)
	if version == "" {
		return DefaultUserAgreementVersion
	}
	return version
}

// AcceptsUserAgreement reports whether a sign-up that names the given
// version satisfies the agreement requirement.
func (s *LegalSettings) AcceptsUserAgreement(accepted bool, version string) bool {
	if !s.UserAgreementRequired() {
		return true
	}
	return accepted && strings.TrimSpace(version) == s.CurrentUserAgreementVersion()
}
