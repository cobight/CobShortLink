package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/cobight/CobShortLink/internal/model"
)

const formNotificationCols = `form_id, enabled, wecom_webhook_url, wecom_secret,
	notify_on_create, mask_sensitive, hide_location, created_at, updated_at`

const formNotificationDeliveryCols = `id, form_id, submission_id, status, attempts,
	last_error, response_code, created_at, updated_at`

func scanFormNotification(sc rowScanner) (*model.FormNotificationConfig, error) {
	cfg := &model.FormNotificationConfig{}
	var enabled, notifyOnCreate, maskSensitive, hideLocation int
	if err := sc.Scan(&cfg.FormID, &enabled, &cfg.WebhookURL, &cfg.WecomSecret,
		&notifyOnCreate, &maskSensitive, &hideLocation, &cfg.CreatedAt, &cfg.UpdatedAt); err != nil {
		return nil, err
	}
	cfg.Enabled = enabled != 0
	cfg.NotifyOnCreate = notifyOnCreate != 0
	cfg.MaskSensitive = maskSensitive != 0
	cfg.HideLocation = hideLocation != 0
	return cfg, nil
}

func scanFormNotificationDelivery(sc rowScanner) (*model.FormNotificationDelivery, error) {
	d := &model.FormNotificationDelivery{}
	if err := sc.Scan(&d.ID, &d.FormID, &d.SubmissionID, &d.Status, &d.Attempts,
		&d.LastError, &d.ResponseCode, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return nil, err
	}
	return d, nil
}

// GetFormNotification 返回指定表单的通知配置；未配置时返回 ErrNotFound。
func (s *Store) GetFormNotification(ctx context.Context, formID int64) (*model.FormNotificationConfig, error) {
	cfg, err := scanFormNotification(s.db.QueryRowContext(ctx,
		`SELECT `+formNotificationCols+` FROM form_notifications WHERE form_id = ?`, formID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, model.ErrNotFound
		}
		return nil, translate(err)
	}
	return cfg, nil
}

// SaveFormNotification 保存或更新表单通知配置；已有记录保留 createdAt。
func (s *Store) SaveFormNotification(ctx context.Context, cfg *model.FormNotificationConfig) error {
	ts := now()
	if cfg.CreatedAt <= 0 {
		cfg.CreatedAt = ts
	}
	cfg.UpdatedAt = ts
	// 当前产品约定只在新增提交时触发，保持字段显式为 1 便于后续扩展。
	cfg.NotifyOnCreate = true
	_, err := s.db.ExecContext(ctx, `INSERT INTO form_notifications
		(form_id, enabled, wecom_webhook_url, wecom_secret,
		 notify_on_create, mask_sensitive, hide_location, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(form_id) DO UPDATE SET
			enabled = excluded.enabled,
			wecom_webhook_url = excluded.wecom_webhook_url,
			wecom_secret = excluded.wecom_secret,
			notify_on_create = excluded.notify_on_create,
			mask_sensitive = excluded.mask_sensitive,
			hide_location = excluded.hide_location,
			updated_at = excluded.updated_at`,
		cfg.FormID, boolInt(cfg.Enabled), cfg.WebhookURL, cfg.WecomSecret,
		boolInt(cfg.NotifyOnCreate), boolInt(cfg.MaskSensitive), boolInt(cfg.HideLocation),
		cfg.CreatedAt, cfg.UpdatedAt)
	if err != nil {
		return translate(err)
	}
	// 读取数据库中的真实 createdAt，避免新插入时客户端传入值覆盖。
	if saved, err := s.GetFormNotification(ctx, cfg.FormID); err == nil {
		cfg.CreatedAt = saved.CreatedAt
		cfg.UpdatedAt = saved.UpdatedAt
	}
	return nil
}

// EnsureFormNotificationDelivery 为提交记录创建唯一的发送记录；已存在时返回原记录。
func (s *Store) EnsureFormNotificationDelivery(ctx context.Context, formID, submissionID int64) (*model.FormNotificationDelivery, bool, error) {
	ts := now()
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO form_notification_deliveries
		(form_id, submission_id, status, attempts, last_error, response_code, created_at, updated_at)
		VALUES (?, ?, 'pending', 0, '', 0, ?, ?)`, formID, submissionID, ts, ts)
	if err != nil {
		return nil, false, translate(err)
	}
	created := false
	if n, _ := res.RowsAffected(); n > 0 {
		created = true
	}
	delivery, err := s.GetFormNotificationDeliveryBySubmission(ctx, formID, submissionID)
	if err != nil {
		return nil, created, err
	}
	return delivery, created, nil
}

// GetFormNotificationDeliveryBySubmission 按表单与提交记录查询发送记录。
func (s *Store) GetFormNotificationDeliveryBySubmission(ctx context.Context, formID, submissionID int64) (*model.FormNotificationDelivery, error) {
	d, err := scanFormNotificationDelivery(s.db.QueryRowContext(ctx,
		`SELECT `+formNotificationDeliveryCols+` FROM form_notification_deliveries
		WHERE form_id = ? AND submission_id = ?`, formID, submissionID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, model.ErrNotFound
		}
		return nil, translate(err)
	}
	return d, nil
}

// GetFormNotificationDelivery 按记录 ID 查询发送记录。
func (s *Store) GetFormNotificationDelivery(ctx context.Context, id int64) (*model.FormNotificationDelivery, error) {
	d, err := scanFormNotificationDelivery(s.db.QueryRowContext(ctx,
		`SELECT `+formNotificationDeliveryCols+` FROM form_notification_deliveries WHERE id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, model.ErrNotFound
		}
		return nil, translate(err)
	}
	return d, nil
}

// UpdateFormNotificationDelivery 更新发送状态、尝试次数、错误与响应码。
func (s *Store) UpdateFormNotificationDelivery(ctx context.Context, d *model.FormNotificationDelivery) error {
	ts := now()
	res, err := s.db.ExecContext(ctx, `UPDATE form_notification_deliveries
		SET status = ?, attempts = ?, last_error = ?, response_code = ?, updated_at = ?
		WHERE id = ?`,
		d.Status, d.Attempts, d.LastError, d.ResponseCode, ts, d.ID)
	if err != nil {
		return translate(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	d.UpdatedAt = ts
	return nil
}
