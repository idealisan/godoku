package auth

// Port of DokuWiki's inc/PassHash.php hashing/verification logic. Hashes
// written here are accepted by PHP's PassHash::verify_hash(), and Go can
// verify every format the PHP backend normally produces.

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"strconv"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// PassConfig mirrors $conf['passcrypt'] and the defaults used by
// PassHash::hash_*(). The zero value selects bcrypt with PHP's default cost.
type PassConfig struct {
	// Method selects the algorithm for newly written passwords: bcrypt,
	// smd5, apr1, md5, sha1, ssha, sha256, sha512, crypt.
	Method string
	// BcryptCost is the log2 iteration count for bcrypt (PHP default: 12).
	BcryptCost int
	// SHA2Rounds is the optional "rounds=N" parameter for sha256/sha512.
	SHA2Rounds int
}

const dokuUnusablePassword = "!"

// cryptPassword mirrors auth_cryptPassword($clear, $method, $salt).
func cryptPassword(clear string, cfg PassConfig, salt string) (string, error) {
	method := cfg.Method
	if method == "" {
		method = "bcrypt"
	}
	switch method {
	case "bcrypt":
		return hashBcrypt(clear, cfg)
	case "smd5", "apr1":
		magic := "1"
		if method == "apr1" {
			magic = "apr1"
		}
		if salt == "" {
			salt = genSalt(8)
		}
		return hashAPR1(clear, salt, magic), nil
	case "md5":
		sum := md5.Sum([]byte(clear))
		return hex.EncodeToString(sum[:]), nil
	case "sha1":
		sum := sha1.Sum([]byte(clear))
		return hex.EncodeToString(sum[:]), nil
	case "ssha":
		if salt == "" {
			salt = genSalt(4)
		}
		if len(salt) > 4 {
			salt = salt[:4]
		}
		h := sha1.Sum([]byte(clear + salt))
		raw := append(h[:], []byte(salt)...)
		return "{SSHA}" + base64.StdEncoding.EncodeToString(raw), nil
	case "sha256", "sha512":
		return hashSHA2Crypt(clear, cfg, salt, method == "sha256")
	case "crypt":
		if salt == "" {
			salt = genSalt(2)
		}
		if len(salt) > 2 {
			salt = salt[:2]
		}
		return shaCryptDES(clear, salt), nil
	default:
		// PHP logs "Unsupported crypt method" and returns false. We fall
		// back to bcrypt so callers never write an empty password hash.
		return hashBcrypt(clear, cfg)
	}
}

// verifyPassword mirrors auth_verifyPassword() / PassHash::verify_hash().
func verifyPassword(clear, hashed string) bool {
	if hashed == "" || hashed == dokuUnusablePassword {
		return false
	}
	if strings.HasPrefix(hashed, "U$") {
		sum := md5.Sum([]byte(clear))
		clear = hex.EncodeToString(sum[:])
		hashed = hashed[1:]
	}
	switch {
	case strings.HasPrefix(hashed, "{SSHA}"):
		// LDAP-style salted SHA-1: base64(sha1(clear+salt) || salt).
		// PHP reads the salt as everything after the first 20 decoded
		// bytes, so accept any salt length, not just the 4 bytes we
		// generate. This case must precede the length-based branches
		// (e.g. kmd5) whose lengths can overlap with SSHA hashes.
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(hashed, "{SSHA}"))
		if err != nil || len(raw) < sha1.Size {
			return false
		}
		sum := sha1.Sum([]byte(clear + string(raw[sha1.Size:])))
		return subtle.ConstantTimeCompare(sum[:], raw[:sha1.Size]) == 1
	case strings.HasPrefix(hashed, "$2a$"), strings.HasPrefix(hashed, "$2b$"), strings.HasPrefix(hashed, "$2y$"):
		return bcrypt.CompareHashAndPassword([]byte(hashed), []byte(clear)) == nil
	case strings.HasPrefix(hashed, "$apr1$"), strings.HasPrefix(hashed, "$1$"):
		parts := strings.Split(hashed, "$")
		if len(parts) != 4 {
			return false
		}
		magic := parts[1]
		return constantEq(hashAPR1(clear, parts[2], magic), hashed)
	case strings.HasPrefix(hashed, "$S$"):
		// Drupal SHA-512: stretched hash truncated to 55 characters.
		return constantEq(stretchedHash(sha512.New, clear, hashed[3:], "S", 55), hashed)
	case strings.HasPrefix(hashed, "$P$"), strings.HasPrefix(hashed, "$H$"):
		if len(hashed) < 4 {
			return false
		}
		return constantEq(stretchedHash(md5.New, clear, hashed[3:], hashed[1:2], 0), hashed)
	case strings.HasPrefix(hashed, "$5$"), strings.HasPrefix(hashed, "$6$"):
		return constantEq(shaCrypt(clear, hashed), hashed)
	case len(hashed) == 32:
		sum := md5.Sum([]byte(clear))
		return constantEq(hex.EncodeToString(sum[:]), hashed)
	case len(hashed) == 40:
		sum := sha1.Sum([]byte(clear))
		return constantEq(hex.EncodeToString(sum[:]), hashed)
	case len(hashed) == 34:
		// kmd5: salt is stored at offset 16.
		key := hashed[16:18]
		inner := md5.Sum([]byte(clear))
		h := md5.Sum([]byte(key + hex.EncodeToString(inner[:])))
		want := strings.ToLower(hex.EncodeToString(h[:]))
		return constantEq(want[:16]+key+want[16:], hashed)
	default:
		// Traditional DES crypt (2-byte salt), used only by legacy hashes.
		if len(hashed) < 2 {
			return false
		}
		return constantEq(shaCryptDES(clear, hashed[:2]), hashed)
	}
}

func constantEq(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// genSalt mirrors PassHash::gen_salt(): random alphanumeric characters.
func genSalt(n int) string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("auth: random source: %v", err))
	}
	for i, b := range buf {
		buf[i] = chars[int(b)%len(chars)]
	}
	return string(buf)
}

// hashBcrypt produces a PHP-compatible $2y$ hash. Go's bcrypt emits $2a$,
// which is cryptographically identical; PHP's crypt()/password_verify()
// accept both, so we rewrite the prefix for byte-level parity with PHP.
func hashBcrypt(clear string, cfg PassConfig) (string, error) {
	cost := cfg.BcryptCost
	if cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
		cost = 12 // PASSWORD_BCRYPT_DEFAULT_COST
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(clear), cost)
	if err != nil {
		return "", fmt.Errorf("auth: bcrypt: %w", err)
	}
	return "$2y$" + string(hashed[4:]), nil
}

// hashAPR1 implements PassHash::hash_apr1(), which also implements smd5 ($1$).
func hashAPR1(clear, salt, magic string) string {
	if len(salt) > 8 {
		salt = salt[:8]
	}
	text := clear + "$" + magic + "$" + salt
	bin := md5Sum(clear + salt + clear)
	for i := len(clear); i > 0; i -= 16 {
		n := 16
		if i < n {
			n = i
		}
		text += string(bin[:n])
	}
	for i := len(clear); i > 0; i >>= 1 {
		if i&1 != 0 {
			text += "\x00"
		} else {
			text += clear[:1]
		}
	}
	bin = md5Sum(text)
	for i := 0; i < 1000; i++ {
		var fresh string
		if i&1 != 0 {
			fresh = clear
		} else {
			fresh = string(bin)
		}
		if i%3 != 0 {
			fresh += salt
		}
		if i%7 != 0 {
			fresh += clear
		}
		if i&1 != 0 {
			fresh += string(bin)
		} else {
			fresh += clear
		}
		bin = md5Sum(fresh)
	}
	const itoa64 = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	var tmp []byte
	for i := 0; i < 5; i++ {
		k, j := i+6, i+12
		if j == 16 {
			j = 5
		}
		tmp = append([]byte{bin[i], bin[k], bin[j]}, tmp...)
	}
	tmp = append([]byte{0, 0, bin[11]}, tmp...)
	encoded := base64.StdEncoding.EncodeToString(tmp)[2:]
	reversed := make([]byte, len(encoded))
	for i := 0; i < len(encoded); i++ {
		reversed[i] = encoded[len(encoded)-1-i]
	}
	const from = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	translated := make([]byte, len(reversed))
	for i, c := range reversed {
		if idx := strings.IndexByte(from, c); idx >= 0 {
			translated[i] = itoa64[idx]
		} else {
			translated[i] = c
		}
	}
	return "$" + magic + "$" + salt + "$" + string(translated)
}

func md5Sum(s string) []byte {
	sum := md5.Sum([]byte(s))
	return sum[:]
}

// stretchedHash implements PassHash::stretched_hash() (phpass $P$/$H$ and
// Drupal $S$). limit truncates the output, as hash_drupal_sha512() does.
func stretchedHash(newHash func() hash.Hash, clear, salt, magic string, limit int) string {
	const itoa64 = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	if len(salt) < 1 {
		return ""
	}
	iterIdx := strings.IndexByte(itoa64, salt[0])
	if iterIdx < 0 || iterIdx > 30 {
		return ""
	}
	h := newHash()
	h.Write([]byte(salt[1:]))
	h.Write([]byte(clear))
	sum := h.Sum(nil)
	for i := 1; i < 1<<uint(iterIdx); i++ {
		h = newHash()
		h.Write(sum)
		h.Write([]byte(clear))
		sum = h.Sum(nil)
	}
	var out strings.Builder
	for i := 0; i < len(sum); {
		value := int(sum[i])
		i++
		out.WriteByte(itoa64[value&0x3f])
		if i < len(sum) {
			value |= int(sum[i]) << 8
		}
		out.WriteByte(itoa64[(value>>6)&0x3f])
		i++
		if i >= len(sum) {
			break
		}
		if i < len(sum) {
			value |= int(sum[i]) << 16
		}
		out.WriteByte(itoa64[(value>>12)&0x3f])
		i++
		if i >= len(sum) {
			break
		}
		out.WriteByte(itoa64[(value>>18)&0x3f])
	}
	result := "$" + magic + "$" + salt[:9] + out.String()
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result
}

// hashSHA2Crypt implements PassHash::hash_sha2() for $5$ (SHA-256) and $6$
// (SHA-512) in pure Go, matching glibc's crypt(3) which PHP uses.
func hashSHA2Crypt(clear string, cfg PassConfig, salt string, sha256Variant bool) (string, error) {
	if salt == "" {
		salt = genSalt(8)
	}
	if len(salt) > 16 {
		salt = salt[:16]
	}
	rounds := 5000
	if cfg.SHA2Rounds > 0 {
		rounds = cfg.SHA2Rounds
		if rounds < 1000 {
			rounds = 1000
		}
		if rounds > 999999999 {
			rounds = 999999999
		}
	}
	prefix := "6"
	newHash := func() hash.Hash { return sha512.New() }
	blockSize := 64
	if sha256Variant {
		prefix = "5"
		newHash = func() hash.Hash { return sha256.New() }
		blockSize = 32
	}
	spec := "$" + prefix + "$"
	if cfg.SHA2Rounds > 0 {
		spec += "rounds=" + strconv.Itoa(rounds) + "$"
	}
	return spec + salt + "$" + shaCryptDigest(newHash, clear, []byte(salt), rounds, blockSize, sha256Variant), nil
}

// shaCrypt verifies a $5$/$6$ hash by recomputing the digest with the hash's
// own salt and round count. Invalid specs produce an empty string, so
// verifyPassword returns false rather than panicking.
func shaCrypt(clear, hashed string) string {
	parts := strings.Split(hashed, "$")
	// ["", "5|6", "salt" | "rounds=N", "salt$digest" | "digest"]
	if len(parts) < 4 || len(parts) > 5 {
		return ""
	}
	sha256Variant := parts[1] == "5"
	if !sha256Variant && parts[1] != "6" {
		return ""
	}
	// "$6$salt$digest" -> ["", "6", "salt", "digest"]
	// "$6$rounds=N$salt$digest" -> ["", "6", "rounds=N", "salt", "digest"]
	salt, wantDigest := parts[2], parts[3]
	rounds := 5000
	if len(parts) == 5 {
		if !strings.HasPrefix(parts[2], "rounds=") {
			return ""
		}
		n, err := strconv.Atoi(strings.TrimPrefix(parts[2], "rounds="))
		if err != nil {
			return ""
		}
		rounds = n
		if rounds < 1000 {
			rounds = 1000
		}
		if rounds > 999999999 {
			rounds = 999999999
		}
		salt, wantDigest = parts[3], parts[4]
	}
	newHash := func() hash.Hash { return sha512.New() }
	blockSize := 64
	if sha256Variant {
		newHash = func() hash.Hash { return sha256.New() }
		blockSize = 32
	}
	digest := shaCryptDigest(newHash, clear, []byte(salt), rounds, blockSize, sha256Variant)
	if !constantEq(digest, wantDigest) {
		return ""
	}
	return hashed
}

// shaCryptDigest is a direct port of Apache Commons Codec's Sha2Crypt,
// which itself follows Ulrich Drepper's SHA-crypt specification.
func shaCryptDigest(newHash func() hash.Hash, key string, salt []byte, rounds, blockSize int, sha256Variant bool) string {
	keyBytes := []byte(key)
	keyLen := len(keyBytes)
	saltLen := len(salt)

	// Steps 1-3: digest A starts with key + salt.
	ctx := newHash()
	ctx.Write(keyBytes)
	ctx.Write(salt)
	// Steps 4-8: digest B = SHA(key + salt + key).
	alt := newHash()
	alt.Write(keyBytes)
	alt.Write(salt)
	alt.Write(keyBytes)
	digestB := alt.Sum(nil)
	// Steps 9-10: add digest B repeatedly for the key length.
	for cnt := keyLen; cnt > blockSize; cnt -= blockSize {
		ctx.Write(digestB[:blockSize])
	}
	ctx.Write(digestB[:min(keyLen, blockSize)])
	// Step 11: for each bit of the key length, add digest B for 1, key for 0.
	for cnt := keyLen; cnt > 0; cnt >>= 1 {
		if cnt&1 != 0 {
			ctx.Write(digestB[:blockSize])
		} else {
			ctx.Write(keyBytes)
		}
	}
	// Step 12: finish digest A.
	digestA := ctx.Sum(nil)

	// Steps 13-16: P byte sequence, length = key length.
	alt = newHash()
	for i := 0; i < keyLen; i++ {
		alt.Write(keyBytes)
	}
	pDigest := alt.Sum(nil)
	pBytes := make([]byte, keyLen)
	for cp := 0; cp < keyLen-blockSize; cp += blockSize {
		copy(pBytes[cp:], pDigest[:blockSize])
	}
	copy(pBytes[len(pBytes)-min(keyLen, blockSize):], pDigest[:min(keyLen, blockSize)])
	// Steps 17-20: S byte sequence, length = salt length.
	alt = newHash()
	for i := 0; i < 16+int(digestA[0]); i++ {
		alt.Write(salt)
	}
	sDigest := alt.Sum(nil)
	sBytes := make([]byte, saltLen)
	for cp := 0; cp < saltLen-blockSize; cp += blockSize {
		copy(sBytes[cp:], sDigest[:blockSize])
	}
	copy(sBytes[len(sBytes)-min(saltLen, blockSize):], sDigest[:min(saltLen, blockSize)])

	// Step 21: burn CPU cycles.
	prev := digestA
	for i := 0; i < rounds; i++ {
		ctx = newHash()
		if i&1 != 0 {
			ctx.Write(pBytes)
		} else {
			ctx.Write(prev[:blockSize])
		}
		if i%3 != 0 {
			ctx.Write(sBytes)
		}
		if i%7 != 0 {
			ctx.Write(pBytes)
		}
		if i&1 != 0 {
			ctx.Write(prev[:blockSize])
		} else {
			ctx.Write(pBytes)
		}
		prev = ctx.Sum(nil)
	}
	return to64Crypt(prev, sha256Variant)
}

const crypt64 = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

func b64From24(a, b, c byte, n int, out *strings.Builder) {
	v := int(a)<<16 | int(b)<<8 | int(c)
	for i := 0; i < n; i++ {
		out.WriteByte(crypt64[v&0x3f])
		v >>= 6
	}
}

func to64Crypt(src []byte, sha256Variant bool) string {
	var b strings.Builder
	if sha256Variant {
		b64From24(src[0], src[10], src[20], 4, &b)
		b64From24(src[21], src[1], src[11], 4, &b)
		b64From24(src[12], src[22], src[2], 4, &b)
		b64From24(src[3], src[13], src[23], 4, &b)
		b64From24(src[24], src[4], src[14], 4, &b)
		b64From24(src[15], src[25], src[5], 4, &b)
		b64From24(src[6], src[16], src[26], 4, &b)
		b64From24(src[27], src[7], src[17], 4, &b)
		b64From24(src[18], src[28], src[8], 4, &b)
		b64From24(src[9], src[19], src[29], 4, &b)
		b64From24(0, src[31], src[30], 3, &b)
	} else {
		b64From24(src[0], src[21], src[42], 4, &b)
		b64From24(src[22], src[43], src[1], 4, &b)
		b64From24(src[44], src[2], src[23], 4, &b)
		b64From24(src[3], src[24], src[45], 4, &b)
		b64From24(src[25], src[46], src[4], 4, &b)
		b64From24(src[47], src[5], src[26], 4, &b)
		b64From24(src[6], src[27], src[48], 4, &b)
		b64From24(src[28], src[49], src[7], 4, &b)
		b64From24(src[50], src[8], src[29], 4, &b)
		b64From24(src[9], src[30], src[51], 4, &b)
		b64From24(src[31], src[52], src[10], 4, &b)
		b64From24(src[53], src[11], src[32], 4, &b)
		b64From24(src[12], src[33], src[54], 4, &b)
		b64From24(src[34], src[55], src[13], 4, &b)
		b64From24(src[56], src[14], src[35], 4, &b)
		b64From24(src[15], src[36], src[57], 4, &b)
		b64From24(src[37], src[58], src[16], 4, &b)
		b64From24(src[59], src[17], src[38], 4, &b)
		b64From24(src[18], src[39], src[60], 4, &b)
		b64From24(src[40], src[61], src[19], 4, &b)
		b64From24(src[62], src[20], src[41], 4, &b)
		b64From24(0, 0, src[63], 2, &b)
	}
	return b.String()
}
