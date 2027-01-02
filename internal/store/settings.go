package store

import (
	"context"
	"database/sql"

	"github.com/cobight/CobShortLink/internal/model"
)

// GetAppSettings 读取单一全局集成配置行（id=1）；缺失时返回全空默认值。
func (s *Store) GetAppSettings(ctx context.Context) (*model.AppSettings, error) {
	out := &model.AppSettings{ID: 1}
	var updatedBy sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT a.id, a.amap_js_api_key, a.amap_security_js_code,
		a.s3_endpoint, a.s3_region, a.s3_bucket, a.s3_access_key_id, a.s3_secret_access_key,
		a.s3_path_prefix, a.s3_public_base_url, a.updated_by, a.updated_at,
		COALESCE(NULLIF(TRIM(u.display_name), ''), u.username, '')
		FROM app_settings a LEFT JOIN users u ON u.id = a.updated_by
		WHERE a.id = 1`).Scan(
		&out.ID, &out.AmapJSAPIKey, &out.AmapSecurityJSCode,
		&out.S3Endpoint, &out.S3Region, &out.S3Bucket, &out.S3AccessKeyID, &out.S3SecretAccessKey,
		&out.S3PathPrefix, &out.S3PublicBaseURL, &updatedBy, &out.UpdatedAt, &out.UpdatedByName)
	if err == sql.ErrNoRows {
		return out, nil
	}
	if err != nil {
		return nil, translate(err)
	}
	if updatedBy.Valid {
		v := updatedBy.Int64
		out.UpdatedBy = &v
	}
	return out, nil
}

// SaveAppSettings 以单行 UPSERT 保存全局集成配置并更新 updated_by/updated_at。
func (s *Store) SaveAppSettings(ctx context.Context, in *model.AppSettings) error {
	ts := now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO app_settings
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
		in.AmapJSAPIKey, in.AmapSecurityJSCode, in.S3Endpoint, in.S3Region, in.S3Bucket,
		in.S3AccessKeyID, in.S3SecretAccessKey, in.S3PathPrefix, in.S3PublicBaseURL,
		nullableID(in.UpdatedBy), ts)
	if err != nil {
		return translate(err)
	}
	in.ID = 1
	in.UpdatedAt = ts
	return nil
}
