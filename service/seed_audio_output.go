package service

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/QuantumNous/new-api/dto"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// seedAudioOutputFormats maps the file extensions of a Seed Audio reply (audio
// in each output_format, subtitles, and the dubbed video) to the stored
// extension and content type.
var seedAudioOutputFormats = map[string][2]string{
	".mp3":   {"mp3", "audio/mpeg"},
	".wav":   {"wav", "audio/wav"},
	".pcm":   {"pcm", "audio/pcm"},
	".ogg":   {"ogg", "audio/ogg"},
	".opus":  {"opus", "audio/ogg"},
	".srt":   {"srt", "application/x-subrip"},
	".jsonl": {"jsonl", "application/jsonl"},
	".mp4":   {"mp4", "video/mp4"},
	".mov":   {"mov", "video/quicktime"},
}

// seedAudioOutputMediaTypes resolves a file whose link has no known extension
// by its response content type.
var seedAudioOutputMediaTypes = map[string]string{
	"audio/mpeg":           ".mp3",
	"audio/mp3":            ".mp3",
	"audio/wav":            ".wav",
	"audio/x-wav":          ".wav",
	"audio/wave":           ".wav",
	"audio/ogg":            ".ogg",
	"audio/opus":           ".opus",
	"application/x-subrip": ".srt",
	"application/jsonl":    ".jsonl",
	"video/mp4":            ".mp4",
	"video/quicktime":      ".mov",
}

// StoreSeedAudioOutputs moves every file a Seed Audio reply links to (audio
// tracks, subtitles, source subtitles and the dubbed video) into the storage
// the request selected (token result storage, else the channel strategy) and
// returns the reply with the stored links. Other strategies keep the upstream
// links, as video tasks do. Nothing is rewritten unless every file is stored.
func StoreSeedAudioOutputs(ctx context.Context, body []byte, strategy, proxy string) ([]byte, error) {
	if strategy != dto.ImageOutputStrategyOSS && strategy != dto.ImageOutputStrategyR2 {
		return body, nil
	}
	httpClient := GetSSRFProtectedHTTPClient()
	if proxy = strings.TrimSpace(proxy); proxy != "" {
		proxyClient, err := GetHttpClientWithProxy(proxy)
		if err != nil {
			return nil, fmt.Errorf("create audio output proxy client: %w", err)
		}
		httpClient = proxyClient
	}
	uploader, bucket, publicBase, provider, err := outputStorageTarget(strategy)
	if err != nil {
		return nil, err
	}
	return storeSeedAudioFiles(ctx, body, httpClient, uploader, bucket, publicBase, provider)
}

// storeSeedAudioFiles uploads each linked file of a Seed Audio reply and
// returns the reply with the stored links.
func storeSeedAudioFiles(ctx context.Context, body []byte, httpClient *http.Client, uploader objectUploader, bucket, publicBase, provider string) ([]byte, error) {
	var fields []string
	for _, list := range []string{"content.audios", "content.subtitles", "content.subtitles_source"} {
		for index, item := range gjson.GetBytes(body, list).Array() {
			if strings.TrimSpace(item.Get("url").String()) != "" {
				fields = append(fields, fmt.Sprintf("%s.%d.url", list, index))
			}
		}
	}
	if strings.TrimSpace(gjson.GetBytes(body, "content.video_url").String()) != "" {
		fields = append(fields, "content.video_url")
	}
	rewritten := body
	for _, field := range fields {
		stored, err := cacheSeedAudioFile(ctx, gjson.GetBytes(body, field).String(), httpClient, uploader, bucket, publicBase, provider)
		if err != nil {
			return nil, fmt.Errorf("store %s: %w", field, err)
		}
		if rewritten, err = sjson.SetBytes(rewritten, field, stored); err != nil {
			return nil, fmt.Errorf("rewrite %s: %w", field, err)
		}
	}
	return rewritten, nil
}

// outputStorageTarget returns the bucket a durable output strategy uploads to.
func outputStorageTarget(strategy string) (objectUploader, string, string, string, error) {
	if strategy == dto.ImageOutputStrategyOSS {
		client, _, err := getAliyunOSSClient()
		if err != nil {
			return nil, "", "", "", err
		}
		bucket := strings.TrimSpace(firstNonEmptyEnv("ALIYUN_OSS_BUCKET", "OSS_BUCKET"))
		publicBase := normalizeHTTPBaseURL(firstNonEmptyEnv("ALIYUN_OSS_PUBLIC_BASE_URL", "OSS_PUBLIC_BASE_URL"))
		if bucket == "" || publicBase == "" {
			return nil, "", "", "", fmt.Errorf("missing Aliyun OSS config: require ALIYUN_OSS_BUCKET and ALIYUN_OSS_PUBLIC_BASE_URL")
		}
		return client, bucket, publicBase, "Aliyun OSS", nil
	}
	client, _ := getR2Client()
	bucket := strings.TrimSpace(os.Getenv("R2_BUCKET"))
	publicBase := normalizeHTTPBaseURL(os.Getenv("R2_PUBLIC_BASE_URL"))
	if bucket == "" || publicBase == "" {
		return nil, "", "", "", fmt.Errorf("missing R2_BUCKET or R2_PUBLIC_BASE_URL")
	}
	return client, bucket, publicBase, "R2", nil
}

func cacheSeedAudioFile(ctx context.Context, source string, httpClient *http.Client, uploader objectUploader, bucket, publicBase, provider string) (string, error) {
	source = strings.TrimSpace(source)
	if strings.HasPrefix(source, publicBase+"/output/") {
		return source, nil
	}
	parsedURL, err := url.Parse(source)
	if err != nil || parsedURL.Scheme != "https" || parsedURL.Host == "" {
		return "", fmt.Errorf("invalid remote audio URL")
	}
	policy := CurrentOutputDownloadPolicy()
	policy.SizeLimit = maxVideoOutputBytes
	response, _, err := DownloadOutput(ctx, httpClient, policy, func(attemptCtx context.Context) (*http.Request, error) {
		return http.NewRequestWithContext(attemptCtx, http.MethodGet, source, nil)
	})
	if err != nil {
		return "", fmt.Errorf("download remote audio: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("download remote audio returned status %d", response.StatusCode)
	}
	if response.ContentLength > maxVideoOutputBytes {
		return "", fmt.Errorf("audio output exceeds %d bytes", maxVideoOutputBytes)
	}

	format, ok := seedAudioOutputFormats[strings.ToLower(path.Ext(parsedURL.Path))]
	if !ok {
		mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
		format, ok = seedAudioOutputFormats[seedAudioOutputMediaTypes[strings.ToLower(mediaType)]]
	}
	if !ok {
		return "", fmt.Errorf("unsupported audio output type: %s", response.Header.Get("Content-Type"))
	}
	return storeOutputObject(ctx, response.Body, maxVideoOutputBytes, "audio", format[0], format[1], uploader, bucket, publicBase, provider)
}
