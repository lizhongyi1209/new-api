package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type multiUploader struct {
	contentTypes map[string]string
	bodies       map[string]string
}

func (uploader *multiUploader) PutObject(_ context.Context, input *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	body, err := io.ReadAll(input.Body)
	uploader.contentTypes[*input.Key] = *input.ContentType
	uploader.bodies[*input.Key] = string(body)
	return &s3.PutObjectOutput{}, err
}

func seedAudioSource(files map[string]http.Response) *http.Client {
	return &http.Client{Transport: videoRoundTripper(func(request *http.Request) (*http.Response, error) {
		response, ok := files[request.URL.Path]
		if !ok {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		}
		body := request.URL.Path
		response.Body = io.NopCloser(bytes.NewReader([]byte(body)))
		if response.Header == nil {
			response.Header = make(http.Header)
		}
		return &response, nil
	})}
}

func storedKey(t *testing.T, link string) string {
	t.Helper()
	require.True(t, strings.HasPrefix(link, "https://upload.example/output/"), link)
	return strings.TrimPrefix(link, "https://upload.example/")
}

// Every file a Seed Audio reply links to is stored with its own type, and the
// reply keeps everything else, so the client never receives a vendor link.
func TestStoreSeedAudioFilesStoresEveryLinkedFile(t *testing.T) {
	reply := []byte(`{"id":"cg-1","content":{"audios":[` +
		`{"url":"https://tos.example/a/speaker.mp3?X-Tos-Expires=86400","description":"人声","type":"speaker"},` +
		`{"url":"https://tos.example/a/bgm","type":"bgm"}],` +
		`"subtitles":[{"format":"srt","url":"https://tos.example/a/sub.srt"}],` +
		`"subtitles_source":[{"format":"jsonl","url":"https://tos.example/a/src.jsonl"}],` +
		`"video_url":"https://tos.example/a/dubbed.mp4"},` +
		`"output_format":"mp3","usage":{"duration_ms":5760,"final_duration_ms":5760}}`)
	wav := make(http.Header)
	wav.Set("Content-Type", "audio/x-wav")
	client := seedAudioSource(map[string]http.Response{
		"/a/speaker.mp3": {StatusCode: http.StatusOK},
		"/a/bgm":         {StatusCode: http.StatusOK, Header: wav},
		"/a/sub.srt":     {StatusCode: http.StatusOK},
		"/a/src.jsonl":   {StatusCode: http.StatusOK},
		"/a/dubbed.mp4":  {StatusCode: http.StatusOK},
	})
	uploader := &multiUploader{contentTypes: map[string]string{}, bodies: map[string]string{}}

	stored, err := storeSeedAudioFiles(context.Background(), reply, client, uploader, "bucket", "https://upload.example", "R2")
	require.NoError(t, err)

	expected := map[string][2]string{
		"content.audios.0.url":           {"audio/mpeg", "/a/speaker.mp3"},
		"content.audios.1.url":           {"audio/wav", "/a/bgm"},
		"content.subtitles.0.url":        {"application/x-subrip", "/a/sub.srt"},
		"content.subtitles_source.0.url": {"application/jsonl", "/a/src.jsonl"},
		"content.video_url":              {"video/mp4", "/a/dubbed.mp4"},
	}
	for field, want := range expected {
		key := storedKey(t, gjson.GetBytes(stored, field).String())
		assert.Equal(t, want[0], uploader.contentTypes[key], field)
		assert.Equal(t, want[1], uploader.bodies[key], field)
	}
	assert.Len(t, uploader.bodies, len(expected))
	assert.True(t, strings.HasSuffix(gjson.GetBytes(stored, "content.audios.1.url").String(), ".wav"))
	assert.Equal(t, "人声", gjson.GetBytes(stored, "content.audios.0.description").String())
	assert.Equal(t, "speaker", gjson.GetBytes(stored, "content.audios.0.type").String())
	assert.Equal(t, int64(5760), gjson.GetBytes(stored, "usage.duration_ms").Int())
	assert.Equal(t, "cg-1", gjson.GetBytes(stored, "id").String())
}

// A file that cannot be stored fails the whole reply, so the caller keeps the
// vendor links rather than a mix of stored and expired ones.
func TestStoreSeedAudioFilesFailsWhenAFileCannotBeStored(t *testing.T) {
	reply := []byte(`{"content":{"audios":[{"url":"https://tos.example/a/ok.mp3"},{"url":"https://tos.example/a/gone.mp3"}]}}`)
	client := seedAudioSource(map[string]http.Response{"/a/ok.mp3": {StatusCode: http.StatusOK}})
	uploader := &multiUploader{contentTypes: map[string]string{}, bodies: map[string]string{}}

	_, err := storeSeedAudioFiles(context.Background(), reply, client, uploader, "bucket", "https://upload.example", "R2")
	require.ErrorContains(t, err, "content.audios.1.url")
}

// Strategies other than R2 and OSS deliver the vendor links unchanged.
func TestStoreSeedAudioOutputsKeepsLinksWithoutDurableStorage(t *testing.T) {
	reply := []byte(`{"content":{"audios":[{"url":"https://tos.example/a/ok.mp3"}]}}`)
	for _, strategy := range []string{"", dto.ImageOutputStrategyPassthrough} {
		stored, err := StoreSeedAudioOutputs(context.Background(), reply, strategy, "")
		require.NoError(t, err)
		assert.Equal(t, string(reply), string(stored), strategy)
	}
}
