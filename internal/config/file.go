package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// MasterKeyField 是 config.json 中持久化主密钥的字段名。
	MasterKeyField = "masterKey"
	// MasterKeyPreviousField 是 config.json 中旧主密钥字段名（可选，字符串或字符串数组）。
	MasterKeyPreviousField = "masterKeyPrevious"
	// SchemaVersionField 是 config.json 中已应用数据库迁移版本号的字段名。
	SchemaVersionField = "schemaVersion"
)

// ReadConfigDocument 读取配置文件为原始 JSON 字段映射，保留调用方未识别的字段。
// 文件不存在时 exists=false 且不返回错误；空文件返回空映射。
func ReadConfigDocument(path string) (doc map[string]json.RawMessage, raw []byte, exists bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]json.RawMessage{}, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("读取配置 %s 失败: %w", path, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return map[string]json.RawMessage{}, data, true, nil
	}
	var parsed map[string]json.RawMessage
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, data, true, fmt.Errorf("解析配置 %s 失败: %w", path, err)
	}
	if parsed == nil {
		parsed = map[string]json.RawMessage{}
	}
	return parsed, data, true, nil
}

// MarshalConfigDocument 将配置字段映射序列化为两空格缩进并带末尾换行的 JSON。
func MarshalConfigDocument(doc map[string]json.RawMessage) ([]byte, error) {
	merged, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("序列化配置失败: %w", err)
	}
	merged = append(merged, '\n')
	return merged, nil
}

// WriteConfigFileAtomic 通过同目录临时文件 + fsync + rename 原子写入配置文件。
// 配置文件可能包含主密钥，权限尽量收紧为 0600。
func WriteConfigFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-config-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return nil
}

// UpdateConfigFile 读取现有配置文件，经 mutate 修改后原子写回；未变更时不改写文件。
func UpdateConfigFile(path string, mutate func(doc map[string]json.RawMessage) (bool, error)) (bool, error) {
	doc, _, exists, err := ReadConfigDocument(path)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, fmt.Errorf("配置文件 %s 不存在", path)
	}
	changed, err := mutate(doc)
	if err != nil {
		return false, err
	}
	if !changed {
		return false, nil
	}
	data, err := MarshalConfigDocument(doc)
	if err != nil {
		return false, err
	}
	if err := WriteConfigFileAtomic(path, data); err != nil {
		return false, fmt.Errorf("写入配置文件 %s 失败: %w", path, err)
	}
	return true, nil
}

// SetConfigFields 更新配置文件中的若干字段，保留原有全部字段与值；值未变化时跳过写入。
func SetConfigFields(path string, fields map[string]any) (bool, error) {
	return UpdateConfigFile(path, func(doc map[string]json.RawMessage) (bool, error) {
		changed := false
		for key, value := range fields {
			raw, err := json.Marshal(value)
			if err != nil {
				return false, fmt.Errorf("序列化配置字段 %s 失败: %w", key, err)
			}
			if existing, ok := doc[key]; ok && compactJSON(existing) == compactJSON(raw) {
				continue
			}
			doc[key] = json.RawMessage(raw)
			changed = true
		}
		return changed, nil
	})
}

// SetConfigField 更新配置文件中的单个字段。
func SetConfigField(path, key string, value any) (bool, error) {
	return SetConfigFields(path, map[string]any{key: value})
}

func compactJSON(raw []byte) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return strings.TrimSpace(string(raw))
	}
	return buf.String()
}
