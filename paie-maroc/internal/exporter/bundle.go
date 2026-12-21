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
	Warnings      []Warning     `json:"warnings"`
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
// Nothing blocks the other periods: rows that would make a file invalid are
// left out with a warning (Generate), and a period with nothing to write is
// left out of the ZIP with a warning naming it. Only when no period has a file
// is an error returned.
func GenerateBundle(requests []Request) (Bundle, error) {
	if len(requests) == 0 {
		return Bundle{}, errors.New("aucune période à exporter")
	}
	format := requests[0].Format
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	bundle := Bundle{Warnings: []Warning{}}
	used := map[string]bool{}
	failures := []string{}
	for _, request := range requests {
		file, err := Generate(request)
		for _, warning := range file.Warnings {
			warning.Message = request.Period + " · " + warning.Message
			bundle.Warnings = AppendWarnings(bundle.Warnings, warning)
		}
		if err != nil {
			failures = append(failures, fmt.Sprintf("période %s : %v", request.Period, err))
			bundle.Warnings = AppendWarnings(bundle.Warnings, Warning{Field: "période " + request.Period, Message: err.Error(), Action: "période exclue de l'archive"})
			continue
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
	if len(bundle.Entries) == 0 {
		return Bundle{Warnings: bundle.Warnings}, errors.New(strings.Join(failures, " ; "))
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
