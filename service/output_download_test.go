package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	status int
	body   []byte
	stats  *OutputDownloadStats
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
	return outputResult{status: response.StatusCode, body: body, stats: stats}, err
}

func distinctAddrs(requests []recordedOutputRequest) int {
	addrs := map[string]bool{}
	for _, request := range requests {
		addrs[request.remoteAddr] = true
	}
	return len(addrs)
}

// stallFirst sends the first 10000 bytes on the first request and then
// holds the connection open; later requests are served normally.
func stallFirst(payload []byte, ignoreRange bool) func(w http.ResponseWriter, r *http.Request, seen int) bool {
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
		if ignoreRange {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(payload)
			return true
		}
		return false
	}
}

func TestDownloadOutputResumesAStalledBodyOnANewConnection(t *testing.T) {
	payload := testOutputPayload()
	server, url := newOutputServer(t, payload, stallFirst(payload, false))

	result, err := fetchOutput(t, url, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, payload, result.body)
	assert.Equal(t, http.StatusOK, result.status)
	assert.Equal(t, 2, result.stats.Attempts())
	assert.Equal(t, []string{"", "bytes=10000-"}, server.ranges())
	requests := server.recorded()
	assert.Equal(t, len(requests), distinctAddrs(requests), "the retry must use a new connection")
	for _, request := range requests {
		assert.True(t, request.close)
	}
}

func TestDownloadOutputSkipsTheReceivedPrefixWhenRangeIsIgnored(t *testing.T) {
	payload := testOutputPayload()
	server, url := newOutputServer(t, payload, stallFirst(payload, true))

	result, err := fetchOutput(t, url, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, payload, result.body)
	assert.Equal(t, 2, result.stats.Attempts())
	assert.Equal(t, []string{"", "bytes=10000-"}, server.ranges())
}

func TestDownloadOutputReopensAConnectionWithoutHeaders(t *testing.T) {
	payload := testOutputPayload()
	_, url := newOutputServer(t, payload, func(w http.ResponseWriter, r *http.Request, seen int) bool {
		if seen == 1 {
			<-r.Context().Done()
			return true
		}
		return false
	})

	result, err := fetchOutput(t, url, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, payload, result.body)
	assert.Equal(t, 2, result.stats.Attempts())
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
	assert.Equal(t, 1, result.stats.Attempts())
	assert.Len(t, server.recorded(), 1)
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

func TestDownloadOutputFailsAfterTheLastAttemptBreaks(t *testing.T) {
	payload := testOutputPayload()
	_, url := newOutputServer(t, payload, func(w http.ResponseWriter, r *http.Request, _ int) bool {
		// Promise the whole file, send 100 bytes, then drop the connection.
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload[:100])
		w.(http.Flusher).Flush()
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = conn.Close()
		}
		return true
	})
	policy := testOutputPolicy
	policy.MaxAttempts = 2

	result, err := fetchOutput(t, url, policy)
	require.Error(t, err)
	assert.Equal(t, 2, result.stats.Attempts())
}
