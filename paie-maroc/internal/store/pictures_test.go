package store_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/imgasset"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func testPicture(t *testing.T, size int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * 7)
	}
	img.Set(0, 0, color.NRGBA{1, 2, 3, 255})
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func normalizedPhoto(t *testing.T) string {
	t.Helper()
	photo, err := imgasset.EmployeePhoto(testPicture(t, 400))
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(photo)
}

// Photo and logo: stored, read back, thumbnails by id, kept by ordinary
// saves, refused when not normalised, and part of a backup.
func TestPicturesRoundTripAndBackup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	source := openStore(t)
	if err := source.Upsert(ctx, validEmployee("PHOTO-001", "168764720")); err != nil {
		t.Fatal(err)
	}
	photo := normalizedPhoto(t)
	if err := source.SetEmployeePhoto(ctx, "PHOTO-001", photo); err != nil {
		t.Fatal(err)
	}
	if got, err := source.GetEmployeePhoto(ctx, "PHOTO-001"); err != nil || got != photo {
		t.Fatalf("photo = %d chars / %v", len(got), err)
	}
	thumbs, err := source.EmployeePhotoThumbs(ctx, []string{"PHOTO-001", "NOPE"}, nil)
	if err != nil || len(thumbs) != 1 || thumbs["PHOTO-001"] == "" {
		t.Fatalf("thumbs = %d / %v", len(thumbs), err)
	}
	if hidden, _ := source.EmployeePhotoThumbs(ctx, []string{"PHOTO-001"}, func(string) bool { return false }); len(hidden) != 0 {
		t.Fatal("site filter ignored")
	}
	if err := source.SetEmployeePhoto(ctx, "PHOTO-001", "bm90IGFuIGltYWdl"); err == nil {
		t.Fatal("non-image photo accepted")
	}
	if err := source.SetEmployeePhoto(ctx, "NOPE", photo); err == nil {
		t.Fatal("photo of an unknown employee accepted")
	}
	// An ordinary save of the record keeps the photo.
	employee, err := source.GetEmployee(ctx, "PHOTO-001")
	if err != nil {
		t.Fatal(err)
	}
	employee.JobTitle = "Réceptionniste"
	if err := source.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	if got, _ := source.GetEmployeePhoto(ctx, "PHOTO-001"); got != photo {
		t.Fatal("Upsert dropped the photo")
	}

	logoBytes, err := imgasset.SiteLogo(testPicture(t, 300))
	if err != nil {
		t.Fatal(err)
	}
	logo := base64.StdEncoding.EncodeToString(logoBytes)
	site, err := source.SetSiteLogo(ctx, "SITE-01", logo)
	if err != nil || site.Logo != logo {
		t.Fatalf("logo = %v", err)
	}
	// SaveSite (forms, setup checklist, relay) never changes the logo.
	site.Logo = ""
	if _, err := source.SaveSite(ctx, site); err != nil {
		t.Fatal(err)
	}
	if again, _ := source.SiteByID(ctx, "SITE-01"); again.Logo != logo {
		t.Fatal("SaveSite dropped the logo")
	}
	if _, err := source.SetSiteLogo(ctx, "SITE-01", photo); err == nil {
		t.Fatal("JPEG accepted as logo")
	}

	path := filepath.Join(t.TempDir(), "photos"+store.BackupExtension)
	if err := source.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	target := openStore(t)
	if _, err := target.Restore(ctx, path); err != nil {
		t.Fatal(err)
	}
	if got, _ := target.GetEmployeePhoto(ctx, "PHOTO-001"); got != photo {
		t.Fatal("photo not restored")
	}
	if thumbs, _ := target.EmployeePhotoThumbs(ctx, []string{"PHOTO-001"}, nil); thumbs["PHOTO-001"] == "" {
		t.Fatal("thumbnail not restored")
	}
	if restored, _ := target.SiteByID(ctx, "SITE-01"); restored.Logo != logo {
		t.Fatal("logo not restored")
	}

	// Removal.
	if err := target.SetEmployeePhoto(ctx, "PHOTO-001", ""); err != nil {
		t.Fatal(err)
	}
	if thumbs, _ := target.EmployeePhotoThumbs(ctx, []string{"PHOTO-001"}, nil); len(thumbs) != 0 {
		t.Fatal("thumbnail kept after removal")
	}
}
