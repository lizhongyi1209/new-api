package controller

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// dashboardTopShares is how many entries each breakdown lists before the rest
// are summed into one "others" entry.
const dashboardTopShares = 8

type dashboardTotals struct {
	Quota               int64            `json:"quota"`
	RefundQuota         int64            `json:"refund_quota"`
	Count               int64            `json:"count"`
	PromptTokens        int64            `json:"prompt_tokens"`
	CompletionTokens    int64            `json:"completion_tokens"`
	CacheReadTokens     int64            `json:"cache_read_tokens"`
	CacheCreationTokens int64            `json:"cache_creation_tokens"`
	KindQuota           map[string]int64 `json:"kind_quota"`
}

type dashboardPoint struct {
	Ts     int64  `json:"ts"`
	Kind   string `json:"kind"`
	Quota  int64  `json:"quota"`
	Count  int64  `json:"count"`
	Tokens int64  `json:"tokens"`
}

type dashboardShare struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Count int64  `json:"count"`
	Quota int64  `json:"quota"`
	// Others is set on the entry that sums every share after the top ones.
	Others int `json:"others,omitempty"`
}

type dashboardDayModel struct {
	ModelName           string `json:"model_name"`
	Kind                string `json:"kind"`
	Count               int64  `json:"count"`
	Quota               int64  `json:"quota"`
	RefundQuota         int64  `json:"refund_quota"`
	PromptTokens        int64  `json:"prompt_tokens"`
	CompletionTokens    int64  `json:"completion_tokens"`
	CacheReadTokens     int64  `json:"cache_read_tokens"`
	CacheCreationTokens int64  `json:"cache_creation_tokens"`
}

type dashboardDay struct {
	Date        string               `json:"date"`
	ActiveUsers int                  `json:"active_users,omitempty"`
	Models      []*dashboardDayModel `json:"models"`
}

type dashboardUserRank struct {
	UserId   int    `json:"user_id"`
	Username string `json:"username"`
	Count    int64  `json:"count"`
	Quota    int64  `json:"quota"`
	TopModel string `json:"top_model"`
}

type dashboardData struct {
	Totals     *dashboardTotals             `json:"totals"`
	Previous   *dashboardTotals             `json:"previous"`
	Points     []*dashboardPoint            `json:"points"`
	Breakdowns map[string][]*dashboardShare `json:"breakdowns"`
	Days       []*dashboardDay              `json:"days"`
	// Site-wide only.
	ActiveUsers int                  `json:"active_users,omitempty"`
	NewUsers    int64                `json:"new_users,omitempty"`
	UserRank    []*dashboardUserRank `json:"user_rank,omitempty"`
}

type dashboardRange struct {
	start, end int64
	location   *time.Location
}

// parseDashboardRange reads start_timestamp, end_timestamp and tz_offset
// (minutes east of UTC) and applies the log range limit.
func parseDashboardRange(c *gin.Context) (dashboardRange, bool) {
	start, end, ok := parseFlowQuotaTimeRange(c)
	if !ok {
		return dashboardRange{}, false
	}
	if _, err := limitLogTimeRange(start, end); err != nil {
		common.ApiError(c, err)
		return dashboardRange{}, false
	}
	tzOffsetMinutes, _ := strconv.Atoi(c.Query("tz_offset"))
	if tzOffsetMinutes < -14*60 || tzOffsetMinutes > 14*60 {
		common.ApiErrorMsg(c, "invalid tz_offset")
		return dashboardRange{}, false
	}
	return dashboardRange{start: start, end: end, location: time.FixedZone("user", tzOffsetMinutes*60)}, true
}

// modelKinds caches billModelKind per model name within one request.
type modelKinds map[string]string

func (k modelKinds) of(modelName string) string {
	kind, ok := k[modelName]
	if !ok {
		kind = billModelKind(modelName)
		k[modelName] = kind
	}
	return kind
}

func newDashboardTotals() *dashboardTotals {
	return &dashboardTotals{KindQuota: map[string]int64{"text": 0, "image": 0, "video": 0}}
}

// add counts one summary row; tokens are only summed for text models, as on
// the bill.
func (t *dashboardTotals) add(row *model.QuotaData, kind string) {
	net := int64(row.Quota - row.RefundQuota)
	t.Quota += net
	t.RefundQuota += int64(row.RefundQuota)
	t.Count += int64(row.Count)
	t.KindQuota[kind] += net
	if kind == "text" {
		t.PromptTokens += row.PromptTokens
		t.CompletionTokens += row.CompletionTokens
		t.CacheReadTokens += row.CacheReadTokens
		t.CacheCreationTokens += row.CacheCreationTokens
	}
}

func dashboardTotalsOf(rows []*model.QuotaData, kinds modelKinds) *dashboardTotals {
	totals := newDashboardTotals()
	for _, row := range rows {
		totals.add(row, kinds.of(row.ModelName))
	}
	return totals
}

// topShares sorts shares by quota and folds everything after the top ones
// into a single "others" entry.
func topShares(shares map[string]*dashboardShare) []*dashboardShare {
	list := make([]*dashboardShare, 0, len(shares))
	for _, share := range shares {
		list = append(list, share)
	}
	slices.SortFunc(list, func(a, b *dashboardShare) int {
		return cmp.Or(cmp.Compare(b.Quota, a.Quota), cmp.Compare(a.Key, b.Key))
	})
	if len(list) <= dashboardTopShares {
		return list
	}
	others := &dashboardShare{Key: "__others__", Others: len(list) - dashboardTopShares}
	for _, share := range list[dashboardTopShares:] {
		others.Count += share.Count
		others.Quota += share.Quota
	}
	return append(list[:dashboardTopShares], others)
}

func addShare(shares map[string]*dashboardShare, key, name string, row *model.QuotaData) {
	share := shares[key]
	if share == nil {
		share = &dashboardShare{Key: key, Name: name}
		shares[key] = share
	}
	share.Count += int64(row.Count)
	share.Quota += int64(row.Quota - row.RefundQuota)
}

// buildDashboard turns summary rows into the dashboard; siteWide adds the
// user, channel and user-activity views, otherwise the API key view.
func buildDashboard(rows []*model.QuotaData, previous []*model.QuotaData, r dashboardRange, userId int, siteWide bool) (*dashboardData, error) {
	kinds := modelKinds{}
	data := &dashboardData{
		Totals:     newDashboardTotals(),
		Previous:   dashboardTotalsOf(previous, kinds),
		Breakdowns: map[string][]*dashboardShare{},
	}
	points := map[[2]any]*dashboardPoint{}
	days := map[string]map[string]*dashboardDayModel{}
	dayUsers := map[string]map[int]struct{}{}
	byModel, byGroup, byToken, byUser, byChannel := map[string]*dashboardShare{}, map[string]*dashboardShare{}, map[string]*dashboardShare{}, map[string]*dashboardShare{}, map[string]*dashboardShare{}
	users := map[int]*dashboardUserRank{}
	userModels := map[int]map[string]int64{}
	activeUsers := map[int]struct{}{}

	for _, row := range rows {
		kind := kinds.of(row.ModelName)
		data.Totals.add(row, kind)
		net := int64(row.Quota - row.RefundQuota)

		pointKey := [2]any{row.CreatedAt, kind}
		point := points[pointKey]
		if point == nil {
			point = &dashboardPoint{Ts: row.CreatedAt, Kind: kind}
			points[pointKey] = point
		}
		point.Quota += net
		point.Count += int64(row.Count)
		if kind == "text" {
			point.Tokens += row.PromptTokens + row.CompletionTokens
		}

		date := time.Unix(row.CreatedAt, 0).In(r.location).Format("2006-01-02")
		if days[date] == nil {
			days[date] = map[string]*dashboardDayModel{}
		}
		usage := days[date][row.ModelName]
		if usage == nil {
			usage = &dashboardDayModel{ModelName: row.ModelName, Kind: kind}
			days[date][row.ModelName] = usage
		}
		usage.Count += int64(row.Count)
		usage.Quota += net
		usage.RefundQuota += int64(row.RefundQuota)
		if kind == "text" {
			usage.PromptTokens += row.PromptTokens
			usage.CompletionTokens += row.CompletionTokens
			usage.CacheReadTokens += row.CacheReadTokens
			usage.CacheCreationTokens += row.CacheCreationTokens
		}

		addShare(byModel, row.ModelName, row.ModelName, row)
		addShare(byGroup, row.UseGroup, row.UseGroup, row)
		if !siteWide {
			addShare(byToken, strconv.Itoa(row.TokenID), "", row)
			continue
		}
		addShare(byChannel, strconv.Itoa(row.ChannelID), "", row)
		addShare(byUser, strconv.Itoa(row.UserID), row.Username, row)
		activeUsers[row.UserID] = struct{}{}
		if dayUsers[date] == nil {
			dayUsers[date] = map[int]struct{}{}
		}
		dayUsers[date][row.UserID] = struct{}{}
		rank := users[row.UserID]
		if rank == nil {
			rank = &dashboardUserRank{UserId: row.UserID, Username: row.Username}
			users[row.UserID] = rank
			userModels[row.UserID] = map[string]int64{}
		}
		rank.Count += int64(row.Count)
		rank.Quota += net
		userModels[row.UserID][row.ModelName] += net
	}

	data.Points = make([]*dashboardPoint, 0, len(points))
	for _, point := range points {
		data.Points = append(data.Points, point)
	}
	slices.SortFunc(data.Points, func(a, b *dashboardPoint) int {
		return cmp.Or(cmp.Compare(a.Ts, b.Ts), cmp.Compare(a.Kind, b.Kind))
	})

	data.Days = make([]*dashboardDay, 0, len(days))
	for date, models := range days {
		day := &dashboardDay{Date: date, ActiveUsers: len(dayUsers[date]), Models: make([]*dashboardDayModel, 0, len(models))}
		for _, usage := range models {
			day.Models = append(day.Models, usage)
		}
		slices.SortFunc(day.Models, func(a, b *dashboardDayModel) int { return cmp.Compare(b.Quota, a.Quota) })
		data.Days = append(data.Days, day)
	}
	slices.SortFunc(data.Days, func(a, b *dashboardDay) int { return cmp.Compare(b.Date, a.Date) })

	data.Breakdowns["model"] = topShares(byModel)
	data.Breakdowns["group"] = topShares(byGroup)
	if !siteWide {
		tokens := topShares(byToken)
		if err := nameTokenShares(userId, tokens); err != nil {
			return nil, err
		}
		data.Breakdowns["token"] = tokens
		return data, nil
	}

	channels := topShares(byChannel)
	if err := nameChannelShares(channels); err != nil {
		return nil, err
	}
	data.Breakdowns["channel"] = channels
	data.Breakdowns["user"] = topShares(byUser)
	data.ActiveUsers = len(activeUsers)
	newUsers, err := model.CountUsersCreatedBetween(r.start, r.end)
	if err != nil {
		return nil, err
	}
	data.NewUsers = newUsers
	ranks := make([]*dashboardUserRank, 0, len(users))
	for id, rank := range users {
		var top string
		var topQuota int64 = -1
		for name, quota := range userModels[id] {
			if quota > topQuota || (quota == topQuota && name < top) {
				top, topQuota = name, quota
			}
		}
		rank.TopModel = top
		ranks = append(ranks, rank)
	}
	slices.SortFunc(ranks, func(a, b *dashboardUserRank) int {
		return cmp.Or(cmp.Compare(b.Quota, a.Quota), cmp.Compare(a.UserId, b.UserId))
	})
	data.UserRank = ranks[:min(len(ranks), dashboardTopShares)]
	return data, nil
}

func nameTokenShares(userId int, shares []*dashboardShare) error {
	ids := make([]int, 0, len(shares))
	for _, share := range shares {
		if id, err := strconv.Atoi(share.Key); err == nil {
			ids = append(ids, id)
		}
	}
	names, err := model.GetUserTokenNames(userId, ids)
	if err != nil {
		return err
	}
	for _, share := range shares {
		if share.Others > 0 {
			continue
		}
		id, _ := strconv.Atoi(share.Key)
		share.Name = cmp.Or(names[id], "#"+share.Key)
	}
	return nil
}

func nameChannelShares(shares []*dashboardShare) error {
	ids := make([]int, 0, len(shares))
	for _, share := range shares {
		if id, err := strconv.Atoi(share.Key); err == nil {
			ids = append(ids, id)
		}
	}
	names, err := model.GetChannelNames(ids)
	if err != nil {
		return err
	}
	for _, share := range shares {
		if share.Others > 0 {
			continue
		}
		id, _ := strconv.Atoi(share.Key)
		share.Name = "#" + share.Key
		if name := names[id]; name != "" {
			share.Name += " " + name
		}
	}
	return nil
}

func respondDashboard(c *gin.Context, userId int, siteWide bool) {
	r, ok := parseDashboardRange(c)
	if !ok {
		return
	}
	rows, err := model.GetDashboardQuotaData(userId, r.start, r.end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// The previous window has the same length and ends where this one starts.
	length := r.end - r.start
	previous, err := model.GetDashboardQuotaData(userId, r.start-length-1, r.start-1)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	data, err := buildDashboard(rows, previous, r, userId, siteWide)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

// GetSelfDashboard returns the signed-in user's own dashboard.
func GetSelfDashboard(c *gin.Context) {
	respondDashboard(c, c.GetInt("id"), false)
}

// GetSiteDashboard returns the whole site's dashboard, or one user's
// (user_id) as that user sees it (administrators).
func GetSiteDashboard(c *gin.Context) {
	userId, _ := strconv.Atoi(c.Query("user_id"))
	if userId < 0 {
		common.ApiErrorMsg(c, "invalid user_id")
		return
	}
	respondDashboard(c, userId, userId == 0)
}
