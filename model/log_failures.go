package model

// failureLogLimit bounds how many failure and refund logs one dashboard
// request reads.
const failureLogLimit = 100000

// GetFailureLogs lists error and refund logs in a time range, for one user or
// every user when userId is 0, newest first.
func GetFailureLogs(userId int, startTs, endTs int64) ([]*Log, error) {
	var logs []*Log
	query := LOG_DB.Model(&Log{}).
		Select("id, user_id, created_at, type, content, username, token_name, model_name, quota, channel_id, token_id, other").
		Where("created_at >= ? AND created_at <= ? AND type IN ?", startTs, endTs, []int{LogTypeError, LogTypeRefund})
	if userId > 0 {
		query = query.Where("user_id = ?", userId)
	}
	err := query.Order("id desc").Limit(failureLogLimit).Find(&logs).Error
	return logs, err
}

// SumRefundQuota totals the refund logs in a time range, for one user or every
// user when userId is 0.
func SumRefundQuota(userId int, startTs, endTs int64) (int64, error) {
	var total int64
	query := LOG_DB.Model(&Log{}).Select("COALESCE(SUM(quota), 0)").
		Where("created_at >= ? AND created_at <= ? AND type = ?", startTs, endTs, LogTypeRefund)
	if userId > 0 {
		query = query.Where("user_id = ?", userId)
	}
	err := query.Scan(&total).Error
	return total, err
}
