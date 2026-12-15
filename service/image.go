package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"golang.org/x/image/webp"
)

// return image.Config, format, clean base64 string, error
func DecodeBase64ImageData(base64String string) (image.Config, string, string, error) {
	// 去除base64数据的URL前缀（如果有）
	if idx := strings.Index(base64String, ","); idx != -1 {
		base64String = base64String[idx+1:]
	}

	if len(base64String) == 0 {
		return image.Config{}, "", "", errors.New("base64 string is empty")
	}

	// 将base64字符串解码为字节切片
	decodedData, err := base64.StdEncoding.DecodeString(base64String)
	if err != nil {
		fmt.Println(common.LogText("Error: Failed to decode base64 string"))
		return image.Config{}, "", "", fmt.Errorf("failed to decode base64 string: %s", err.Error())
	}

	// 创建一个bytes.Buffer用于存储解码后的数据
	reader := bytes.NewReader(decodedData)
	config, format, err := getImageConfig(reader)
	return config, format, base64String, err
}

func DecodeBase64FileData(base64String string) (string, string, error) {
	var mimeType string
	var idx int
	idx = strings.Index(base64String, ",")
	if idx == -1 {
		_, file_type, base64, err := DecodeBase64ImageData(base64String)
		return "image/" + file_type, base64, err
	}
	mimeType = base64String[:idx]
	base64String = base64String[idx+1:]
	idx = strings.Index(mimeType, ";")
	if idx == -1 {
		_, file_type, base64, err := DecodeBase64ImageData(base64String)
		return "image/" + file_type, base64, err
	}
	mimeType = mimeType[:idx]
	idx = strings.Index(mimeType, ":")
	if idx == -1 {
		_, file_type, base64, err := DecodeBase64ImageData(base64String)
		return "image/" + file_type, base64, err
	}
	mimeType = mimeType[idx+1:]
	return mimeType, base64String, nil
}

// GetImageFromUrl 获取图片的类型和base64编码的数据
func GetImageFromUrl(url string) (mimeType string, data string, err error) {
	return GetImageFromUrlWithLimit(url, 0)
}

// GetImageFromUrlWithLimit 获取图片的类型和base64编码的数据，支持自定义大小限制
// maxSizeMB: 最大文件大小（MB），0 表示使用默认限制
func GetImageFromUrlWithLimit(url string, maxSizeMB int) (mimeType string, data string, err error) {
	mimeType, imageBytes, err := GetImageBytesFromUrlWithLimit(url, maxSizeMB)
	if err != nil {
		return "", "", err
	}
	return mimeType, base64.StdEncoding.EncodeToString(imageBytes), nil
}

// GetImageBytesFromUrl downloads an image and returns its original bytes and
// the number of connections the download used (0 when no HTTP download ran).
func GetImageBytesFromUrl(url string) (mimeType string, data []byte, attempts int, err error) {
	return downloadImageBytes(url, 0)
}

// GetImageBytesFromUrlWithLimit downloads an image without Base64-encoding it,
// allowing object-storage upload paths to preserve the original byte stream.
func GetImageBytesFromUrlWithLimit(url string, maxSizeMB int) (mimeType string, data []byte, err error) {
	mimeType, data, _, err = downloadImageBytes(url, maxSizeMB)
	return mimeType, data, err
}

func downloadImageBytes(url string, maxSizeMB int) (mimeType string, data []byte, attempts int, err error) {
	var body io.ReadCloser
	var stats *OutputDownloadStats
	defer func() { attempts = stats.Attempts() }()
	var contentType string
	var contentLength int64 = -1
	if objectKey, ownR2Input := r2OwnedInputImageKey(url); ownR2Input {
		startedAt := time.Now()
		client, _ := getR2Client()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		object, getErr := client.GetObject(ctx, &s3.GetObjectInput{
			Bucket: aws.String(strings.TrimSpace(os.Getenv("R2_BUCKET"))),
			Key:    aws.String(objectKey),
		})
		if getErr != nil {
			common.SysLog(fmt.Sprintf("image_reference_fetch source=r2_sdk result=error duration_ms=%.3f", time.Since(startedAt).Seconds()*1000))
			return "", nil, 0, fmt.Errorf("failed to download image from R2: %w", getErr)
		}
		body = object.Body
		contentType = aws.ToString(object.ContentType)
		if object.ContentLength != nil {
			contentLength = *object.ContentLength
		}
		defer func() {
			result := "ok"
			if err != nil {
				result = "error"
			}
			common.SysLog(fmt.Sprintf("image_reference_fetch source=r2_sdk result=%s duration_ms=%.3f", result, time.Since(startedAt).Seconds()*1000))
		}()
	} else {
		// The initial request is followed by at most three immediate HTTP 522/525 retries.
		const maxHTTPRetries = 3
		var resp *http.Response
		for retry := 0; retry <= maxHTTPRetries; retry++ {
			resp, stats, err = downloadImageResponse(url)
			if err != nil {
				return "", nil, 0, fmt.Errorf("failed to download image: %w", err)
			}
			if (resp.StatusCode != 522 && resp.StatusCode != 525) || retry == maxHTTPRetries {
				break
			}
			_ = resp.Body.Close()
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return "", nil, 0, fmt.Errorf("failed to download image: HTTP %d", resp.StatusCode)
		}
		body = resp.Body
		contentType = resp.Header.Get("Content-Type")
		contentLength = resp.ContentLength
	}
	defer body.Close()

	if contentType != "application/octet-stream" && !strings.HasPrefix(contentType, "image/") {
		return "", nil, 0, fmt.Errorf("invalid content type: %s, required image/*", contentType)
	}

	// Use custom limit or default
	var maxImageSize int64
	if maxSizeMB > 0 {
		maxImageSize = int64(maxSizeMB * 1024 * 1024)
	} else {
		maxImageSize = int64(constant.MaxFileDownloadMB * 1024 * 1024)
	}

	// Check Content-Length if available
	if contentLength > maxImageSize {
		return "", nil, 0, fmt.Errorf("image size %d exceeds maximum allowed size of %d bytes", contentLength, maxImageSize)
	}

	// Read one byte beyond the limit so an image exactly at the limit remains valid.
	limitReader := io.LimitReader(body, maxImageSize+1)
	buffer := &bytes.Buffer{}

	written, err := io.Copy(buffer, limitReader)
	if err != nil {
		return "", nil, 0, fmt.Errorf("failed to read image data: %w", err)
	}
	if written > maxImageSize {
		return "", nil, 0, fmt.Errorf("image size exceeds maximum allowed size of %d bytes", maxImageSize)
	}

	data = buffer.Bytes()
	mimeType = contentType

	// Handle application/octet-stream type
	if mimeType == "application/octet-stream" {
		_, detectedContentType, err := detectImageUploadFormat(data)
		if err != nil {
			return "", nil, 0, err
		}
		mimeType = detectedContentType
	}

	return mimeType, data, 0, nil
}

// downloadImageResponse fetches an image URL. Through the configured Worker
// it is a single request; directly it is an output download with low-speed
// retries on new connections (stats is nil for the Worker).
func downloadImageResponse(url string) (*http.Response, *OutputDownloadStats, error) {
	if system_setting.EnableWorker() {
		resp, err := DoDownloadRequest(url)
		return resp, nil, err
	}
	if err := ValidateSSRFProtectedFetchURL(url); err != nil {
		return nil, nil, fmt.Errorf("request reject: %v", err)
	}
	common.SysLog(common.LogText("downloading from origin: %s, reason: ", common.MaskSensitiveInfo(url)))
	return DownloadOutput(context.Background(), GetSSRFProtectedHTTPClient(), CurrentOutputDownloadPolicy(), func(ctx context.Context) (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	})
}

func r2OwnedInputImageKey(rawURL string) (string, bool) {
	baseURL := normalizeHTTPBaseURL(os.Getenv("R2_PUBLIC_BASE_URL"))
	if baseURL == "" || strings.TrimSpace(os.Getenv("R2_BUCKET")) == "" {
		return "", false
	}
	base, baseErr := url.Parse(baseURL)
	imageURL, imageErr := url.Parse(rawURL)
	if baseErr != nil || imageErr != nil || base.Scheme != "https" || base.Host == "" ||
		imageURL.Scheme != base.Scheme || !strings.EqualFold(imageURL.Host, base.Host) ||
		imageURL.User != nil || imageURL.RawQuery != "" || imageURL.ForceQuery || imageURL.Fragment != "" ||
		imageURL.EscapedPath() != imageURL.Path {
		return "", false
	}
	pathPrefix := strings.TrimSuffix(base.Path, "/") + "/"
	if !strings.HasPrefix(imageURL.Path, pathPrefix) {
		return "", false
	}
	objectPath := strings.TrimPrefix(imageURL.Path, pathPrefix)
	objectPrefix := ""
	for _, candidate := range []string{"tmp/input/", "gallery/input/"} {
		if strings.HasPrefix(objectPath, candidate) {
			objectPrefix = candidate
			break
		}
	}
	if objectPrefix == "" {
		return "", false
	}
	filename := strings.TrimPrefix(objectPath, objectPrefix)
	if !isTemporaryInputFilename(filename) {
		return "", false
	}
	format := temporaryInputFormats[strings.ToLower(filepath.Ext(filename))]
	if !strings.HasPrefix(format.ContentType, "image/") {
		return "", false
	}
	return objectPrefix + filename, true
}

func DecodeUrlImageData(imageUrl string) (image.Config, string, error) {
	response, err := DoDownloadRequest(imageUrl)
	if err != nil {
		common.SysLog(common.LogText("fail to get image from url: %s", err.Error()))
		return image.Config{}, "", err
	}
	defer response.Body.Close()

	if response.StatusCode != 200 {
		err = errors.New(fmt.Sprintf("fail to get image from url: %s", response.Status))
		return image.Config{}, "", err
	}

	mimeType := response.Header.Get("Content-Type")

	if mimeType != "application/octet-stream" && !strings.HasPrefix(mimeType, "image/") {
		return image.Config{}, "", fmt.Errorf("invalid content type: %s, required image/*", mimeType)
	}

	var readData []byte
	for _, limit := range []int64{1024 * 8, 1024 * 24, 1024 * 64} {
		common.SysLog(common.LogText("try to decode image config with limit: %d", limit))

		// 从response.Body读取更多的数据直到达到当前的限制
		additionalData := make([]byte, limit-int64(len(readData)))
		n, _ := io.ReadFull(response.Body, additionalData)
		readData = append(readData, additionalData[:n]...)

		// 使用io.MultiReader组合已经读取的数据和response.Body
		limitReader := io.MultiReader(bytes.NewReader(readData), response.Body)

		var config image.Config
		var format string
		config, format, err = getImageConfig(limitReader)
		if err == nil {
			return config, format, nil
		}
	}

	return image.Config{}, "", err // 返回最后一个错误
}

func getImageConfig(reader io.Reader) (image.Config, string, error) {
	// Read all data so we can retry with different decoders
	data, readErr := io.ReadAll(reader)
	if readErr != nil {
		return image.Config{}, "", fmt.Errorf("failed to read image data: %w", readErr)
	}

	// 读取图片的头部信息来获取图片尺寸
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err == nil {
		return config, format, nil
	}
	common.SysLog(common.LogText("fail to decode image config(gif, jpg, png): %s", err.Error()))

	config, err = webp.DecodeConfig(bytes.NewReader(data))
	if err == nil {
		return config, "webp", nil
	}
	common.SysLog(common.LogText("fail to decode image config(webp): %s", err.Error()))

	// Try HEIF/HEIC: parse ISOBMFF ispe box for dimensions
	if heifMime := detectHEIF(data); heifMime != "" {
		formatName := "heif"
		if heifMime == "image/heic" {
			formatName = "heic"
		}
		if w, h, ok := parseHEIFDimensions(data); ok {
			return image.Config{Width: w, Height: h}, formatName, nil
		}
		return image.Config{}, "", fmt.Errorf("failed to decode HEIF/HEIC image dimensions")
	}

	return image.Config{}, "", err
}
