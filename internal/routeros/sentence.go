// Package routeros mengimplementasikan client RouterOS API (sentence codec,
// login, TLS pinning) dan provider apply untuk PPP profile, Hotspot profile,
// dan Simple Queue. Hanya standard library Go yang dipakai.
package routeros

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	maxWordLength    = 1 << 20
	maxSentenceWords = 1024
)

// EncodeSentence mengubah daftar word menjadi satu sentence API RouterOS:
// setiap word didahului panjangnya (format variabel 1..5 byte) dan sentence
// diakhiri satu byte nol.
func EncodeSentence(words []string) []byte {
	size := 1
	for _, w := range words {
		size += encodedWordLength(len(w)) + len(w)
	}
	buf := make([]byte, 0, size)
	for _, w := range words {
		buf = appendWordLength(buf, len(w))
		buf = append(buf, w...)
	}
	return append(buf, 0)
}

func encodedWordLength(n int) int {
	switch {
	case n < 0x80:
		return 1
	case n < 0x4000:
		return 2
	case n < 0x200000:
		return 3
	case n < 0x10000000:
		return 4
	default:
		return 5
	}
}

func appendWordLength(buf []byte, n int) []byte {
	switch {
	case n < 0x80:
		return append(buf, byte(n))
	case n < 0x4000:
		return append(buf, byte(0x80|(n>>8)), byte(n))
	case n < 0x200000:
		return append(buf, byte(0xC0|(n>>16)), byte(n>>8), byte(n))
	case n < 0x10000000:
		return append(buf, byte(0xE0|(n>>24)), byte(n>>16), byte(n>>8), byte(n))
	default:
		return append(buf, 0xF0, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
}

// ReadSentence membaca satu sentence dari r. Sentence kosong (satu byte nol)
// dilewati. Jika EOF terjadi tepat di awal sentence, io.EOF dikembalikan.
func ReadSentence(r *bufio.Reader) ([]string, error) {
	var words []string
	for {
		length, err := readWordLength(r)
		if err != nil {
			if errors.Is(err, io.EOF) {
				if len(words) == 0 {
					return nil, io.EOF
				}
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
		if length == 0 {
			if len(words) == 0 {
				// Sentence kosong dipakai sebagian RouterOS sebagai keepalive.
				continue
			}
			return words, nil
		}
		if length > maxWordLength {
			return nil, fmt.Errorf("routeros: word terlalu panjang (%d byte)", length)
		}
		if len(words) >= maxSentenceWords {
			return nil, fmt.Errorf("routeros: terlalu banyak word dalam sentence")
		}
		buf := make([]byte, length)
		if _, err := io.ReadFull(r, buf); err != nil {
			if errors.Is(err, io.EOF) {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
		words = append(words, string(buf))
	}
}

func readWordLength(r *bufio.Reader) (int, error) {
	b, err := r.ReadByte()
	if err != nil {
		return 0, err
	}
	switch {
	case b == 0:
		return 0, nil
	case b&0x80 == 0:
		return int(b), nil
	case b&0xC0 == 0x80:
		b2, err := r.ReadByte()
		if err != nil {
			return 0, eofToUnexpected(err)
		}
		return int(b&0x3F)<<8 | int(b2), nil
	case b&0xE0 == 0xC0:
		var rest [2]byte
		if _, err := io.ReadFull(r, rest[:]); err != nil {
			return 0, eofToUnexpected(err)
		}
		return int(b&0x1F)<<16 | int(rest[0])<<8 | int(rest[1]), nil
	case b&0xF0 == 0xE0:
		var rest [3]byte
		if _, err := io.ReadFull(r, rest[:]); err != nil {
			return 0, eofToUnexpected(err)
		}
		return int(b&0x0F)<<24 | int(rest[0])<<16 | int(rest[1])<<8 | int(rest[2]), nil
	case b == 0xF0:
		var rest [4]byte
		if _, err := io.ReadFull(r, rest[:]); err != nil {
			return 0, eofToUnexpected(err)
		}
		v := binary.BigEndian.Uint32(rest[:])
		if v > maxWordLength {
			return 0, fmt.Errorf("routeros: panjang word tidak masuk akal (%d)", v)
		}
		return int(v), nil
	default:
		return 0, fmt.Errorf("routeros: prefix panjang word tidak dikenal (0x%02x)", b)
	}
}

func eofToUnexpected(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}
