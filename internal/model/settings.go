package model

// AppSettings 是保存在数据库中的单一全局集成配置。
// 高德 Key/安全密钥与 S3 密钥属于敏感配置，不直接通过 JSON 输出，外部只使用专用掩码视图。
type AppSettings struct {
	ID                 int64  `json:"-"`
	AmapJSAPIKey       string `json:"-"`
	AmapSecurityJSCode string `json:"-"`
	S3Endpoint         string `json:"s3Endpoint"`
	S3Region           string `json:"s3Region"`
	S3Bucket           string `json:"s3Bucket"`
	S3AccessKeyID      string `json:"-"`
	S3SecretAccessKey  string `json:"-"`
	S3PathPrefix       string `json:"s3PathPrefix"`
	S3PublicBaseURL    string `json:"s3PublicBaseUrl"`
	UpdatedBy          *int64 `json:"updatedBy,omitempty"`
	UpdatedByName      string `json:"updatedByName"`
	UpdatedAt          int64  `json:"updatedAt"`
}

// AmapSettingsView 是全局高德配置的非敏感视图，只暴露是否已配置与掩码。
type AmapSettingsView struct {
	Configured           bool   `json:"configured"`
	HasJSAPIKey          bool   `json:"hasJsApiKey"`
	JSAPIKeyMasked       string `json:"jsApiKeyMasked"`
	HasSecurityJSCode    bool   `json:"hasSecurityJsCode"`
	SecurityJSCodeMasked string `json:"securityJsCodeMasked"`
}

// S3SettingsView 是全局 S3 配置的非敏感视图。
type S3SettingsView struct {
	Configured            bool   `json:"configured"`
	Endpoint              string `json:"endpoint"`
	Region                string `json:"region"`
	Bucket                string `json:"bucket"`
	HasAccessKeyID        bool   `json:"hasAccessKeyId"`
	AccessKeyIDMasked     string `json:"accessKeyIdMasked"`
	HasSecretAccessKey    bool   `json:"hasSecretAccessKey"`
	SecretAccessKeyMasked string `json:"secretAccessKeyMasked"`
	PathPrefix            string `json:"pathPrefix"`
	PublicBaseURL         string `json:"publicBaseUrl"`
}

// AppSettingsView 是 GET/PUT /api/v1/settings/runtime 返回的全局集成配置掩码视图。
type AppSettingsView struct {
	Amap          AmapSettingsView `json:"amap"`
	S3            S3SettingsView   `json:"s3"`
	UpdatedBy     *int64           `json:"updatedBy,omitempty"`
	UpdatedByName string           `json:"updatedByName"`
	UpdatedAt     int64            `json:"updatedAt"`
}

// LocationVerification 是一次提交/修改通过位置范围门禁后记录的验证信息（坐标为 GCJ-02）。
type LocationVerification struct {
	Verified       bool    `json:"verified"`
	Lat            float64 `json:"lat"`
	Lng            float64 `json:"lng"`
	AccuracyMeters float64 `json:"accuracyMeters"`
	DistanceMeters float64 `json:"distanceMeters"`
	VerifiedAt     int64   `json:"verifiedAt"`
	ExpiresAt      int64   `json:"expiresAt"`
}
