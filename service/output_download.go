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
// (for example US West to Volcengine TOS Singapore at the evening peak) can
// collapse to ~13 KB/s while a new connection is usually fast again. An output
// download therefore abandons a connection whose response headers take longer
// than HeaderTimeout, or whose throughput over the last LowSpeedWindow stays
// below MinBytesPerSecond, and continues on a new connection with a Range
// request from the bytes already received (an upstream that ignores Range is
// read from the start and the received prefix skipped). The last of
// MaxAttempts connections has no time or speed limit, so a download that
// keeps stalling still finishes as it did before.
//
// Splitting a file into parallel ranges was measured and rejected: every extra
// connection is another chance to land on a slow path, and the tail got worse
// (97-110 s) than one connection replaced after 3 s (at most 14.4 s).
//
// Every request sets Connection: close. HTTP/2 then dials a dedicated
// connection and HTTP/1.1 never returns the connection to the idle pool, so a
// retry never reuses the connection that stalled.

var (
	errOutputDownloadTooSlow   = errors.New("output download below the low-speed limit")
	errOutputDownloadNoHeaders = errors.New("output download got no response headers in time")
)

// OutputDownloadPolicy bounds one output download.
type OutputDownloadPolicy struct {
	MaxAttempts       int
	MinBytesPerSecond int64
	LowSpeedWindow    time.Duration
	HeaderTimeout     time.Duration
}

// CurrentOutputDownloadPolicy reads the policy from the environment:
//
//	OUTPUT_DOWNLOAD_MAX_ATTEMPTS               connections per download (default 6)
//	OUTPUT_DOWNLOAD_LOW_SPEED_BYTES_PER_SECOND per-connection floor (default 131072; 0 disables)
//	OUTPUT_DOWNLOAD_LOW_SPEED_SECONDS          window for that floor (default 3)
//	OUTPUT_DOWNLOAD_HEADER_TIMEOUT_SECONDS     wait for response headers (default 5; 0 disables)
func CurrentOutputDownloadPolicy() OutputDownloadPolicy {
	return OutputDownloadPolicy{
		MaxAttempts:       max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_MAX_ATTEMPTS", 6), 1),
		MinBytesPerSecond: int64(max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_LOW_SPEED_BYTES_PER_SECOND", 128*1024), 0)),
		LowSpeedWindow:    time.Duration(max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_LOW_SPEED_SECONDS", 3), 1)) * time.Second,
		HeaderTimeout:     time.Duration(max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_HEADER_TIMEOUT_SECONDS", 5), 0)) * time.Second,
	}
}

// OutputDownloadStats reports how many connections a download opened. It is
// final once the response body has been read to the end or closed. A nil
// value reads as zero.
type OutputDownloadStats struct {
	attempts atomic.Int32
}

func (s *OutputDownloadStats) Attempts() int {
	if s == nil {
		return 0
	}
	return int(s.attempts.Load())
}

// DownloadOutput fetches the URL built by newRequest (called once per
// connection with that connection's context). A 2xx body transparently moves
// to a new connection when one stalls or breaks; any other status is returned
// as it is, without retries.
func DownloadOutput(ctx context.Context, client *http.Client, policy OutputDownloadPolicy, newRequest func(ctx context.Context) (*http.Request, error)) (*http.Response, *OutputDownloadStats, error) {
	body := &resumingOutputBody{
		ctx:        ctx,
		client:     client,
		policy:     policy,
		newRequest: newRequest,
		stats:      &OutputDownloadStats{},
	}
	for {
		last := body.stats.Attempts()+1 >= policy.MaxAttempts
		response, attempt, err := body.send("", last)
		if err != nil {
			if body.retryable(err, last) {
				continue
			}
			return nil, body.stats, err
		}
		body.current, body.attempt, body.final = response.Body, attempt, last
		if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
			attempt.guard.stop()
			body.final = true
		}
		body.total = response.ContentLength
		body.rangeResumable = !response.Uncompressed
		response.Body = body
		return response, body.stats, nil
	}
}

// outputAttempt is one connection: its context and, unless it is the last
// attempt, the low-speed guard watching it.
type outputAttempt struct {
	cancel context.CancelFunc
	guard  *speedGuard
}

func (a *outputAttempt) end() {
	if a == nil {
		return
	}
	a.guard.stop()
	a.cancel()
}

// resumingOutputBody streams one connection and continues on a new one from
// the bytes already delivered when it stalls or breaks.
type resumingOutputBody struct {
	ctx        context.Context
	client     *http.Client
	policy     OutputDownloadPolicy
	newRequest func(ctx context.Context) (*http.Request, error)
	stats      *OutputDownloadStats

	current        io.ReadCloser
	attempt        *outputAttempt
	delivered      int64
	total          int64
	rangeResumable bool
	final          bool
	err            error
}

// send opens one connection. A non-final attempt is abandoned when its
// headers take longer than HeaderTimeout and is watched for low speed after.
func (b *resumingOutputBody) send(rangeHeader string, last bool) (*http.Response, *outputAttempt, error) {
	b.stats.attempts.Add(1)
	attemptCtx, cancel := context.WithCancel(b.ctx)
	request, err := b.newRequest(attemptCtx)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	request.Close = true
	if rangeHeader != "" {
		request.Header.Set("Range", rangeHeader)
	}

	var headerTimer *time.Timer
	var headersLate atomic.Bool
	if !last && b.policy.HeaderTimeout > 0 {
		headerTimer = time.AfterFunc(b.policy.HeaderTimeout, func() {
			headersLate.Store(true)
			cancel()
		})
	}
	response, err := b.client.Do(request)
	if headerTimer != nil {
		headerTimer.Stop()
	}
	if headersLate.Load() {
		if err == nil {
			_ = response.Body.Close()
		}
		cancel()
		return nil, nil, fmt.Errorf("%w (%s)", errOutputDownloadNoHeaders, b.policy.HeaderTimeout)
	}
	if err != nil {
		cancel()
		return nil, nil, err
	}
	attempt := &outputAttempt{cancel: cancel}
	if !last {
		attempt.guard = startSpeedGuard(b.policy, cancel)
	}
	return response, attempt, nil
}

func (b *resumingOutputBody) retryable(err error, last bool) bool {
	return !last && b.ctx.Err() == nil && errors.Is(err, errOutputDownloadNoHeaders)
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
		b.attempt.guard.add(n)
		if err == nil {
			return n, nil
		}
		tooSlow := b.attempt.guard.slow()
		b.endAttempt()
		if err == io.EOF {
			b.err = io.EOF
			return n, io.EOF
		}
		if b.final || b.ctx.Err() != nil {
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

func (b *resumingOutputBody) endAttempt() {
	if b.current != nil {
		_ = b.current.Close()
		b.current = nil
	}
	b.attempt.end()
}

// resume continues from the bytes already delivered. A 206 must start exactly
// there; a 200 (the upstream ignores Range) is read from the start and the
// delivered prefix is skipped.
func (b *resumingOutputBody) resume() error {
	for {
		last := b.stats.Attempts()+1 >= b.policy.MaxAttempts
		rangeHeader := ""
		if b.rangeResumable {
			rangeHeader = "bytes=" + strconv.FormatInt(b.delivered, 10) + "-"
		}
		response, attempt, err := b.send(rangeHeader, last)
		if err != nil {
			if b.retryable(err, last) {
				continue
			}
			return fmt.Errorf("resume output download: %w", err)
		}
		b.current, b.attempt, b.final = response.Body, attempt, last
		switch {
		case response.StatusCode == http.StatusPartialContent && rangeHeader != "":
			start, total, ok := parseContentRange(response.Header.Get("Content-Range"))
			if !ok || start != b.delivered || (b.total >= 0 && total >= 0 && total != b.total) {
				b.endAttempt()
				return fmt.Errorf("resume output download: unexpected Content-Range %q", response.Header.Get("Content-Range"))
			}
			return nil
		case response.StatusCode == http.StatusOK:
			if b.total >= 0 && response.ContentLength >= 0 && response.ContentLength != b.total {
				b.endAttempt()
				return fmt.Errorf("resume output download: length changed from %d to %d", b.total, response.ContentLength)
			}
			_, err := io.CopyN(io.Discard, &guardedReader{reader: response.Body, guard: attempt.guard}, b.delivered)
			if err == nil {
				return nil
			}
			b.endAttempt()
			if !last && b.ctx.Err() == nil {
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

// speedGuard cancels a connection whose throughput over the last window
// stays below the policy floor. Its first verdict comes one full window after
// the response headers, which covers TCP slow start. A nil guard is inert.
type speedGuard struct {
	progress atomic.Int64
	tooSlow  atomic.Bool
	done     chan struct{}
	once     sync.Once
}

func startSpeedGuard(policy OutputDownloadPolicy, cancel context.CancelFunc) *speedGuard {
	if policy.MinBytesPerSecond <= 0 || policy.LowSpeedWindow <= 0 {
		return nil
	}
	guard := &speedGuard{done: make(chan struct{})}
	go guard.watch(policy, cancel)
	return guard
}

func (g *speedGuard) watch(policy OutputDownloadPolicy, cancel context.CancelFunc) {
	const steps = 3
	minBytes := int64(float64(policy.MinBytesPerSecond) * policy.LowSpeedWindow.Seconds())
	ticker := time.NewTicker(policy.LowSpeedWindow / steps)
	defer ticker.Stop()
	samples := []int64{0}
	for {
		select {
		case <-g.done:
			return
		case <-ticker.C:
			samples = append(samples, g.progress.Load())
			if len(samples) > steps+1 {
				samples = samples[1:]
			}
			if len(samples) == steps+1 && samples[steps]-samples[0] < minBytes {
				g.tooSlow.Store(true)
				cancel()
				return
			}
		}
	}
}

func (g *speedGuard) add(n int) {
	if g != nil {
		g.progress.Add(int64(n))
	}
}

func (g *speedGuard) stop() {
	if g != nil {
		g.once.Do(func() { close(g.done) })
	}
}

func (g *speedGuard) slow() bool {
	return g != nil && g.tooSlow.Load()
}

type guardedReader struct {
	reader io.Reader
	guard  *speedGuard
}

func (r *guardedReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.guard.add(n)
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
