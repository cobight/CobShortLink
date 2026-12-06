package media

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cobight/CobShortLink/internal/config"
	"github.com/cobight/CobShortLink/internal/model"
	"github.com/cobight/CobShortLink/internal/store"
)

const publicIDCharset = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

// Service 将上传图片存储到数据卷并记录到
// SQLite。文件以原子方式写入，并按 SHA-256 去重。
type Service struct {
	Store *store.Store
	Cfg   *config.Config
	Root  string
	// sem 串行化图片解码与缩略图生成，避免大图并发时内存峰值叠加。
	sem chan struct{}
	// signingKey 用于签发带过期时间的媒体预览 URL。
	signingKey []byte
	urlTTL     time.Duration
	limiter    *uploadLimiter
}

func New(st *store.Store, cfg *config.Config) *Service {
	key := []byte(cfg.MediaSigningKey)
	if len(key) == 0 {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			// crypto/rand 失效时退回固定的进程内随机串，避免启动失败；
			// 生产环境应显式配置 COB_SHORT_LINK_MEDIA_SIGNING_KEY。
			key = []byte(strconv.FormatInt(time.Now().UnixNano(), 10))
		}
	}
	return &Service{
		Store:      st,
		Cfg:        cfg,
		Root:       cfg.MediaPath(),
		sem:        make(chan struct{}, 1),
		signingKey: key,
		urlTTL:     time.Hour,
		limiter:    newUploadLimiter(cfg.UploadLimitPerHour),
	}
}

// Import 校验并持久化图片。返回值中的 bool 表示
// 是否已存在完全相同文件。
func (s *Service) Import(ctx context.Context, r io.Reader, actor int64) (*model.Media, bool, error) {
	if s.sem != nil {
		s.sem <- struct{}{}
		defer func() { <-s.sem }()
	}
	max := int64(s.Cfg.MaxUploadMB) * 1024 * 1024
	data, err := readAllLimit(r, max)
	if err != nil {
		return nil, false, model.NewError("invalid_image", err.Error())
	}
	if len(data) == 0 {
		return nil, false, model.NewError("invalid_image", "上传内容为空")
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if existing, err := s.Store.GetMediaBySHA(ctx, sha); err == nil {
		if err := s.Store.AttachUserMedia(ctx, actor, existing.ID); err != nil {
			return nil, false, err
		}
		s.Decorate(existing)
		return existing, true, nil
	}
	format, cfg, err := Inspect(data)
	if err != nil {
		return nil, false, model.NewError("invalid_image", err.Error())
	}
	img, err := decode(data)
	if err != nil {
		return nil, false, model.NewError("invalid_image", "图片解码失败")
	}
	ext := extFor(format)
	id, err := randomString(16)
	if err != nil {
		return nil, false, err
	}
	now := time.Now()
	rel := filepath.ToSlash(filepath.Join(now.Format("2006"), now.Format("01"), now.Format("02"), id+"."+ext))
	thumbRel := filepath.ToSlash(filepath.Join("thumbs", id+".jpg"))
	abs := filepath.Join(s.Root, filepath.FromSlash(rel))
	if err := writeFileAtomic(abs, data); err != nil {
		return nil, false, fmt.Errorf("写入图片失败: %w", err)
	}
	thumb, err := makeThumb(img, s.Cfg.ThumbWidth, 85)
	if err != nil {
		os.Remove(abs)
		return nil, false, fmt.Errorf("生成缩略图失败: %w", err)
	}
	thumbAbs := filepath.Join(s.Root, filepath.FromSlash(thumbRel))
	if err := writeFileAtomic(thumbAbs, thumb); err != nil {
		os.Remove(abs)
		return nil, false, fmt.Errorf("写入缩略图失败: %w", err)
	}
	m := &model.Media{
		PublicID:  id,
		RelPath:   rel,
		ThumbPath: thumbRel,
		Mime:      mimeFor(format),
		Width:     cfg.Width,
		Height:    cfg.Height,
		SizeBytes: int64(len(data)),
		SHA256:    sha,
		CreatedBy: &actor,
	}
	if err := s.Store.CreateMediaForUser(ctx, m, actor); err != nil {
		os.Remove(abs)
		os.Remove(thumbAbs)
		// 并发上传相同图片时可能同时通过 SHA 查询，后写入者会撞唯一约束；
		// 此时回读已有记录、补上当前用户关联并复用。
		if existing, gerr := s.Store.GetMediaBySHA(ctx, sha); gerr == nil {
			if aerr := s.Store.AttachUserMedia(ctx, actor, existing.ID); aerr != nil {
				return nil, false, aerr
			}
			s.Decorate(existing)
			return existing, true, nil
		}
		return nil, false, err
	}
	s.Decorate(m)
	return m, false, nil
}

func (s *Service) List(ctx context.Context, userID int64, page, pageSize int) ([]*model.Media, int64, error) {
	items, total, err := s.Store.ListMediaForUser(ctx, userID, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	for _, m := range items {
		s.Decorate(m)
	}
	return items, total, nil
}

func (s *Service) Get(ctx context.Context, id int64) (*model.Media, error) {
	m, err := s.Store.GetMedia(ctx, id)
	if err == nil {
		s.Decorate(m)
	}
	return m, err
}

// Delete 只删除当前用户与图片的关联，不删除全局媒体记录和文件。
func (s *Service) Delete(ctx context.Context, id, userID int64) error {
	return s.Store.DeleteUserMedia(ctx, userID, id)
}

// CleanupOrphan 删除没有被任何链接引用的媒体记录及其
// 文件。仅手动触发。
func (s *Service) CleanupOrphan(ctx context.Context) (int, error) {
	items, err := s.Store.ListOrphanMedia(ctx)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, m := range items {
		if err := s.Store.DeleteMedia(ctx, m.ID); err != nil {
			// 清理扫描后可能刚好有人重新关联或建链，跳过即可。
			if model.Is(err, model.ErrInUse) {
				continue
			}
			return removed, err
		}
		s.removeFiles(m)
		removed++
	}
	return removed, nil
}

func (s *Service) removeFiles(m *model.Media) {
	if m == nil {
		return
	}
	if m.RelPath != "" {
		os.Remove(filepath.Join(s.Root, filepath.FromSlash(m.RelPath)))
	}
	if m.ThumbPath != "" {
		os.Remove(filepath.Join(s.Root, filepath.FromSlash(m.ThumbPath)))
	}
}

// Open 返回用于响应的原图或缩略图文件。
func (s *Service) Open(m *model.Media, thumb bool) (*os.File, error) {
	rel := m.RelPath
	if thumb && m.ThumbPath != "" {
		rel = m.ThumbPath
	}
	root, err := filepath.Abs(s.Root)
	if err != nil {
		return nil, model.ErrNotFound
	}
	full, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, model.ErrNotFound
	}
	inside, err := filepath.Rel(root, full)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(os.PathSeparator)) {
		return nil, model.ErrNotFound
	}
	return os.Open(full)
}

// Decorate 为媒体补充带过期时间和 HMAC 签名的预览地址。
func (s *Service) Decorate(m *model.Media) {
	if m == nil {
		return
	}
	exp := time.Now().Add(s.urlTTL).Unix()
	m.PreviewURL = s.signedURL(m.PublicID, false, exp)
	m.ThumbURL = s.signedURL(m.PublicID, true, exp)
}

func (s *Service) signedURL(publicID string, thumb bool, exp int64) string {
	path := "/_media/" + publicID
	if thumb {
		path += "/thumb"
	}
	return path + "?exp=" + strconv.FormatInt(exp, 10) + "&sig=" + s.signature(publicID, thumb, exp)
}

func (s *Service) signature(publicID string, thumb bool, exp int64) string {
	mac := hmac.New(sha256.New, s.signingKey)
	_, _ = fmt.Fprintf(mac, "%s|%t|%d", publicID, thumb, exp)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyMediaURL 校验媒体预览地址的签名与有效期。
func (s *Service) VerifyMediaURL(publicID string, thumb bool, exp int64, sig string) bool {
	if exp < time.Now().Unix() {
		return false
	}
	expected := s.signature(publicID, thumb, exp)
	return hmac.Equal([]byte(expected), []byte(sig))
}

// AllowUpload 预占一次每小时上传配额。
func (s *Service) AllowUpload(userID int64) bool {
	if s.limiter == nil {
		return true
	}
	return s.limiter.allow(userID)
}

// RefundUpload 在上传失败时归还配额。
func (s *Service) RefundUpload(userID int64) {
	if s.limiter != nil {
		s.limiter.refund(userID)
	}
}

// UploadLimit 返回每小时上传上限；0 表示不限。
func (s *Service) UploadLimit() int {
	if s.limiter == nil {
		return 0
	}
	return s.limiter.limit
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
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
	if err := os.Chmod(name, 0o644); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func randomString(n int) (string, error) {
	max := big.NewInt(int64(len(publicIDCharset)))
	var sb strings.Builder
	for i := 0; i < n; i++ {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		sb.WriteByte(publicIDCharset[v.Int64()])
	}
	return sb.String(), nil
}

func extFor(format string) string {
	switch format {
	case "jpeg":
		return "jpg"
	default:
		return format
	}
}

func mimeFor(format string) string {
	switch format {
	case "jpeg":
		return "image/jpeg"
	default:
		return "image/" + format
	}
}
