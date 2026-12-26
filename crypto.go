package main

// Szyfrowanie wartosci parametrow AES-256-GCM, klucz z MODERN_ACS_KEY (hex 64)
// Format: enc:v1:<base64 nonce+ciphertext>
import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"os"
	"strings"
)

func cryptoKey() []byte {
	k := os.Getenv("MODERN_ACS_KEY")
	if len(k) == 64 {
		if b, err := hex.DecodeString(k); err == nil {
			return b
		}
	}
	return nil
}

func encryptValue(plain string) string {
	key := cryptoKey()
	if key == nil || strings.HasPrefix(plain, "enc:v1:") {
		return plain
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return plain
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return plain
	}
	nonce := make([]byte, gcm.NonceSize())
	rand.Read(nonce)
	ct := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return "enc:v1:" + base64.StdEncoding.EncodeToString(ct)
}

func decryptValue(enc string) string {
	key := cryptoKey()
	if key == nil || !strings.HasPrefix(enc, "enc:v1:") {
		return enc
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, "enc:v1:"))
	if err != nil {
		return enc
	}
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	if len(data) < gcm.NonceSize() {
		return enc
	}
	pt, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
	if err != nil {
		return enc
	}
	return string(pt)
}

func isSensitive(param string) bool {
	p := strings.ToLower(param)
	return strings.Contains(p, "password") || strings.Contains(p, "key") ||
		strings.Contains(p, "secret") || strings.Contains(p, "psk")
}
