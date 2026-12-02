package oss

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"catcube/internal/ports"
)

// postPolicyDoc OSS PostObject 的 policy 文档。
type postPolicyDoc struct {
	Expiration string `json:"expiration"`
	Conditions []any  `json:"conditions"`
}

// buildPostPolicy 生成 policy（base64）与签名。
// 约束三条：bucket、key 精确匹配、content-length-range（这才是 PUT 预签名做不到的部分）。
func buildPostPolicy(secret, bucket, objectKey, mime string, maxSize int64, expiry time.Time) (policyB64, signature string, err error) {
	if bucket == "" || objectKey == "" {
		return "", "", fmt.Errorf("oss: bucket/key 不能为空")
	}
	if maxSize <= 0 {
		return "", "", fmt.Errorf("oss: maxSize 必须为正")
	}
	conds := []any{
		map[string]string{"bucket": bucket},
		[]any{"content-length-range", 1, maxSize},
		[]any{"eq", "$key", objectKey},
	}
	if mime != "" {
		conds = append(conds, []any{"eq", "$Content-Type", mime})
	}
	doc := postPolicyDoc{
		Expiration: expiry.UTC().Format("2006-01-02T15:04:05.000Z"),
		Conditions: conds,
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return "", "", err
	}
	policyB64 = base64.StdEncoding.EncodeToString(raw)
	mac := hmac.New(sha1.New, []byte(secret))
	_, _ = mac.Write([]byte(policyB64))
	return policyB64, base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

// PostPolicy 生成受限的表单直传凭证（POST Object）。
// 相比 PresignUpload 的 PUT 预签名，policy 里的 content-length-range 能让存储层直接拒绝超大对象。
func (c *Client) PostPolicy(ctx context.Context, bucket, objectKey, mime string, maxSize int64, ttl time.Duration) (ports.PostPolicy, error) {
	if c.disabled {
		return ports.PostPolicy{}, ErrDisabled
	}
	if c.Endpoint == "" {
		return ports.PostPolicy{}, fmt.Errorf("oss: 未配置对象存储")
	}
	if err := c.requireKeys(); err != nil {
		return ports.PostPolicy{}, err
	}
	_ = ctx
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	expiry := c.now().Add(ttl)
	policy, sig, err := buildPostPolicy(c.secretKey, bucket, objectKey, mime, maxSize, expiry)
	if err != nil {
		return ports.PostPolicy{}, err
	}
	u, err := c.objectURL(bucket, "")
	if err != nil {
		return ports.PostPolicy{}, err
	}
	// 表单直传目标是 bucket 根路径（objectURL 已拼上 /bucket/）
	fields := map[string]string{
		"key":                   objectKey,
		"policy":                policy,
		"OSSAccessKeyId":        c.accessKey,
		"Signature":             sig,
		"success_action_status": "200",
	}
	if mime != "" {
		fields["Content-Type"] = mime
	}
	return ports.PostPolicy{URL: u.String(), Fields: fields}, nil
}

var _ ports.PostPolicyProvider = (*Client)(nil)
