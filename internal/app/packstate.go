// packstate.go 负责附加包启停状态 packs.json 的读写（PACKAGING PK-20 / PN-05）：
// 状态只写 ~/.config/trux-toolbox/packs.json，不写包目录（包升级/重装后保持）。
package app

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// packStateFileName 是附加包启停状态文件名（PN-05）。
const packStateFileName = "packs.json"

// packStateDoc 是 packs.json 的已知结构；未知顶层字段由读写时原样保留。
type packStateDoc struct {
	Disabled []string `json:"disabled"`
}

// loadPackState 读取 dir 下的附加包启停状态。
//
// 返回 map[name]true 表示该包被停用。文件不存在视为全部启用且不报错；
// 文件损坏/不可读返回 warning（A-11），并按全部启用继续。
func loadPackState(dir string) (map[string]bool, string) {
	state := map[string]bool{}
	if dir == "" {
		return state, ""
	}
	data, err := os.ReadFile(filepath.Join(dir, packStateFileName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return state, ""
		}
		return state, noticePackStateReadFailedPrefix + err.Error()
	}
	var doc packStateDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return state, noticePackStateCorrupt
	}
	for _, name := range doc.Disabled {
		name = strings.TrimSpace(name)
		if name != "" {
			state[name] = true
		}
	}
	return state, ""
}

// savePackState 原子写入附加包启停状态（保留未知顶层字段、0600/保留原权限）。
func savePackState(dir string, disabled map[string]bool) error {
	if dir == "" {
		return errNoConfigDir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	doc := readJSONDoc(dir, packStateFileName)
	names := make([]string, 0, len(disabled))
	for name, off := range disabled {
		if off && strings.TrimSpace(name) != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	encoded, err := json.Marshal(names)
	if err != nil {
		return err
	}
	doc["disabled"] = encoded
	return writeJSONDoc(dir, packStateFileName, doc)
}
