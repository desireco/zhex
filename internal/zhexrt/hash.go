package zhexrt

import (
	"crypto/hmac"
	"crypto/sha256"
)

// The hash words: raw 32-byte digests over Bytes, total and shared by the
// interpreter and the native target. Hex or base64url text is an explicit
// composition with the encoding words.

// SHA256 is hash.sha256: the FIPS 180-4 digest as 32 Bytes.
func SHA256(data Bytes) Bytes {
	sum := sha256.Sum256(BytesData(data))
	return Bytes{data: sum[:]}
}

// HMACSHA256 is hash.hmac-sha256: RFC 2104 HMAC over SHA-256 with the key
// first and the data second, as 32 Bytes. A key longer than the 64-byte
// block is hashed first, as RFC 2104 specifies.
func HMACSHA256(key, data Bytes) Bytes {
	mac := hmac.New(sha256.New, BytesData(key))
	mac.Write(BytesData(data))
	return Bytes{data: mac.Sum(nil)}
}
