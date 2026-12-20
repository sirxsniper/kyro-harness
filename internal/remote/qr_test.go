package remote

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"
)

// matrix is a code's modules as rows of 1 and 0.
func matrix(q *QRCode) string {
	var b strings.Builder
	for y := 0; y < q.Size; y++ {
		for x := 0; x < q.Size; x++ {
			if q.Dark(x, y) {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// qrSamples are addresses as the console gives them, of every version a
// remote's address can take, and longer.
var qrSamples = []string{
	"https://kyro.skynest.uk/remote/Q2x8Rk3vT9pLm0aZ1yXw7uBc4dEf6gHi",
	"https://k.uk/r/ab",
	"https://kyro.skynest.uk/remote/Q2x8Rk3vT9pLm0aZ1yXw7uBc4dEf6gHi?from=terminal&session=6f0e2c1a-9b7d-4e55-8a31-0c2d4b9e7f10",
	strings.Repeat("https://example.com/", 10),
}

// The codes match a reference encoder (segno 1.6.6, error level M, byte
// mode) module for module, for every mask: the SHA-256 of each matrix is
// the reference's. KYRO_QR_DUMP=<file> writes the matrices instead.
func TestQRMatchesTheReference(t *testing.T) {
	if path := os.Getenv("KYRO_QR_DUMP"); path != "" {
		var b strings.Builder
		for _, s := range qrSamples {
			for mask := 0; mask < 8; mask++ {
				q, err := encodeQR([]byte(s), mask)
				if err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(&b, "%d %d %s\n%s", q.Version, mask, s, matrix(q))
			}
		}
		os.WriteFile(path, []byte(b.String()), 0o644)
		return
	}
	for i, s := range qrSamples {
		for mask := 0; mask < 8; mask++ {
			q, err := encodeQR([]byte(s), mask)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256([]byte(matrix(q)))
			got := hex.EncodeToString(sum[:8])
			if want := qrReference[i][mask]; got != want {
				t.Errorf("sample %d (version %d) mask %d: matrix %s, the reference's is %s", i, q.Version, mask, got, want)
			}
		}
	}
}

// The terminal rows: a quiet zone of two modules round the code, two
// modules a row, black and white set explicitly.
func TestQRRows(t *testing.T) {
	q, _ := EncodeQR(qrSamples[0])
	rows := QR(qrSamples[0])
	if want := (q.Size + 4 + 1) / 2; len(rows) != want {
		t.Fatalf("%d rows, want %d", len(rows), want)
	}
	if !strings.Contains(rows[0], "\x1b[38;5;231;48;5;231m") || strings.Count(rows[3], "▀") != q.Size+4 {
		t.Fatalf("row: %q", rows[3])
	}
	if QR(strings.Repeat("x", 300)) != nil {
		t.Fatal("a text past version 10 has no code")
	}
}
