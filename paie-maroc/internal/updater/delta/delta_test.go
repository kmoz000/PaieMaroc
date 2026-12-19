package delta

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"math/rand/v2"
	"os"
	"runtime"
	"sort"
	"strconv"
	"testing"
	"time"
)

func roundTrip(t *testing.T, old, new []byte) []byte {
	t.Helper()
	var patch bytes.Buffer
	if err := Diff(old, new, &patch); err != nil {
		t.Fatalf("Diff: %v", err)
	}
	var out bytes.Buffer
	if err := Apply(bytes.NewReader(old), int64(len(old)), bytes.NewReader(patch.Bytes()), int64(patch.Len()), &out); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !bytes.Equal(out.Bytes(), new) {
		t.Fatalf("round trip mismatch: got %d bytes, want %d", out.Len(), len(new))
	}
	return patch.Bytes()
}

func TestSuffixArrayMatchesBruteForce(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for _, size := range []int{1, 2, 7, 100, 5000, 70000} {
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(rng.IntN(4)) // small alphabet: many repeats
		}
		sa, err := suffixArray(data)
		if err != nil {
			t.Fatal(err)
		}
		want := make([]int32, size)
		for i := range want {
			want[i] = int32(i)
		}
		sort.Slice(want, func(a, b int) bool { return bytes.Compare(data[want[a]:], data[want[b]:]) < 0 })
		if len(sa) != len(want) {
			t.Fatalf("size %d: got %d entries", size, len(sa))
		}
		for i := range want {
			if sa[i] != want[i] {
				t.Fatalf("size %d: entry %d = %d, want %d", size, i, sa[i], want[i])
			}
		}
	}
}

func TestRoundTripEdgeCases(t *testing.T) {
	text := []byte("PaieMaroc bulletin de paie CNSS AMO IR — version 1.2.3\n")
	cases := map[string][2][]byte{
		"both empty":   {nil, nil},
		"empty old":    {nil, text},
		"empty new":    {text, nil},
		"identical":    {text, text},
		"one byte":     {[]byte{1}, []byte{2}},
		"prefix added": {text, append([]byte("XX"), text...)},
		"zeros":        {make([]byte, 100000), make([]byte, 100003)},
	}
	for name, pair := range cases {
		t.Run(name, func(t *testing.T) { roundTrip(t, pair[0], pair[1]) })
	}
}

// synthetic builds an "old build" and a "new build" the way a recompile
// changes an executable: code blocks shift, embedded addresses change by a
// constant every few bytes, some sections are inserted or deleted, and an
// embedded compressed asset (random bytes) is kept as is.
func synthetic(size int) (old, new []byte) {
	rng := rand.New(rand.NewPCG(42, 7))
	old = make([]byte, size)
	// Code-like section: repetitive patterns with small variations.
	for i := 0; i < size/2; i++ {
		old[i] = byte(i%251) ^ byte(rng.IntN(3))
	}
	// Asset-like section: incompressible.
	for i := size / 2; i < size; i++ {
		old[i] = byte(rng.Uint32())
	}
	// Zero padding inside the code section, like alignment.
	clear(old[size/8 : size/8+256<<10])

	new = make([]byte, 0, size+size/16)
	new = append(new, old[:size/10]...)
	insert := make([]byte, 300<<10)
	for i := range insert {
		insert[i] = byte(rng.Uint32())
	}
	new = append(new, insert...) // new code: everything after shifts
	shifted := append([]byte(nil), old[size/10:size/2]...)
	for i := 0; i+4 <= len(shifted); i += 64 {
		shifted[i] += 0x10 // relocated address operand
	}
	new = append(new, shifted...)
	new = append(new, old[size/2+size/20:]...) // a region was deleted
	new = append(new, []byte("PaieMaroc v1.4.0 build metadata")...)
	return old, new
}

func TestRoundTripRealisticSize(t *testing.T) {
	size := 24 << 20
	if testing.Short() || raceEnabled {
		size = 4 << 20
	}
	if env := os.Getenv("PAIEMAROC_DELTA_TEST_MB"); env != "" {
		if mb, err := strconv.Atoi(env); err == nil && mb > 0 {
			size = mb << 20
		}
	}
	old, new := synthetic(size)
	start := time.Now()
	patch := roundTrip(t, old, new)
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	t.Logf("old %d MB, new %d MB, patch %d KB (%.1f%%), %s, heap sys %d MB",
		len(old)>>20, len(new)>>20, len(patch)>>10, 100*float64(len(patch))/float64(len(new)),
		time.Since(start).Round(time.Millisecond), mem.HeapSys>>20)
	// The patch must be far smaller than the new file: only the 300 KB
	// insert, the address bytes and a little metadata are really new.
	if len(patch) > 300<<10+len(new)/50 {
		t.Fatalf("patch too large: %d bytes for %d", len(patch), len(new))
	}
	if sha256.Sum256(old) == sha256.Sum256(new) {
		t.Fatal("synthetic data unchanged")
	}
}

func TestApplyRejectsCorruptPatch(t *testing.T) {
	old := []byte("ancienne version de l'exécutable")
	new := []byte("nouvelle version de l'exécutable, plus longue")
	var patch bytes.Buffer
	if err := Diff(old, new, &patch); err != nil {
		t.Fatal(err)
	}
	valid := patch.Bytes()
	mutations := map[string][]byte{
		"truncated": valid[:len(valid)-3],
		"bad magic": append([]byte("BSDIFF40"), valid[8:]...),
		"short":     valid[:10],
	}
	flipped := append([]byte(nil), valid...)
	flipped[len(flipped)/2] ^= 0xff
	mutations["flipped byte"] = flipped
	for name, data := range mutations {
		var out bytes.Buffer
		err := Apply(bytes.NewReader(old), int64(len(old)), bytes.NewReader(data), int64(len(data)), &out)
		if err == nil && bytes.Equal(out.Bytes(), new) {
			t.Fatalf("%s: corrupt patch produced the expected output", name)
		}
		if err != nil && !errors.Is(err, ErrCorrupt) {
			t.Logf("%s: %v", name, err)
		}
	}
}

// A universal macOS binary embeds the same assets twice (one copy per
// architecture). Two near-equal long matches made the scan advance one byte
// at a time and re-compare the whole block at each step: v0.5.24's macOS
// patch from 0.5.21 never finished in CI. Before the fix this case took ~9 s;
// it must stay linear.
func TestDiffDuplicatedBlocksStaysFast(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	text := func(k int) []byte {
		b := make([]byte, k)
		for i := range b {
			b[i] = byte('a' + r.UintN(26))
		}
		return b
	}
	n := 1 << 19
	block := text(n)
	edit := func(b []byte, i int, v byte) []byte {
		c := append([]byte{}, b...)
		c[i] = v
		return c
	}
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	a1, a2 := block, edit(block, n/2, '!')
	old := join(text(5000), a1, text(7000), a2, text(3000))
	new := join(text(5003), edit(a1, n/4, '#'), text(7001), edit(a2, 3*n/4, '%'), text(3000))

	start := time.Now()
	patch := roundTrip(t, old, new)
	elapsed := time.Since(start)
	if !raceEnabled && elapsed > 3*time.Second {
		t.Fatalf("diff took %s: quadratic scan is back", elapsed)
	}
	if len(patch) > 64<<10 {
		t.Fatalf("patch %d bytes for four changed bytes and three short inserts", len(patch))
	}
}
