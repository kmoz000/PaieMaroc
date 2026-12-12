package hrdocs

import (
	"fmt"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Document kinds.
const (
	KindAttestationTravail = "attestation_travail"
	KindAttestationSalaire = "attestation_salaire"
	KindCertificatTravail  = "certificat_travail"
	KindSoldeToutCompte    = "solde_tout_compte"
)

// Company is the employer identity printed on documents (letterhead and footer).
type Company struct {
	Name          string `json:"name"`
	Address       string `json:"address"`
	City          string `json:"city"`
	ICE           string `json:"ice"`
	IF            string `json:"if"`
	RC            string `json:"rc"`
	Patente       string `json:"patente"`
	AffiliateCNSS string `json:"affiliateCnss"`
}

// Request carries everything a document needs.
type Request struct {
	Kind            string           `json:"kind"`
	Company         Company          `json:"company"`
	Letterhead      Letterhead       `json:"letterhead"`
	Employee        payroll.Employee `json:"employee"`
	IssueDate       string           `json:"issueDate"`
	SignatoryName   string           `json:"signatoryName"`
	SignatoryTitle  string           `json:"signatoryTitle"`
	ExitDate        string           `json:"exitDate"`
	MonthlyGross    int64            `json:"monthlyGross"`
	MonthlyNet      int64            `json:"monthlyNet"`
	STC             *STCInput        `json:"stc,omitempty"`
	STCResult       *STCResult       `json:"stcResult,omitempty"`
	Template        *Template        `json:"template,omitempty"`
	SalaryReference string           `json:"salaryReference"`
}

// Document is a rendered HTML page (preview); see RenderPDF for the PDF.
type Document struct {
	Title string `json:"title"`
	HTML  string `json:"html"`
}

func frDate(value string) string {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	if err != nil {
		return value
	}
	months := []string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}
	return fmt.Sprintf("%d %s %d", t.Day(), months[t.Month()-1], t.Year())
}

func mad(centimes int64) string {
	negative := centimes < 0
	if negative {
		centimes = -centimes
	}
	whole := fmt.Sprint(centimes / 100)
	var grouped strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			grouped.WriteRune(' ')
		}
		grouped.WriteRune(r)
	}
	out := fmt.Sprintf("%s,%02d MAD", grouped.String(), centimes%100)
	if negative {
		return "-" + out
	}
	return out
}

func civility(gender string) string {
	if strings.EqualFold(strings.TrimSpace(gender), "F") {
		return "Madame"
	}
	return "Monsieur"
}
