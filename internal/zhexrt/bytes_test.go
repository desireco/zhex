package zhexrt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMaxBytesConstant(t *testing.T) {
	if MaxBytes != 64<<20 {
		t.Fatalf("MaxBytes = %d, want %d", MaxBytes, 64<<20)
	}
}

func TestBytesUTF8StrictAndLossyVectors(t *testing.T) {
	fffd := "\uFFFD"
	vectors := []struct {
		name  string
		in    []byte
		lossy string
		valid bool
	}{
		{"FF FE", []byte{0xFF, 0xFE}, fffd + fffd, false},
		{"a + truncated 2-byte", []byte{'a', 0xC3}, "a" + fffd, false},
		{"truncated 3-byte valid prefix", []byte{0xE2, 0x82}, fffd, false},
		{"overlong 2-byte", []byte{0xC0, 0xAF}, fffd + fffd, false},
		{"overlong 3-byte", []byte{0xE0, 0x80, 0xAF}, fffd + fffd + fffd, false},
		{"overlong 4-byte", []byte{0xF0, 0x80, 0x80, 0x80}, fffd + fffd + fffd + fffd, false},
		{"surrogate", []byte{0xED, 0xA0, 0x80}, fffd + fffd + fffd, false},
		{"above U+10FFFF", []byte{0xF4, 0x90, 0x80, 0x80}, fffd + fffd + fffd + fffd, false},
		{"lone continuation 80", []byte{0x80}, fffd, false},
		{"lone continuation BF", []byte{0xBF}, fffd, false},
		{"truncated 4-byte valid prefix", []byte{0xF0, 0x9F, 0x92}, fffd, false},
		{"cafe", []byte("café"), "café", true},
		{"euro", []byte("€"), "€", true},
		{"clef", []byte("𝄞"), "𝄞", true},
		{"empty", []byte{}, "", true},
		{"ascii", []byte("hello\n"), "hello\n", true},
	}
	for _, tc := range vectors {
		t.Run(tc.name, func(t *testing.T) {
			gotLossy := UTF8DecodeLossy(tc.in)
			if gotLossy != tc.lossy {
				t.Errorf("lossy(% x) = %q, want %q", tc.in, gotLossy, tc.lossy)
			}
			gotStrict, ok := UTF8DecodeStrict(tc.in)
			if ok != tc.valid {
				t.Errorf("strict(% x) valid = %v, want %v", tc.in, ok, tc.valid)
			}
			if tc.valid && gotStrict != tc.lossy {
				t.Errorf("valid strict/lossy differ: strict=%q lossy=%q", gotStrict, gotLossy)
			}
			// Bytes wrappers must agree with the raw helpers.
			b := BytesFromBytes(append([]byte(nil), tc.in...))
			if got := BytesToUTF8Lossy(b); got != tc.lossy {
				t.Errorf("BytesToUTF8Lossy(% x) = %q, want %q", tc.in, got, tc.lossy)
			}
			res := BytesToUTF8(At("t.zhex", 1, 1), b)
			if tc.valid {
				if res.Err != nil || res.Value != tc.lossy {
					t.Errorf("BytesToUTF8(% x) = %q, %v; want %q", tc.in, res.Value, res.Err, tc.lossy)
				}
			} else if res.Err == nil || res.Err.Code != "bytes-utf8" || res.Err.Message != "bytes.to-utf8 input is not valid UTF-8" {
				t.Errorf("BytesToUTF8(% x) err = %v, want bytes-utf8 fixed message", tc.in, res.Err)
			}
		})
	}
}

func TestBytesFromListValidatesAndNamesFirstOffender(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	res := BytesFromList(pos, &List[Int]{Items: []Int{I64(0), I64(255), I64(65)}})
	if res.Err != nil {
		t.Fatalf("valid list failed: %v", res.Err)
	}
	if got := BytesData(res.Value); string(got) != string([]byte{0, 255, 65}) {
		t.Fatalf("data = %v", got)
	}
	empty := BytesFromList(pos, &List[Int]{})
	if empty.Err != nil || len(BytesData(empty.Value)) != 0 {
		t.Fatalf("empty list: %v, %v", empty.Value, empty.Err)
	}
	for _, tc := range []struct {
		name string
		item Int
		text string
	}{
		{"above", I64(256), "256"},
		{"below", I64(-1), "-1"},
		{"wide", Max, "170141183460469231731687303715884105727"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := BytesFromList(pos, &List[Int]{Items: []Int{I64(65), tc.item, I64(999)}})
			if r.Err == nil || r.Err.Code != "bytes-range" || !strings.Contains(r.Err.Message, tc.text) || !strings.Contains(r.Err.Message, "outside 0..255") {
				t.Fatalf("got %v, want bytes-range naming %s", r.Err, tc.text)
			}
			if r.Err.Operation != "bytes.from-list" {
				t.Errorf("operation = %q", r.Err.Operation)
			}
		})
	}
}

func TestBytesToListLimit(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	small := BytesFromList(pos, &List[Int]{Items: []Int{I64(0), I64(255)}}).Value
	list := BytesToList(pos, small)
	if len(list.Items) != 2 || list.Items[0].AsInt64() != 0 || list.Items[1].AsInt64() != 255 {
		t.Fatalf("to-list = %v", list.Items)
	}
	big := BytesFromUTF8(pos, strings.Repeat("a", MaxElements+1))
	defer func() {
		r := recover()
		e, ok := r.(*Error)
		if !ok || e.Code != "collection-limit" || e.Message != "bytes.to-list exceeds element limit" {
			t.Fatalf("want collection-limit bytes.to-list message, got %v", r)
		}
	}()
	BytesToList(pos, big)
	t.Fatal("expected panic")
}

func TestBytesAtAndSlice(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	b := BytesFromList(pos, &List[Int]{Items: []Int{I64(10), I64(20), I64(30)}}).Value
	for _, tc := range []struct {
		index Int
		want  int64
	}{
		{I64(0), 10}, {I64(1), 20}, {I64(2), 30}, {I64(-1), 30}, {I64(-3), 10},
	} {
		r := BytesAt(pos, b, tc.index)
		if r.Err != nil || r.Value.AsInt64() != tc.want {
			t.Errorf("at(%s) = %v, %v; want %d", Str(tc.index), r.Value, r.Err, tc.want)
		}
	}
	for _, idx := range []Int{I64(3), I64(-4), Max, Min} {
		r := BytesAt(pos, b, idx)
		if r.Err == nil || r.Err.Code != "bytes-range" || r.Err.Message != "byte index is out of range" || r.Err.Operation != "bytes.at" {
			t.Errorf("at(%s) err = %v", Str(idx), r.Err)
			continue
		}
		if r.Err.Details["index"] != Str(idx) || r.Err.Details["length"] != "3" {
			t.Errorf("at(%s) details = %v", Str(idx), r.Err.Details)
		}
	}
	if got := string(BytesData(BytesSlice(b, I64(1), I64(2)))); got != string([]byte{20}) {
		t.Errorf("slice(1,2) = %v", []byte(got))
	}
	if got := string(BytesData(BytesSlice(b, I64(-2), I64(99)))); got != string([]byte{20, 30}) {
		t.Errorf("slice(-2,99) = %v", []byte(got))
	}
	if got := string(BytesData(BytesSlice(b, I64(2), I64(1)))); got != "" {
		t.Errorf("inverted slice = %v", []byte(got))
	}
	if got := string(BytesData(BytesSliceFrom(b, I64(1)))); got != string([]byte{20, 30}) {
		t.Errorf("sliceFrom(1) = %v", []byte(got))
	}
	if got := string(BytesData(BytesSlice(b, Min, Max))); got != string([]byte{10, 20, 30}) {
		t.Errorf("slice(Min,Max) = %v", []byte(got))
	}
}

func TestBytesConcatAndLimit(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	a := BytesFromList(pos, &List[Int]{Items: []Int{I64(1), I64(2)}}).Value
	b := BytesFromList(pos, &List[Int]{Items: []Int{I64(3)}}).Value
	r := BytesConcat(pos, &List[Bytes]{Items: []Bytes{a, BytesEmpty(), b}})
	if r.Err != nil || string(BytesData(r.Value)) != string([]byte{1, 2, 3}) {
		t.Fatalf("concat = %v, %v", r.Value, r.Err)
	}
	empty := BytesConcat(pos, &List[Bytes]{})
	if empty.Err != nil || len(BytesData(empty.Value)) != 0 {
		t.Fatalf("empty concat = %v, %v", empty.Value, empty.Err)
	}
	// > 1M total succeeds: the List cap does not apply to Bytes.
	big := BytesFromBytes(make([]byte, 600000))
	joined := BytesConcat(pos, &List[Bytes]{Items: []Bytes{big, big}})
	if joined.Err != nil || len(BytesData(joined.Value)) != 1200000 {
		t.Fatalf("large concat len=%d err=%v", len(BytesData(joined.Value)), joined.Err)
	}
	// Cap failure before allocation.
	huge := BytesFromBytes(make([]byte, 33<<20))
	over := BytesConcat(pos, &List[Bytes]{Items: []Bytes{huge, huge}})
	if over.Err == nil || over.Err.Code != "bytes-limit" || over.Err.Message != "bytes exceeds 64 MiB limit" || over.Err.Operation != "bytes.concat" {
		t.Fatalf("cap error = %v", over.Err)
	}
	// from-utf8 cap.
	func() {
		defer func() {
			r := recover()
			e, ok := r.(*Error)
			if !ok || e.Code != "bytes-limit" || e.Message != "bytes exceeds 64 MiB limit" {
				t.Fatalf("from-utf8 cap: %v", r)
			}
		}()
		BytesFromUTF8(pos, strings.Repeat("a", MaxBytes+1))
	}()
}

func TestBytesEqualityAndSummary(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	a := BytesFromUTF8(pos, "abc")
	b := BytesFromUTF8(pos, "abc")
	c := BytesFromUTF8(pos, "abd")
	if !BytesEqual(a, b) || BytesEqual(a, c) || !BytesEqual(BytesEmpty(), BytesEmpty()) {
		t.Fatal("BytesEqual mismatch")
	}
	if BytesSummary(a) != "bytes(3)" || BytesSummary(BytesEmpty()) != "bytes(0)" {
		t.Fatalf("summary = %q / %q", BytesSummary(a), BytesSummary(BytesEmpty()))
	}
}

func TestFileWriteBytesWritesRawBytes(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	dir := t.TempDir()
	path := filepath.Join(dir, "raw.bin")
	data := BytesFromList(pos, &List[Int]{Items: []Int{I64(0), I64(255), I64(65), I64(128), I64(10)}}).Value
	if r := FileWriteBytes(pos, data, path, false); r.Err != nil {
		t.Fatalf("write: %v", r.Err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string([]byte{0, 255, 65, 128, 10}) {
		t.Fatalf("wrote %v", got)
	}
	if r := FileWriteBytes(pos, BytesFromUTF8(pos, "x"), path, false); r.Err != nil {
		t.Fatalf("rewrite: %v", r.Err)
	}
	got, _ = os.ReadFile(path)
	if string(got) != "x" {
		t.Fatalf("rewrite left %v", got)
	}
	missing := FileWriteBytes(pos, data, filepath.Join(dir, "no-such-dir", "x.bin"), false)
	if missing.Err == nil || missing.Err.Code != "file-write" || missing.Err.Details["reason"] != "not-found" {
		t.Fatalf("missing parent err = %v", missing.Err)
	}
}

func TestBytesSliceCapsBackingAndUTF8Operation(t *testing.T) {
	pos := At("t.zhex", 1, 1)
	b := BytesFromList(pos, &List[Int]{Items: []Int{I64(10), I64(20), I64(30)}}).Value
	sliced := BytesSlice(b, I64(0), I64(1))
	raw := BytesData(sliced)
	if cap(raw) != len(raw) {
		t.Fatalf("BytesSlice cap = %d, want %d (must cap backing slice)", cap(raw), len(raw))
	}
	_ = append(raw, 99)
	if got := BytesAt(pos, b, I64(1)).Value.AsInt64(); got != 20 {
		t.Fatalf("parent byte mutated to %d, want 20", got)
	}
	bad := BytesFromBytes([]byte{0xff})
	res := BytesToUTF8(pos, bad)
	if res.Err == nil || res.Err.Code != "bytes-utf8" || res.Err.Operation != "bytes.to-utf8" {
		t.Fatalf("BytesToUTF8 err = %+v, want code=bytes-utf8 operation=bytes.to-utf8", res.Err)
	}
}
