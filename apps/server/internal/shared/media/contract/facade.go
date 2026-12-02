// Package contract media 对外契约：上传、URL、绑定与引用计数。
package contract

import (
	"context"
	"time"
)

// File 媒体文件。
type File struct {
	ID        int64  `json:"id,string"`
	Bucket    string `json:"bucket"`
	ObjectKey string `json:"object_key"`
	Mime      string `json:"mime"`
	SizeBytes int64  `json:"size_bytes"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	RefCount  int    `json:"ref_count"`
}

// UploadTicket 直传凭证。
// 表单直传（POST Object）用 UploadURL + Fields；不带 Fields 时表示服务端上传或历史 PUT 直传。
type UploadTicket struct {
	FileID    int64             `json:"file_id,string"`
	UploadURL string            `json:"upload_url"`
	Fields    map[string]string `json:"fields,omitempty"`
	ExpiresAt time.Time         `json:"expires_at"`
}

// Facade media 对外接口。
type Facade interface {
	// Upload 申请预签名直传（JPG/JPEG/PNG ≤5MB；封面 16:9 最小 750×422）。
	Upload(ctx context.Context, mime string, sizeBytes int64, purpose string) (UploadTicket, error)
	// URL 访问地址（spec 如缩略图规格）。
	URL(ctx context.Context, fileID int64, spec string) (string, error)
	// Raw 读取图片原始字节（内部服务使用，如 OCR）。
	Raw(ctx context.Context, fileID int64) (mime string, data []byte, err error)
	// Bind 记录引用（引用计数+1）。
	Bind(ctx context.Context, fileID int64, ownerRef string) error
	// Own 设置文件归属但不增加引用计数（用于身份证/资质等私有材料）。
	Own(ctx context.Context, fileID int64, ownerRef string) error
	// Unbind 解除引用（归零进孤儿清理队列）。
	Unbind(ctx context.Context, fileID int64, ownerRef string) error
	// PurgeUnreferenced 立即删除无引用的媒体对象与元数据（账号注销清理）。
	PurgeUnreferenced(ctx context.Context, fileID int64) error
}
