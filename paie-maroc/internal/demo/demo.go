// Package demo builds a deterministic, realistic Moroccan payroll dataset used by
// the "données de démonstration" action and as a fixture for export tests.
// Identifiers follow real formats (CIN, 9-digit CNSS, 24-digit RIB with a valid key,
// 15-digit ICE) but are fictitious.
package demo

import (
	"fmt"
	"math/rand/v2"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Company returns the demo employer.
type CompanyInfo struct {
	Name, Address, City, ICE, IF, RC, Patente, AffiliateCNSS, RIB, BankName, Participant string
}

// Site is a demo establishment.
type Site struct{ ID, Name, City string }

var Sites = []Site{
	{"SIEGE", "Siège Casablanca", "Casablanca"},
	{"AGADIR", "Hôtel Atlas Agadir", "Agadir"},
	{"MARRAKECH", "Riad Palmeraie", "Marrakech"},
}

type bank struct{ code, name string }

var banks = []bank{
	{"007", "Attijariwafa bank"}, {"011", "Bank of Africa"}, {"013", "BMCI"}, {"022", "Société Générale Maroc"},
	{"145", "Banque Populaire"}, {"230", "CIH Bank"}, {"225", "Crédit Agricole du Maroc"}, {"021", "Crédit du Maroc"},
}

var cityCodes = []string{"780", "010", "640", "450", "810", "360"}

var firstNamesF = []string{"Fatima Zahra", "Khadija", "Salma", "Imane", "Nadia", "Hajar", "Meryem", "Soukaina", "Latifa", "Zineb", "Aicha", "Houda"}
var firstNamesM = []string{"Mohamed", "Youssef", "Hamza", "Omar", "Rachid", "Karim", "Anas", "Mehdi", "Abdelilah", "Said", "Hicham", "Ayoub"}
var lastNames = []string{"El Amrani", "Benali", "Ouazzani", "Alaoui", "Bennani", "Tazi", "El Idrissi", "Chraibi", "Berrada",
	"Ait Mansour", "Lahlou", "Fassi Fihri", "Zouaki", "El Arbaoui", "Haddad", "Naciri", "Skalli", "Bouzidi", "Amrani", "Ouali"}
var cinPrefixes = []string{"BE", "BK", "JM", "J", "EE", "AB", "BH", "JB", "X", "C", "D", "BJ"}
var jobs = []struct{ title, department string }{
	{"Directeur administratif et financier", "Direction"}, {"Comptable", "Finance"}, {"Assistante RH", "Ressources humaines"},
	{"Réceptionniste", "Hébergement"}, {"Chef de cuisine", "Restauration"}, {"Commis de cuisine", "Restauration"},
	{"Serveur", "Restauration"}, {"Gouvernante", "Hébergement"}, {"Femme de chambre", "Hébergement"},
	{"Technicien de maintenance", "Technique"}, {"Agent de sécurité", "Technique"}, {"Commercial", "Commercial"},
}
var restDays = []string{"DIM", "LUN", "MAR", "MER", "JEU", "VEN", "SAM"}

// RIB builds a valid 24-digit Moroccan RIB.
func RIB(bankCode, cityCode string, account int64) string {
	first := fmt.Sprintf("%s%s%016d", bankCode, cityCode, account)
	key, err := exporter.RIBKey(first)
	if err != nil {
		panic(err)
	}
	return first + key
}

// Company returns the demo employer identity.
func Company() CompanyInfo {
	return CompanyInfo{
		Name: "ATLAS HOSPITALITY SARL", Address: "45, boulevard Mohammed V, 3e étage", City: "Casablanca",
		ICE: "002345678000091", IF: "40123456", RC: "512347", Patente: "35712345",
		AffiliateCNSS: "6389408", RIB: RIB("007", "780", 1234567890123), BankName: "Attijariwafa bank", Participant: "007",
	}
}

// FirstSeededMonth is the earliest payroll month seeded with the demo data
// (store.LoadDemoData default): every demo hire date falls on or before it.
const FirstSeededMonth = "2026-08"

// hireDate keeps the random draw but never lands after FirstSeededMonth,
// which payroll validation would refuse ("postérieure au mois de paie").
func hireDate(year, month, day int) string {
	value := fmt.Sprintf("%04d-%02d-%02d", year, month, day)
	if limit := FirstSeededMonth + "-01"; value > limit {
		return limit
	}
	return value
}

// HiredBy moves every hire date after the first day of month (YYYY-MM) back to
// that day, for demo data seeded on other months than the default ones.
func HiredBy(employees []payroll.Employee, month string) []payroll.Employee {
	limit := month + "-01"
	for i := range employees {
		if employees[i].HireDate > limit {
			employees[i].HireDate = limit
		}
	}
	return employees
}

// Employees returns n deterministic employees mixing every pay mode: typed gross,
// base salary with seniority / overtime, net → brut, CIMR, mutuelle, exempt
// indemnities, deductions and advances.
func Employees(n int) []payroll.Employee {
	r := rand.New(rand.NewPCG(2026, 10))
	out := make([]payroll.Employee, 0, n)
	usedCNSS := make(map[int]bool, n)
	for i := 0; i < n; i++ {
		female := r.IntN(2) == 0
		first := firstNamesM[r.IntN(len(firstNamesM))]
		gender := "M"
		if female {
			first = firstNamesF[r.IntN(len(firstNamesF))]
			gender = "F"
		}
		job := jobs[r.IntN(len(jobs))]
		site := Sites[i%len(Sites)]
		b := banks[r.IntN(len(banks))]
		hireYear := 2026 - r.IntN(22)
		birthYear := min(hireYear-18, 2004) - r.IntN(25)
		married := r.IntN(3) > 0
		children := 0
		if married {
			children = r.IntN(4)
		}
		dependants := min(children+boolInt(married && female == false), 6)
		e := payroll.Employee{
			ID:            fmt.Sprintf("%05d", i+1),
			FirstName:     first,
			LastName:      lastNames[r.IntN(len(lastNames))],
			CIN:           fmt.Sprintf("%s%d", cinPrefixes[r.IntN(len(cinPrefixes))], 100000+r.IntN(899999)),
			CNSS:          cnssNumber(uniqueCNSSBase(usedCNSS, r.IntN(89999999))),
			RIB:           RIB(b.code, cityCodes[r.IntN(len(cityCodes))], int64(1_000_000_000+r.IntN(8_999_999_999))),
			DaysWorked:    26,
			Dependants:    dependants,
			HireDate:      hireDate(hireYear, 1+r.IntN(12), 1+r.IntN(28)),
			BirthDate:     fmt.Sprintf("%04d-%02d-%02d", birthYear, 1+r.IntN(12), 1+r.IntN(28)),
			JobTitle:      job.title,
			Department:    job.department,
			SiteID:        site.ID,
			ContractType:  []string{"CDI", "CDI", "CDI", "CDD", "ANAPEC"}[r.IntN(5)],
			Gender:        gender,
			MaritalStatus: map[bool]string{true: "Marié(e)", false: "Célibataire"}[married],
			ChildrenCount: children,
			Address:       fmt.Sprintf("%d, rue %s, %s", 1+r.IntN(120), []string{"Ibn Batouta", "Al Massira", "Hassan II", "Oued Sebou", "Anfa"}[r.IntN(5)], site.City),
			Phone:         fmt.Sprintf("06%08d", r.IntN(100_000_000)),
			PaymentMethod: "Virement",
			BankName:      b.name,
			RestDay:       restDays[r.IntN(len(restDays))],
		}
		e.Email = ""
		switch i % 4 {
		case 0: // typed gross (legacy mode) with exempt transport
			e.GrossCentimes = int64(3_500_00 + r.IntN(9_000_00))
			e.ExemptCentimes = int64([]int{0, 300_00, 500_00}[r.IntN(3)])
			e.GrossCentimes += e.ExemptCentimes
		case 1: // base salary with seniority, overtime and rubrics
			e.BaseSalaryCentimes = int64(3_200_00 + r.IntN(12_000_00))
			e.OvertimeHours25 = float64(r.IntN(12))
			e.Items = []payroll.PayItem{
				{Code: "5010", Label: "Indemnité de transport", Kind: payroll.ItemGain, AmountCentimes: 400_00},
				{Code: "5020", Label: "Prime de panier", Kind: payroll.ItemGain, AmountCentimes: int64(200_00 + r.IntN(300_00))},
				{Code: "3010", Label: "Prime de rendement", Kind: payroll.ItemGain, AmountCentimes: int64(r.IntN(1_500_00) + 100_00), Taxable: true},
			}
		case 2: // net → brut like the Sage livre de paie
			e.TargetNetCentimes = int64(3_000_00 + 500_00*int64(r.IntN(10)))
			e.Items = []payroll.PayItem{{Code: "5010", Label: "Indemnité de transport", Kind: payroll.ItemGain, AmountCentimes: 300_00}}
			if r.IntN(2) == 0 {
				e.AdvanceCentimes = 1_000_00
			}
		default: // executive: CIMR, mutuelle, loan deduction
			e.BaseSalaryCentimes = int64(15_000_00 + r.IntN(25_000_00))
			e.CIMRRateBP = []int{300, 450, 600}[r.IntN(3)]
			e.CIMRNumber = fmt.Sprintf("%07d", r.IntN(10_000_000))
			e.MutuelleNumber = fmt.Sprintf("MUT-%06d", r.IntN(1_000_000))
			e.MutuelleEmployeeCentimes = 250_00
			e.MutuelleEmployerCentimes = 320_00
			e.Items = []payroll.PayItem{
				{Code: "5030", Label: "Indemnité de représentation", Kind: payroll.ItemGain, AmountCentimes: 1_000_00},
				{Code: "9100", Label: "Remboursement prêt", Kind: payroll.ItemDeduction, AmountCentimes: 800_00},
			}
		}
		if i%7 == 5 {
			e.DaysWorked = 20 // absences this month
		}
		if i%9 == 8 {
			e.CNSS = "" // new entrant awaiting CNSS number
		}
		out = append(out, e)
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ForPeriod returns the employees anchored on a payroll period.
func ForPeriod(employees []payroll.Employee, period string) []payroll.Employee {
	out := make([]payroll.Employee, len(employees))
	for i, e := range employees {
		e.Period = period
		out[i] = e
	}
	return out
}

// uniqueCNSSBase maps a draw to an unused 8-digit base (linear probing, no
// extra draw): CNSS numbers are unique in the store.
func uniqueCNSSBase(used map[int]bool, draw int) int {
	for used[draw] {
		draw = (draw + 1) % 89999999
	}
	used[draw] = true
	return 10000000 + draw
}

// cnssNumber appends the CNSS check digit (weights 1,2,1,2… on the first eight
// digits, as verified by internal/cnss) so demo entrants pass the e-BDS checks.
func cnssNumber(first8 int) string {
	digits := fmt.Sprintf("%08d", first8)
	sum := 0
	for i, c := range digits {
		sum += int(c-'0') * (1 + i%2)
	}
	return fmt.Sprintf("%s%d", digits, (10-sum%10)%10)
}
