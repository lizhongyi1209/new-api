package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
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
// few KB/s while a fresh connection is fast again, so an output download:
//
//   - asks for "Range: bytes=0-" first. When parallel ranges are enabled and the
//     upstream answers 206 for a file of at least ParallelMinBytes, the file is
//     split into ParallelChunks ranges fetched on separate connections at once
//     (the first connection keeps the first range) and assembled in a
//     temporary file;
//   - otherwise streams the body on one connection;
//   - abandons a connection whose response headers take longer than
//     HeaderTimeout, or whose throughput over the last LowSpeedWindow stays below
//     MinBytesPerSecond, and continues that range on a new connection from the
//     bytes already received. Each range gets MaxAttempts connections; the last
//     one has no time or speed limit, so a download that keeps stalling still
//     finishes as it did before.
//
// Every request sets Connection: close. HTTP/2 then dials a dedicated
// connection and HTTP/1.1 never returns the connection to the idle pool, so a
// retry or a parallel range never shares the connection that stalled.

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
	ParallelChunks    int
	ParallelMinBytes  int64
	// SizeLimit, when positive, keeps a larger file out of the parallel path so
	// the caller can reject it by Content-Length before downloading it.
	SizeLimit int64
}

// CurrentOutputDownloadPolicy reads the policy from the environment:
//
//	OUTPUT_DOWNLOAD_MAX_ATTEMPTS               connections per range (default 6)
//	OUTPUT_DOWNLOAD_LOW_SPEED_BYTES_PER_SECOND per-connection floor (default 131072; 0 disables)
//	OUTPUT_DOWNLOAD_LOW_SPEED_SECONDS          window for that floor (default 3)
//	OUTPUT_DOWNLOAD_HEADER_TIMEOUT_SECONDS     wait for response headers (default 5; 0 disables)
//	OUTPUT_DOWNLOAD_PARALLEL_CHUNKS            ranges fetched at once (default 1, off)
//
// Parallel ranges are off by default: measured against Volcengine TOS
// Singapore at the evening peak, 4 or 2 ranges had worse tails (97-110 s) than
// one connection, because each extra connection is another chance to land on
// a slow path. One connection replaced after 3 s stayed within 15 s.
//
//	OUTPUT_DOWNLOAD_PARALLEL_MIN_BYTES         smallest file split into ranges (default 1048576)
func CurrentOutputDownloadPolicy() OutputDownloadPolicy {
	return OutputDownloadPolicy{
		MaxAttempts:       max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_MAX_ATTEMPTS", 6), 1),
		MinBytesPerSecond: int64(max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_LOW_SPEED_BYTES_PER_SECOND", 128*1024), 0)),
		LowSpeedWindow:    time.Duration(max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_LOW_SPEED_SECONDS", 3), 1)) * time.Second,
		HeaderTimeout:     time.Duration(max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_HEADER_TIMEOUT_SECONDS", 5), 0)) * time.Second,
		ParallelChunks:    max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_PARALLEL_CHUNKS", 1), 1),
		ParallelMinBytes:  int64(max(common.GetEnvOrDefault("OUTPUT_DOWNLOAD_PARALLEL_MIN_BYTES", 1024*1024), 0)),
	}
}

// OutputDownloadStats describes a download: the connections it opened, the
// ranges it was split into, and how long it took. It is final once the
// response body has been read to the end or closed. A nil value reads as zero.
type OutputDownloadStats struct {
	attempts   atomic.Int32
	chunks     atomic.Int32
	startedAt  time.Time
	finishedAt atomic.Int64
}

func (s *OutputDownloadStats) Attempts() int {
	if s == nil {
		return 0
	}
	return int(s.attempts.Load())
}

func (s *OutputDownloadStats) Chunks() int {
	if s == nil {
		return 0
	}
	return int(s.chunks.Load())
}

// Elapsed runs from the first request to the last byte received.
func (s *OutputDownloadStats) Elapsed() time.Duration {
	if s == nil {
		return 0
	}
	if finished := s.finishedAt.Load(); finished > 0 {
		return time.Duration(finished - s.startedAt.UnixNano())
	}
	return time.Since(s.startedAt)
}

func (s *OutputDownloadStats) finish() {
	s.finishedAt.CompareAndSwap(0, time.Now().UnixNano())
}

// DownloadOutput fetches the URL built by newRequest (called once per
// connection with that connection's context) and returns a response whose
// 2xx body is complete and in order, reported as 200 with the full length.
// Any other status is returned as it is, without retries.
func DownloadOutput(ctx context.Context, client *http.Client, policy OutputDownloadPolicy, newRequest func(ctx context.Context) (*http.Request, error)) (*http.Response, *OutputDownloadStats, error) {
	d := &outputDownloader{
		ctx:        ctx,
		client:     client,
		policy:     policy,
		newRequest: newRequest,
		stats:      &OutputDownloadStats{startedAt: time.Now()},
	}
	response, attempt, err := d.firstResponse()
	if err != nil {
		return nil, d.stats, err
	}
	d.stats.chunks.Store(1)
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		attempt.stopGuard()
		response.Body = &resumingOutputBody{d: d, current: response.Body, attempt: attempt, final: true}
		return response, d.stats, nil
	}
	if total, ok := d.parallelTotal(response); ok {
		return d.downloadParallel(response, attempt, total)
	}
	return d.streamSingle(response, attempt), d.stats, nil
}

type outputDownloader struct {
	ctx        context.Context
	client     *http.Client
	policy     OutputDownloadPolicy
	newRequest func(ctx context.Context) (*http.Request, error)
	stats      *OutputDownloadStats
}

// outputAttempt is one connection: its context and, unless it is the last
// attempt of its range, the low-speed guard watching it.
type outputAttempt struct {
	cancel context.CancelFunc
	guard  *speedGuard
}

func (a *outputAttempt) stopGuard() {
	if a != nil {
		a.guard.stop()
	}
}

func (a *outputAttempt) end() {
	if a == nil {
		return
	}
	a.guard.stop()
	a.cancel()
}

func (a *outputAttempt) tooSlow() bool {
	return a != nil && a.guard.slow()
}

// send opens one connection. A non-final attempt is abandoned when its
// headers take longer than HeaderTimeout and is watched for low speed after.
func (d *outputDownloader) send(ctx context.Context, rangeHeader string, last bool) (*http.Response, *outputAttempt, error) {
	d.stats.attempts.Add(1)
	attemptCtx, cancel := context.WithCancel(ctx)
	request, err := d.newRequest(attemptCtx)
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
	if !last && d.policy.HeaderTimeout > 0 {
		headerTimer = time.AfterFunc(d.policy.HeaderTimeout, func() {
			headersLate.Store(true)
			cancel()
		})
	}
	response, err := d.client.Do(request)
	if headerTimer != nil {
		headerTimer.Stop()
	}
	if headersLate.Load() {
		if err == nil {
			_ = response.Body.Close()
		}
		cancel()
		return nil, nil, fmt.Errorf("%w (%s)", errOutputDownloadNoHeaders, d.policy.HeaderTimeout)
	}
	if err != nil {
		cancel()
		return nil, nil, err
	}
	attempt := &outputAttempt{cancel: cancel}
	if !last {
		attempt.guard = startSpeedGuard(d.policy, cancel)
	}
	return response, attempt, nil
}

func (d *outputDownloader) retryable(err error, last bool) bool {
	return !last && d.ctx.Err() == nil && errors.Is(err, errOutputDownloadNoHeaders)
}

// firstResponse asks for the whole file as a range, which tells whether the
// upstream can serve ranges. A 416 (for example an empty file) is asked once
// more without Range; any other answer is kept as it is.
func (d *outputDownloader) firstResponse() (*http.Response, *outputAttempt, error) {
	for {
		last := d.stats.Attempts()+1 >= d.policy.MaxAttempts
		response, attempt, err := d.send(d.ctx, "bytes=0-", last)
		if err != nil {
			if d.retryable(err, last) {
				continue
			}
			return nil, nil, err
		}
		if response.StatusCode != http.StatusRequestedRangeNotSatisfiable {
			return response, attempt, nil
		}
		_ = response.Body.Close()
		attempt.end()
		return d.send(d.ctx, "", true)
	}
}

func (d *outputDownloader) parallelTotal(response *http.Response) (int64, bool) {
	if response.StatusCode != http.StatusPartialContent || d.policy.ParallelChunks < 2 {
		return 0, false
	}
	start, total, ok := parseContentRange(response.Header.Get("Content-Range"))
	if !ok || start != 0 || total < max(d.policy.ParallelMinBytes, int64(d.policy.ParallelChunks)) {
		return 0, false
	}
	if d.policy.SizeLimit > 0 && total > d.policy.SizeLimit {
		return 0, false
	}
	return total, true
}

// asFullResponse presents a "bytes 0-" partial answer as the whole file.
func asFullResponse(response *http.Response, total int64) {
	response.StatusCode = http.StatusOK
	response.Status = "200 OK"
	response.Header.Del("Content-Range")
	response.ContentLength = total
	if total >= 0 {
		response.Header.Set("Content-Length", strconv.FormatInt(total, 10))
	}
}

func (d *outputDownloader) streamSingle(response *http.Response, attempt *outputAttempt) *http.Response {
	total := response.ContentLength
	if response.StatusCode == http.StatusPartialContent {
		if start, rangeTotal, ok := parseContentRange(response.Header.Get("Content-Range")); ok && start == 0 {
			total = rangeTotal
			asFullResponse(response, total)
		}
	}
	response.Body = &resumingOutputBody{
		d:              d,
		current:        response.Body,
		attempt:        attempt,
		total:          total,
		rangeResumable: !response.Uncompressed,
		final:          d.stats.Attempts() >= d.policy.MaxAttempts,
	}
	return response
}

// resumingOutputBody streams one connection and continues on a new one from
// the bytes already delivered when it stalls or breaks.
type resumingOutputBody struct {
	d              *outputDownloader
	current        io.ReadCloser
	attempt        *outputAttempt
	delivered      int64
	total          int64
	rangeResumable bool
	final          bool
	err            error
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
		tooSlow := b.attempt.tooSlow()
		b.endAttempt()
		if err == io.EOF {
			b.d.stats.finish()
			b.err = io.EOF
			return n, io.EOF
		}
		if b.final || b.d.ctx.Err() != nil || b.d.stats.Attempts() >= b.d.policy.MaxAttempts {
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
		last := b.d.stats.Attempts()+1 >= b.d.policy.MaxAttempts
		rangeHeader := ""
		if b.rangeResumable {
			rangeHeader = "bytes=" + strconv.FormatInt(b.delivered, 10) + "-"
		}
		response, attempt, err := b.d.send(b.d.ctx, rangeHeader, last)
		if err != nil {
			if b.d.retryable(err, last) {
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
			if !last && b.d.ctx.Err() == nil {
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

type outputChunk struct {
	start, end int64 // inclusive
}

// downloadParallel fetches the file as ranges on separate connections into a
// temporary file. The first connection, already open on "bytes=0-", serves
// the first range.
func (d *outputDownloader) downloadParallel(first *http.Response, firstAttempt *outputAttempt, total int64) (*http.Response, *OutputDownloadStats, error) {
	file, err := os.CreateTemp("", "output-download-*")
	if err != nil {
		_ = first.Body.Close()
		firstAttempt.end()
		return nil, d.stats, fmt.Errorf("create output download file: %w", err)
	}
	chunkSize := (total + int64(d.policy.ParallelChunks) - 1) / int64(d.policy.ParallelChunks)
	var chunks []outputChunk
	for start := int64(0); start < total; start += chunkSize {
		chunks = append(chunks, outputChunk{start: start, end: min(start+chunkSize, total) - 1})
	}
	d.stats.chunks.Store(int32(len(chunks)))

	groupCtx, cancelGroup := context.WithCancel(d.ctx)
	defer cancelGroup()
	stopFirst := context.AfterFunc(groupCtx, firstAttempt.cancel)
	defer stopFirst()

	errs := make([]error, len(chunks))
	var wg sync.WaitGroup
	for i, chunk := range chunks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i == 0 {
				errs[i] = d.fetchChunk(groupCtx, file, chunk, first, firstAttempt)
			} else {
				errs[i] = d.fetchChunk(groupCtx, file, chunk, nil, nil)
			}
			if errs[i] != nil {
				cancelGroup()
			}
		}()
	}
	wg.Wait()
	d.stats.finish()

	if err := errors.Join(errs...); err != nil {
		_ = file.Close()
		_ = os.Remove(file.Name())
		return nil, d.stats, fmt.Errorf("parallel output download: %w", err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		_ = file.Close()
		_ = os.Remove(file.Name())
		return nil, d.stats, fmt.Errorf("rewind output download file: %w", err)
	}
	asFullResponse(first, total)
	first.Body = &tempFileBody{file: file}
	return first, d.stats, nil
}

// fetchChunk writes one range into file, moving to a new connection from the
// bytes it already has when a connection stalls or breaks. response and
// attempt, when given, are an open connection already positioned at the start.
func (d *outputDownloader) fetchChunk(ctx context.Context, file *os.File, chunk outputChunk, response *http.Response, attempt *outputAttempt) error {
	length := chunk.end - chunk.start + 1
	written := int64(0)
	attemptNo := 0
	if response != nil {
		attemptNo = 1
	}
	for {
		if response == nil {
			attemptNo++
			last := attemptNo >= d.policy.MaxAttempts
			from := chunk.start + written
			var err error
			response, attempt, err = d.send(ctx, fmt.Sprintf("bytes=%d-%d", from, chunk.end), last)
			if err != nil {
				if !last && ctx.Err() == nil && errors.Is(err, errOutputDownloadNoHeaders) {
					continue
				}
				return fmt.Errorf("range %d-%d: %w", from, chunk.end, err)
			}
			start, _, ok := parseContentRange(response.Header.Get("Content-Range"))
			if response.StatusCode != http.StatusPartialContent || !ok || start != from {
				status := response.StatusCode
				_ = response.Body.Close()
				attempt.end()
				return fmt.Errorf("range %d-%d returned status %d", from, chunk.end, status)
			}
		}
		n, err := copyRangeToFile(file, chunk.start+written, length-written, response.Body, attempt.guard)
		written += n
		tooSlow := attempt.tooSlow()
		_ = response.Body.Close()
		attempt.end()
		response, attempt = nil, nil
		if written == length {
			return nil
		}
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		if attemptNo >= d.policy.MaxAttempts || ctx.Err() != nil {
			if tooSlow {
				err = fmt.Errorf("%w: %v", errOutputDownloadTooSlow, err)
			}
			return fmt.Errorf("range %d-%d: %w", chunk.start, chunk.end, err)
		}
	}
}

func copyRangeToFile(file *os.File, offset, remaining int64, body io.Reader, guard *speedGuard) (int64, error) {
	buffer := make([]byte, 32*1024)
	written := int64(0)
	for written < remaining {
		n, err := body.Read(buffer[:min(int64(len(buffer)), remaining-written)])
		if n > 0 {
			if _, writeErr := file.WriteAt(buffer[:n], offset+written); writeErr != nil {
				return written, writeErr
			}
			written += int64(n)
			guard.add(n)
		}
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

// tempFileBody serves an assembled download and deletes it on Close.
type tempFileBody struct {
	file *os.File
}

func (b *tempFileBody) Read(p []byte) (int, error) {
	return b.file.Read(p)
}

func (b *tempFileBody) Close() error {
	err := b.file.Close()
	_ = os.Remove(b.file.Name())
	return err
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
