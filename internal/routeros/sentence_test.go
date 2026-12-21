package routeros

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestSentenceRoundTrip(t *testing.T) {
	cases := [][]string{
		{"/login", "=name=burstcalc", "=password=rahasia"},
		{"/ppp/profile/print"},
		{"/ip/hotspot/user/profile/set", "=.id=*1A", `=rate-limit=5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k`},
		{"/queue/simple/set", "=.id=*2", "=max-limit=5M/10M", "=burst-limit=10M/20M", "=burst-threshold=3750k/7500k", "=burst-time=8s/8s", "=limit-at=2500k/5000k", "=priority=8"},
		{strings.Repeat("x", 127)},
		{strings.Repeat("x", 128)},
		{strings.Repeat("x", 16383)},
		{strings.Repeat("x", 16384)},
		{strings.Repeat("x", 200000)},
	}
	for i, words := range cases {
		encoded := EncodeSentence(words)
		got, err := ReadSentence(bufio.NewReader(bytes.NewReader(encoded)))
		if err != nil {
			t.Fatalf("kasus %d: ReadSentence error: %v", i, err)
		}
		if len(got) != len(words) {
			t.Fatalf("kasus %d: jumlah word = %d, want %d", i, len(got), len(words))
		}
		for j := range words {
			if got[j] != words[j] {
				t.Fatalf("kasus %d word %d tidak sama (len %d vs %d)", i, j, len(got[j]), len(words[j]))
			}
		}
		// Pastikan sentence diakhiri byte nol.
		if encoded[len(encoded)-1] != 0 {
			t.Errorf("kasus %d: sentence tidak diakhiri nol", i)
		}
	}
}

func TestWordLengthPrefixEncoding(t *testing.T) {
	cases := []struct {
		n      int
		prefix []byte
	}{
		{1, []byte{0x01}},
		{127, []byte{0x7F}},
		{128, []byte{0x80, 0x80}},
		{16383, []byte{0xBF, 0xFF}},
		{16384, []byte{0xC0, 0x40, 0x00}},
		{2097151, []byte{0xDF, 0xFF, 0xFF}},
	}
	for _, tc := range cases {
		enc := EncodeSentence([]string{strings.Repeat("a", tc.n)})
		if !bytes.Equal(enc[:len(tc.prefix)], tc.prefix) {
			t.Errorf("prefix untuk panjang %d = % x, want % x", tc.n, enc[:len(tc.prefix)], tc.prefix)
		}
	}
	// Panjang >= 0x200000 memakai 4 byte.
	enc := appendWordLength(nil, 0x200000)
	if !bytes.Equal(enc, []byte{0xE0, 0x20, 0x00, 0x00}) {
		t.Errorf("prefix 0x200000 = % x", enc)
	}
	enc = appendWordLength(nil, 0x10000000)
	if !bytes.Equal(enc, []byte{0xF0, 0x10, 0x00, 0x00, 0x00}) {
		t.Errorf("prefix 0x10000000 = % x", enc)
	}
}

func TestReadSentenceSkipsEmptyAndEOF(t *testing.T) {
	// Dua sentence kosong (keepalive) lalu satu sentence nyata.
	data := []byte{0, 0}
	data = append(data, EncodeSentence([]string{"!done"})...)
	br := bufio.NewReader(bytes.NewReader(data))
	got, err := ReadSentence(br)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(got) != 1 || got[0] != "!done" {
		t.Fatalf("got = %v", got)
	}
	if _, err := ReadSentence(br); !errors.Is(err, io.EOF) {
		t.Errorf("setelah sentence harus io.EOF, dapat %v", err)
	}
}

func TestReadSentenceErrors(t *testing.T) {
	// Word terpotong.
	br := bufio.NewReader(bytes.NewReader([]byte{5, 'a', 'b'}))
	if _, err := ReadSentence(br); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("word terpotong error = %v, want ErrUnexpectedEOF", err)
	}
	// Prefix tidak dikenal.
	br = bufio.NewReader(bytes.NewReader([]byte{0xF5, 0, 0, 0, 0}))
	if _, err := ReadSentence(br); err == nil {
		t.Error("prefix 0xF5 seharusnya error")
	}
	// Panjang melebihi batas.
	oversized := appendWordLength(nil, maxWordLength+1)
	br = bufio.NewReader(bytes.NewReader(oversized))
	if _, err := ReadSentence(br); err == nil {
		t.Error("word terlalu panjang seharusnya error")
	}
	// EOF di tengah prefix multi-byte.
	br = bufio.NewReader(bytes.NewReader([]byte{0x80}))
	if _, err := ReadSentence(br); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("prefix terpotong error = %v, want ErrUnexpectedEOF", err)
	}
}

func TestParseAttrs(t *testing.T) {
	attrs := parseAttrs([]string{"=name=profil-1", "=.id=*1A", "=rate-limit=", "=empty", "!re", ".next=abc", "=disabled=true"})
	if attrs["name"] != "profil-1" || attrs["id"] != "*1A" || attrs["disabled"] != "true" {
		t.Errorf("attrs = %+v", attrs)
	}
	if v, ok := attrs["rate-limit"]; !ok || v != "" {
		t.Errorf("rate-limit kosong harus tersimpan: %+v", attrs)
	}
	if _, ok := attrs["empty"]; ok {
		t.Errorf("word tanpa '=' tidak boleh masuk: %+v", attrs)
	}
}
