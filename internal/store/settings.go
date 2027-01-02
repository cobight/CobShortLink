package store

import (
	"context"
	"database/sql"

	"github.com/cobight/CobShortLink/internal/model"
)

// GetAppSettings 读取单一全局集成配置行（id=1）；缺失时返回全空默认值。
// 所有配置值列在应用层解密后返回。
func (s *Store) GetAppSettings(ctx context.Context) (*model.AppSettings, error) {
	out := &model.AppSettings{ID: 1}
	var updatedBy sql.NullInt64
	var amapKey, amapCode, s3Endpoint, s3Region, s3Bucket, s3AccessKey, s3Secret, s3Prefix, s3Public string
	err := s.db.QueryRowContext(ctx, `SELECT a.id, a.amap_js_api_key, a.amap_security_js_code,
		a.s3_endpoint, a.s3_region, a.s3_bucket, a.s3_access_key_id, a.s3_secret_access_key,
		a.s3_path_prefix, a.s3_public_base_url, a.updated_by, a.updated_at,
		COALESCE(NULLIF(TRIM(u.display_name), ''), u.username, '')
		FROM app_settings a LEFT JOIN users u ON u.id = a.updated_by
		WHERE a.id = 1`).Scan(
		&out.ID, &amapKey, &amapCode,
		&s3Endpoint, &s3Region, &s3Bucket, &s3AccessKey, &s3Secret,
		&s3Prefix, &s3Public, &updatedBy, &out.UpdatedAt, &out.UpdatedByName)
	if err == sql.ErrNoRows {
		return out, nil
	}
	if err != nil {
		return nil, translate(err)
	}
	id := out.ID
	fields := []struct {
		column string
		raw    string
		target *string
	}{
		{"amap_js_api_key", amapKey, &out.AmapJSAPIKey},
		{"amap_security_js_code", amapCode, &out.AmapSecurityJSCode},
		{"s3_endpoint", s3Endpoint, &out.S3Endpoint},
		{"s3_region", s3Region, &out.S3Region},
		{"s3_bucket", s3Bucket, &out.S3Bucket},
		{"s3_access_key_id", s3AccessKey, &out.S3AccessKeyID},
		{"s3_secret_access_key", s3Secret, &out.S3SecretAccessKey},
		{"s3_path_prefix", s3Prefix, &out.S3PathPrefix},
		{"s3_public_base_url", s3Public, &out.S3PublicBaseURL},
	}
	for _, f := range fields {
		plain, err := s.decryptField("app_settings", f.column, id, f.raw)
		if err != nil {
			return nil, err
		}
		*f.target = plain
	}
	if updatedBy.Valid {
		v := updatedBy.Int64
		out.UpdatedBy = &v
	}
	return out, nil
}

// SaveAppSettings 以单行 UPSERT 保存全局集成配置并更新 updated_by/updated_at。
// 所有配置值列在落库前使用记录 ID=1 加密。
func (s *Store) SaveAppSettings(ctx context.Context, in *model.AppSettings) error {
	ts := now()
	const recordID int64 = 1
	encrypt := func(column, plain string) (string, error) {
		return s.encryptField("app_settings", column, recordID, plain)
	}
	amapKey, err := encrypt("amap_js_api_key", in.AmapJSAPIKey)
	if err != nil {
		return err
	}
	amapCode, err := encrypt("amap_security_js_code", in.AmapSecurityJSCode)
	if err != nil {
		return err
	}
	s3Endpoint, err := encrypt("s3_endpoint", in.S3Endpoint)
	if err != nil {
		return err
	}
	s3Region, err := encrypt("s3_region", in.S3Region)
	if err != nil {
		return err
	}
	s3Bucket, err := encrypt("s3_bucket", in.S3Bucket)
	if err != nil {
		return err
	}
	s3Access, err := encrypt("s3_access_key_id", in.S3AccessKeyID)
	if err != nil {
		return err
	}
	s3Secret, err := encrypt("s3_secret_access_key", in.S3SecretAccessKey)
	if err != nil {
		return err
	}
	s3Prefix, err := encrypt("s3_path_prefix", in.S3PathPrefix)
	if err != nil {
		return err
	}
	s3Public, err := encrypt("s3_public_base_url", in.S3PublicBaseURL)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO app_settings
		(id, amap_js_api_key, amap_security_js_code, s3_endpoint, s3_region, s3_bucket,
		 s3_access_key_id, s3_secret_access_key, s3_path_prefix, s3_public_base_url, updated_by, updated_at)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
		 amap_js_api_key = excluded.amap_js_api_key,
		 amap_security_js_code = excluded.amap_security_js_code,
		 s3_endpoint = excluded.s3_endpoint,
		 s3_region = excluded.s3_region,
		 s3_bucket = excluded.s3_bucket,
		 s3_access_key_id = excluded.s3_access_key_id,
		 s3_secret_access_key = excluded.s3_secret_access_key,
		 s3_path_prefix = excluded.s3_path_prefix,
		 s3_public_base_url = excluded.s3_public_base_url,
		 updated_by = excluded.updated_by,
		 updated_at = excluded.updated_at`,
		amapKey, amapCode, s3Endpoint, s3Region, s3Bucket,
		s3Access, s3Secret, s3Prefix, s3Public,
		nullableID(in.UpdatedBy), ts)
	if err != nil {
		return translate(err)
	}
	in.ID = 1
	in.UpdatedAt = ts
	return nil
}
