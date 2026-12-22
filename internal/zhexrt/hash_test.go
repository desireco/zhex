package zhexrt

import (
	"strings"
	"testing"
)

func TestSHA256FIPS1804Vectors(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	for _, tc := range []struct {
		name string
		text string
		want string
	}{
		{"empty", "", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		{"abc", "abc", "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
		{"two-block 56 bytes", "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq", "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1"},
		{"112 bytes", "abcdefghbcdefghicdefghijdefghijkefghijklfghijklmghijklmnhijklmnoijklmnopjklmnopqklmnopqrlmnopqrsmnopqrstnopqrstu", "cf5b16a778af8380036ce59e7b0492370b249b11e8f07a51afac45037afee9d1"},
		{"million a", strings.Repeat("a", 1_000_000), "cdc76e5c9914fb9281a1c7e284d73e67f1809a48a497200e046d39ccc7112cd0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sum := SHA256(BytesFromUTF8(pos, tc.text))
			if got := HexEncode(sum); got != tc.want {
				t.Fatalf("sha256 = %s, want %s", got, tc.want)
			}
			if len(BytesData(sum)) != 32 {
				t.Fatalf("digest length = %d, want 32", len(BytesData(sum)))
			}
		})
	}
	// Binary input that is not UTF-8 hashes byte-for-byte (SHA-256 of 00).
	sum := SHA256(BytesFromList(pos, &List[Int]{Items: []Int{I64(0)}}).Value)
	if got := HexEncode(sum); got != "6e340b9cffb37a989ca544e6bb780a2c78901d3fb33738768511a30617afa01d" {
		t.Fatalf("sha256(00) = %s", got)
	}
}

func TestHMACSHA256RFC4231Vectors(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	for _, tc := range []struct {
		name string
		key  string
		data string
		want string
	}{
		{"case 1", strings.Repeat("\x0b", 20), "Hi There", "b0344c61d8db38535ca8afceaf0bf12b881dc200c9833da726e9376c2e32cff7"},
		{"case 2", "Jefe", "what do ya want for nothing?", "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843"},
		{"case 3", strings.Repeat("\xaa", 20), strings.Repeat("\xdd", 50), "773ea91e36800e46854db8ebd09181a72959098b3ef8c122d9635514ced565fe"},
		{"case 4", "\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b\x0c\x0d\x0e\x0f\x10\x11\x12\x13\x14\x15\x16\x17\x18\x19", strings.Repeat("\xcd", 50), "82558a389a443c0ea4cc819899f2083a85f0faa3e578f8077a2e3ff46729665b"},
		{"case 6", strings.Repeat("\xaa", 131), "Test Using Larger Than Block-Size Key - Hash Key First", "60e431591ee0b67f0d8a26aacbf5b77f8e0bc6213728c5140546040f0ee37f54"},
		{"case 7", strings.Repeat("\xaa", 131), "This is a test using a larger than block-size key and a larger than block-size data. The key needs to be hashed before being used by the HMAC algorithm.", "9b09ffa71b942fcb27635fbcd5b0e944bfdc63644f0713938a7f51535c3a35e2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mac := HMACSHA256(BytesFromUTF8(pos, tc.key), BytesFromUTF8(pos, tc.data))
			if got := HexEncode(mac); got != tc.want {
				t.Fatalf("hmac-sha256 = %s, want %s", got, tc.want)
			}
			if len(BytesData(mac)) != 32 {
				t.Fatalf("digest length = %d, want 32", len(BytesData(mac)))
			}
		})
	}
	// Empty key and empty data are valid.
	if got := HexEncode(HMACSHA256(BytesEmpty(), BytesEmpty())); got != "b613679a0814d9ec772f95d778c35fc5ff1697c493715653c6c712144292c5ad" {
		t.Fatalf("empty hmac = %s", got)
	}
	// Key and data order matters.
	a := HMACSHA256(BytesFromUTF8(pos, "key"), BytesFromUTF8(pos, "data"))
	b := HMACSHA256(BytesFromUTF8(pos, "data"), BytesFromUTF8(pos, "key"))
	if BytesEqual(a, b) {
		t.Fatal("swapped key and data produced the same MAC")
	}
}
