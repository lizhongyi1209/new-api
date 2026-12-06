package service

import (
	"bytes"
	"context"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cachex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/gin-gonic/gin"
	"github.com/samber/hot"
)

// File download relay.
//
// Chat models create files with code execution: Claude's code_execution tool
// stores them in the Anthropic Files API, OpenAI's code_interpreter in a
// container. Such a file exists only in the upstream account that ran the
// tool, so a download must use the channel (and key) that produced it. The
// relay records file/container id -> channel when the response passes
// through, and falls back to probing the token's channels when the record is
// missing (expired, or created before this relay existed).

type FileRelayKind string

const (
	// FileRelayKindAnthropicFile is a file id of the Anthropic Files API.
	FileRelayKindAnthropicFile FileRelayKind = "anthropic_file"
	// FileRelayKindOpenAIContainer is an OpenAI code_interpreter container id.
	FileRelayKindOpenAIContainer FileRelayKind = "openai_container"
)

const (
	fileRelayAffinityNamespace = "file_relay_affinity:v1"
	fileRelayAffinityTTL       = 48 * time.Hour
	fileRelayAffinityCapacity  = 200_000
	// FileRelayMaxProbe bounds how many channel keys a download without a
	// recorded channel tries.
	FileRelayMaxProbe = 8
	// fileRelayHeaderTimeout bounds the wait for upstream response headers of
	// one attempt; the body then streams for as long as the client reads.
	fileRelayHeaderTimeout = 30 * time.Second
	// FileRelayModelHeader optionally names the model that created the file;
	// it narrows the probe and is never sent upstream.
	FileRelayModelHeader = "x-o1key-model"
)

type fileRelayAffinity struct {
	ChannelID int `json:"c"`
	KeyIndex  int `json:"k"`
	UserID    int `json:"u"`
}

var (
	fileRelayAffinityCacheOnce sync.Once
	fileRelayAffinityCache     *cachex.HybridCache[fileRelayAffinity]
)

func getFileRelayAffinityCache() *cachex.HybridCache[fileRelayAffinity] {
	fileRelayAffinityCacheOnce.Do(func() {
		fileRelayAffinityCache = cachex.NewHybridCache[fileRelayAffinity](cachex.HybridCacheConfig[fileRelayAffinity]{
			Namespace: cachex.Namespace(fileRelayAffinityNamespace),
			Redis:     common.RDB,
			RedisEnabled: func() bool {
				return common.RedisEnabled && common.RDB != nil
			},
			RedisCodec: cachex.JSONCodec[fileRelayAffinity]{},
			Memory: func() *hot.HotCache[string, fileRelayAffinity] {
				return hot.NewHotCache[string, fileRelayAffinity](hot.LRU, fileRelayAffinityCapacity).
					WithTTL(fileRelayAffinityTTL).
					WithJanitor().
					Build()
			},
		})
	})
	return fileRelayAffinityCache
}

func fileRelayAffinityKey(kind FileRelayKind, id string) string {
	return string(kind) + ":" + id
}

// RecordFileRelayAffinity remembers which channel key created a file or
// container, and for which user.
func RecordFileRelayAffinity(kind FileRelayKind, id string, channelID int, keyIndex int, userID int) {
	if id == "" || channelID <= 0 || !ValidFileRelayID(id) {
		return
	}
	err := getFileRelayAffinityCache().SetWithTTL(fileRelayAffinityKey(kind, id), fileRelayAffinity{
		ChannelID: channelID,
		KeyIndex:  keyIndex,
		UserID:    userID,
	}, fileRelayAffinityTTL)
	if err != nil {
		common.SysLog(common.LogText("file relay: record affinity failed: %v", err))
	}
}

func lookupFileRelayAffinity(kind FileRelayKind, id string) (fileRelayAffinity, bool) {
	value, found, err := getFileRelayAffinityCache().Get(fileRelayAffinityKey(kind, id))
	if err != nil || !found {
		return fileRelayAffinity{}, false
	}
	return value, true
}

// FileRelayAffinityChannel returns the channel recorded for a file or
// container id.
func FileRelayAffinityChannel(kind FileRelayKind, id string) (int, bool) {
	affinity, ok := lookupFileRelayAffinity(kind, id)
	return affinity.ChannelID, ok
}

func recordFileRelayAffinityFromInfo(info *relaycommon.RelayInfo, kind FileRelayKind, id string) {
	if info == nil || info.ChannelMeta == nil {
		return
	}
	keyIndex := 0
	if info.ChannelIsMultiKey {
		keyIndex = info.ChannelMultiKeyIndex
	}
	RecordFileRelayAffinity(kind, id, info.ChannelId, keyIndex, info.UserId)
}

// ObserveClaudeCodeExecutionFiles records the file ids that one Claude
// content block carries when it is a code execution tool result
// (bash_code_execution_tool_result, text_editor_code_execution_tool_result,
// code_execution_tool_result).
func ObserveClaudeCodeExecutionFiles(info *relaycommon.RelayInfo, blockType string, content any) {
	if !strings.HasSuffix(blockType, "code_execution_tool_result") || content == nil {
		return
	}
	for _, id := range collectFileIDs(content, nil, 0) {
		recordFileRelayAffinityFromInfo(info, FileRelayKindAnthropicFile, id)
	}
}

func collectFileIDs(value any, ids []string, depth int) []string {
	if depth > 8 {
		return ids
	}
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if key == "file_id" {
				if id, ok := item.(string); ok && id != "" {
					ids = append(ids, id)
				}
				continue
			}
			ids = collectFileIDs(item, ids, depth+1)
		}
	case []any:
		for _, item := range v {
			ids = collectFileIDs(item, ids, depth+1)
		}
	}
	return ids
}

var containerIDPattern = regexp.MustCompile(`"container_id"\s*:\s*"([A-Za-z0-9_\-]{1,200})"`)

// ObserveOpenAIContainerIDs records the code_interpreter container ids in a
// Responses payload (a whole response or one stream event):
// code_interpreter_call items and container_file_citation annotations.
func ObserveOpenAIContainerIDs(info *relaycommon.RelayInfo, payload []byte) {
	if !bytes.Contains(payload, []byte(`"container_id"`)) {
		return
	}
	seen := make(map[string]struct{})
	for _, match := range containerIDPattern.FindAllSubmatch(payload, -1) {
		id := string(match[1])
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		recordFileRelayAffinityFromInfo(info, FileRelayKindOpenAIContainer, id)
	}
}

var fileRelayIDPattern = regexp.MustCompile(`^[A-Za-z0-9_\-]{1,200}$`)

// ValidFileRelayID accepts upstream file and container ids and rejects
// anything that could change the upstream path.
func ValidFileRelayID(id string) bool {
	return fileRelayIDPattern.MatchString(id)
}

// FileRelayRequest describes one download.
type FileRelayRequest struct {
	Kind FileRelayKind
	// AffinityID is the id the channel record is kept under: the file id or
	// the container id.
	AffinityID string
	// UpstreamPath is appended to the channel base URL, e.g. /v1/files/x/content.
	UpstreamPath string
	// Model optionally narrows the probe to channels serving that model.
	Model string
}

type fileRelayCandidate struct {
	channel  *model.Channel
	key      string
	keyIndex int
}

func fileRelayChannelTypeMatches(kind FileRelayKind, channelType int) bool {
	switch kind {
	case FileRelayKindAnthropicFile:
		return channelType == constant.ChannelTypeAnthropic
	case FileRelayKindOpenAIContainer:
		return channelType == constant.ChannelTypeOpenAI
	}
	return false
}

func fileRelayChannelKey(channel *model.Channel, keyIndex int) (string, bool) {
	if !channel.ChannelInfo.IsMultiKey {
		return channel.Key, channel.Key != ""
	}
	keys := channel.GetKeys()
	if keyIndex < 0 || keyIndex >= len(keys) {
		return "", false
	}
	return keys[keyIndex], keys[keyIndex] != ""
}

func fileRelayEnabledKeyIndexes(channel *model.Channel) []int {
	if !channel.ChannelInfo.IsMultiKey {
		return []int{0}
	}
	keys := channel.GetKeys()
	indexes := make([]int, 0, len(keys))
	for i := range keys {
		if status, ok := channel.ChannelInfo.MultiKeyStatusList[i]; ok && status != common.ChannelStatusEnabled {
			continue
		}
		indexes = append(indexes, i)
	}
	return indexes
}

// fileRelayGroups lists the groups the token may use, in order.
func fileRelayGroups(c *gin.Context) []string {
	usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	if usingGroup == "auto" {
		return GetRequestAutoGroups(c, common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	}
	if usingGroup == "" {
		return nil
	}
	return []string{usingGroup}
}

// fileRelayChannelLookup and fileRelayChannelIds are swapped in tests.
var (
	fileRelayChannelLookup = model.CacheGetChannel
	fileRelayChannelIds    = model.GetEnabledChannelIdsForGroup
)

// resolveFileRelayCandidates returns the channel keys to try. A recorded
// channel is the only candidate; a record that belongs to another user hides
// the file entirely.
func resolveFileRelayCandidates(c *gin.Context, req FileRelayRequest) []fileRelayCandidate {
	userID := c.GetInt("id")
	if affinity, ok := lookupFileRelayAffinity(req.Kind, req.AffinityID); ok {
		if affinity.UserID != 0 && affinity.UserID != userID {
			return nil
		}
		channel, err := fileRelayChannelLookup(affinity.ChannelID)
		if err == nil && channel != nil && channel.Status == common.ChannelStatusEnabled && fileRelayChannelTypeMatches(req.Kind, channel.Type) {
			if key, ok := fileRelayChannelKey(channel, affinity.KeyIndex); ok {
				return []fileRelayCandidate{{channel: channel, key: key, keyIndex: affinity.KeyIndex}}
			}
		}
	}

	candidates := make([]fileRelayCandidate, 0, FileRelayMaxProbe)
	seen := make(map[int]struct{})
	for _, group := range fileRelayGroups(c) {
		for _, channelID := range fileRelayChannelIds(group, req.Model) {
			if _, ok := seen[channelID]; ok {
				continue
			}
			seen[channelID] = struct{}{}
			channel, err := fileRelayChannelLookup(channelID)
			if err != nil || channel == nil || channel.Status != common.ChannelStatusEnabled || !fileRelayChannelTypeMatches(req.Kind, channel.Type) {
				continue
			}
			for _, index := range fileRelayEnabledKeyIndexes(channel) {
				key, ok := fileRelayChannelKey(channel, index)
				if !ok {
					continue
				}
				candidates = append(candidates, fileRelayCandidate{channel: channel, key: key, keyIndex: index})
				if len(candidates) >= FileRelayMaxProbe {
					return candidates
				}
			}
		}
	}
	return candidates
}

func fileRelayBaseURL(channel *model.Channel) string {
	base := channel.GetBaseURL()
	if base == "" {
		base = constant.GetChannelBaseURL(channel.Type)
	}
	return strings.TrimRight(base, "/")
}

func buildFileRelayUpstreamRequest(ctx context.Context, c *gin.Context, kind FileRelayKind, candidate fileRelayCandidate, path string) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, fileRelayBaseURL(candidate.channel)+path, nil)
	if err != nil {
		return nil, err
	}
	switch kind {
	case FileRelayKindAnthropicFile:
		request.Header.Set("x-api-key", candidate.key)
		version := c.Request.Header.Get("anthropic-version")
		if version == "" {
			version = "2023-06-01"
		}
		request.Header.Set("anthropic-version", version)
		// The Files API began as a beta; the header is accepted after GA and
		// keeps beta-only upstreams working.
		beta := strings.Join(c.Request.Header.Values("anthropic-beta"), ",")
		if beta == "" {
			beta = "files-api-2025-04-14"
		}
		request.Header.Set("anthropic-beta", beta)
	case FileRelayKindOpenAIContainer:
		request.Header.Set("Authorization", "Bearer "+candidate.key)
	}
	return request, nil
}

func fileRelayHTTPClient(channel *model.Channel) (*http.Client, error) {
	setting := channel.GetSetting()
	return GetHttpClientWithProxySettings(setting.Proxy, setting)
}

// FileRelayResult is a successful upstream response; the caller streams
// Body and must close it.
type FileRelayResult struct {
	Response *http.Response
	cancel   context.CancelFunc
}

func (r *FileRelayResult) Close() {
	if r == nil {
		return
	}
	if r.Response != nil && r.Response.Body != nil {
		_ = r.Response.Body.Close()
	}
	if r.cancel != nil {
		r.cancel()
	}
}

// FileRelayError is a failed download; Status is 404 when no channel had the
// file, 502 when an upstream failed otherwise. It never carries upstream
// URLs, keys or bodies.
type FileRelayError struct {
	Status  int
	Message string
}

// fileRelayClient is swapped in tests.
var fileRelayClient = fileRelayHTTPClient

// RelayFileDownload fetches the file from the channel that created it, or
// probes the token's channels when no record exists.
func RelayFileDownload(c *gin.Context, req FileRelayRequest) (*FileRelayResult, *FileRelayError) {
	candidates := resolveFileRelayCandidates(c, req)
	upstreamFailure := 0
	for _, candidate := range candidates {
		client, err := fileRelayClient(candidate.channel)
		if err != nil {
			upstreamFailure = http.StatusBadGateway
			continue
		}
		ctx, cancel := context.WithCancel(c.Request.Context())
		request, err := buildFileRelayUpstreamRequest(ctx, c, req.Kind, candidate, req.UpstreamPath)
		if err != nil {
			cancel()
			upstreamFailure = http.StatusBadGateway
			continue
		}
		timer := time.AfterFunc(fileRelayHeaderTimeout, cancel)
		response, err := client.Do(request)
		timer.Stop()
		if err != nil {
			cancel()
			upstreamFailure = http.StatusBadGateway
			common.SysLog(common.LogText("file relay: channel #%d request failed: %v", candidate.channel.Id, err))
			continue
		}
		if response.StatusCode >= 200 && response.StatusCode < 300 {
			RecordFileRelayAffinity(req.Kind, req.AffinityID, candidate.channel.Id, candidate.keyIndex, c.GetInt("id"))
			return &FileRelayResult{Response: response, cancel: cancel}, nil
		}
		CloseResponseBodyGracefully(response)
		cancel()
		switch response.StatusCode {
		case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden:
			// Not this account's file (or this key cannot see it).
		default:
			upstreamFailure = response.StatusCode
			common.SysLog(common.LogText("file relay: channel #%d returned status %d", candidate.channel.Id, response.StatusCode))
		}
	}
	if upstreamFailure != 0 {
		status := http.StatusBadGateway
		if upstreamFailure == http.StatusTooManyRequests {
			status = http.StatusTooManyRequests
		}
		return nil, &FileRelayError{Status: status, Message: "the upstream file service failed; try again later"}
	}
	return nil, &FileRelayError{Status: http.StatusNotFound, Message: "file not found"}
}
