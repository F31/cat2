// Package cos 腾讯云 COS 适配器（XML API + q-sign-algorithm=sha1）。
// 只依赖标准库，支持服务端 Put/Open/Delete 与小程序直传预签名。
package cos

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"catcube/internal/ports"
)

// Client 腾讯云 COS 客户端。
type Client struct {
	Bucket    string
	Region    string
	Domain    string // 可选：CDN/自定义域名（不带协议也可）
	SecretID  string
	SecretKey string
	HTTP      *http.Client
	now       func() time.Time
}

func New(bucket, region, domain, secretID, secretKey string) *Client {
	return &Client{
		Bucket: strings.TrimSpace(bucket), Region: strings.TrimSpace(region), Domain: strings.TrimSpace(domain),
		SecretID: secretID, SecretKey: secretKey, HTTP: &http.Client{Timeout: 30 * time.Second}, now: time.Now,
	}
}

func (c *Client) host() string {
	return c.Bucket + ".cos." + c.Region + ".myqcloud.com"
}

func (c *Client) endpointURL(key string) string {
	return "https://" + c.host() + "/" + strings.TrimLeft(key, "/")
}

func (c *Client) objectURL(key string) string {
	if c.Domain != "" {
		d := strings.TrimRight(c.Domain, "/")
		if !strings.Contains(d, "://") {
			d = "https://" + d
		}
		return d + "/" + strings.TrimLeft(key, "/")
	}
	return c.endpointURL(key)
}

func (c *Client) valid() error {
	switch {
	case c.Bucket == "":
		return fmt.Errorf("cos: 未配置 Bucket")
	case c.Region == "":
		return fmt.Errorf("cos: 未配置 Region")
	case c.SecretID == "" || c.SecretKey == "":
		return fmt.Errorf("cos: 未配置 SecretID/SecretKey")
	}
	return nil
}

// sign 生成 COS 请求签名；headerNames 必须与实际发送的请求头一致且小写。
func (c *Client) sign(method, key string, query url.Values, headers map[string]string, start, end int64) (string, string, string) {
	signTime := fmt.Sprintf("%d;%d", start, end)
	keyTime := signTime

	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, strings.ToLower(name))
	}
	sort.Strings(names)
	var ch strings.Builder
	for i, name := range names {
		if i > 0 {
			ch.WriteString("&")
		}
		ch.WriteString(strings.ToLower(name))
		ch.WriteString("=")
		ch.WriteString(url.QueryEscape(headers[name]))
	}

	qnames := make([]string, 0, len(query))
	for name := range query {
		qnames = append(qnames, strings.ToLower(name))
	}
	sort.Strings(qnames)
	var canonicalQuery strings.Builder
	for i, name := range qnames {
		if i > 0 {
			canonicalQuery.WriteString("&")
		}
		canonicalQuery.WriteString(url.QueryEscape(name))
		canonicalQuery.WriteString("=")
		canonicalQuery.WriteString(url.QueryEscape(query.Get(name)))
	}

	canonicalRequest := method + "\n" +
		"/" + strings.TrimLeft(key, "/") + "\n" +
		canonicalQuery.String() + "\n" +
		ch.String() + "\n"

	sum := sha1.Sum([]byte(canonicalRequest))
	stringToSign := "sha1\n" + signTime + "\n" + hex.EncodeToString(sum[:]) + "\n"
	signKey := hmacSHA1([]byte(c.SecretKey), keyTime)
	signature := hmacSHA1(signKey, stringToSign)
	headerList := strings.Join(names, ";")
	paramList := strings.Join(qnames, ";")
	return hex.EncodeToString(signature), headerList, paramList
}

func hmacSHA1(key []byte, data string) []byte {
	h := hmac.New(sha1.New, key)
	_, _ = h.Write([]byte(data))
	return h.Sum(nil)
}

func (c *Client) do(ctx context.Context, method, key string, body io.Reader, query url.Values) (*http.Response, error) {
	if err := c.valid(); err != nil {
		return nil, err
	}
	if query == nil {
		query = url.Values{}
	}
	headers := map[string]string{"host": c.host()}
	if method == http.MethodPut {
		headers["content-type"] = "application/octet-stream"
	}
	now := c.now().Unix()
	sig, headerList, paramList := c.sign(method, key, query, headers, now-60, now+3600)
	u, err := url.Parse(c.endpointURL(key))
	if err != nil {
		return nil, err
	}
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.Host = c.host()
	req.Header.Set("Authorization", fmt.Sprintf(
		"q-sign-algorithm=sha1&q-ak=%s&q-sign-time=%d;%d&q-key-time=%s&q-header-list=%s&q-url-param-list=%s&q-signature=%s",
		c.SecretID, now-60, now+3600, fmt.Sprintf("%d;%d", now-60, now+3600), headerList, paramList, sig))
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("cos: %s %s 返回 %d: %s", method, key, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return resp, nil
}

// StatObject 读取对象元信息（HEAD，COS 签名）。
// 预签名 PUT 无法约束 Content-Length，直传完成后由调用方用它兜底核验尺寸与类型。
func (c *Client) StatObject(ctx context.Context, _ string, key string) (ports.ObjectInfo, error) {
	resp, err := c.do(ctx, http.MethodHead, key, nil, nil)
	if err != nil {
		return ports.ObjectInfo{}, err
	}
	defer resp.Body.Close()
	size := resp.ContentLength
	if v := resp.Header.Get("Content-Length"); v != "" {
		if n, perr := strconv.ParseInt(v, 10, 64); perr == nil {
			size = n
		}
	}
	return ports.ObjectInfo{Size: size, ContentType: resp.Header.Get("Content-Type")}, nil
}

var _ ports.ObjectStatter = (*Client)(nil)

func (c *Client) Put(ctx context.Context, _ string, key string, r io.Reader) error {
	resp, err := c.do(ctx, http.MethodPut, key, r, nil)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

func (c *Client) Open(ctx context.Context, _ string, key string) (io.ReadCloser, error) {
	resp, err := c.do(ctx, http.MethodGet, key, nil, nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (c *Client) Delete(ctx context.Context, _ string, key string) error {
	resp, err := c.do(ctx, http.MethodDelete, key, nil, nil)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

func (c *Client) URL(_ context.Context, _ string, key string, _ string) (string, error) {
	return c.objectURL(key), nil
}

// PresignUpload 生成 15 分钟 PUT 直传地址（客户端需使用 Content-Type: application/octet-stream）。
func (c *Client) PresignUpload(_ context.Context, _ string, key, _ string, ttl time.Duration) (string, error) {
	if err := c.valid(); err != nil {
		return "", err
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	now := c.now().Unix()
	start, end := now-60, now+int64(ttl.Seconds())
	query := url.Values{}
	sig, headerList, paramList := c.sign(http.MethodPut, key, query, map[string]string{
		"host": c.host(), "content-type": "application/octet-stream",
	}, start, end)
	u, err := url.Parse(c.endpointURL(key))
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("q-sign-algorithm", "sha1")
	q.Set("q-ak", c.SecretID)
	q.Set("q-sign-time", fmt.Sprintf("%d;%d", start, end))
	q.Set("q-key-time", fmt.Sprintf("%d;%d", start, end))
	q.Set("q-header-list", headerList)
	q.Set("q-url-param-list", paramList)
	q.Set("q-signature", sig)
	u.RawQuery = q.Encode()
	return u.String(), nil
}
