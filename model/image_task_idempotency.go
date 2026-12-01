package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ImageTaskIdempotencyTTLSeconds is how long an Idempotency-Key on
// POST /v2/images keeps returning the task it created.
const ImageTaskIdempotencyTTLSeconds int64 = 24 * 60 * 60

// ImageTaskIdempotency binds a user's Idempotency-Key to the image task its
// first request created. TaskID is empty while that request is in flight.
type ImageTaskIdempotency struct {
	Id          int64  `json:"id"`
	UserId      int    `json:"user_id" gorm:"uniqueIndex:idx_image_task_idempotency_user_key"`
	IdemKey     string `json:"idem_key" gorm:"type:varchar(128);uniqueIndex:idx_image_task_idempotency_user_key"`
	RequestHash string `json:"request_hash" gorm:"type:varchar(64)"`
	TaskID      string `json:"task_id" gorm:"type:varchar(191)"`
	CreatedAt   int64  `json:"created_at" gorm:"bigint;index"`
}

// ReserveImageTaskIdempotencyKey records key for the user unless a live
// record exists. It returns the record and whether this call created it; a
// concurrent request that loses the insert gets the winner's record.
func ReserveImageTaskIdempotencyKey(userID int, key, requestHash string) (*ImageTaskIdempotency, bool, error) {
	now := common.GetTimestamp()
	existing, err := findImageTaskIdempotency(userID, key)
	if err != nil {
		return nil, false, err
	}
	if existing != nil {
		if now-existing.CreatedAt < ImageTaskIdempotencyTTLSeconds {
			return existing, false, nil
		}
		// An expired record no longer binds the key.
		if err := DB.Delete(&ImageTaskIdempotency{}, existing.Id).Error; err != nil {
			return nil, false, err
		}
	}
	record := &ImageTaskIdempotency{UserId: userID, IdemKey: key, RequestHash: requestHash, CreatedAt: now}
	if err := DB.Create(record).Error; err != nil {
		winner, findErr := findImageTaskIdempotency(userID, key)
		if findErr != nil || winner == nil {
			return nil, false, err
		}
		return winner, false, nil
	}
	return record, true, nil
}

func findImageTaskIdempotency(userID int, key string) (*ImageTaskIdempotency, error) {
	var record ImageTaskIdempotency
	err := DB.Where("user_id = ? AND idem_key = ?", userID, key).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &record, nil
}

// BindImageTaskIdempotencyKey stores the task a reserved key created.
func BindImageTaskIdempotencyKey(id int64, taskID string) error {
	return DB.Model(&ImageTaskIdempotency{}).Where("id = ?", id).Update("task_id", taskID).Error
}

// ReleaseImageTaskIdempotencyKey frees a reserved key whose request was
// rejected, so the client can send it again.
func ReleaseImageTaskIdempotencyKey(id int64) error {
	return DB.Delete(&ImageTaskIdempotency{}, id).Error
}

// DeleteExpiredImageTaskIdempotencyKeys removes records older than the TTL.
func DeleteExpiredImageTaskIdempotencyKeys(now int64) error {
	return DB.Where("created_at < ?", now-ImageTaskIdempotencyTTLSeconds).Delete(&ImageTaskIdempotency{}).Error
}
