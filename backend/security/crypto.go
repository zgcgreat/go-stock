package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"os"
)

// 凭据加解密（AES-GCM）。
// 密钥来源：环境变量 GO_STOCK_SECRET_KEY（推荐，32 字节）。
// 未配置时回退为内置开发密钥（仅本地开发，生产务必配置固定密钥）。
// 说明：加密用于避免明文凭据落入数据库/访问日志；密钥本身仍需通过环境变量安全管理。

// devFallbackKey 内置开发密钥，**必须恰好 32 字节**（AES-256 的密钥长度要求）。
//
// 014 批次 T03 修复：原常量 "go-stock-dev-insecure-secret-key-change-me!" 是 43 字节，
// aes.NewCipher 会直接报 "invalid key size 43"，导致未设置 GO_STOCK_SECRET_KEY 时
// 加解密**必然失败**（fallback 分支本身就是坏的）。
//
// 取值变更说明：旧 fallback 从未成功加密过任何数据（加密调用在 aes.NewCipher 处即报错），
// 因此不存在依赖旧值的存量密文，改值是安全的。
const devFallbackKey = "go-stock-dev-fallback-key-32byte"

func getKey() []byte {
	if k := os.Getenv("GO_STOCK_SECRET_KEY"); k != "" {
		return normalizeKey([]byte(k))
	}
	log.Println("[WARN] GO_STOCK_SECRET_KEY 未设置，凭据使用内置开发密钥加密（生产环境不安全）。")
	return normalizeKey([]byte(devFallbackKey))
}

// normalizeKey 归一化密钥到 32 字节（AES-256）：超长截断，不足则零填充。
//
// 014 批次 T03：环境变量分支与开发密钥分支共用同一归一化逻辑，
// 杜绝「某个分支返回了非 32 字节原始值」导致 aes.NewCipher 失败。
func normalizeKey(b []byte) []byte {
	if len(b) >= 32 {
		return b[:32]
	}
	padded := make([]byte, 32)
	copy(padded, b)
	return padded
}

// EncryptString 加密明文，返回 base64 字符串。
func EncryptString(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, err := aes.NewCipher(getKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// DecryptString 解密 base64 密文，返回明文。
func DecryptString(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(getKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	ns := gcm.NonceSize()
	if len(data) < ns {
		return "", errors.New("ciphertext too short")
	}
	nonce, ct := data[:ns], data[ns:]
	plaintext, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}
