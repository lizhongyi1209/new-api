package common

import (
	"time"

	"github.com/gin-gonic/gin"
)

// ResponsesTimingAudit records aggregate durations and byte counts of one
// synchronous relay request (it began with /v1/responses, hence the name and
// the "responses_timing" log key kept for older logs). It intentionally
// excludes request bodies, response bodies, URLs, credentials, and other user
// or upstream content.
type ResponsesTimingAudit struct {
	ClientRequestBytes  int64   `json:"client_request_bytes,omitempty"`
	ClientBodyReceiveMs float64 `json:"client_body_receive_ms,omitempty"`
	LocalRequestMs      float64 `json:"local_request_ms,omitempty"`

	UpstreamRequestBytes      int64   `json:"upstream_request_bytes,omitempty"`
	UpstreamTotalMs           float64 `json:"upstream_total_ms,omitempty"`
	UpstreamConnectionMs      float64 `json:"upstream_connection_ms,omitempty"`
	UpstreamDNSMs             float64 `json:"upstream_dns_ms,omitempty"`
	UpstreamConnectMs         float64 `json:"upstream_connect_ms,omitempty"`
	UpstreamTLSMs             float64 `json:"upstream_tls_ms,omitempty"`
	UpstreamRequestWriteMs    float64 `json:"upstream_request_write_ms,omitempty"`
	UpstreamWaitMs            float64 `json:"upstream_wait_ms,omitempty"`
	UpstreamResponseHeaderMs  float64 `json:"upstream_response_header_ms,omitempty"`
	UpstreamFirstEventMs      float64 `json:"upstream_first_event_ms,omitempty"`
	UpstreamResponseBytes     int64   `json:"upstream_response_bytes,omitempty"`
	UpstreamResponseReadMs    float64 `json:"upstream_response_read_ms,omitempty"`
	UpstreamAttempts          int     `json:"upstream_attempts,omitempty"`
	UpstreamTransportAttempts int     `json:"upstream_transport_attempts,omitempty"`
	UpstreamStatus            int     `json:"upstream_status,omitempty"`

	// Result storage: generated images re-hosted on R2/OSS/temporary storage
	// inside the response path. Download covers fetching an upstream URL.
	OutputBytes      int64   `json:"output_bytes,omitempty"`
	OutputDownloadMs float64 `json:"output_download_ms,omitempty"`
	// OutputDownloadAttempts counts upstream connections across downloads and
	// OutputDownloadChunks the ranges fetched in parallel; attempts exceed
	// chunks when a slow connection was replaced.
	OutputDownloadAttempts int     `json:"output_download_attempts,omitempty"`
	OutputDownloadChunks   int     `json:"output_download_chunks,omitempty"`
	OutputUploadMs         float64 `json:"output_upload_ms,omitempty"`
	OutputStorage          string  `json:"output_storage,omitempty"`

	// TotalMs runs from the first request byte the server saw to the moment
	// the consume log is written, so it includes settlement.
	TotalMs float64 `json:"total_ms,omitempty"`

	LocalResponseMs         float64 `json:"local_response_ms,omitempty"`
	DownstreamResponseBytes int64   `json:"downstream_response_bytes,omitempty"`
	DownstreamWriteMs       float64 `json:"downstream_write_ms,omitempty"`
	DownstreamTotalMs       float64 `json:"downstream_total_ms,omitempty"`
}

// RecordOutputStorage adds the time spent re-hosting one generated file.
// download, downloadAttempts and downloadChunks are zero when the upstream returned the file inline.
func (a *ResponsesTimingAudit) RecordOutputStorage(strategy string, bytes int, download time.Duration, downloadAttempts, downloadChunks int, upload time.Duration) {
	if a == nil {
		return
	}
	a.OutputStorage = strategy
	a.OutputBytes += int64(bytes)
	a.OutputDownloadMs += download.Seconds() * 1000
	a.OutputDownloadAttempts += downloadAttempts
	a.OutputDownloadChunks += downloadChunks
	a.OutputUploadMs += upload.Seconds() * 1000
}

const responsesTimingContextKey = "responses_timing_audit"

// AttachResponsesTiming makes the request's timing audit reachable from code
// that only holds the gin context, such as the image storage rewriters.
func AttachResponsesTiming(c *gin.Context, audit *ResponsesTimingAudit) {
	if c == nil || audit == nil {
		return
	}
	c.Set(responsesTimingContextKey, audit)
}

// RecordOutputStorageTiming adds one re-hosted file to the request's timing
// audit, if the request has one.
func RecordOutputStorageTiming(c *gin.Context, strategy string, bytes int, download time.Duration, downloadAttempts, downloadChunks int, upload time.Duration) {
	if c == nil {
		return
	}
	value, ok := c.Get(responsesTimingContextKey)
	if !ok {
		return
	}
	audit, _ := value.(*ResponsesTimingAudit)
	audit.RecordOutputStorage(strategy, bytes, download, downloadAttempts, downloadChunks, upload)
}
