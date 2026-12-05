package model

// Media 是已上传图片。PublicID 是不可枚举的随机标识，
// 用于仅管理端可访问的预览接口。
type Media struct {
	ID         int64  `json:"id"`
	PublicID   string `json:"publicId"`
	RelPath    string `json:"-"`
	ThumbPath  string `json:"-"`
	Mime       string `json:"mime"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	SizeBytes  int64  `json:"sizeBytes"`
	SHA256     string `json:"sha256"`
	RefCount   int64  `json:"refCount"`
	PreviewURL string `json:"previewUrl"`
	ThumbURL   string `json:"thumbUrl"`
	CreatedBy  *int64 `json:"createdBy,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
}
