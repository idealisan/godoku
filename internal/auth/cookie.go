package auth

// Cookie encryption compatible with DokuWiki's auth_encrypt()/auth_decrypt()
// (phpseclib AES-256-CBC with PBKDF2-HMAC-SHA1 key derivation).

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
)

// pbkdf2SHA1 implements RFC 2898 PBKDF2-HMAC-SHA1, matching PHP's
// hash_pbkdf2('sha1', $password, $salt, $iterations, $length, true).
func pbkdf2SHA1(password, salt []byte, iter, keyLen int) []byte {
	const hLen = sha1.Size
	numBlocks := (keyLen + hLen - 1) / hLen
	var out []byte
	for block := 1; block <= numBlocks; block++ {
		mac := hmac.New(sha1.New, password)
		mac.Write(salt)
		var idx [4]byte
		binary.BigEndian.PutUint32(idx[:], uint32(block))
		mac.Write(idx[:])
		u := mac.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < iter; i++ {
			mac = hmac.New(sha1.New, password)
			mac.Write(u)
			u = mac.Sum(nil)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		out = append(out, t...)
	}
	return out[:keyLen]
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("auth: crypto/rand failed: " + err.Error())
	}
	return b
}

// authEncrypt produces the same byte layout as PHP's auth_encrypt():
//   AES-256-CBC(key=PBKDF2(secret, "phpseclib/salt", 1000), IV=random) of
//   (IV || plaintext) with PKCS#7 padding, prefixed by the plain IV.
func authEncrypt(plaintext []byte, secret string) []byte {
	key := pbkdf2SHA1([]byte(secret), []byte("phpseclib/salt"), 1000, 32)
	iv := randomBytes(aes.BlockSize)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	// phpseclib encrypts (IV || plaintext), not just plaintext.
	plain := make([]byte, 0, len(iv)+len(plaintext))
	plain = append(plain, iv...)
	plain = append(plain, plaintext...)
	padLen := aes.BlockSize - len(plain)%aes.BlockSize
	for i := 0; i < padLen; i++ {
		plain = append(plain, byte(padLen))
	}
	ciphertext := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ciphertext, plain)
	return append(iv, ciphertext...)
}

// authDecrypt reverses authEncrypt. It returns nil on any decryption error.
func authDecrypt(ciphertext []byte, secret string) []byte {
	if len(ciphertext) < 2*aes.BlockSize {
		return nil
	}
	key := pbkdf2SHA1([]byte(secret), []byte("phpseclib/salt"), 1000, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	iv := ciphertext[:aes.BlockSize]
	body := ciphertext[aes.BlockSize:]
	if len(body)%aes.BlockSize != 0 {
		return nil
	}
	plain := make([]byte, len(body))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, body)
	if len(plain) == 0 {
		return nil
	}
	pad := int(plain[len(plain)-1])
	if pad < 1 || pad > aes.BlockSize || pad > len(plain) {
		return nil
	}
	plain = plain[:len(plain)-pad]
	if len(plain) < aes.BlockSize {
		return nil
	}
	// The first block is the (encrypted) IV; phpseclib discards it.
	return plain[aes.BlockSize:]
}
