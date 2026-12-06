package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type R2 struct {
	provider      string
	accountID     string
	region        string
	accessKeyID   string
	secretKey     string
	sessionToken  string
	bucket        string
	publicBaseURL string
	http          *http.Client
	imds          *http.Client

	credsMu     sync.Mutex
	cachedCreds *awsCredentials
}

type awsCredentials struct {
	accessKeyID  string
	secretKey    string
	sessionToken string
	expires      time.Time
}

const imdsBaseURL = "http://169.254.169.254"

func NewR2(accountID, accessKeyID, secretKey, bucket, publicBaseURL string) *R2 {
	return &R2{
		provider:      "r2",
		accountID:     strings.TrimSpace(accountID),
		region:        "auto",
		accessKeyID:   strings.TrimSpace(accessKeyID),
		secretKey:     strings.TrimSpace(secretKey),
		bucket:        strings.TrimSpace(bucket),
		publicBaseURL: strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"),
		http:          &http.Client{Timeout: 30 * time.Second},
		imds:          &http.Client{Timeout: 2 * time.Second},
	}
}

func NewS3(region, bucket, publicBaseURL string) *R2 {
	region = strings.TrimSpace(region)
	if region == "" {
		region = "eu-north-1"
	}
	return &R2{
		provider:      "s3",
		region:        region,
		accessKeyID:   strings.TrimSpace(os.Getenv("AWS_ACCESS_KEY_ID")),
		secretKey:     strings.TrimSpace(os.Getenv("AWS_SECRET_ACCESS_KEY")),
		sessionToken:  strings.TrimSpace(os.Getenv("AWS_SESSION_TOKEN")),
		bucket:        strings.TrimSpace(bucket),
		publicBaseURL: strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"),
		http:          &http.Client{Timeout: 30 * time.Second},
		imds:          &http.Client{Timeout: 2 * time.Second},
	}
}

func (r *R2) Configured() bool {
	if r.bucket == "" {
		return false
	}
	if r.provider == "s3" {
		return r.region != ""
	}
	return r.accountID != "" && r.accessKeyID != "" && r.secretKey != ""
}

func (r *R2) isS3() bool {
	return r.provider == "s3"
}

func (r *R2) endpointHost() string {
	if r.isS3() {
		return fmt.Sprintf("%s.s3.%s.amazonaws.com", r.bucket, r.region)
	}
	return fmt.Sprintf("%s.r2.cloudflarestorage.com", r.accountID)
}

func (r *R2) objectPath(key string) string {
	key = strings.TrimLeft(key, "/")
	if r.isS3() {
		return "/" + escapePath(key)
	}
	return "/" + r.bucket + "/" + escapePath(key)
}

func (r *R2) Upload(ctx context.Context, key, contentType string, data []byte) (string, error) {
	if !r.Configured() {
		return "", errors.New("file storage is not configured")
	}
	key = strings.TrimLeft(key, "/")
	if key == "" {
		return "", errors.New("object key is required")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	creds, err := r.credentials(ctx)
	if err != nil {
		return "", err
	}

	host := r.endpointHost()
	objectPath := r.objectPath(key)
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
	if creds.sessionToken != "" {
		req.Header.Set("x-amz-security-token", creds.sessionToken)
	}

	headers := map[string]string{
		"content-type":         contentType,
		"host":                 host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if creds.sessionToken != "" {
		headers["x-amz-security-token"] = creds.sessionToken
	}
	canonicalHeaders, signedHeaders := canonicalizeHeaders(headers)
	canonicalRequest := strings.Join([]string{
		http.MethodPut,
		objectPath,
		"",
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, r.region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	signingKey := deriveSigningKey(creds.secretKey, dateStamp, r.region, "s3")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		creds.accessKeyID, scope, signedHeaders, signature)
	req.Header.Set("Authorization", authHeader)

	res, err := r.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return "", fmt.Errorf("file upload failed: %s %s", res.Status, string(raw))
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
	creds, err := r.credentials(context.Background())
	if err != nil {
		return ""
	}
	key = strings.TrimLeft(key, "/")
	host := r.endpointHost()
	objectPath := r.objectPath(key)

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, r.region)
	secs := int(expiry.Seconds())
	if secs <= 0 || secs > 604800 {
		secs = 604800
	}

	params := url.Values{}
	params.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	params.Set("X-Amz-Credential", fmt.Sprintf("%s/%s", creds.accessKeyID, scope))
	params.Set("X-Amz-Date", amzDate)
	params.Set("X-Amz-Expires", fmt.Sprintf("%d", secs))
	params.Set("X-Amz-SignedHeaders", "host")
	if creds.sessionToken != "" {
		params.Set("X-Amz-Security-Token", creds.sessionToken)
	}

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

	signingKey := deriveSigningKey(creds.secretKey, dateStamp, r.region, "s3")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
	return fmt.Sprintf("https://%s%s?%s&X-Amz-Signature=%s", host, objectPath, canonicalQuery, signature)
}

func (r *R2) credentials(ctx context.Context) (*awsCredentials, error) {
	if r.accessKeyID != "" && r.secretKey != "" {
		return &awsCredentials{
			accessKeyID:  r.accessKeyID,
			secretKey:    r.secretKey,
			sessionToken: r.sessionToken,
		}, nil
	}
	if !r.isS3() {
		return nil, errors.New("file storage credentials are not configured")
	}
	return r.instanceCredentials(ctx)
}

func (r *R2) instanceCredentials(ctx context.Context) (*awsCredentials, error) {
	r.credsMu.Lock()
	defer r.credsMu.Unlock()
	if r.cachedCreds != nil && time.Until(r.cachedCreds.expires) > 5*time.Minute {
		return r.cachedCreds, nil
	}

	token, err := r.imdsToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("file storage is not configured: %w", err)
	}
	roleRaw, err := r.imdsGet(ctx, token, "/latest/meta-data/iam/security-credentials/")
	if err != nil {
		return nil, fmt.Errorf("file storage is not configured: %w", err)
	}
	role := strings.TrimSpace(strings.Split(string(roleRaw), "\n")[0])
	if role == "" {
		return nil, errors.New("file storage is not configured: no instance role")
	}
	credRaw, err := r.imdsGet(ctx, token, "/latest/meta-data/iam/security-credentials/"+url.PathEscape(role))
	if err != nil {
		return nil, fmt.Errorf("file storage is not configured: %w", err)
	}
	var payload struct {
		AccessKeyID     string `json:"AccessKeyId"`
		SecretAccessKey string `json:"SecretAccessKey"`
		Token           string `json:"Token"`
		Expiration      string `json:"Expiration"`
	}
	if err := json.Unmarshal(credRaw, &payload); err != nil {
		return nil, fmt.Errorf("file storage is not configured: %w", err)
	}
	expiry, _ := time.Parse(time.RFC3339, payload.Expiration)
	creds := &awsCredentials{
		accessKeyID:  payload.AccessKeyID,
		secretKey:    payload.SecretAccessKey,
		sessionToken: payload.Token,
		expires:      expiry,
	}
	r.cachedCreds = creds
	return creds, nil
}

func (r *R2) imdsToken(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, imdsBaseURL+"/latest/api/token", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("X-aws-ec2-metadata-token-ttl-seconds", "21600")
	res, err := r.imds.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("instance metadata returned %s", res.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

func (r *R2) imdsGet(ctx context.Context, token, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imdsBaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("X-aws-ec2-metadata-token", token)
	}
	res, err := r.imds.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("instance metadata returned %s", res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 64<<10))
}

func canonicalizeHeaders(headers map[string]string) (string, string) {
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, strings.ToLower(k))
	}
	sort.Strings(keys)
	var builder strings.Builder
	for _, k := range keys {
		builder.WriteString(k)
		builder.WriteString(":")
		builder.WriteString(strings.TrimSpace(headers[k]))
		builder.WriteString("\n")
	}
	return builder.String(), strings.Join(keys, ";")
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
