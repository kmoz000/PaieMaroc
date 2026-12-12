package delta

import (
	"encoding/binary"
	"errors"
	"index/suffixarray"
	"math"
)

// suffixArray returns the suffix array of data (int32 positions, the empty
// suffix excluded). It reuses the standard library's linear-time SA-IS
// construction: index/suffixarray keeps the array private, but its Write
// method serialises it in a documented, stable layout (an index written by
// one Go release must be readable by another), which saDecoder parses while
// it is being written.
func suffixArray(data []byte) ([]int32, error) {
	if len(data) == 0 {
		return nil, nil
	}
	if len(data) >= math.MaxInt32 {
		return nil, errors.New("fichier trop volumineux pour un correctif")
	}
	decoder := &saDecoder{dataLen: len(data), out: make([]int32, 0, len(data))}
	if err := suffixarray.New(data).Write(decoder); err != nil {
		return nil, err
	}
	if decoder.err != nil {
		return nil, decoder.err
	}
	if len(decoder.out) != len(data) {
		return nil, errors.New("tableau des suffixes incomplet")
	}
	return decoder.out, nil
}

// saDecoder parses the stream produced by (*suffixarray.Index).Write:
//
//	varint(len(data)) padded to 10 bytes | data | blocks
//
// where each block is varint(blockLen) padded to 10 bytes followed by
// uvarint suffix positions, blockLen counting the 10-byte prefix.
type saDecoder struct {
	dataLen int
	stage   int // 0 header, 1 data, 2 block header, 3 block body
	pending []byte
	skip    int
	block   int
	out     []int32
	err     error
}

const varintField = binary.MaxVarintLen64

func (d *saDecoder) Write(p []byte) (int, error) {
	if d.err != nil {
		return 0, d.err
	}
	total := len(p)
	for len(p) > 0 {
		switch d.stage {
		case 0, 2:
			need := varintField - len(d.pending)
			take := min(need, len(p))
			d.pending = append(d.pending, p[:take]...)
			p = p[take:]
			if len(d.pending) < varintField {
				continue
			}
			value, n := binary.Varint(d.pending)
			d.pending = d.pending[:0]
			if n <= 0 || value < 0 {
				d.err = errors.New("tableau des suffixes illisible")
				return 0, d.err
			}
			if d.stage == 0 {
				if int(value) != d.dataLen {
					d.err = errors.New("tableau des suffixes inattendu")
					return 0, d.err
				}
				d.skip, d.stage = d.dataLen, 1
			} else {
				if value < varintField {
					d.err = errors.New("bloc de suffixes invalide")
					return 0, d.err
				}
				d.block, d.stage = int(value)-varintField, 3
			}
		case 1:
			take := min(d.skip, len(p))
			d.skip -= take
			p = p[take:]
			if d.skip == 0 {
				d.stage = 2
			}
		case 3:
			// Varints can straddle Write calls: keep the incomplete tail.
			take := min(d.block, len(p))
			buf := append(d.pending, p[:take]...)
			p = p[take:]
			d.block -= take
			for len(buf) > 0 {
				value, n := binary.Uvarint(buf)
				if n == 0 {
					break
				}
				if n < 0 || value >= uint64(d.dataLen) {
					d.err = errors.New("position de suffixe invalide")
					return 0, d.err
				}
				d.out = append(d.out, int32(value))
				buf = buf[n:]
			}
			d.pending = append(d.pending[:0], buf...)
			if d.block == 0 {
				if len(d.pending) != 0 {
					d.err = errors.New("bloc de suffixes tronqué")
					return 0, d.err
				}
				d.stage = 2
			}
		}
	}
	return total, nil
}
