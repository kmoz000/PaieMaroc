package store

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Shared helpers of the CSV imports (salariés, navette): the text encoding
// is detected on the whole file (Excel FR saves « CSV (séparateur : point-
// virgule) » in Windows-1252, « CSV UTF-8 » with a BOM), and the reader's
// errors are turned into French sentences with the file line.

// csvUTF8Reader returns a UTF-8 view of an import: the content as is when it
// is valid UTF-8 (BOM kept, the callers strip it), else decoded from
// Windows-1252. A seekable reader (file, strings.Reader) is checked in full
// and rewound; any other reader is judged on its first 64 KB.
func csvUTF8Reader(reader io.Reader) (io.Reader, error) {
	if seeker, ok := reader.(io.ReadSeeker); ok {
		valid, err := streamIsUTF8(seeker)
		if err != nil {
			return nil, fmt.Errorf("lecture du fichier : %w", err)
		}
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			return nil, fmt.Errorf("lecture du fichier : %w", err)
		}
		if valid {
			return seeker, nil
		}
		return charmap.Windows1252.NewDecoder().Reader(seeker), nil
	}
	buffered := bufio.NewReaderSize(reader, 64*1024)
	sample, err := buffered.Peek(64 * 1024)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return nil, fmt.Errorf("lecture du fichier : %w", err)
	}
	if validUTF8Prefix(sample) {
		return buffered, nil
	}
	return charmap.Windows1252.NewDecoder().Reader(buffered), nil
}

// csvUTF8Text is csvUTF8Reader for text already in memory.
func csvUTF8Text(content string) (string, error) {
	if utf8.ValidString(content) {
		return content, nil
	}
	decoded, err := charmap.Windows1252.NewDecoder().String(content)
	if err != nil {
		return "", errors.New("encodage du fichier non reconnu : enregistrez-le en « CSV UTF-8 »")
	}
	return decoded, nil
}

func streamIsUTF8(reader io.Reader) (bool, error) {
	buffered := bufio.NewReaderSize(reader, 64*1024)
	for {
		r, size, err := buffered.ReadRune()
		if errors.Is(err, io.EOF) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if r == utf8.RuneError && size == 1 {
			return false, nil
		}
	}
}

// validUTF8Prefix accepts a sample cut in the middle of a multi-byte rune.
func validUTF8Prefix(sample []byte) bool {
	for cut := 0; cut < utf8.UTFMax && cut <= len(sample); cut++ {
		if utf8.Valid(sample[:len(sample)-cut]) {
			return true
		}
	}
	return false
}

// csvReadError explains a csv.Reader error in French, with its file line.
func csvReadError(err error) string {
	var parse *csv.ParseError
	if !errors.As(err, &parse) {
		return "ligne illisible"
	}
	switch {
	case errors.Is(parse.Err, csv.ErrBareQuote):
		return fmt.Sprintf("ligne %d : guillemet « \" » isolé dans un champ (colonne %d) ; entourez le champ de guillemets ou retirez-le", parse.StartLine, parse.Column)
	case errors.Is(parse.Err, csv.ErrQuote):
		return fmt.Sprintf("ligne %d : guillemet ouvert mais jamais refermé (colonne %d)", parse.StartLine, parse.Column)
	case errors.Is(parse.Err, csv.ErrFieldCount):
		return fmt.Sprintf("ligne %d : nombre de colonnes incorrect", parse.StartLine)
	}
	return fmt.Sprintf("ligne %d : ligne illisible", parse.StartLine)
}

// csvHeaderError explains why the header line could not be read.
func csvHeaderError(err error) error {
	if errors.Is(err, io.EOF) {
		return errors.New("fichier CSV vide : la première ligne doit contenir les noms des colonnes")
	}
	return fmt.Errorf("en-tête CSV illisible : %s", csvReadError(err))
}

func delimiterName(delimiter rune) string {
	switch delimiter {
	case ';':
		return "point-virgule"
	case ',':
		return "virgule"
	case '\t':
		return "tabulation"
	}
	return strings.TrimSpace(string(delimiter))
}
