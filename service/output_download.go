package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// Generated results (images, videos, audio) are fetched from the upstream and
// re-hosted on our storage. A single TCP connection on a lossy long-haul path
// (for example US West to Singapore during the evening peak) can collapse to a
// few KB/s while a fresh connection is fast again. An output download therefore
// runs with low-speed detection: an attempt that receives fewer than
// minBytesPerSecond bytes per second over a whole window is abandoned and the
// download resumes on a new connection, with a Range request from the bytes
// already received. The last attempt has no low-speed limit, so a download
// that keeps stalling still finishes as it did before retries existed.
//
// Every attempt sets Connection: close. HTTP/2 then dials a dedicated
// connection and HTTP/1.1 never returns the connection to the idle pool, so a
// retry can never land on the connection that stalled.

var errOutputDownloadTooSlow = errors.New("output download below the low-speed limit")

// OutputDownloadPolicy bounds one output download.
type OutputDownloadPolicy struct {
	MaxAttempts       int
	MinBytesPerSecond int64
	LowSpeedWindow    time.Duration
}

// CurrentOutputDownloadPolicy reads the policy from the environment:
// OUTPUT_DOWNLOAD_MAX_ATTEMPTS (default 3), OUTPUT_DOWNLOAD_LOW_SPEED_BYTES_PER_SECOND
// (default 65536; 0 disables low-speed retries) and OUTPUT_DOWNLOAD_LOW_SPEED_SECONDS
// (default 20).
func CurrentOutputDownloadPolicy() OutputDownloadPolicy {
	return OutputDownloadPolicy{
		MaxAttempts:       max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_MAX_ATTEMPTS", 3), 1),
		MinBytesPerSecond: int64(max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_LOW_SPEED_BYTES_PER_SECOND", 64*1024), 0)),
		LowSpeedWindow:    time.Duration(max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_LOW_SPEED_SECONDS", 20), 1)) * time.Second,
	}
}

// OutputDownloadStats reports how many connections a download used. It is
// final once the response body has been read to the end or closed.
type OutputDownloadStats struct {
	attempts atomic.Int32
}

func (s *OutputDownloadStats) Attempts() int {
	if s == nil {
		return 0
	}
	return int(s.attempts.Load())
}

// DownloadOutput sends the request built by newRequest with client and returns
// the response. A 2xx response body transparently resumes on a new connection
// when an attempt falls below the low-speed limit or fails mid-body. Any other
// status is returned as it is, without retries. newRequest is called once per
// attempt with the attempt's context.
func DownloadOutput(ctx context.Context, client *http.Client, policy OutputDownloadPolicy, newRequest func(ctx context.Context) (*http.Request, error)) (*http.Response, *OutputDownloadStats, error) {
	body := &resumingOutputBody{
		ctx:        ctx,
		client:     client,
		policy:     policy,
		newRequest: newRequest,
		stats:      &OutputDownloadStats{},
		total:      -1,
	}
	for {
		response, err := body.startAttempt(0)
		if err != nil {
			if errors.Is(err, errOutputDownloadTooSlow) && body.canRetry() {
				continue
			}
			return nil, body.stats, err
		}
		if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
			// Errors are not retried; the caller reads the error body as before.
			body.current = response.Body
			body.stopWatch()
			body.policy.MaxAttempts = 0
			response.Body = body
			return response, body.stats, nil
		}
		body.current = response.Body
		body.rangeResumable = !response.Uncompressed
		if response.ContentLength >= 0 {
			body.total = response.ContentLength
		}
		response.Body = body
		return response, body.stats, nil
	}
}

type resumingOutputBody struct {
	ctx        context.Context
	client     *http.Client
	policy     OutputDownloadPolicy
	newRequest func(ctx context.Context) (*http.Request, error)
	stats      *OutputDownloadStats

	current        io.ReadCloser
	cancel         context.CancelFunc
	watchDone      chan struct{}
	watchOnce      *sync.Once
	progress       *atomic.Int64
	tooSlow        *atomic.Bool
	delivered      int64
	total          int64
	rangeResumable bool
	err            error
}

func (b *resumingOutputBody) canRetry() bool {
	return b.ctx.Err() == nil && b.stats.Attempts() < b.policy.MaxAttempts
}

// startAttempt sends one request on a new connection. offset > 0 asks for the
// remaining bytes with a Range header. The low-speed watch starts before the
// request is sent, so an upstream that never answers is also abandoned.
func (b *resumingOutputBody) startAttempt(offset int64) (*http.Response, error) {
	attempt := int(b.stats.attempts.Add(1))
	attemptCtx, cancel := context.WithCancel(b.ctx)
	b.cancel = cancel
	b.watchDone = make(chan struct{})
	b.watchOnce = &sync.Once{}
	b.progress = &atomic.Int64{}
	b.tooSlow = &atomic.Bool{}
	if attempt < b.policy.MaxAttempts && b.policy.MinBytesPerSecond > 0 {
		go watchOutputDownloadSpeed(b.progress, b.tooSlow, cancel, b.watchDone, b.policy)
	}

	request, err := b.newRequest(attemptCtx)
	if err != nil {
		b.endAttempt()
		return nil, err
	}
	request.Close = true
	if offset > 0 {
		request.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
	}
	response, err := b.client.Do(request)
	if err != nil {
		tooSlow := b.tooSlow.Load()
		b.endAttempt()
		if tooSlow {
			return nil, fmt.Errorf("%w: no response within %s", errOutputDownloadTooSlow, b.policy.LowSpeedWindow)
		}
		return nil, err
	}
	return response, nil
}

func watchOutputDownloadSpeed(progress *atomic.Int64, tooSlow *atomic.Bool, cancel context.CancelFunc, done <-chan struct{}, policy OutputDownloadPolicy) {
	minBytes := int64(float64(policy.MinBytesPerSecond) * policy.LowSpeedWindow.Seconds())
	ticker := time.NewTicker(policy.LowSpeedWindow)
	defer ticker.Stop()
	last := int64(0)
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			current := progress.Load()
			if current-last < minBytes {
				tooSlow.Store(true)
				cancel()
				return
			}
			last = current
		}
	}
}

func (b *resumingOutputBody) stopWatch() {
	if b.watchOnce != nil {
		b.watchOnce.Do(func() { close(b.watchDone) })
	}
}

func (b *resumingOutputBody) endAttempt() {
	b.stopWatch()
	if b.current != nil {
		_ = b.current.Close()
		b.current = nil
	}
	if b.cancel != nil {
		b.cancel()
	}
}

func (b *resumingOutputBody) Read(p []byte) (int, error) {
	for {
		if b.current == nil {
			if b.err == nil {
				b.err = io.EOF
			}
			return 0, b.err
		}
		n, err := b.current.Read(p)
		b.delivered += int64(n)
		b.progress.Add(int64(n))
		if err == nil {
			return n, nil
		}
		if err == io.EOF {
			b.endAttempt()
			b.err = io.EOF
			return n, io.EOF
		}
		tooSlow := b.tooSlow.Load()
		b.endAttempt()
		if !b.canRetry() {
			if tooSlow {
				err = fmt.Errorf("%w: %v", errOutputDownloadTooSlow, err)
			}
			b.err = err
			return n, err
		}
		if resumeErr := b.resume(); resumeErr != nil {
			b.err = resumeErr
			return n, resumeErr
		}
		if n > 0 {
			return n, nil
		}
	}
}

// resume continues the body on a new connection from the bytes already
// delivered. A 206 must start exactly there; a 200 (the upstream ignored
// Range, or the first response was transparently decompressed) is read from
// the start and the delivered prefix is skipped.
func (b *resumingOutputBody) resume() error {
	for {
		offset := int64(0)
		if b.rangeResumable {
			offset = b.delivered
		}
		response, err := b.startAttempt(offset)
		if err != nil {
			if errors.Is(err, errOutputDownloadTooSlow) && b.canRetry() {
				continue
			}
			return fmt.Errorf("resume output download: %w", err)
		}
		b.current = response.Body
		switch {
		case response.StatusCode == http.StatusPartialContent && offset > 0:
			start, total, ok := parseContentRange(response.Header.Get("Content-Range"))
			if !ok || start != offset || (b.total >= 0 && total >= 0 && total != b.total) {
				b.endAttempt()
				return fmt.Errorf("resume output download: unexpected Content-Range %q", response.Header.Get("Content-Range"))
			}
			return nil
		case response.StatusCode == http.StatusOK:
			if b.total >= 0 && response.ContentLength >= 0 && response.ContentLength != b.total {
				b.endAttempt()
				return fmt.Errorf("resume output download: length changed from %d to %d", b.total, response.ContentLength)
			}
			_, err := io.CopyN(io.Discard, &progressReader{reader: response.Body, progress: b.progress}, b.delivered)
			if err == nil {
				return nil
			}
			b.endAttempt()
			if b.canRetry() {
				continue
			}
			return fmt.Errorf("resume output download: %w", err)
		default:
			status := response.StatusCode
			b.endAttempt()
			return fmt.Errorf("resume output download returned status %d", status)
		}
	}
}

func (b *resumingOutputBody) Close() error {
	b.endAttempt()
	if b.err == nil {
		b.err = errors.New("output download body closed")
	}
	return nil
}

type progressReader struct {
	reader   io.Reader
	progress *atomic.Int64
}

func (r *progressReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.progress.Add(int64(n))
	return n, err
}

// parseContentRange reads "bytes START-END/TOTAL"; total is -1 for "*".
func parseContentRange(value string) (start, total int64, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(value), "bytes ")
	if !found {
		return 0, 0, false
	}
	span, size, found := strings.Cut(rest, "/")
	if !found {
		return 0, 0, false
	}
	first, _, found := strings.Cut(span, "-")
	if !found {
		return 0, 0, false
	}
	start, err := strconv.ParseInt(first, 10, 64)
	if err != nil || start < 0 {
		return 0, 0, false
	}
	if size == "*" {
		return start, -1, true
	}
	total, err = strconv.ParseInt(size, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	return start, total, true
}
