// Package delta builds and applies binary patches between two versions of an
// update payload (the signed Windows executable or the macOS bundle tar).
//
// The algorithm is bsdiff 4.3 (Colin Percival): a suffix array of the old
// file finds long matches, regions that almost match are stored as byte-wise
// differences (mostly zeros after a recompile shifts addresses), and the rest
// is stored verbatim. The container differs from BSDIFF40: the three streams
// (control, diff, extra) are xz-compressed instead of bzip2-compressed, because
// Go has no bzip2 encoder and xz is already a dependency of this module.
//
// PMDIFF1 layout (all integers little-endian uint64):
//
//	"PMDIFF1\n" | newSize | ctrlLen | diffLen | extraLen | ctrl.xz | diff.xz | extra.xz
//
// The control stream is a sequence of signed varint triples
// (add, copy, seek): add bytes of diff are added to old bytes, copy bytes of
// extra are copied, then the old position moves by seek.
package delta

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/ulikunitz/xz"
)

// Format is the identifier written in update manifests for this patch format.
const Format = "pmdiff1"

var magic = []byte("PMDIFF1\n")

const headerSize = 8 + 4*8

// MaxOutput bounds the size of a patched file (protects Apply from a corrupt
// header asking for an absurd allocation or write).
const MaxOutput = 2 << 30

// skipMatchLen: matches longer than this are skipped over (see generate).
const skipMatchLen = 128

// Diff writes a patch that turns old into new.
func Diff(old, new []byte, w io.Writer) error {
	sa, err := suffixArray(old)
	if err != nil {
		return err
	}
	var ctrlBuf, diffBuf, extraBuf bytes.Buffer
	ctrlXZ, err := newXZ(&ctrlBuf)
	if err != nil {
		return err
	}
	diffXZ, err := newXZ(&diffBuf)
	if err != nil {
		return err
	}
	extraXZ, err := newXZ(&extraBuf)
	if err != nil {
		return err
	}
	ctrlW := bufio.NewWriterSize(ctrlXZ, 64<<10)
	diffW := bufio.NewWriterSize(diffXZ, 256<<10)
	extraW := bufio.NewWriterSize(extraXZ, 256<<10)

	if err := generate(old, new, sa, ctrlW, diffW, extraW); err != nil {
		return err
	}
	for _, pair := range []struct {
		buf *bufio.Writer
		xz  *xz.Writer
	}{{ctrlW, ctrlXZ}, {diffW, diffXZ}, {extraW, extraXZ}} {
		if err := pair.buf.Flush(); err != nil {
			return err
		}
		if err := pair.xz.Close(); err != nil {
			return err
		}
	}

	header := make([]byte, headerSize)
	copy(header, magic)
	binary.LittleEndian.PutUint64(header[8:], uint64(len(new)))
	binary.LittleEndian.PutUint64(header[16:], uint64(ctrlBuf.Len()))
	binary.LittleEndian.PutUint64(header[24:], uint64(diffBuf.Len()))
	binary.LittleEndian.PutUint64(header[32:], uint64(extraBuf.Len()))
	for _, part := range [][]byte{header, ctrlBuf.Bytes(), diffBuf.Bytes(), extraBuf.Bytes()} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}

func newXZ(w io.Writer) (*xz.Writer, error) {
	config := xz.WriterConfig{DictCap: 8 << 20, CheckSum: xz.CRC32}
	return config.NewWriter(w)
}

// generate is the bsdiff 4.3 main loop. sa is the suffix array of old
// (without the empty suffix).
func generate(old, new []byte, sa []int32, ctrl, diff, extra *bufio.Writer) error {
	oldSize, newSize := len(old), len(new)
	var scan, length, pos, lastScan, lastPos, lastOffset int
	varint := make([]byte, binary.MaxVarintLen64)
	putCtrl := func(values ...int) error {
		for _, value := range values {
			n := binary.PutVarint(varint, int64(value))
			if _, err := ctrl.Write(varint[:n]); err != nil {
				return err
			}
		}
		return nil
	}

	for scan < newSize {
		oldScore := 0
		scan += length
		for scsc := scan; scan < newSize; scan++ {
			length, pos = search(sa, old, new[scan:])
			for ; scsc < scan+length; scsc++ {
				if scsc+lastOffset < oldSize && scsc+lastOffset >= 0 && old[scsc+lastOffset] == new[scsc] {
					oldScore++
				}
			}
			if (length == oldScore && length != 0) || length > oldScore+8 {
				break
			}
			// Inside a long match that is barely better than the current
			// alignment (long runs of zeros or repeated blocks), stepping one
			// byte at a time re-compares the whole run at every step: quadratic,
			// hours on a 190 MB bundle. Jump to near the end of the match
			// instead; positions in between only yield shorter suffixes of it.
			step := 1
			if length > skipMatchLen {
				step = length - skipMatchLen
			}
			for end := scan + step; scan < end; scan++ {
				if scan+lastOffset < oldSize && scan+lastOffset >= 0 && old[scan+lastOffset] == new[scan] {
					oldScore--
				}
			}
			scan-- // the loop header adds the last byte
		}

		if length == oldScore && scan != newSize {
			continue
		}

		// Extend the previous match forwards.
		s, sf, lenf := 0, 0, 0
		for i := 0; lastScan+i < scan && lastPos+i < oldSize; {
			if old[lastPos+i] == new[lastScan+i] {
				s++
			}
			i++
			if s*2-i > sf*2-lenf {
				sf, lenf = s, i
			}
		}

		// Extend the next match backwards.
		lenb := 0
		if scan < newSize {
			s, sb := 0, 0
			for i := 1; scan >= lastScan+i && pos >= i; i++ {
				if old[pos-i] == new[scan-i] {
					s++
				}
				if s*2-i > sb*2-lenb {
					sb, lenb = s, i
				}
			}
		}

		// Resolve an overlap between the two extensions.
		if lastScan+lenf > scan-lenb {
			overlap := (lastScan + lenf) - (scan - lenb)
			s, ss, lens := 0, 0, 0
			for i := 0; i < overlap; i++ {
				if new[lastScan+lenf-overlap+i] == old[lastPos+lenf-overlap+i] {
					s++
				}
				if new[scan-lenb+i] == old[pos-lenb+i] {
					s--
				}
				if s > ss {
					ss, lens = s, i+1
				}
			}
			lenf += lens - overlap
			lenb -= lens
		}

		for i := 0; i < lenf; i++ {
			if err := diff.WriteByte(new[lastScan+i] - old[lastPos+i]); err != nil {
				return err
			}
		}
		extraLen := (scan - lenb) - (lastScan + lenf)
		if extraLen > 0 {
			if _, err := extra.Write(new[lastScan+lenf : lastScan+lenf+extraLen]); err != nil {
				return err
			}
		}
		if err := putCtrl(lenf, extraLen, (pos-lenb)-(lastPos+lenf)); err != nil {
			return err
		}
		lastScan, lastPos, lastOffset = scan-lenb, pos-lenb, pos-scan
	}
	return nil
}

// search returns the longest prefix of target found in old and its position.
func search(sa []int32, old, target []byte) (int, int) {
	if len(sa) == 0 {
		return 0, 0
	}
	st, en := 0, len(sa)-1
	for en-st >= 2 {
		x := st + (en-st)/2
		suffix := old[sa[x]:]
		n := min(len(suffix), len(target))
		if bytes.Compare(suffix[:n], target[:n]) < 0 {
			st = x
		} else {
			en = x
		}
	}
	x := matchLen(old[sa[st]:], target)
	y := matchLen(old[sa[en]:], target)
	if x > y {
		return x, int(sa[st])
	}
	return y, int(sa[en])
}

func matchLen(a, b []byte) int {
	n := min(len(a), len(b))
	i := 0
	for i+8 <= n && binary.LittleEndian.Uint64(a[i:]) == binary.LittleEndian.Uint64(b[i:]) {
		i += 8
	}
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

// ErrCorrupt reports a malformed patch.
var ErrCorrupt = errors.New("correctif binaire corrompu")

// Apply reconstructs the new file from old and a PMDIFF1 patch and writes it
// to out. Memory use is bounded by small buffers: old is read through
// ReaderAt, the patch streams are decompressed incrementally.
func Apply(old io.ReaderAt, oldSize int64, patch io.ReaderAt, patchSize int64, out io.Writer) error {
	if patchSize < headerSize {
		return ErrCorrupt
	}
	header := make([]byte, headerSize)
	if _, err := patch.ReadAt(header, 0); err != nil {
		return fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	if !bytes.Equal(header[:8], magic) {
		return fmt.Errorf("%w: signature inconnue", ErrCorrupt)
	}
	newSize := binary.LittleEndian.Uint64(header[8:])
	ctrlLen := binary.LittleEndian.Uint64(header[16:])
	diffLen := binary.LittleEndian.Uint64(header[24:])
	extraLen := binary.LittleEndian.Uint64(header[32:])
	if newSize > MaxOutput || ctrlLen > uint64(patchSize) || diffLen > uint64(patchSize) || extraLen > uint64(patchSize) ||
		uint64(headerSize)+ctrlLen+diffLen+extraLen != uint64(patchSize) {
		return fmt.Errorf("%w: tailles incohérentes", ErrCorrupt)
	}
	offset := int64(headerSize)
	section := func(length uint64) (*bufio.Reader, error) {
		reader, err := xz.NewReader(io.NewSectionReader(patch, offset, int64(length)))
		offset += int64(length)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
		}
		return bufio.NewReaderSize(reader, 64<<10), nil
	}
	ctrl, err := section(ctrlLen)
	if err != nil {
		return err
	}
	diff, err := section(diffLen)
	if err != nil {
		return err
	}
	extra, err := section(extraLen)
	if err != nil {
		return err
	}

	const chunk = 64 << 10
	diffBuf := make([]byte, chunk)
	oldBuf := make([]byte, chunk)
	var newPos, oldPos int64
	readCtrl := func() (int64, error) {
		value, err := binary.ReadVarint(ctrl)
		if err != nil {
			return 0, fmt.Errorf("%w: contrôle: %v", ErrCorrupt, err)
		}
		return value, nil
	}
	for newPos < int64(newSize) {
		add, err := readCtrl()
		if err != nil {
			return err
		}
		cp, err := readCtrl()
		if err != nil {
			return err
		}
		seek, err := readCtrl()
		if err != nil {
			return err
		}
		if add < 0 || cp < 0 || newPos+add+cp > int64(newSize) {
			return fmt.Errorf("%w: contrôle hors limites", ErrCorrupt)
		}
		for remaining := add; remaining > 0; {
			n := min(remaining, chunk)
			if _, err := io.ReadFull(diff, diffBuf[:n]); err != nil {
				return fmt.Errorf("%w: différences: %v", ErrCorrupt, err)
			}
			if err := readOld(old, oldSize, oldPos, oldBuf[:n]); err != nil {
				return err
			}
			for i := range n {
				diffBuf[i] += oldBuf[i]
			}
			if _, err := out.Write(diffBuf[:n]); err != nil {
				return err
			}
			remaining -= n
			oldPos += n
			newPos += n
		}
		if cp > 0 {
			if _, err := io.CopyN(out, extra, cp); err != nil {
				return fmt.Errorf("%w: ajouts: %v", ErrCorrupt, err)
			}
			newPos += cp
		}
		oldPos += seek
	}
	return nil
}

// readOld fills buf with old[pos:pos+len(buf)], using zero for bytes outside
// the old file (bspatch semantics).
func readOld(old io.ReaderAt, oldSize, pos int64, buf []byte) error {
	clear(buf)
	start, end := pos, pos+int64(len(buf))
	if end <= 0 || start >= oldSize {
		return nil
	}
	lo := max(start, 0)
	hi := min(end, oldSize)
	if _, err := old.ReadAt(buf[lo-start:hi-start], lo); err != nil && !(errors.Is(err, io.EOF) && hi == oldSize) {
		return fmt.Errorf("lecture de la version installée: %w", err)
	}
	return nil
}
