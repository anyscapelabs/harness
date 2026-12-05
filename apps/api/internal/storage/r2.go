package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type R2 struct {
	accountID     string
	accessKeyID   string
	secretKey     string
	bucket        string
	publicBaseURL string
	http          *http.Client
}

func NewR2(accountID, accessKeyID, secretKey, bucket, publicBaseURL string) *R2 {
	return &R2{
		accountID:     strings.TrimSpace(accountID),
		accessKeyID:   strings.TrimSpace(accessKeyID),
		secretKey:     strings.TrimSpace(secretKey),
		bucket:        strings.TrimSpace(bucket),
		publicBaseURL: strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"),
		http:          &http.Client{Timeout: 30 * time.Second},
	}
}

func (r *R2) Configured() bool {
	return r.accountID != "" && r.accessKeyID != "" && r.secretKey != "" && r.bucket != ""
}

func (r *R2) endpointHost() string {
	return fmt.Sprintf("%s.r2.cloudflarestorage.com", r.accountID)
}

func (r *R2) Upload(ctx context.Context, key, contentType string, data []byte) (string, error) {
	if !r.Configured() {
		return "", errors.New("r2 storage is not configured")
	}
	key = strings.TrimLeft(key, "/")
	if key == "" {
		return "", errors.New("object key is required")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	host := r.endpointHost()
	objectPath := "/" + r.bucket + "/" + escapePath(key)
	endpoint := "https://" + host + objectPath

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256Hex(data)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Host", host)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	canonicalHeaders := fmt.Sprintf("content-type:%s\nhost:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
		contentType, host, payloadHash, amzDate)
	signedHeaders := "content-type;host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		http.MethodPut,
		objectPath,
		"",
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := fmt.Sprintf("%s/auto/s3/aws4_request", dateStamp)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	signingKey := deriveSigningKey(r.secretKey, dateStamp, "auto", "s3")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		r.accessKeyID, scope, signedHeaders, signature)
	req.Header.Set("Authorization", authHeader)

	res, err := r.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return "", fmt.Errorf("r2 upload failed: %s %s", res.Status, string(raw))
	}

	return r.URL(key), nil
}

func (r *R2) URL(key string) string {
	key = strings.TrimLeft(key, "/")
	if r.publicBaseURL != "" {
		return r.publicBaseURL + "/" + escapePath(key)
	}
	return r.PresignGet(key, 7*24*time.Hour)
}

func (r *R2) PresignGet(key string, expiry time.Duration) string {
	if !r.Configured() {
		return ""
	}
	key = strings.TrimLeft(key, "/")
	host := r.endpointHost()
	objectPath := "/" + r.bucket + "/" + escapePath(key)

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	scope := fmt.Sprintf("%s/auto/s3/aws4_request", dateStamp)
	secs := int(expiry.Seconds())
	if secs <= 0 || secs > 604800 {
		secs = 604800
	}

	params := url.Values{}
	params.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	params.Set("X-Amz-Credential", fmt.Sprintf("%s/%s", r.accessKeyID, scope))
	params.Set("X-Amz-Date", amzDate)
	params.Set("X-Amz-Expires", fmt.Sprintf("%d", secs))
	params.Set("X-Amz-SignedHeaders", "host")

	canonicalQuery := encodeCanonicalQuery(params)
	canonicalHeaders := fmt.Sprintf("host:%s\n", host)
	canonicalRequest := strings.Join([]string{
		http.MethodGet,
		objectPath,
		canonicalQuery,
		canonicalHeaders,
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")

	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	signingKey := deriveSigningKey(r.secretKey, dateStamp, "auto", "s3")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
	return fmt.Sprintf("https://%s%s?%s&X-Amz-Signature=%s", host, objectPath, canonicalQuery, signature)
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func encodeCanonicalQuery(params url.Values) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(params.Get(k)))
	}
	return strings.Join(parts, "&")
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func deriveSigningKey(secret, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}
