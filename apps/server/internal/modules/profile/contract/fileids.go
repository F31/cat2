package contract

import (
	"encoding/json"
	"strconv"
	"strings"
)

// FileID 媒体文件 ID：前端以字符串传输（雪花 ID 超出 JS 安全整数），
// 同时兼容数字形式，避免 "参数错误"。
type FileID int64

func (f FileID) MarshalJSON() ([]byte, error) {
	return json.Marshal(strconv.FormatInt(int64(f), 10))
}

func (f *FileID) UnmarshalJSON(data []byte) error {
	s := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return err
	}
	*f = FileID(n)
	return nil
}

// FileIDList 媒体文件 ID 列表（元素同样兼容字符串/数字）。
type FileIDList []int64

func (l FileIDList) MarshalJSON() ([]byte, error) {
	out := make([]string, 0, len(l))
	for _, id := range l {
		out = append(out, strconv.FormatInt(id, 10))
	}
	return json.Marshal(out)
}

func (l *FileIDList) UnmarshalJSON(data []byte) error {
	var raws []json.RawMessage
	if err := json.Unmarshal(data, &raws); err != nil {
		return err
	}
	out := make([]int64, 0, len(raws))
	for _, raw := range raws {
		s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
		if s == "" || s == "null" {
			continue
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return err
		}
		out = append(out, n)
	}
	*l = out
	return nil
}

// Int16 兼容字符串/数字的整数（前端有时以字符串传枚举/ID）。
type Int16 int16

func (n Int16) MarshalJSON() ([]byte, error) {
	return json.Marshal(int64(n))
}

func (n *Int16) UnmarshalJSON(data []byte) error {
	s := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if s == "" || s == "null" {
		*n = 0
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 16)
	if err != nil {
		return err
	}
	*n = Int16(v)
	return nil
}
