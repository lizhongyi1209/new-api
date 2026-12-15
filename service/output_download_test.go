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
	LowSpeedWindow:    200 * time.Millisecond,
}

type recordedOutputRequest struct {
	rangeHeader string
	remoteAddr  string
	close       bool
}

type outputServer struct {
	mu       sync.Mutex
	requests []recordedOutputRequest
}

func (s *outputServer) record(r *http.Request) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, recordedOutputRequest{rangeHeader: r.Header.Get("Range"), remoteAddr: r.RemoteAddr, close: r.Close})
	return len(s.requests)
}

func (s *outputServer) recorded() []recordedOutputRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedOutputRequest(nil), s.requests...)
}

func testOutputPayload() []byte {
	return bytes.Repeat([]byte("0123456789abcdef"), 4096) // 64 KiB
}

// writeThenStall sends the first n bytes of payload and then holds the
// connection open without sending anything, like a collapsed TCP flow.
func writeThenStall(w http.ResponseWriter, r *http.Request, payload []byte, n int) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload[:n])
	w.(http.Flusher).Flush()
	<-r.Context().Done()
}

func readOutput(t *testing.T, url string, policy OutputDownloadPolicy) ([]byte, int, error) {
	t.Helper()
	response, stats, err := DownloadOutput(context.Background(), http.DefaultClient, policy, func(ctx context.Context) (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	})
	if err != nil {
		return nil, stats.Attempts(), err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	return data, stats.Attempts(), err
}

func TestDownloadOutputResumesAStalledBodyOnANewConnection(t *testing.T) {
	payload := testOutputPayload()
	server := &outputServer{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if server.record(r) == 1 {
			writeThenStall(w, r, payload, 10000)
			return
		}
		w.Header().Set("Content-Range", "bytes 10000-"+strconv.Itoa(len(payload)-1)+"/"+strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[10000:])
	}))
	defer ts.Close()

	data, attempts, err := readOutput(t, ts.URL, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, payload, data)
	assert.Equal(t, 2, attempts)

	requests := server.recorded()
	require.Len(t, requests, 2)
	assert.Empty(t, requests[0].rangeHeader)
	assert.Equal(t, "bytes=10000-", requests[1].rangeHeader)
	assert.True(t, requests[0].close)
	assert.True(t, requests[1].close)
	assert.NotEqual(t, requests[0].remoteAddr, requests[1].remoteAddr, "the retry must use a new connection")
}

func TestDownloadOutputSkipsTheReceivedPrefixWhenRangeIsIgnored(t *testing.T) {
	payload := testOutputPayload()
	server := &outputServer{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if server.record(r) == 1 {
			writeThenStall(w, r, payload, 10000)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(payload)
	}))
	defer ts.Close()

	data, attempts, err := readOutput(t, ts.URL, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, payload, data)
	assert.Equal(t, 2, attempts)
}

func TestDownloadOutputRetriesAnUpstreamThatNeverAnswers(t *testing.T) {
	payload := testOutputPayload()
	server := &outputServer{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if server.record(r) == 1 {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(payload)
	}))
	defer ts.Close()

	data, attempts, err := readOutput(t, ts.URL, testOutputPolicy)
	require.NoError(t, err)
	assert.Equal(t, payload, data)
	assert.Equal(t, 2, attempts)
}

func TestDownloadOutputLetsTheLastAttemptFinishSlowly(t *testing.T) {
	payload := testOutputPayload()[:4096]
	server := &outputServer{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		server.record(r)
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		// 512 bytes per 100ms is far below the 64 KiB/s limit.
		for offset := 0; offset < len(payload); offset += 512 {
			if _, err := w.Write(payload[offset : offset+512]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}))
	defer ts.Close()

	policy := testOutputPolicy
	policy.MaxAttempts = 2
	data, attempts, err := readOutput(t, ts.URL, policy)
	require.NoError(t, err)
	assert.Equal(t, payload, data)
	assert.Equal(t, 2, attempts)
}

func TestDownloadOutputReturnsErrorStatusesWithoutRetrying(t *testing.T) {
	server := &outputServer{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		server.record(r)
		http.Error(w, "expired", http.StatusForbidden)
	}))
	defer ts.Close()

	response, stats, err := DownloadOutput(context.Background(), http.DefaultClient, testOutputPolicy, func(ctx context.Context) (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, ts.URL, nil)
	})
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, response.StatusCode)
	assert.Equal(t, "expired\n", string(body))
	assert.Equal(t, 1, stats.Attempts())
	assert.Len(t, server.recorded(), 1)
}

func TestDownloadOutputRejectsAResumeAtTheWrongOffset(t *testing.T) {
	payload := testOutputPayload()
	server := &outputServer{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if server.record(r) == 1 {
			writeThenStall(w, r, payload, 10000)
			return
		}
		w.Header().Set("Content-Range", "bytes 0-"+strconv.Itoa(len(payload)-1)+"/"+strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload)
	}))
	defer ts.Close()

	_, _, err := readOutput(t, ts.URL, testOutputPolicy)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unexpected Content-Range")
}

func TestDownloadOutputFailsAfterTheLastAttemptBreaks(t *testing.T) {
	payload := testOutputPayload()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hijacker := w.(http.Hijacker)
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload[:100])
		w.(http.Flusher).Flush()
		conn, _, err := hijacker.Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	defer ts.Close()

	policy := testOutputPolicy
	policy.MaxAttempts = 2
	_, attempts, err := readOutput(t, ts.URL, policy)
	require.Error(t, err)
	assert.Equal(t, 2, attempts)
}
