package model

import (
	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// Sources of a user agreement consent.
const (
	UserAgreementSourcePassword = "password"
	UserAgreementSourceWeChat   = "wechat"
	UserAgreementSourceOAuth    = "oauth"
)

// UserAgreementConsent records that a user accepted one version of the user
// agreement. A re-consent after a new version adds another row, so the latest
// row per user is the version that user currently accepts.
type UserAgreementConsent struct {
	Id        int    `json:"id"`
	UserId    int    `json:"user_id" gorm:"not null;index"`
	Version   string `json:"version" gorm:"type:varchar(64);not null"`
	Source    string `json:"source" gorm:"type:varchar(64);not null;default:''"`
	Ip        string `json:"ip" gorm:"type:varchar(64);not null;default:''"`
	CreatedAt int64  `json:"created_at" gorm:"bigint;index"`
}

func (UserAgreementConsent) TableName() string {
	return "user_agreement_consents"
}

// RecordUserAgreementConsent stores one consent; tx may be nil to use the
// main database.
func RecordUserAgreementConsent(tx *gorm.DB, userId int, version string, source string, ip string) error {
	if tx == nil {
		tx = DB
	}
	if len(ip) > 64 {
		ip = ip[:64]
	}
	return tx.Create(&UserAgreementConsent{
		UserId:    userId,
		Version:   version,
		Source:    source,
		Ip:        ip,
		CreatedAt: common.GetTimestamp(),
	}).Error
}

// GetLatestUserAgreementConsent returns the user's most recent consent, or
// nil when the user never accepted one (accounts created before consents were
// recorded). Re-consent after a new version builds on this.
func GetLatestUserAgreementConsent(userId int) (*UserAgreementConsent, error) {
	var consents []UserAgreementConsent
	err := DB.Where("user_id = ?", userId).Order("id desc").Limit(1).Find(&consents).Error
	if err != nil || len(consents) == 0 {
		return nil, err
	}
	return &consents[0], nil
}
