package store_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func docEmployee(t *testing.T, db *store.Store, id, site string) {
	t.Helper()
	employee := payroll.Employee{ID: id, FirstName: "Salma", LastName: "Tazi", CIN: "AB" + id[len(id)-3:] + "456",
		DaysWorked: 26, GrossCentimes: 800_000, SiteID: site}
	if err := db.Upsert(context.Background(), employee); err != nil {
		t.Fatal(err)
	}
}

func testPDF(size int) []byte {
	data := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("x"), size)...)
	return data
}

func TestEmployeeDocumentsRoundTripRenameAndTombstone(t *testing.T) {
	ctx := store.WithActor(context.Background(), 1, "Admin Test")
	db := openStore(t)
	docEmployee(t, db, "EMP-201", "SITE-01")

	pdf := testPDF(2000)
	saved, err := db.AddEmployeeDocument(ctx, "EMP-201", `C:\scans\contrat.pdf`, "  Contrat  ", pdf)
	if err != nil {
		t.Fatal(err)
	}
	if saved.FileName != "contrat.pdf" || saved.Label != "Contrat" || saved.Mime != "application/pdf" ||
		saved.Size != int64(len(pdf)) || saved.SHA256 != store.DocumentSHA256(pdf) || saved.UploadedBy != "Admin Test" || saved.Content != "" {
		t.Fatalf("saved: %+v", saved)
	}
	png := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, make([]byte, 64)...)
	if _, err := db.AddEmployeeDocument(ctx, "EMP-201", "cin.png", "", png); err != nil {
		t.Fatal(err)
	}
	listed, err := db.ListEmployeeDocuments(ctx, "EMP-201")
	if err != nil || len(listed) != 2 {
		t.Fatalf("list: %+v %v", listed, err)
	}
	for _, doc := range listed {
		if doc.Content != "" {
			t.Fatal("the list carries content")
		}
	}
	full, err := db.GetEmployeeDocument(ctx, saved.ID, true)
	if err != nil || full.Content != base64.StdEncoding.EncodeToString(pdf) {
		t.Fatalf("get with content: %v", err)
	}

	renamed, err := db.RenameEmployeeDocument(ctx, saved.ID, "contrat-cdi.pdf", "CDI")
	if err != nil || renamed.FileName != "contrat-cdi.pdf" || renamed.Label != "CDI" {
		t.Fatalf("rename: %+v %v", renamed, err)
	}
	tomb, err := db.DeleteEmployeeDocument(ctx, saved.ID)
	if err != nil || !tomb.Deleted {
		t.Fatalf("delete: %+v %v", tomb, err)
	}
	if _, err := db.DeleteEmployeeDocument(ctx, saved.ID); !errors.Is(err, store.ErrEmployeeDocumentNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if again, _ := db.GetEmployeeDocument(ctx, saved.ID, true); !again.Deleted || again.Content != "" {
		t.Fatalf("tombstone keeps content: %+v", again)
	}
	if listed, _ := db.ListEmployeeDocuments(ctx, "EMP-201"); len(listed) != 1 {
		t.Fatalf("tombstone listed: %+v", listed)
	}
	if err := store.ValidateEmployeeDocument(tomb); err != nil {
		t.Fatalf("tombstone invalid: %v", err)
	}
}

func TestEmployeeDocumentsRefuseSizeTypeAndUnknownEmployee(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	docEmployee(t, db, "EMP-202", "SITE-01")
	cases := map[string]struct {
		data []byte
		want error
	}{
		"too large": {testPDF(store.MaxEmployeeDocumentBytes), store.ErrEmployeeDocumentTooLarge},
		"gif":       {[]byte("GIF89a......"), store.ErrEmployeeDocumentType},
		"renamed":   {[]byte("not a pdf at all"), store.ErrEmployeeDocumentType},
		"empty":     {nil, store.ErrEmployeeDocumentEmpty},
	}
	for name, tc := range cases {
		if _, err := db.AddEmployeeDocument(ctx, "EMP-202", "x.pdf", "", tc.data); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if _, err := db.AddEmployeeDocument(ctx, "EMP-202", "x.pdf", "", testPDF(store.MaxEmployeeDocumentBytes-9)); err != nil {
		t.Fatalf("exactly 5 MB refused: %v", err)
	}
	if _, err := db.AddEmployeeDocument(ctx, "EMP-999", "x.pdf", "", testPDF(10)); err == nil {
		t.Fatal("document of an unknown employee accepted")
	}
	heic := append([]byte{0, 0, 0, 0x18}, []byte("ftypheic0000")...)
	if store.SniffEmployeeDocument(heic) != "image/heic" || store.SniffEmployeeDocument([]byte{0xff, 0xd8, 0xff, 0xe0}) != "image/jpeg" {
		t.Fatal("HEIC or JPEG not sniffed")
	}
	// A synchronised record whose content does not match its description.
	doc := store.EmployeeDocument{ID: "doc-x", EmployeeID: "EMP-202", FileName: "a.pdf", Mime: "image/png", Size: 19,
		SHA256: store.DocumentSHA256(testPDF(10)), Content: base64.StdEncoding.EncodeToString(testPDF(10))}
	if err := store.ValidateEmployeeDocument(doc); err == nil {
		t.Fatal("mismatched mime accepted")
	}
}

func TestEmployeeDocumentsGoWithTheEmployeeAndSurviveBackup(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	docEmployee(t, db, "EMP-203", "SITE-01")
	docEmployee(t, db, "EMP-204", "SITE-01")
	docEmployee(t, db, "EMP-205", "SITE-01")
	pdf := testPDF(3000)
	kept, err := db.AddEmployeeDocument(ctx, "EMP-205", "kept.pdf", "", pdf)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"EMP-203", "EMP-204"} {
		if _, err := db.AddEmployeeDocument(ctx, id, "a.pdf", "", testPDF(10)); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.DropEmployeeOutOfScope(ctx, "EMP-203", "SITE-02"); err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(ctx, "EMP-204"); err != nil {
		t.Fatal(err)
	}
	all, err := db.AllEmployeeDocuments(ctx)
	if err != nil || len(all) != 1 || all[0].ID != kept.ID {
		t.Fatalf("documents left: %+v %v", all, err)
	}

	path := filepath.Join(t.TempDir(), "docs.paiebak")
	if err := db.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DeleteEmployeeDocument(ctx, kept.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Restore(ctx, path); err != nil {
		t.Fatal(err)
	}
	back, err := db.GetEmployeeDocument(ctx, kept.ID, true)
	if err != nil || back.Deleted || back.Content != base64.StdEncoding.EncodeToString(pdf) {
		t.Fatalf("restored: deleted=%v err=%v same=%v", back.Deleted, err, back.Content == base64.StdEncoding.EncodeToString(pdf))
	}
}

func TestApplyRemoteEmployeeDocument(t *testing.T) {
	ctx := context.Background()
	db := openStore(t)
	docEmployee(t, db, "EMP-206", "SITE-01")
	pdf := testPDF(500)
	doc := store.EmployeeDocument{ID: "doc-remote", EmployeeID: "EMP-206", FileName: "a.pdf", Mime: "application/pdf",
		Size: int64(len(pdf)), SHA256: store.DocumentSHA256(pdf), UploadedAt: "2026-12-01 10:00:00", UpdatedAt: "2026-12-01 10:00:00"}
	rename := doc
	rename.FileName = "b.pdf"
	if err := db.ApplyRemoteEmployeeDocument(ctx, rename); err == nil {
		t.Fatal("rename of a document whose content is not held applied")
	}
	doc.Content = base64.StdEncoding.EncodeToString(pdf)
	if err := db.ApplyRemoteEmployeeDocument(ctx, doc); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyRemoteEmployeeDocument(ctx, rename); err != nil {
		t.Fatal(err)
	}
	got, _ := db.GetEmployeeDocument(ctx, doc.ID, true)
	if got.FileName != "b.pdf" || got.Content != doc.Content {
		t.Fatalf("rename: %+v", got.FileName)
	}
	other := doc
	other.EmployeeID = "EMP-404"
	if err := db.ApplyRemoteEmployeeDocument(ctx, other); err == nil {
		t.Fatal("document of an employee not held here applied")
	}
	tomb := store.EmployeeDocument{ID: doc.ID, EmployeeID: doc.EmployeeID, Deleted: true}
	if err := db.ApplyRemoteEmployeeDocument(ctx, tomb); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetEmployeeDocument(ctx, doc.ID, true); !got.Deleted || got.Content != "" {
		t.Fatal("tombstone not applied")
	}
}
