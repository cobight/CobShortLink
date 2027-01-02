package datacrypt

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func randomKeyBase64(t *testing.T) string {
	t.Helper()
	buf := make([]byte, KeySize)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

// TestParseKeyFormats 验证 base64 / 64 位 hex 主密钥解析与非法格式拒绝。
func TestParseKeyFormats(t *testing.T) {
	raw := make([]byte, KeySize)
	for i := range raw {
		raw[i] = byte(i + 1)
	}
	b64 := base64.StdEncoding.EncodeToString(raw)
	hexStr := hex.EncodeToString(raw)
	hexUpper := strings.ToUpper(hexStr)
	rawB64 := base64.RawStdEncoding.EncodeToString(raw)

	for name, input := range map[string]string{
		"base64": b64, "base64-no-padding": rawB64, "hex": hexStr, "hex-upper": hexUpper,
		"trimmed": "  " + b64 + "\n",
	} {
		k, err := ParseKey(input)
		if err != nil {
			t.Fatalf("%s 应解析成功: %v", name, err)
		}
		if len(k.ID) != 16 || k.Bytes != [KeySize]byte(raw) {
			t.Fatalf("%s 解析结果异常: id=%q", name, k.ID)
		}
	}
	k1, _ := ParseKey(b64)
	k2, _ := ParseKey(hexStr)
	if k1.ID != k2.ID {
		t.Fatalf("同一密钥不同编码应得到相同 keyId: %s vs %s", k1.ID, k2.ID)
	}
	if k1.ID == b64 || strings.Contains(k1.ID, strings.TrimRight(b64, "=")) {
		t.Fatal("keyId 不应直接包含密钥内容")
	}
	bad := []string{
		"", "   ", "short", strings.Repeat("a", 63), strings.Repeat("a", 65),
		strings.Repeat("z", 64), base64.StdEncoding.EncodeToString(make([]byte, 16)),
		base64.StdEncoding.EncodeToString(make([]byte, 33)), "with space in key",
	}
	for _, input := range bad {
		if _, err := ParseKey(input); err == nil {
			t.Fatalf("非法密钥 %q 应被拒绝", input)
		}
	}
}

// TestEncryptDecryptRoundTripAndFormat 验证加密格式、随机 nonce 与加解密往返。
func TestEncryptDecryptRoundTripAndFormat(t *testing.T) {
	ring, err := NewKeyring(randomKeyBase64(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	aad := ColumnAAD("form_submissions", "data_json", 42)
	plain := `{"name":"张三","phone":"13800138000","note":"中文 & emoji 😀"}`
	c1, err := ring.Encrypt(plain, aad)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(c1, "enc:v1:"+ring.CurrentKeyID()+":") {
		t.Fatalf("密文格式不符合 enc:v1:<keyId>:<payload>: %q", c1)
	}
	parts := strings.SplitN(c1, ":", 4)
	if len(parts) != 4 || len(parts[2]) != 16 {
		t.Fatalf("密文分段异常: %q", c1)
	}
	payload, err := base64.StdEncoding.DecodeString(parts[3])
	if err != nil {
		t.Fatalf("密文 payload 应为 base64: %v", err)
	}
	if len(payload) < NonceSize+16+1 {
		t.Fatalf("密文 payload 过短: %d", len(payload))
	}
	got, err := ring.Decrypt(c1, aad)
	if err != nil || got != plain {
		t.Fatalf("解密往返失败: got=%q err=%v", got, err)
	}
	c2, err := ring.Encrypt(plain, aad)
	if err != nil {
		t.Fatal(err)
	}
	if c1 == c2 {
		t.Fatal("相同明文两次加密应使用不同随机 nonce 生成不同密文")
	}
	if got2, err := ring.Decrypt(c2, aad); err != nil || got2 != plain {
		t.Fatalf("第二份密文解密失败: %q %v", got2, err)
	}
	// 空字符串保持为空，避免无意义密文。
	if empty, err := ring.Encrypt("", aad); err != nil || empty != "" {
		t.Fatalf("空明文应保持为空: %q %v", empty, err)
	}
	if empty, err := ring.Decrypt("", aad); err != nil || empty != "" {
		t.Fatalf("空密文应返回空: %q %v", empty, err)
	}
}

// TestDecryptRejectsWrongKeyTamperAndAADMismatch 验证错误密钥、篡改与 AAD 不匹配均失败。
func TestDecryptRejectsWrongKeyTamperAndAADMismatch(t *testing.T) {
	ring1, _ := NewKeyring(randomKeyBase64(t), nil)
	ring2, _ := NewKeyring(randomKeyBase64(t), nil)
	aad := ColumnAAD("forms", "name", 7)
	ct, err := ring1.Encrypt("敏感表单名称", aad)
	if err != nil {
		t.Fatal(err)
	}
	// 错误密钥（keyId 不同）。
	if _, err := ring2.Decrypt(ct, aad); err == nil {
		t.Fatal("错误密钥不应解密成功")
	}
	// AAD 不匹配：不同记录 ID、列名、表名。
	for _, other := range []string{
		ColumnAAD("forms", "name", 8),
		ColumnAAD("forms", "description", 7),
		ColumnAAD("form_templates", "name", 7),
	} {
		if _, err := ring1.Decrypt(ct, other); err == nil {
			t.Fatalf("AAD 不匹配（%s）不应解密成功", other)
		}
	}
	// 篡改 payload 字节。
	parts := strings.SplitN(ct, ":", 4)
	payload, _ := base64.StdEncoding.DecodeString(parts[3])
	payload[len(payload)-1] ^= 0xff
	tampered := Algorithm + parts[2] + ":" + base64.StdEncoding.EncodeToString(payload)
	if _, err := ring1.Decrypt(tampered, aad); err == nil {
		t.Fatal("篡改密文不应解密成功")
	}
	// 损坏格式：截断 base64、错误版本、非密文。
	for _, bad := range []string{
		"enc:v1:" + parts[2] + ":!!!not-base64!!!",
		"enc:v1:" + parts[2] + ":" + parts[3][:4],
		"enc:v2:" + parts[2] + ":" + parts[3],
		"enc:v1:unknownkey:" + parts[3],
		"enc:garbage",
	} {
		if _, err := ring1.Decrypt(bad, aad); err == nil {
			t.Fatalf("损坏密文 %q 应解密失败", bad)
		}
	}
}

// TestKeyringPreviousRotation 验证旧密钥可解密旧密文，并可重加密为当前密钥。
func TestKeyringPreviousRotation(t *testing.T) {
	oldRaw := randomKeyBase64(t)
	newRaw := randomKeyBase64(t)
	oldRing, _ := NewKeyring(oldRaw, nil)
	aad := ColumnAAD("app_settings", "s3_secret_access_key", 1)
	oldCipher, err := oldRing.Encrypt("old-secret-value", aad)
	if err != nil {
		t.Fatal(err)
	}
	// 未配置 previous 时只带新密钥应拒绝旧密文。
	onlyNew, err := NewKeyring(newRaw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := onlyNew.Decrypt(oldCipher, aad); err == nil {
		t.Fatal("未配置旧密钥时不应解密旧密文")
	}
	// 配置 previous 后可解密，且 Reencrypt 返回当前密钥密文。
	rotated, err := NewKeyring(newRaw, []string{oldRaw})
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := rotated.Decrypt(oldCipher, aad); err != nil || plain != "old-secret-value" {
		t.Fatalf("旧密钥解密失败: %q %v", plain, err)
	}
	next, changed, err := rotated.Reencrypt(oldCipher, aad)
	if err != nil || !changed {
		t.Fatalf("旧密文应被重加密: changed=%v err=%v", changed, err)
	}
	if !strings.HasPrefix(next, "enc:v1:"+rotated.CurrentKeyID()+":") {
		t.Fatalf("重加密后应使用当前 keyId: %q", next)
	}
	if plain, err := rotated.Decrypt(next, aad); err != nil || plain != "old-secret-value" {
		t.Fatalf("重加密后解密失败: %q %v", plain, err)
	}
	// 已是当前密钥且校验通过时保持不变。
	same, changed, err := rotated.Reencrypt(next, aad)
	if err != nil || changed || same != next {
		t.Fatalf("当前密钥密文不应重复重写: changed=%v err=%v", changed, err)
	}
	// 多个 previous 密钥（逗号分隔字符串）通过 NewKeyring 解析。
	midRaw := randomKeyBase64(t)
	midRing, _ := NewKeyring(midRaw, nil)
	midCipher, _ := midRing.Encrypt("mid-secret", aad)
	multi, err := NewKeyring(newRaw, []string{oldRaw, midRaw})
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := multi.Decrypt(midCipher, aad); err != nil || plain != "mid-secret" {
		t.Fatalf("多个旧密钥解密失败: %q %v", plain, err)
	}
}

// TestKeyringFromEnv 验证环境变量读取与缺失/非法错误。
func TestKeyringFromEnv(t *testing.T) {
	valid := randomKeyBase64(t)
	t.Setenv(EnvMasterKey, "")
	t.Setenv(EnvPreviousMasterKeys, "")
	if _, err := KeyringFromEnv(); err == nil {
		t.Fatal("缺少主密钥应报错")
	}
	t.Setenv(EnvMasterKey, valid)
	t.Setenv(EnvPreviousMasterKeys, "")
	ring, err := KeyringFromEnv()
	if err != nil || ring == nil || ring.CurrentKeyID() == "" {
		t.Fatalf("合法主密钥环境变量应构建密钥环: %v", err)
	}
	old := randomKeyBase64(t)
	t.Setenv(EnvMasterKey, valid)
	t.Setenv(EnvPreviousMasterKeys, old+", "+randomKeyBase64(t))
	ring, err = KeyringFromEnv()
	if err != nil {
		t.Fatalf("合法多旧密钥应解析成功: %v", err)
	}
	aad := ColumnAAD("form_templates", "name", 1)
	oldRing, _ := NewKeyring(old, nil)
	ct, _ := oldRing.Encrypt("legacy", aad)
	if got, err := ring.Decrypt(ct, aad); err != nil || got != "legacy" {
		t.Fatalf("逗号分隔旧密钥应可解密: %q %v", got, err)
	}
}

// TestGenerateMasterKey 验证自动生成的主密钥为标准 base64 的 32 字节且每次随机不同。
func TestGenerateMasterKey(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 4; i++ {
		key, err := GenerateMasterKey()
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := base64.StdEncoding.DecodeString(key)
		if err != nil {
			t.Fatalf("生成的主密钥不是标准 base64: %v", err)
		}
		if len(decoded) != KeySize {
			t.Fatalf("生成的主密钥解码长度=%d，期望=%d", len(decoded), KeySize)
		}
		if _, err := ParseKey(key); err != nil {
			t.Fatalf("生成的主密钥应可解析: %v", err)
		}
		if seen[key] {
			t.Fatal("自动生成的主密钥不应重复")
		}
		seen[key] = true
	}
}
