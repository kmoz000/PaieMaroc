package demo

// One-year simulation: a deterministic Moroccan SME (logistics and distribution,
// three sites) paid every month of a year, with hires, exits and their solde de
// tout compte, overtime, primes, advances, loans, mutuelle, CIMR, net → brut
// contracts, absences entered through the navette, the Aïd bonus (May) and a
// 13th month (December). The plan only describes inputs: every amount paid is
// computed by the payroll engine when the store seeds it (store.LoadYearSimulation).

import (
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// YearSites are the establishments of the one-year simulation. Their IDs stay
// short: the Sage OD label « IR retenu à la source MM/AA SITE » is 35 characters max.
var YearSites = []Site{
	{"SIEGE", "Siège Casablanca", "Casablanca"},
	{"AGADIR", "Agence Agadir", "Agadir"},
	{"TANGER", "Agence Tanger", "Tanger"},
}

// YearCompany returns the employer of the one-year simulation (fictitious identifiers).
func YearCompany() CompanyInfo {
	return CompanyInfo{
		Name: "ATLAS LOGISTIQUE ET DISTRIBUTION SARL", Address: "12, rue Ibnou Sina, Quartier Gauthier", City: "Casablanca",
		ICE: "002611457000032", IF: "52318764", RC: "498231", Patente: "34587120",
		AffiliateCNSS: "7452136", RIB: RIB("007", "780", 4523000187654), BankName: "Attijariwafa bank", Participant: "007",
	}
}

// YearSalaryFloorCentimes is the lowest monthly base salary of the simulation.
// The payroll package has no SMIG constant: this floor is a dataset choice and
// is not checked against any legal minimum by the code.
const YearSalaryFloorCentimes = 3_600_00

// Absence is a run of navette codes for one employee in one month.
type Absence struct {
	Code      string // navette code: MAL, CGE, ABS
	LeaveType string // leave record type (store.LeaveInput), "" when none
	Days      []int  // days of the month (never the employee's rest day)
}

// YearMember is one employee of the simulation and their contract events.
type YearMember struct {
	Master     payroll.Employee // master record at hire (no Period)
	Category   string           // cadre, maitrise, employe, netbrut
	HireMonth  int              // 1..12 hired during the year, 0 hired before
	ExitMonth  int              // 1..12 leaves during the year, 0 stays
	ExitDate   string
	ExitReason string // hrdocs.Reason*
	Overtime   bool   // operational job paid overtime
	loanFrom   int
	loanTo     int
	loanAmount int64
}

// MonthLine is the month input of one active employee.
type MonthLine struct {
	Employee payroll.Employee // full month input (Period set), saved with SavePeriodEmployee
	Absences []Absence
	Hired    bool              // first month
	Leaving  bool              // last month (STC paid through pay items)
	STC      *hrdocs.STCResult // set when Leaving
	STCInput *hrdocs.STCInput  // set when Leaving
}

// YearPlan is the deterministic simulation of one year.
type YearPlan struct {
	Year    int
	Members []YearMember
	// leaveTaken counts the paid-leave (CGE) days each employee took, filled
	// month by month as Month is called in order.
	leaveTaken map[string]int
}

type jobSpec struct {
	title, department, category string
	minBase, maxBase            int64 // MAD
	overtime                    bool
}

var yearJobs = map[string][]jobSpec{
	"cadre": {
		{"Directeur d'agence", "Direction", "cadre", 22_000, 30_000, false},
		{"Responsable logistique", "Logistique", "cadre", 16_000, 22_000, false},
		{"Responsable commercial", "Commercial", "cadre", 16_000, 24_000, false},
		{"Contrôleur de gestion", "Finance", "cadre", 15_000, 19_000, false},
		{"Responsable ressources humaines", "Ressources humaines", "cadre", 15_000, 20_000, false},
	},
	"maitrise": {
		{"Comptable", "Finance", "maitrise", 7_000, 10_000, false},
		{"Chef d'équipe entrepôt", "Logistique", "maitrise", 7_500, 9_500, true},
		{"Commercial terrain", "Commercial", "maitrise", 6_500, 9_000, false},
		{"Technicien de maintenance", "Technique", "maitrise", 7_000, 9_500, true},
		{"Assistante de direction", "Direction", "maitrise", 6_500, 8_500, false},
		{"Gestionnaire paie", "Ressources humaines", "maitrise", 7_500, 10_500, false},
	},
	"employe": {
		{"Magasinier", "Logistique", "employe", 3_600, 4_800, true},
		{"Cariste", "Logistique", "employe", 4_000, 5_200, true},
		{"Chauffeur livreur", "Logistique", "employe", 4_200, 5_800, true},
		{"Préparateur de commandes", "Logistique", "employe", 3_600, 4_600, true},
		{"Agent administratif", "Administration", "employe", 4_200, 6_000, false},
		{"Agent d'accueil", "Administration", "employe", 3_800, 4_800, false},
		{"Agent de sécurité", "Technique", "employe", 3_600, 4_400, true},
	},
}

var yearFirstNamesF = []string{"Fatima Zahra", "Khadija", "Salma", "Imane", "Nadia", "Hajar", "Meryem", "Soukaina", "Latifa",
	"Zineb", "Aicha", "Houda", "Asmae", "Ghizlane", "Loubna", "Sanaa", "Najat", "Rim", "Siham", "Btissam"}
var yearFirstNamesM = []string{"Mohamed", "Youssef", "Hamza", "Omar", "Rachid", "Karim", "Anas", "Mehdi", "Abdelilah", "Said",
	"Hicham", "Ayoub", "Brahim", "Lahcen", "Mustapha", "Driss", "Khalid", "Adil", "Soufiane", "Tarik", "Jamal", "Hassan"}
var yearLastNames = []string{"El Amrani", "Benali", "Ouazzani", "Alaoui", "Bennani", "Tazi", "El Idrissi", "Chraibi", "Berrada",
	"Ait Mansour", "Lahlou", "Fassi Fihri", "Zouaki", "El Arbaoui", "Haddad", "Naciri", "Skalli", "Bouzidi", "Amrani", "Ouali",
	"Ait Brahim", "Oubella", "Akhannouch", "El Fadili", "Boutaleb", "Temsamani", "El Khamlichi", "Ziani", "Rifi", "Bakkali"}

var yearCINPrefixes = map[string][]string{"SIEGE": {"BE", "BK", "BH", "BJ"}, "AGADIR": {"J", "JB", "JM", "JE"}, "TANGER": {"K", "KB", "L", "LC"}}
var yearCityCodes = map[string]string{"SIEGE": "780", "AGADIR": "010", "TANGER": "640"}
var yearStreets = map[string][]string{
	"SIEGE":  {"bd Zerktouni", "rue Ibnou Sina", "bd Al Qods", "rue Moulay Youssef", "bd Abdelmoumen"},
	"AGADIR": {"av. Hassan II", "bd Mohammed V", "rue de la Foire", "quartier Dakhla", "av. des FAR"},
	"TANGER": {"bd Pasteur", "av. Moulay Rachid", "rue Al Mansour Dahbi", "quartier Mesnana", "route de Tétouan"},
}

// roster of the year: (site, category) blocks of initial staff, then hires and exits.
type rosterBlock struct {
	site, category string
	count          int
}

var yearInitialRoster = []rosterBlock{
	{"SIEGE", "cadre", 6}, {"SIEGE", "maitrise", 12}, {"SIEGE", "employe", 26}, {"SIEGE", "netbrut", 2},
	{"AGADIR", "cadre", 2}, {"AGADIR", "maitrise", 7}, {"AGADIR", "employe", 25}, {"AGADIR", "netbrut", 2},
	{"TANGER", "cadre", 2}, {"TANGER", "maitrise", 6}, {"TANGER", "employe", 21}, {"TANGER", "netbrut", 1},
}

// hires during the year: month, day, site, category, contract.
var yearHires = []struct {
	month, day     int
	site, category string
	contract       string
}{
	{2, 1, "SIEGE", "employe", "CDD"}, {3, 16, "AGADIR", "employe", "CDD"}, {4, 1, "TANGER", "maitrise", "CDI"},
	{4, 1, "SIEGE", "employe", "ANAPEC"}, {5, 4, "AGADIR", "employe", "CDD"}, {6, 1, "SIEGE", "cadre", "CDI"},
	{6, 15, "TANGER", "employe", "CDD"}, {7, 1, "AGADIR", "employe", "CDD"}, {7, 1, "AGADIR", "employe", "CDD"},
	{8, 3, "SIEGE", "maitrise", "CDI"}, {9, 1, "TANGER", "employe", "CDI"}, {9, 14, "SIEGE", "employe", "ANAPEC"},
	{10, 1, "AGADIR", "maitrise", "CDI"}, {11, 2, "SIEGE", "employe", "CDD"},
}

// exits during the year: member index (initial roster), exit month/day, reason.
var yearExits = []struct {
	member, month, day int
	reason             string
}{
	{20, 2, 28, hrdocs.ReasonResignation}, {50, 3, 13, hrdocs.ReasonEndOfCDD}, {9, 4, 30, hrdocs.ReasonResignation},
	{60, 5, 20, hrdocs.ReasonDismissal}, {33, 6, 30, hrdocs.ReasonEndOfCDD}, {77, 7, 17, hrdocs.ReasonResignation},
	{90, 8, 31, hrdocs.ReasonAgreement}, {41, 9, 15, hrdocs.ReasonEndOfCDD}, {100, 10, 9, hrdocs.ReasonDismissal},
	{70, 11, 30, hrdocs.ReasonResignation},
}

// NewYearPlan builds the deterministic simulation of year.
func NewYearPlan(year int) *YearPlan {
	r := rand.New(rand.NewPCG(uint64(year), 1200))
	plan := &YearPlan{Year: year, leaveTaken: map[string]int{}}
	usedCNSS := map[int]bool{}
	next := 1
	add := func(site, category, contract, hireDate string, hireMonth int) {
		plan.Members = append(plan.Members, newMember(r, usedCNSS, fmt.Sprintf("E%04d", next), site, category, contract, hireDate, hireMonth, year))
		next++
	}
	for _, block := range yearInitialRoster {
		for i := 0; i < block.count; i++ {
			hireYear := year - 1 - r.IntN(22)
			contract := "CDI"
			if block.category == "employe" && r.IntN(4) == 0 {
				contract = "CDD"
				hireYear = year - 1
			}
			add(block.site, block.category, contract, fmt.Sprintf("%04d-%02d-%02d", hireYear, 1+r.IntN(12), 1+r.IntN(28)), 0)
		}
	}
	for _, exit := range yearExits {
		m := &plan.Members[exit.member]
		m.ExitMonth = exit.month
		m.ExitDate = fmt.Sprintf("%04d-%02d-%02d", year, exit.month, exit.day)
		m.ExitReason = exit.reason
		if exit.reason == hrdocs.ReasonEndOfCDD { // a one-year CDD reaching its term
			m.Master.ContractType = "CDD"
			m.Master.HireDate = fmt.Sprintf("%04d-%02d-%02d", year-1, exit.month, min(exit.day+1, 28))
			m.Master.MutuelleNumber, m.Master.MutuelleEmployeeCentimes, m.Master.MutuelleEmployerCentimes = "", 0, 0
		}
	}
	for _, hire := range yearHires {
		add(hire.site, hire.category, hire.contract, fmt.Sprintf("%04d-%02d-%02d", year, hire.month, hire.day), hire.month)
	}
	// Loans repaid through payroll (« Remboursement prêt », deduction).
	for i := range plan.Members {
		m := &plan.Members[i]
		if m.Category == "netbrut" || r.IntN(9) != 0 {
			continue
		}
		m.loanFrom = 1 + r.IntN(8)
		m.loanTo = min(12, m.loanFrom+3+r.IntN(8))
		m.loanAmount = int64(500+100*r.IntN(11)) * 100
	}
	return plan
}

func newMember(r *rand.Rand, usedCNSS map[int]bool, id, site, category, contract, hireDate string, hireMonth, year int) YearMember {
	female := r.IntN(5) < 2
	first, gender := yearFirstNamesM[r.IntN(len(yearFirstNamesM))], "M"
	if female {
		first, gender = yearFirstNamesF[r.IntN(len(yearFirstNamesF))], "F"
	}
	jobCategory := category
	if category == "netbrut" {
		jobCategory = []string{"employe", "maitrise"}[r.IntN(2)]
	}
	jobs := yearJobs[jobCategory]
	job := jobs[r.IntN(len(jobs))]
	if category == "cadre" && site == "SIEGE" && id == "E0001" {
		job = jobSpec{"Directeur général", "Direction", "cadre", 38_000, 38_000, false}
	}
	hireYear := 0
	fmt.Sscanf(hireDate, "%d", &hireYear)
	birthYear := hireYear - 20 - r.IntN(18)
	if birthYear > year-19 {
		birthYear = year - 19 - r.IntN(4)
	}
	married := r.IntN(3) > 0 && year-birthYear > 24
	children := 0
	if married {
		children = r.IntN(4)
	}
	dependants := children
	if married && !female {
		dependants++
	}
	b := banks[r.IntN(len(banks))]
	cnss := cnssNumber(uniqueCNSSBase(usedCNSS, r.IntN(89999999)))
	if hireMonth >= 9 && r.IntN(2) == 0 {
		cnss = "" // recent entrant awaiting the CNSS card
	}
	streets := yearStreets[site]
	prefixes := yearCINPrefixes[site]
	restDay := "DIM"
	if job.overtime && r.IntN(4) == 0 {
		restDay = []string{"LUN", "SAM", "VEN"}[r.IntN(3)]
	}
	base := (job.minBase + int64(r.IntN(int(job.maxBase-job.minBase)/50+1))*50) * 100
	e := payroll.Employee{
		ID: id, FirstName: first, LastName: yearLastNames[r.IntN(len(yearLastNames))],
		CIN:           fmt.Sprintf("%s%d", prefixes[r.IntN(len(prefixes))], 100000+r.IntN(899999)),
		CNSS:          cnss,
		RIB:           RIB(b.code, yearCityCodes[site], int64(1_000_000_000+r.IntN(8_999_999_999))),
		DaysWorked:    payroll.StandardMonthlyDays,
		Dependants:    min(dependants, 6),
		HireDate:      hireDate,
		BirthDate:     fmt.Sprintf("%04d-%02d-%02d", birthYear, 1+r.IntN(12), 1+r.IntN(28)),
		JobTitle:      job.title,
		Department:    job.department,
		SiteID:        site,
		ContractType:  contract,
		Gender:        gender,
		MaritalStatus: map[bool]string{true: "Marié(e)", false: "Célibataire"}[married],
		ChildrenCount: children,
		Address:       fmt.Sprintf("%d, %s, %s", 1+r.IntN(150), streets[r.IntN(len(streets))], yearSiteCity(site)),
		Phone:         fmt.Sprintf("06%08d", r.IntN(100_000_000)),
		PaymentMethod: "Virement",
		BankName:      b.name,
		RestDay:       restDay,
	}
	switch category {
	case "netbrut":
		e.TargetNetCentimes = int64(4_500+250*r.IntN(15)) * 100
	default:
		e.BaseSalaryCentimes = max(base, YearSalaryFloorCentimes)
	}
	if contract == "CDI" && category != "employe" || contract == "CDI" && r.IntN(2) == 0 {
		e.MutuelleNumber = fmt.Sprintf("MUT-%06d", r.IntN(1_000_000))
		switch category {
		case "cadre":
			e.MutuelleEmployeeCentimes, e.MutuelleEmployerCentimes = 300_00, 400_00
		case "maitrise":
			e.MutuelleEmployeeCentimes, e.MutuelleEmployerCentimes = 200_00, 250_00
		default:
			e.MutuelleEmployeeCentimes, e.MutuelleEmployerCentimes = 120_00, 150_00
		}
	}
	if category == "cadre" || category == "maitrise" && r.IntN(2) == 0 {
		e.CIMRRateBP = map[bool]int{true: 600, false: 300}[category == "cadre"]
		e.CIMRNumber = fmt.Sprintf("%07d", r.IntN(10_000_000))
	}
	return YearMember{Master: e, Category: category, HireMonth: hireMonth, Overtime: job.overtime}
}

func yearSiteCity(site string) string {
	for _, s := range YearSites {
		if s.ID == site {
			return s.City
		}
	}
	return site
}

// Period returns the AAAA-MM of month m of the plan.
func (plan *YearPlan) Period(m int) string { return fmt.Sprintf("%04d-%02d", plan.Year, m) }

// Active reports whether member is paid in month m (hire month ≤ m ≤ exit month).
func (member YearMember) Active(m int) bool {
	return member.HireMonth <= m && (member.ExitMonth == 0 || m <= member.ExitMonth)
}

// Hires returns the master records to create before month m is opened (m = 1:
// the staff present on January 1st plus January hires).
func (plan *YearPlan) Hires(m int) []payroll.Employee {
	out := []payroll.Employee{}
	for _, member := range plan.Members {
		if member.HireMonth == m || m == 1 && member.HireMonth == 0 {
			out = append(out, member.Master)
		}
	}
	return out
}

// Gone returns the IDs of the employees who left before month m.
func (plan *YearPlan) Gone(m int) []string {
	out := []string{}
	for _, member := range plan.Members {
		if member.ExitMonth != 0 && member.ExitMonth < m {
			out = append(out, member.Master.ID)
		}
	}
	return out
}

// workDays lists the days from..to of month m that are not the rest day.
func (plan *YearPlan) workDays(m, from, to int, restDay string) []int {
	days := []int{}
	for d := from; d <= to; d++ {
		weekday := time.Date(plan.Year, time.Month(m), d, 0, 0, 0, 0, time.UTC).Weekday()
		if navetteDays[weekday] != restDay {
			days = append(days, d)
		}
	}
	return days
}

var navetteDays = [...]string{"DIM", "LUN", "MAR", "MER", "JEU", "VEN", "SAM"}

func daysIn(year, m int) int {
	return time.Date(year, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// Month returns the input of every employee paid in month m. Call it once per
// month, in order: paid-leave days taken feed the leavers' STC.
func (plan *YearPlan) Month(m int) []MonthLine {
	r := rand.New(rand.NewPCG(uint64(plan.Year)*100+uint64(m), 77))
	period := plan.Period(m)
	navetteMonth := daysIn(plan.Year, m) == 31 // 31-day months: full presence gives ≥ 26 paid days
	lines := []MonthLine{}
	for _, member := range plan.Members {
		// Draws happen for every member so one member's events never shift another's.
		otDraw, ot50Draw, advanceDraw, advanceAmount := r.IntN(100), r.IntN(100), r.IntN(100), r.IntN(11)
		absenceDraw, absenceLen, primeDraw := r.IntN(100), r.IntN(4), r.IntN(13)
		if !member.Active(m) {
			continue
		}
		e := member.Master
		e.Period = period
		e.DaysWorked = payroll.StandardMonthlyDays
		// July: 3 % raise of permanent staff (net → brut contracts: +3 % on the contractual net).
		if m >= 7 && e.ContractType == "CDI" {
			if e.BaseSalaryCentimes > 0 {
				e.BaseSalaryCentimes = roundTo(e.BaseSalaryCentimes*103/100, 100)
			}
			if e.TargetNetCentimes > 0 {
				e.TargetNetCentimes = roundTo(e.TargetNetCentimes*103/100, 100)
			}
		}
		line := MonthLine{Hired: member.HireMonth == m && member.HireMonth > 0, Leaving: member.ExitMonth == m}
		hireDay, exitDay := 1, daysIn(plan.Year, m)
		if line.Hired {
			fmt.Sscanf(e.HireDate[8:], "%d", &hireDay)
		}
		if line.Leaving {
			fmt.Sscanf(member.ExitDate[8:], "%d", &exitDay)
		}
		if line.Hired || line.Leaving {
			e.DaysWorked = min(len(plan.workDays(m, hireDay, exitDay, e.RestDay)), payroll.StandardMonthlyDays)
		}
		items := []payroll.PayItem{}
		gain := func(code, label string, amount int64, taxable bool) {
			if amount > 0 {
				items = append(items, payroll.PayItem{Code: code, Label: label, Kind: payroll.ItemGain, AmountCentimes: amount, Taxable: taxable})
			}
		}
		prorata := func(amount int64) int64 { return roundTo(amount*int64(e.DaysWorked)/payroll.StandardMonthlyDays, 100) }
		switch member.Category {
		case "cadre":
			gain("5030", "Indemnité de représentation", min(roundTo(e.BaseSalaryCentimes/10, 100_00), 3_000_00), false)
		case "maitrise":
			gain("5010", "Indemnité de transport", prorata(500_00), false)
			gain("3010", "Prime de rendement", int64(300+100*primeDraw)*100, true)
		case "employe":
			transport := int64(300_00)
			if e.SiteID == "SIEGE" {
				transport = 400_00
			}
			gain("5010", "Indemnité de transport", prorata(transport), false)
			if member.Overtime {
				gain("5020", "Prime de panier", int64(e.DaysWorked)*15_00, false)
			}
			if primeDraw >= 9 {
				gain("3010", "Prime de rendement", int64(200+50*primeDraw)*100, true)
			}
		case "netbrut":
			gain("5010", "Indemnité de transport", 300_00, false)
		}
		if member.Overtime && member.Category != "netbrut" && !line.Hired && !line.Leaving {
			if otDraw < 55 {
				e.OvertimeHours25 = float64(2 + otDraw%13)
			}
			if ot50Draw < 25 {
				e.OvertimeHours50 = float64(2 + ot50Draw%6)
			}
			if m == 12 || m == 6 && ot50Draw%2 == 0 { // inventory (December), Aïd peak (June)
				e.OvertimeHours100 = float64(4 + ot50Draw%5)
			}
		}
		if m == 5 && member.Category != "cadre" && member.Category != "netbrut" && !line.Leaving {
			gain("3050", "Prime de l'Aïd", 1_000_00, true)
		}
		if m == 12 && e.ContractType == "CDI" && member.Category != "netbrut" && e.HireDate < fmt.Sprintf("%04d-07-01", plan.Year) {
			months := 12
			if member.HireMonth > 0 {
				months = 13 - member.HireMonth
			}
			gain("3060", "Prime de 13e mois", roundTo(e.BaseSalaryCentimes*int64(months)/12, 100), true)
		}
		if member.loanAmount > 0 && m >= member.loanFrom && m <= member.loanTo {
			items = append(items, payroll.PayItem{Code: "9100", Label: "Remboursement prêt", Kind: payroll.ItemDeduction, AmountCentimes: member.loanAmount})
		}
		if advanceDraw < 9 && !line.Leaving && !line.Hired && member.Category != "netbrut" {
			e.AdvanceCentimes = min(int64(500+100*advanceAmount)*100, roundTo(e.BaseSalaryCentimes/4, 100_00))
		}
		// Absences through the navette (31-day months only, see navetteMonth).
		if navetteMonth && !line.Hired && !line.Leaving && member.Category != "netbrut" { // net → brut pays the full contractual net
			days := plan.workDays(m, 1, daysIn(plan.Year, m), e.RestDay)
			start := 3 + absenceDraw%12
			pick := func(n int) []int { return days[start : start+n] }
			switch {
			case absenceDraw < 4:
				line.Absences = append(line.Absences, Absence{Code: "MAL", LeaveType: "maladie", Days: pick(2 + absenceLen)})
			case absenceDraw < 5:
				line.Absences = append(line.Absences, Absence{Code: "ABS", Days: pick(1)})
			case absenceDraw < 9 || m == 8 && absenceDraw < 30:
				n := 3 + absenceLen
				if m == 8 {
					n = 6 + absenceLen
				}
				line.Absences = append(line.Absences, Absence{Code: "CGE", LeaveType: "conge_paye", Days: pick(n)})
				plan.leaveTaken[e.ID] += n
			}
		}
		e.Items = items
		if line.Leaving {
			reference := e
			reference.Items, reference.DaysWorked = nil, payroll.StandardMonthlyDays
			reference.OvertimeHours25, reference.OvertimeHours50, reference.OvertimeHours100 = 0, 0, 0
			monthlyGross, _ := payroll.ComposedGross(reference)
			monthsThisYear := m - member.HireMonth
			if member.HireMonth == 0 {
				monthsThisYear = m
			}
			remaining := math.Max(0, 1.5*float64(monthsThisYear)+3-float64(plan.leaveTaken[e.ID]))
			input := hrdocs.STCInput{
				HireDate: e.HireDate, ExitDate: member.ExitDate, Reason: member.ExitReason,
				MonthlyGrossCentimes: monthlyGross, DaysWorkedLastMonth: e.DaysWorked,
				RemainingLeaveDays: remaining,
			}
			if member.ExitReason == hrdocs.ReasonDismissal {
				input.NoticeDaysPaid = payroll.StandardMonthlyDays
			}
			stc, err := hrdocs.ComputeSTC(input)
			if err != nil {
				panic(fmt.Sprintf("STC %s: %v", e.ID, err))
			}
			line.STC, line.STCInput = &stc, &input
			gain("5110", "Indemnité compensatrice de congés payés", stc.LeaveIndemnity, true)
			gain("5120", "Indemnité de préavis", stc.NoticeIndemnity, true)
			// Legal severance is exempt from IR and CNSS (CGI art. 57-7°, within the legal scale).
			gain("5130", "Indemnité légale de licenciement", stc.SeveranceIndemnity, false)
			e.Items = items
		}
		line.Employee = e
		lines = append(lines, line)
	}
	return lines
}

func roundTo(value, step int64) int64 {
	return (value + step/2) / step * step
}
