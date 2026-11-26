//go:build integration

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"testing"
)

// 跨账号媒体隔离：A 的证件材料，B 不能取签名 URL；A 本人可以。
func TestIntegrationMediaOwnerIsolation(t *testing.T) {
	h := newTestApp(t)
	aID, aTok := loginUser(t, h)
	_, bTok := loginUser(t, h)

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", "id.png")
	_, _ = part.Write([]byte("\x89PNG\r\n\x1a\nfake-image-bytes"))
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/api/mp/v1/media/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+aTok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var up envelope
	if err := json.NewDecoder(resp.Body).Decode(&up); err != nil {
		t.Fatal(err)
	}
	var data struct {
		FileID string `json:"file_id"`
	}
	_ = json.Unmarshal(up.Data, &data)
	if resp.StatusCode != http.StatusOK || data.FileID == "" {
		t.Fatalf("上传失败: %d %+v", resp.StatusCode, up)
	}
	if _, err := h.app.Pool.Exec(t.Context(),
		`UPDATE med_file SET owner_ref=jsonb_build_object('ref',$1) WHERE id=$2`,
		fmt.Sprintf("user:%d", aID), data.FileID); err != nil {
		t.Fatal(err)
	}

	if status, _ := h.do(http.MethodGet, "/api/mp/v1/media/"+data.FileID, bTok, nil); status != http.StatusForbidden {
		t.Fatalf("其他账号读取私有材料应 403，实际 %d", status)
	}
	if status, env := h.do(http.MethodGet, "/api/mp/v1/media/"+data.FileID, aTok, nil); status != http.StatusOK || env.Code != 0 {
		t.Fatalf("本人读取私有材料应成功: %d %+v", status, env)
	}
}
