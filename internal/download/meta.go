// meta.go 负责 <dest>.truxpart / <dest>.truxmeta 的命名与续传元数据读写（SPEC DL-02）。
package download

import (
	"encoding/json"
	"errors"
	"os"
)

// 临时文件后缀：.truxpart 存放未完成数据，.truxmeta 存放续传元数据。
const (
	partSuffix = ".truxpart"
	metaSuffix = ".truxmeta"
)

// segmentInfo 是某一段的续传状态：字节区间与已写入长度。
type segmentInfo struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
	Done  int64 `json:"done"`
}

// partMeta 是 <dest>.truxmeta 的 JSON 内容。
type partMeta struct {
	URL          string        `json:"url"`
	ETag         string        `json:"etag,omitempty"`
	LastModified string        `json:"last_modified,omitempty"`
	Total        int64         `json:"total"`
	Segments     []segmentInfo `json:"segments,omitempty"`
}

// partPath 返回临时数据文件路径。
func partPath(dest string) string { return dest + partSuffix }

// metaPath 返回续传元数据文件路径。
func metaPath(dest string) string { return dest + metaSuffix }

// loadPartMeta 读取续传元数据。
func loadPartMeta(target string) (*partMeta, error) {
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	var meta partMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, err
	}
	if meta.URL == "" || meta.Total < 0 {
		return nil, errors.New(errMetaInvalidText)
	}
	return &meta, nil
}

// savePartMeta 原子写入续传元数据（先写 .tmp 再 rename）。
func savePartMeta(target string, meta *partMeta) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	temp := target + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temp, target); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

// removeFile 尽力删除文件，不关心是否本来就不存在。
func removeFile(target string) {
	if target == "" {
		return
	}
	_ = os.Remove(target)
}
