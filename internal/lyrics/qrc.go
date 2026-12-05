package lyrics

// QQ Music QRC decoder (custom Triple-DES + zlib + XML LyricContent).
// Algorithm adapted from J0R6IT0/navidrome-lyrics-plugin (MIT) and BiliMusic-Desktop.

import (
	"bytes"
	"compress/zlib"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"strconv"
	"strings"
)

const (
	maxQRCInputBytes    = 2_000_000
	maxQRCInflatedBytes = 2_000_000
	qrcEncrypt          = 1
	qrcDecrypt          = 0
)

var qrcKey = [24]byte{'!', '@', '#', ')', '(', '*', '$', '%', '1', '2', '3', 'Z', 'X', 'C', '!', '@', '!', '@', '#', ')', '(', 'N', 'H', 'L'}

type qrcRoundKey [6]byte
type qrcDesSchedule [16]qrcRoundKey
type qrcTripleSchedule [3]qrcDesSchedule

var qrcSBox = [8][64]byte{
	{
		14, 4, 13, 1, 2, 15, 11, 8, 3, 10, 6, 12, 5, 9, 0, 7,
		0, 15, 7, 4, 14, 2, 13, 1, 10, 6, 12, 11, 9, 5, 3, 8,
		4, 1, 14, 8, 13, 6, 2, 11, 15, 12, 9, 7, 3, 10, 5, 0,
		15, 12, 8, 2, 4, 9, 1, 7, 5, 11, 3, 14, 10, 0, 6, 13,
	},
	{
		15, 1, 8, 14, 6, 11, 3, 4, 9, 7, 2, 13, 12, 0, 5, 10,
		3, 13, 4, 7, 15, 2, 8, 15, 12, 0, 1, 10, 6, 9, 11, 5,
		0, 14, 7, 11, 10, 4, 13, 1, 5, 8, 12, 6, 9, 3, 2, 15,
		13, 8, 10, 1, 3, 15, 4, 2, 11, 6, 7, 12, 0, 5, 14, 9,
	},
	{
		10, 0, 9, 14, 6, 3, 15, 5, 1, 13, 12, 7, 11, 4, 2, 8,
		13, 7, 0, 9, 3, 4, 6, 10, 2, 8, 5, 14, 12, 11, 15, 1,
		13, 6, 4, 9, 8, 15, 3, 0, 11, 1, 2, 12, 5, 10, 14, 7,
		1, 10, 13, 0, 6, 9, 8, 7, 4, 15, 14, 3, 11, 5, 2, 12,
	},
	{
		7, 13, 14, 3, 0, 6, 9, 10, 1, 2, 8, 5, 11, 12, 4, 15,
		13, 8, 11, 5, 6, 15, 0, 3, 4, 7, 2, 12, 1, 10, 14, 9,
		10, 6, 9, 0, 12, 11, 7, 13, 15, 1, 3, 14, 5, 2, 8, 4,
		3, 15, 0, 6, 10, 10, 13, 8, 9, 4, 5, 11, 12, 7, 2, 14,
	},
	{
		2, 12, 4, 1, 7, 10, 11, 6, 8, 5, 3, 15, 13, 0, 14, 9,
		14, 11, 2, 12, 4, 7, 13, 1, 5, 0, 15, 10, 3, 9, 8, 6,
		4, 2, 1, 11, 10, 13, 7, 8, 15, 9, 12, 5, 6, 3, 0, 14,
		11, 8, 12, 7, 1, 14, 2, 13, 6, 15, 0, 9, 10, 4, 5, 3,
	},
	{
		12, 1, 10, 15, 9, 2, 6, 8, 0, 13, 3, 4, 14, 7, 5, 11,
		10, 15, 4, 2, 7, 12, 9, 5, 6, 1, 13, 14, 0, 11, 3, 8,
		9, 14, 15, 5, 2, 8, 12, 3, 7, 0, 4, 10, 1, 13, 11, 6,
		4, 3, 2, 12, 9, 5, 15, 10, 11, 14, 1, 7, 6, 0, 8, 13,
	},
	{
		4, 11, 2, 14, 15, 0, 8, 13, 3, 12, 9, 7, 5, 10, 6, 1,
		13, 0, 11, 7, 4, 9, 1, 10, 14, 3, 5, 12, 2, 15, 8, 6,
		1, 4, 11, 13, 12, 3, 7, 14, 10, 15, 6, 8, 0, 5, 9, 2,
		6, 11, 13, 8, 1, 4, 10, 7, 9, 5, 0, 15, 14, 2, 3, 12,
	},
	{
		13, 2, 8, 4, 6, 15, 11, 1, 10, 9, 3, 14, 5, 0, 12, 7,
		1, 15, 13, 8, 10, 3, 7, 4, 12, 5, 6, 11, 0, 14, 9, 2,
		7, 11, 4, 1, 9, 12, 14, 2, 0, 6, 10, 13, 15, 3, 5, 8,
		2, 1, 14, 7, 4, 10, 8, 13, 15, 12, 9, 0, 3, 5, 6, 11,
	},
}

var qrcKeyPermC = [28]int{
	56, 48, 40, 32, 24, 16, 8, 0, 57, 49, 41, 33, 25, 17,
	9, 1, 58, 50, 42, 34, 26, 18, 10, 2, 59, 51, 43, 35,
}

var qrcKeyPermD = [28]int{
	62, 54, 46, 38, 30, 22, 14, 6, 61, 53, 45, 37, 29, 21,
	13, 5, 60, 52, 44, 36, 28, 20, 12, 4, 27, 19, 11, 3,
}

var qrcKeyCompression = [48]uint32{
	13, 16, 10, 23, 0, 4, 2, 27, 14, 5, 20, 9, 22, 18, 11, 3,
	25, 7, 15, 6, 26, 19, 12, 1, 40, 51, 30, 36, 46, 54, 29, 39,
	50, 44, 32, 47, 43, 48, 38, 55, 33, 52, 45, 41, 49, 35, 28, 31,
}

var qrcKeyRndShift = [16]uint32{1, 1, 2, 2, 2, 2, 2, 2, 1, 2, 2, 2, 2, 2, 2, 1}

func decryptQRC(hexPayload string) (string, error) {
	hexPayload = strings.TrimSpace(hexPayload)
	if len(hexPayload) == 0 || len(hexPayload) > maxQRCInputBytes {
		return "", errors.New("invalid qrc payload length")
	}
	raw, err := hex.DecodeString(hexPayload)
	if err != nil || len(raw) == 0 || len(raw)%8 != 0 {
		return "", errors.New("invalid qrc hex payload")
	}

	schedule := qrcTripleDESKeySetup(qrcKey, qrcDecrypt)
	decrypted := make([]byte, len(raw))
	for i := 0; i < len(raw); i += 8 {
		var block [8]byte
		copy(block[:], raw[i:i+8])
		out := qrcTripleDESCrypt(block, &schedule)
		copy(decrypted[i:i+8], out[:])
	}

	zr, err := zlib.NewReader(bytes.NewReader(decrypted))
	if err != nil {
		return "", fmt.Errorf("qrc zlib header: %w", err)
	}
	defer zr.Close()

	inflated, err := io.ReadAll(io.LimitReader(zr, maxQRCInflatedBytes+1))
	if err != nil {
		return "", fmt.Errorf("qrc inflate: %w", err)
	}
	if len(inflated) > maxQRCInflatedBytes {
		return "", errors.New("qrc text too large")
	}
	return string(inflated), nil
}

func encryptQRCForTest(plain string) (string, error) {
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	if _, err := zw.Write([]byte(plain)); err != nil {
		return "", err
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	data := compressed.Bytes()
	if rem := len(data) % 8; rem != 0 {
		data = append(data, make([]byte, 8-rem)...)
	}
	schedule := qrcTripleDESKeySetup(qrcKey, qrcEncrypt)
	out := make([]byte, len(data))
	for i := 0; i < len(data); i += 8 {
		var block [8]byte
		copy(block[:], data[i:i+8])
		enc := qrcTripleDESCrypt(block, &schedule)
		copy(out[i:i+8], enc[:])
	}
	return strings.ToUpper(hex.EncodeToString(out)), nil
}

func qrcBitnum(a [8]byte, b int, c uint32) uint32 {
	return uint32((a[(b/32)*4+3-(b%32)/8]>>uint(7-b%8))&1) << c
}

func qrcBitnumIntr(a, b, c uint32) uint32 {
	return ((a >> (31 - b)) & 1) << c
}

func qrcBitnumIntl(a, b, c uint32) uint32 {
	return ((a << b) & 0x80000000) >> c
}

func qrcSBoxBit(a uint32) int {
	return int((a & 32) | ((a & 31) >> 1) | ((a & 1) << 4))
}

func qrcInitialPermutation(input [8]byte) (uint32, uint32) {
	s0 := qrcBitnum(input, 57, 31) | qrcBitnum(input, 49, 30) | qrcBitnum(input, 41, 29) | qrcBitnum(input, 33, 28) |
		qrcBitnum(input, 25, 27) | qrcBitnum(input, 17, 26) | qrcBitnum(input, 9, 25) | qrcBitnum(input, 1, 24) |
		qrcBitnum(input, 59, 23) | qrcBitnum(input, 51, 22) | qrcBitnum(input, 43, 21) | qrcBitnum(input, 35, 20) |
		qrcBitnum(input, 27, 19) | qrcBitnum(input, 19, 18) | qrcBitnum(input, 11, 17) | qrcBitnum(input, 3, 16) |
		qrcBitnum(input, 61, 15) | qrcBitnum(input, 53, 14) | qrcBitnum(input, 45, 13) | qrcBitnum(input, 37, 12) |
		qrcBitnum(input, 29, 11) | qrcBitnum(input, 21, 10) | qrcBitnum(input, 13, 9) | qrcBitnum(input, 5, 8) |
		qrcBitnum(input, 63, 7) | qrcBitnum(input, 55, 6) | qrcBitnum(input, 47, 5) | qrcBitnum(input, 39, 4) |
		qrcBitnum(input, 31, 3) | qrcBitnum(input, 23, 2) | qrcBitnum(input, 15, 1) | qrcBitnum(input, 7, 0)

	s1 := qrcBitnum(input, 56, 31) | qrcBitnum(input, 48, 30) | qrcBitnum(input, 40, 29) | qrcBitnum(input, 32, 28) |
		qrcBitnum(input, 24, 27) | qrcBitnum(input, 16, 26) | qrcBitnum(input, 8, 25) | qrcBitnum(input, 0, 24) |
		qrcBitnum(input, 58, 23) | qrcBitnum(input, 50, 22) | qrcBitnum(input, 42, 21) | qrcBitnum(input, 34, 20) |
		qrcBitnum(input, 26, 19) | qrcBitnum(input, 18, 18) | qrcBitnum(input, 10, 17) | qrcBitnum(input, 2, 16) |
		qrcBitnum(input, 60, 15) | qrcBitnum(input, 52, 14) | qrcBitnum(input, 44, 13) | qrcBitnum(input, 36, 12) |
		qrcBitnum(input, 28, 11) | qrcBitnum(input, 20, 10) | qrcBitnum(input, 12, 9) | qrcBitnum(input, 4, 8) |
		qrcBitnum(input, 62, 7) | qrcBitnum(input, 54, 6) | qrcBitnum(input, 46, 5) | qrcBitnum(input, 38, 4) |
		qrcBitnum(input, 30, 3) | qrcBitnum(input, 22, 2) | qrcBitnum(input, 14, 1) | qrcBitnum(input, 6, 0)

	return s0, s1
}

func qrcInversePermutation(s0, s1 uint32) [8]byte {
	var d [8]byte
	d[3] = byte(qrcBitnumIntr(s1, 7, 7) | qrcBitnumIntr(s0, 7, 6) | qrcBitnumIntr(s1, 15, 5) | qrcBitnumIntr(s0, 15, 4) | qrcBitnumIntr(s1, 23, 3) | qrcBitnumIntr(s0, 23, 2) | qrcBitnumIntr(s1, 31, 1) | qrcBitnumIntr(s0, 31, 0))
	d[2] = byte(qrcBitnumIntr(s1, 6, 7) | qrcBitnumIntr(s0, 6, 6) | qrcBitnumIntr(s1, 14, 5) | qrcBitnumIntr(s0, 14, 4) | qrcBitnumIntr(s1, 22, 3) | qrcBitnumIntr(s0, 22, 2) | qrcBitnumIntr(s1, 30, 1) | qrcBitnumIntr(s0, 30, 0))
	d[1] = byte(qrcBitnumIntr(s1, 5, 7) | qrcBitnumIntr(s0, 5, 6) | qrcBitnumIntr(s1, 13, 5) | qrcBitnumIntr(s0, 13, 4) | qrcBitnumIntr(s1, 21, 3) | qrcBitnumIntr(s0, 21, 2) | qrcBitnumIntr(s1, 29, 1) | qrcBitnumIntr(s0, 29, 0))
	d[0] = byte(qrcBitnumIntr(s1, 4, 7) | qrcBitnumIntr(s0, 4, 6) | qrcBitnumIntr(s1, 12, 5) | qrcBitnumIntr(s0, 12, 4) | qrcBitnumIntr(s1, 20, 3) | qrcBitnumIntr(s0, 20, 2) | qrcBitnumIntr(s1, 28, 1) | qrcBitnumIntr(s0, 28, 0))
	d[7] = byte(qrcBitnumIntr(s1, 3, 7) | qrcBitnumIntr(s0, 3, 6) | qrcBitnumIntr(s1, 11, 5) | qrcBitnumIntr(s0, 11, 4) | qrcBitnumIntr(s1, 19, 3) | qrcBitnumIntr(s0, 19, 2) | qrcBitnumIntr(s1, 27, 1) | qrcBitnumIntr(s0, 27, 0))
	d[6] = byte(qrcBitnumIntr(s1, 2, 7) | qrcBitnumIntr(s0, 2, 6) | qrcBitnumIntr(s1, 10, 5) | qrcBitnumIntr(s0, 10, 4) | qrcBitnumIntr(s1, 18, 3) | qrcBitnumIntr(s0, 18, 2) | qrcBitnumIntr(s1, 26, 1) | qrcBitnumIntr(s0, 26, 0))
	d[5] = byte(qrcBitnumIntr(s1, 1, 7) | qrcBitnumIntr(s0, 1, 6) | qrcBitnumIntr(s1, 9, 5) | qrcBitnumIntr(s0, 9, 4) | qrcBitnumIntr(s1, 17, 3) | qrcBitnumIntr(s0, 17, 2) | qrcBitnumIntr(s1, 25, 1) | qrcBitnumIntr(s0, 25, 0))
	d[4] = byte(qrcBitnumIntr(s1, 0, 7) | qrcBitnumIntr(s0, 0, 6) | qrcBitnumIntr(s1, 8, 5) | qrcBitnumIntr(s0, 8, 4) | qrcBitnumIntr(s1, 16, 3) | qrcBitnumIntr(s0, 16, 2) | qrcBitnumIntr(s1, 24, 1) | qrcBitnumIntr(s0, 24, 0))
	return d
}

func qrcFeistel(state uint32, key *qrcRoundKey) uint32 {
	t1 := qrcBitnumIntl(state, 31, 0) | ((state & 0xf0000000) >> 1) |
		qrcBitnumIntl(state, 4, 5) | qrcBitnumIntl(state, 3, 6) | ((state & 0x0f000000) >> 3) |
		qrcBitnumIntl(state, 8, 11) | qrcBitnumIntl(state, 7, 12) | ((state & 0x00f00000) >> 5) |
		qrcBitnumIntl(state, 12, 17) | qrcBitnumIntl(state, 11, 18) | ((state & 0x000f0000) >> 7) |
		qrcBitnumIntl(state, 16, 23)

	t2 := qrcBitnumIntl(state, 15, 0) | ((state & 0x0000f000) << 15) |
		qrcBitnumIntl(state, 20, 5) | qrcBitnumIntl(state, 19, 6) | ((state & 0x00000f00) << 13) |
		qrcBitnumIntl(state, 24, 11) | qrcBitnumIntl(state, 23, 12) | ((state & 0x000000f0) << 11) |
		qrcBitnumIntl(state, 28, 17) | qrcBitnumIntl(state, 27, 18) | ((state & 0x0000000f) << 9) |
		qrcBitnumIntl(state, 0, 23)

	lrg := [6]uint32{
		((t1 >> 24) & 0xff) ^ uint32(key[0]),
		((t1 >> 16) & 0xff) ^ uint32(key[1]),
		((t1 >> 8) & 0xff) ^ uint32(key[2]),
		((t2 >> 24) & 0xff) ^ uint32(key[3]),
		((t2 >> 16) & 0xff) ^ uint32(key[4]),
		((t2 >> 8) & 0xff) ^ uint32(key[5]),
	}

	s := (uint32(qrcSBox[0][qrcSBoxBit(lrg[0]>>2)]) << 28) |
		(uint32(qrcSBox[1][qrcSBoxBit(((lrg[0]&0x03)<<4)|(lrg[1]>>4))]) << 24) |
		(uint32(qrcSBox[2][qrcSBoxBit(((lrg[1]&0x0f)<<2)|(lrg[2]>>6))]) << 20) |
		(uint32(qrcSBox[3][qrcSBoxBit(lrg[2]&0x3f)]) << 16) |
		(uint32(qrcSBox[4][qrcSBoxBit(lrg[3]>>2)]) << 12) |
		(uint32(qrcSBox[5][qrcSBoxBit(((lrg[3]&0x03)<<4)|(lrg[4]>>4))]) << 8) |
		(uint32(qrcSBox[6][qrcSBoxBit(((lrg[4]&0x0f)<<2)|(lrg[5]>>6))]) << 4) |
		uint32(qrcSBox[7][qrcSBoxBit(lrg[5]&0x3f)])

	return qrcBitnumIntl(s, 15, 0) | qrcBitnumIntl(s, 6, 1) | qrcBitnumIntl(s, 19, 2) | qrcBitnumIntl(s, 20, 3) |
		qrcBitnumIntl(s, 28, 4) | qrcBitnumIntl(s, 11, 5) | qrcBitnumIntl(s, 27, 6) | qrcBitnumIntl(s, 16, 7) |
		qrcBitnumIntl(s, 0, 8) | qrcBitnumIntl(s, 14, 9) | qrcBitnumIntl(s, 22, 10) | qrcBitnumIntl(s, 25, 11) |
		qrcBitnumIntl(s, 4, 12) | qrcBitnumIntl(s, 17, 13) | qrcBitnumIntl(s, 30, 14) | qrcBitnumIntl(s, 9, 15) |
		qrcBitnumIntl(s, 1, 16) | qrcBitnumIntl(s, 7, 17) | qrcBitnumIntl(s, 23, 18) | qrcBitnumIntl(s, 13, 19) |
		qrcBitnumIntl(s, 31, 20) | qrcBitnumIntl(s, 26, 21) | qrcBitnumIntl(s, 2, 22) | qrcBitnumIntl(s, 8, 23) |
		qrcBitnumIntl(s, 18, 24) | qrcBitnumIntl(s, 12, 25) | qrcBitnumIntl(s, 29, 26) | qrcBitnumIntl(s, 5, 27) |
		qrcBitnumIntl(s, 21, 28) | qrcBitnumIntl(s, 10, 29) | qrcBitnumIntl(s, 3, 30) | qrcBitnumIntl(s, 24, 31)
}

func qrcDesCrypt(input [8]byte, schedule *qrcDesSchedule) [8]byte {
	s0, s1 := qrcInitialPermutation(input)
	for i := 0; i < 15; i++ {
		prev := s1
		s1 = qrcFeistel(s1, &schedule[i]) ^ s0
		s0 = prev
	}
	s0 ^= qrcFeistel(s1, &schedule[15])
	return qrcInversePermutation(s0, s1)
}

func qrcKeySchedule(key [8]byte, mode byte) qrcDesSchedule {
	var schedule qrcDesSchedule
	var c, d uint32
	for i := 0; i < 28; i++ {
		c += qrcBitnum(key, qrcKeyPermC[i], uint32(31-i))
		d += qrcBitnum(key, qrcKeyPermD[i], uint32(31-i))
	}
	for i, shift := range qrcKeyRndShift {
		c = ((c << shift) | (c >> (28 - shift))) & 0xfffffff0
		d = ((d << shift) | (d >> (28 - shift))) & 0xfffffff0
		togen := i
		if mode == qrcDecrypt {
			togen = 15 - i
		}
		round := &schedule[togen]
		for j := 0; j < 24; j++ {
			round[j/8] |= byte(qrcBitnumIntr(c, qrcKeyCompression[j], uint32(7-j%8)))
		}
		for j := 24; j < 48; j++ {
			round[j/8] |= byte(qrcBitnumIntr(d, qrcKeyCompression[j]-27, uint32(7-j%8)))
		}
	}
	return schedule
}

func qrcTripleDESKeySetup(key [24]byte, mode byte) qrcTripleSchedule {
	var k0, k1, k2 [8]byte
	copy(k0[:], key[0:8])
	copy(k1[:], key[8:16])
	copy(k2[:], key[16:24])
	if mode == qrcEncrypt {
		return qrcTripleSchedule{
			qrcKeySchedule(k0, qrcEncrypt),
			qrcKeySchedule(k1, qrcDecrypt),
			qrcKeySchedule(k2, qrcEncrypt),
		}
	}
	return qrcTripleSchedule{
		qrcKeySchedule(k2, qrcDecrypt),
		qrcKeySchedule(k1, qrcEncrypt),
		qrcKeySchedule(k0, qrcDecrypt),
	}
}

func qrcTripleDESCrypt(data [8]byte, schedule *qrcTripleSchedule) [8]byte {
	block := data
	for i := range schedule {
		block = qrcDesCrypt(block, &schedule[i])
	}
	return block
}

// qqSearchSignature computes QQ Music's public zzc request checksum for musics.fcg.
func qqSearchSignature(body []byte) string {
	sum := sha1.Sum(body)
	hexStr := hex.EncodeToString(sum[:])
	pick := func(indices []int) string {
		var b strings.Builder
		b.Grow(len(indices))
		for _, idx := range indices {
			if idx < len(hexStr) {
				b.WriteByte(hexStr[idx])
			}
		}
		return b.String()
	}
	mask := [20]byte{89, 39, 179, 150, 218, 82, 58, 252, 177, 52, 186, 123, 120, 64, 242, 133, 143, 161, 121, 179}
	var mixed [20]byte
	for i := range sum {
		mixed[i] = sum[i] ^ mask[i]
	}
	middle := strings.NewReplacer("/", "", "+", "", "=", "", "\\", "").Replace(base64.StdEncoding.EncodeToString(mixed[:]))
	return strings.ToLower("zzc" + pick([]int{23, 14, 6, 36, 16, 40, 7, 19}) + middle + pick([]int{16, 1, 32, 12, 19, 27, 8, 5}))
}

// decodeQQLyric decodes a QQ lyric payload (plain LRC, base64 LRC, or hex-encrypted QRC XML)
// into Enhanced LRC or standard LRC text suitable for Parse.
func decodeQQLyric(source string) string {
	source = strings.TrimSpace(source)
	if source == "" || len(source) > maxQRCInputBytes {
		return ""
	}
	var raw string
	switch {
	case strings.HasPrefix(source, "[") || strings.HasPrefix(source, "<"):
		raw = source
	case len(source)%16 == 0 && isASCIIHex(source):
		var err error
		raw, err = decryptQRC(source)
		if err != nil {
			return ""
		}
	default:
		decoded, err := base64.StdEncoding.DecodeString(source)
		if err != nil {
			return ""
		}
		raw = string(decoded)
	}
	normalized := normalizeQQLyric(raw)
	for line := range strings.SplitSeq(normalized, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			return normalized
		}
	}
	return ""
}

func isASCIIHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func qqXMLContent(raw string) (string, bool) {
	decoder := xml.NewDecoder(strings.NewReader(raw))
	var found string
	hasFound := false
	for {
		tok, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return found, hasFound
		}
		if err != nil {
			return "", false
		}
		if start, ok := tok.(xml.StartElement); ok {
			for _, attr := range start.Attr {
				if attr.Name.Local == "LyricContent" {
					if hasFound {
						return "", false
					}
					found = attr.Value
					hasFound = true
				}
			}
		}
	}
}

func extractQQLyricContent(raw string) (string, bool) {
	if content, ok := qqXMLContent(raw); ok {
		return content, true
	}
	// Recover QQ's single-lyric QRC XML when LyricContent contains unescaped quotes.
	endIdx := strings.LastIndex(raw, "</LyricInfo>")
	if endIdx < 0 {
		return "", false
	}
	beforeEnd := raw[:endIdx]
	closeIdx := strings.LastIndex(beforeEnd, "/>")
	if closeIdx < 0 || strings.TrimSpace(beforeEnd[closeIdx+2:]) != "" {
		return "", false
	}
	if strings.Count(raw, "LyricContent=") != 1 {
		return "", false
	}
	prefix, _, ok := strings.Cut(raw, "LyricContent=")
	if !ok || !strings.Contains(prefix, "<QrcInfos>") {
		return "", false
	}
	valStart := len(prefix) + len("LyricContent=")
	if valStart >= len(raw) {
		return "", false
	}
	quote := raw[valStart]
	if quote != '"' && quote != '\'' {
		return "", false
	}
	beforeClose := strings.TrimRight(raw[:closeIdx], " \t\r\n")
	if len(beforeClose) == 0 || beforeClose[len(beforeClose)-1] != quote {
		return "", false
	}
	valEnd := len(beforeClose) - 1
	if valEnd <= valStart {
		return "", false
	}
	return raw[valStart+1 : valEnd], true
}

func normalizeQQLyric(raw string) string {
	content := raw
	if strings.HasPrefix(strings.TrimSpace(raw), "<") {
		var ok bool
		content, ok = extractQQLyricContent(raw)
		if !ok {
			return ""
		}
	}
	content = html.UnescapeString(content)
	var out []string
	for line := range strings.SplitSeq(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "[") {
			continue
		}
		stamp, body, ok := strings.Cut(line[1:], "]")
		if !ok {
			continue
		}
		if strings.Contains(stamp, ":") {
			out = append(out, line)
			continue
		}
		startStr, durStr, ok := strings.Cut(stamp, ",")
		if !ok {
			continue
		}
		lineStart, err1 := strconv.ParseUint(startStr, 10, 64)
		lineDur, err2 := strconv.ParseUint(durStr, 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		var b strings.Builder
		pending := 0
		scan := 0
		for scan < len(body) {
			relBegin := strings.IndexByte(body[scan:], '(')
			if relBegin < 0 {
				break
			}
			begin := scan + relBegin
			relEnd := strings.IndexByte(body[begin+1:], ')')
			if relEnd < 0 {
				break
			}
			end := begin + 1 + relEnd
			parts := strings.Split(body[begin+1:end], ",")
			if len(parts) >= 2 && len(parts) <= 3 {
				ws, e1 := strconv.ParseUint(parts[0], 10, 64)
				wd, e2 := strconv.ParseUint(parts[1], 10, 64)
				validThird := true
				if len(parts) == 3 {
					_, e3 := strconv.ParseUint(parts[2], 10, 64)
					validThird = e3 == nil
				}
				if e1 == nil && e2 == nil && validThird {
					word := body[pending:begin]
					if word != "" {
						stop := ws + wd
						if ws >= lineStart && stop <= lineStart+lineDur+500 && stop > ws {
							fmt.Fprintf(&b, "<%02d:%02d.%03d>%s<%02d:%02d.%03d>",
								ws/60000, (ws/1000)%60, ws%1000,
								word,
								stop/60000, (stop/1000)%60, stop%1000)
						} else {
							b.WriteString(word)
						}
					}
					pending = end + 1
					scan = pending
					continue
				}
			}
			scan = begin + 1
		}
		b.WriteString(body[pending:])
		text := strings.TrimSpace(b.String())
		if text != "" {
			out = append(out, fmt.Sprintf("[%02d:%02d.%03d]%s",
				lineStart/60000, (lineStart/1000)%60, lineStart%1000, text))
		}
	}
	return strings.Join(out, "\n")
}
