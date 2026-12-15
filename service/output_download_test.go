package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testOutputPolicy = OutputDownloadPolicy{
	MaxAttempts:       3,
	MinBytesPerSecond: 64 * 1024,
	LowSpeedWindow:    300 * time.Millisecond,
	HeaderTimeout:     300 * time.Millisecond,
	ParallelChunks:    4,
	ParallelMinBytes:  1024,
}

type recordedOutputRequest struct {
	rangeHeader string
	remoteAddr  string
	close       bool
}

// outputServer serves payload and records every request. handle may take over
// a request (return true) to simulate a stalled or broken upstream; untaken
// requests get http.ServeContent, which honours Range like object storage.
type outputServer struct {
	payload []byte
	handle  func(w http.ResponseWriter, r *http.Request, seen int) bool

	mu       sync.Mutex
	requests []recordedOutputRequest
	byRange  map[string]int
}

func newOutputServer(t *testing.T, payload []byte, handle func(w http.ResponseWriter, r *http.Request, seen int) bool) (*outputServer, string) {
	t.Helper()
	server := &outputServer{payload: payload, handle: handle, byRange: map[string]int{}}
	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)
	return server, ts.URL
}

func (s *outputServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, recordedOutputRequest{rangeHeader: r.Header.Get("Range"), remoteAddr: r.RemoteAddr, close: r.Close})
	s.byRange[r.Header.Get("Range")]++
	seen := s.byRange[r.Header.Get("Range")]
	s.mu.Unlock()
	if s.handle != nil && s.handle(w, r, seen) {
		return
	}
	w.Header().Set("Content-Type", "image/png")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(s.payload))
}

func (s *outputServer) recorded() []recordedOutputRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedOutputRequest(nil), s.requests...)
}

func (s *outputServer) ranges() []string {
	var ranges []string
	for _, request := range s.recorded() {
		ranges = append(ranges, request.rangeHeader)
	}
	return ranges
}

func testOutputPayload() []byte {
	return bytes.Repeat([]byte("0123456789abcdef"), 4096) // 64 KiB
}

// sendThenStall answers with the first n bytes of body and then holds the
// connection open without sending more, like a collapsed TCP flow.
func sendThenStall(w http.ResponseWriter, r *http.Request, status int, header map[string]string, body []byte, n int) {
	for name, value := range header {
		w.Header().Set(name, value)
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body[:n])
	w.(http.Flusher).Flush()
	<-r.Context().Done()
}

type outputResult struct {
	status        int
	contentLength int64
	body          []byte
	stats         *OutputDownloadStats
}

func fetchOutput(t *testing.T, url string, policy OutputDownloadPolicy) (outputResult, error) {
	t.Helper()
	response, stats, err := DownloadOutput(context.Background(), http.DefaultClient, policy, func(ctx context.Context) (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	})
	if err != nil {
		return outputResult{stats: stats}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	return outputResult{status: response.StatusCode, contentLength: response.ContentLength, body: body, stats: stats}, err
}

func distinctAddrs(requests []recordedOutputRequest) int {
	addrs := map[string]bool{}
	for _, request := range requests {
		addrs[request.remoteAddr] = true
	}
	return len(addrs)
}

func TestDownloadOutputFetchesRangesInParallelOnSeparateConnections(t *testing.T) {
	payload := testOutputPayload()
	server, url := newOutputServer(t, payload, nil)

	result, err := fetchOutput(t, url, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, payload, result.body)
	assert.Equal(t, http.StatusOK, result.status)
	assert.Equal(t, int64(len(payload)), result.contentLength)
	assert.Equal(t, 4, result.stats.Chunks())
	assert.Equal(t, 4, result.stats.Attempts())

	assert.ElementsMatch(t, []string{"bytes=0-", "bytes=16384-32767", "bytes=32768-49151", "bytes=49152-65535"}, server.ranges())
	requests := server.recorded()
	assert.Equal(t, len(requests), distinctAddrs(requests))
	for _, request := range requests {
		assert.True(t, request.close)
	}
}

func TestDownloadOutputRefetchesOnlyTheStalledRange(t *testing.T) {
	payload := testOutputPayload()
	server, url := newOutputServer(t, payload, func(w http.ResponseWriter, r *http.Request, seen int) bool {
		if r.Header.Get("Range") != "bytes=32768-49151" || seen > 1 {
			return false
		}
		part := payload[32768:49152]
		sendThenStall(w, r, http.StatusPartialContent, map[string]string{"Content-Range": "bytes 32768-49151/65536"}, part, 1000)
		return true
	})

	result, err := fetchOutput(t, url, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, payload, result.body)
	assert.Equal(t, 4, result.stats.Chunks())
	assert.Equal(t, 5, result.stats.Attempts())
	assert.Contains(t, server.ranges(), "bytes=33768-49151", "the stalled range continues from the bytes it already has")
	requests := server.recorded()
	assert.Equal(t, len(requests), distinctAddrs(requests))
}

// ignoreRange serves the whole payload with 200, like an upstream without
// Range support; the first request stalls after 10000 bytes.
func ignoreRange(payload []byte) func(w http.ResponseWriter, r *http.Request, seen int) bool {
	var mu sync.Mutex
	calls := 0
	return func(w http.ResponseWriter, r *http.Request, _ int) bool {
		mu.Lock()
		calls++
		call := calls
		mu.Unlock()
		if call == 1 {
			sendThenStall(w, r, http.StatusOK, map[string]string{"Content-Type": "image/png"}, payload, 10000)
			return true
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(payload)
		return true
	}
}

func TestDownloadOutputStreamsOneConnectionWhenRangeIsUnsupported(t *testing.T) {
	payload := testOutputPayload()
	server, url := newOutputServer(t, payload, ignoreRange(payload))

	result, err := fetchOutput(t, url, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, payload, result.body)
	assert.Equal(t, 1, result.stats.Chunks())
	assert.Equal(t, 2, result.stats.Attempts())
	// The retry still asks for the rest; the upstream answers 200 again and the
	// received prefix is skipped.
	assert.Equal(t, []string{"bytes=0-", "bytes=10000-"}, server.ranges())
	requests := server.recorded()
	assert.Equal(t, len(requests), distinctAddrs(requests))
}

func TestDownloadOutputKeepsSmallFilesOnOneConnection(t *testing.T) {
	payload := testOutputPayload()[:512]
	server, url := newOutputServer(t, payload, nil)

	result, err := fetchOutput(t, url, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, payload, result.body)
	assert.Equal(t, http.StatusOK, result.status, "a bytes=0- answer is reported as the whole file")
	assert.Equal(t, int64(512), result.contentLength)
	assert.Equal(t, 1, result.stats.Chunks())
	assert.Equal(t, []string{"bytes=0-"}, server.ranges())
}

func TestDownloadOutputKeepsFilesOverTheSizeLimitOutOfTheParallelPath(t *testing.T) {
	payload := testOutputPayload()
	_, url := newOutputServer(t, payload, nil)
	policy := testOutputPolicy
	policy.SizeLimit = 1000

	result, err := fetchOutput(t, url, policy)
	require.NoError(t, err)
	assert.Equal(t, int64(len(payload)), result.contentLength, "the caller sees the real size and can reject it")
	assert.Equal(t, 1, result.stats.Chunks())
}

func TestDownloadOutputReopensAConnectionWithoutHeaders(t *testing.T) {
	payload := testOutputPayload()
	_, url := newOutputServer(t, payload, func(w http.ResponseWriter, r *http.Request, seen int) bool {
		if r.Header.Get("Range") == "bytes=0-" && seen == 1 {
			<-r.Context().Done()
			return true
		}
		return false
	})

	result, err := fetchOutput(t, url, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, payload, result.body)
	assert.Equal(t, 4, result.stats.Chunks())
	assert.Equal(t, 5, result.stats.Attempts())
}

func TestDownloadOutputLetsTheLastAttemptFinishSlowly(t *testing.T) {
	payload := testOutputPayload()[:4096]
	_, url := newOutputServer(t, payload, func(w http.ResponseWriter, r *http.Request, _ int) bool {
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		// 512 bytes per 100ms is far below the 64 KiB/s floor.
		for offset := 0; offset < len(payload); offset += 512 {
			if _, err := w.Write(payload[offset : offset+512]); err != nil {
				return true
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return true
			case <-time.After(100 * time.Millisecond):
			}
		}
		return true
	})
	policy := testOutputPolicy
	policy.MaxAttempts = 2

	result, err := fetchOutput(t, url, policy)
	require.NoError(t, err)
	assert.Equal(t, payload, result.body)
	assert.Equal(t, 2, result.stats.Attempts())
}

func TestDownloadOutputReturnsErrorStatusesWithoutRetrying(t *testing.T) {
	payload := testOutputPayload()
	server, url := newOutputServer(t, payload, func(w http.ResponseWriter, r *http.Request, _ int) bool {
		http.Error(w, "expired", http.StatusForbidden)
		return true
	})

	result, err := fetchOutput(t, url, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, result.status)
	assert.Equal(t, "expired\n", string(result.body))
	assert.Equal(t, []string{"bytes=0-"}, server.ranges())
}

func TestDownloadOutputAsksAgainWithoutRangeAfter416(t *testing.T) {
	server, url := newOutputServer(t, nil, func(w http.ResponseWriter, r *http.Request, _ int) bool {
		if r.Header.Get("Range") != "" {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return true
		}
		w.WriteHeader(http.StatusOK)
		return true
	})

	result, err := fetchOutput(t, url, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, result.status)
	assert.Empty(t, result.body)
	assert.Equal(t, []string{"bytes=0-", ""}, server.ranges())
}

func TestDownloadOutputRejectsAResumeAtTheWrongOffset(t *testing.T) {
	payload := testOutputPayload()
	var mu sync.Mutex
	calls := 0
	_, url := newOutputServer(t, payload, func(w http.ResponseWriter, r *http.Request, _ int) bool {
		mu.Lock()
		calls++
		call := calls
		mu.Unlock()
		if call == 1 {
			sendThenStall(w, r, http.StatusOK, nil, payload, 10000)
			return true
		}
		w.Header().Set("Content-Range", "bytes 0-65535/65536")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload)
		return true
	})

	_, err := fetchOutput(t, url, testOutputPolicy)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unexpected Content-Range")
}

func TestDownloadOutputFailsWhenARangeKeepsBreaking(t *testing.T) {
	payload := testOutputPayload()
	_, url := newOutputServer(t, payload, func(w http.ResponseWriter, r *http.Request, _ int) bool {
		rangeHeader := r.Header.Get("Range")
		if !strings.HasPrefix(rangeHeader, "bytes=49") {
			return false
		}
		// Promise more than is sent, then drop the connection.
		w.Header().Set("Content-Range", "bytes "+strings.TrimPrefix(rangeHeader, "bytes=")+"/65536")
		w.Header().Set("Content-Length", "100000")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[:100])
		w.(http.Flusher).Flush()
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = conn.Close()
		}
		return true
	})

	result, err := fetchOutput(t, url, testOutputPolicy)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "range 49152-65535")
	assert.Equal(t, 4, result.stats.Chunks())
}
