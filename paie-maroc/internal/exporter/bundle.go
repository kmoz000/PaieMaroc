package exporter

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"strings"
)

// BundleEntry summarises one period's file inside a multi-period bundle.
type BundleEntry struct {
	Period        string `json:"period"`
	Name          string `json:"name"`
	RecordCount   int    `json:"recordCount"`
	TotalCentimes int64  `json:"totalCentimes"`
}

// Bundle is a multi-period bank export: one validated file per period, packed
// into a single ZIP.
type Bundle struct {
	Name          string        `json:"name"`
	MediaType     string        `json:"mediaType"`
	Content       []byte        `json:"content"`
	RecordCount   int           `json:"recordCount"`
	TotalCentimes int64         `json:"totalCentimes"`
	Contract      string        `json:"contract"`
	Entries       []BundleEntry `json:"entries"`
}

// GenerateBundle validates and generates one bank file per request and packs
// them into a ZIP, keeping each period in its own file.
//
// A pay period is never merged with another into a single bank file: a SIMT 500
// header carries exactly one execution date, one lot number and one control
// total, and the filename, references, MsgId/PmtInfId and remittance labels are
// all period-keyed. Merging periods would either break those single-valued
// fields or emit same-RIB / same-amount lines a bank reads as duplicates. One
// file per period keeps every file independently reconcilable, and matches the
// ZIP the bulk SIMT export already produces.
//
// Validation is all-or-nothing: the first period that fails (missing RIB, bad
// key, empty selection…) aborts the whole bundle before anything is written,
// and the error names the period so the caller can point the user at it.
func GenerateBundle(requests []Request) (Bundle, error) {
	if len(requests) == 0 {
		return Bundle{}, errors.New("aucune période à exporter")
	}
	format := requests[0].Format
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	bundle := Bundle{}
	used := map[string]bool{}
	for _, request := range requests {
		file, err := Generate(request)
		if err != nil {
			_ = archive.Close()
			return Bundle{}, fmt.Errorf("période %s : %w", request.Period, err)
		}
		name := file.Name
		if used[name] {
			name = request.Period + "_" + name
		}
		used[name] = true
		writer, err := archive.Create(name)
		if err != nil {
			_ = archive.Close()
			return Bundle{}, err
		}
		if _, err := writer.Write(file.Content); err != nil {
			_ = archive.Close()
			return Bundle{}, err
		}
		bundle.RecordCount += file.RecordCount
		bundle.TotalCentimes += file.TotalCentimes
		bundle.Entries = append(bundle.Entries, BundleEntry{
			Period:        request.Period,
			Name:          name,
			RecordCount:   file.RecordCount,
			TotalCentimes: file.TotalCentimes,
		})
	}
	if err := archive.Close(); err != nil {
		return Bundle{}, err
	}
	first := bundle.Entries[0].Period
	last := bundle.Entries[len(bundle.Entries)-1].Period
	span := first
	if last != first {
		span = first + "_" + last
	}
	bundle.Name = fmt.Sprintf("PAIE_%s_%s.zip", strings.ToUpper(string(format)), span)
	bundle.MediaType = "application/zip"
	bundle.Content = buffer.Bytes()
	bundle.Contract = "Archive ZIP — un fichier bancaire par période (en-tête à date, lot et total de contrôle uniques)"
	return bundle, nil
}
