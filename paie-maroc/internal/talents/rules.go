package talents

import (
	"strconv"
	"strings"
)

// Moroccan regulation of the indemnité de stage and the ANAPEC contrat
// d'insertion. These values describe how a stage indemnité is (or is not)
// taxed and whether it bears CNSS/AMO; they are DATA for the payroll engine to
// apply later. This package never computes IR or CNSS itself — internal/payroll
// owns the calculation and will read StageTaxTreatment when a stagiaire is paid.
//
// À CONFIRMER. Every figure here carries Confirmed == false. It was assembled
// from SECONDARY sources (summaries, not the official text): the official CGI
// art. 57-16° wording and the DGI application notes could not be fetched. Do
// not let an unconfirmed rule drive a real deduction silently — honour
// ConfirmBeforeApplying and surface an "à confirmer" notice. Rates would be
// basis points and amounts centimes (as in internal/payroll/rules.go) once
// confirmed.
//
// What the secondary sources say (CGI art. 57-16°, indemnité de stage):
//   - IR exemption of the indemnité de stage, monthly gross ceiling 6 000 MAD.
//   - Exceeding the ceiling forfeits the WHOLE exemption (employer and
//     stagiaire both lose it), not only the excess.
//   - Historic regime (ANAPEC "Idmaj"): lauréats de l'enseignement
//     supérieur/formation pro, inscrits ≥ 6 mois à l'ANAPEC, 24 mois,
//     non renouvelable pour un même stagiaire.
//   - Loi de finances 2025: extended to ALL stagiaires (including
//     non-diplômés), REDUCED the eligible period from 24 to 12 months, and
//     allowed continuity across a change of employer within those 12 months.
//
// Sources (secondary, à confirmer against the official CGI / DGI notes):
//   - Upsilon Consulting, "Indemnités exonérées d'IR au Maroc 2026"
//     https://upsilon-consulting.com/indemnites-exonerees-ir-maroc/
//   - Forvis Mazars, "Clarification des règles fiscales IR" (art. 57-16°)
//   - Loi de finances 2025 commentaries (12-mois change).

// StageTaxRule is the tax and social treatment of a stage indemnité under one
// StageRegime, for a given payroll year. It is advisory until Confirmed.
type StageTaxRule struct {
	Regime StageRegime `json:"regime"`

	// IRExempt: the indemnité is exempt from income tax within the limits below.
	IRExempt bool `json:"irExempt"`
	// IRMonthlyCeilingCentimes: monthly gross ceiling of the exemption
	// (0 = no specific ceiling known/applicable).
	IRMonthlyCeilingCentimes int64 `json:"irMonthlyCeilingCentimes"`
	// IRMaxDurationMonths: maximum number of months the exemption applies
	// (0 = no duration limit known/applicable).
	IRMaxDurationMonths int `json:"irMaxDurationMonths"`
	// IRExemptionLostIfAboveCeiling: when true, exceeding the monthly ceiling
	// forfeits the WHOLE exemption (the entire indemnité becomes taxable),
	// rather than taxing only the excess.
	IRExemptionLostIfAboveCeiling bool `json:"irExemptionLostIfAboveCeiling"`

	// CNSSApplicable / AMOApplicable: whether the indemnité bears CNSS / AMO
	// contributions (a stagiaire under a convention is normally not affiliated).
	CNSSApplicable bool `json:"cnssApplicable"`
	AMOApplicable  bool `json:"amoApplicable"`

	// ATInsuranceRequired: the employer should cover the stagiaire against
	// accidents du travail (assurance AT), even when CNSS does not apply.
	ATInsuranceRequired bool `json:"atInsuranceRequired"`

	// Confirmed is false for every indemnité rule here (à confirmer); Source and
	// Note record the claimed basis and what is uncertain.
	Confirmed bool   `json:"confirmed"`
	Source    string `json:"source"`
	Note      string `json:"note"`
}

// ConfirmBeforeApplying reports whether a rule still needs legal confirmation
// before it may drive a real deduction. Callers (payroll, UI) should surface an
// "à confirmer" notice rather than apply an unconfirmed rule silently.
func (r StageTaxRule) ConfirmBeforeApplying() bool { return !r.Confirmed }

// StageIndemniteIRCeilingCentimes is the monthly IR-exemption ceiling: 6 000
// MAD/month (CGI art. 57-16°, secondary sources). À confirmer. It applies to
// conventions concluded before 1 January 2027.
const StageIndemniteIRCeilingCentimes = int64(600_000)

// StageIndemniteIRCeiling2027Centimes is the ceiling of art. 57-16° as
// amended by the loi de finances n° 60.26 for 2027 (BO n° 7568 bis du
// 11/12/2026, p. 9543): « التعويض الشهري الإجمالي في حدود ثمانية آلاف (8.000)
// درهم ». Application rule n° 8 of the same law: contracts concluded from
// 1 January 2027 (a convention signed earlier keeps the former ceiling).
const StageIndemniteIRCeiling2027Centimes = int64(800_000)

// StageIndemniteIRCeilingFor returns the monthly ceiling of a convention
// from its start date (AAAA-MM-JJ; empty or invalid = the former ceiling,
// the conservative choice).
func StageIndemniteIRCeilingFor(conventionStart string) int64 {
	start := strings.TrimSpace(conventionStart)
	if len(start) == len("2006-01-02") && start >= "2027-01-01" {
		return StageIndemniteIRCeiling2027Centimes
	}
	return StageIndemniteIRCeilingCentimes
}

// StageTaxTreatmentForConvention is StageTaxTreatment with the ceiling of the
// convention's date (LF 2027: 8 000 MAD for conventions from 2027-01-01).
func StageTaxTreatmentForConvention(regime StageRegime, year int, conventionStart string) StageTaxRule {
	rule := StageTaxTreatment(regime, year)
	if rule.IRExempt && rule.IRMonthlyCeilingCentimes > 0 {
		rule.IRMonthlyCeilingCentimes = StageIndemniteIRCeilingFor(conventionStart)
		if rule.IRMonthlyCeilingCentimes == StageIndemniteIRCeiling2027Centimes {
			rule.Source += " ; plafond 8 000 MAD : LF n° 60.26 (BO n° 7568 bis du 11/12/2026), contrats conclus à partir du 1er janvier 2027"
			rule.Note = strings.Replace(rule.Note, "plafond 6 000 MAD/mois", "plafond 8 000 MAD/mois (LF 2027, texte officiel)", 1)
		}
	}
	return rule
}

// stageExemptionMaxMonths is the IR-exemption duration for a payroll year. The
// loi de finances 2025 reduced it from 24 to 12 months; both are à confirmer
// against the official text.
func stageExemptionMaxMonths(year int) int {
	if year <= 2024 {
		return 24
	}
	return 12
}

// StageTaxTreatment returns the tax/social rule for a regime and payroll year.
// Every indemnité-bearing regime returns Confirmed == false.
func StageTaxTreatment(regime StageRegime, year int) StageTaxRule {
	switch regime {
	case RegimeANAPEC:
		months := stageExemptionMaxMonths(year)
		eligibility := "lauréats inscrits ≥ 6 mois à l'ANAPEC, exonération non renouvelable (régime historique)"
		if year >= 2025 {
			eligibility = "tous les stagiaires y compris non diplômés, continuité possible en cas de changement d'employeur dans la limite de la période (LF 2025)"
		}
		return StageTaxRule{
			Regime:                        RegimeANAPEC,
			IRExempt:                      true,
			IRMonthlyCeilingCentimes:      StageIndemniteIRCeilingCentimes,
			IRMaxDurationMonths:           months,
			IRExemptionLostIfAboveCeiling: true,
			CNSSApplicable:                false,
			AMOApplicable:                 false,
			ATInsuranceRequired:           true,
			Confirmed:                     false,
			Source:                        "CGI art. 57-16° (indemnité de stage) ; ANAPEC contrat d'insertion / Idmaj — sources secondaires (Upsilon 2026, Mazars, LF 2025), NON vérifié sur le texte officiel",
			Note: "à confirmer : plafond 6 000 MAD/mois, durée " +
				strconv.Itoa(months) + " mois (" + eligibility + ") ; perte totale de l'exonération au-delà du plafond ; assujettissement CNSS/AMO présumé nul mais à vérifier (réformes récentes).",
		}
	case RegimeAcademic:
		// A student stage under a tripartite school convention: the LF 2025
		// broadened the indemnité-de-stage exemption to all stagiaires, so such
		// a gratification MAY now qualify under art. 57-16°, but whether a purely
		// academic convention (outside any ANAPEC registration) falls within the
		// article is not settled. IR fields are left unset (indéterminé).
		return StageTaxRule{
			Regime:              RegimeAcademic,
			IRExempt:            false,
			ATInsuranceRequired: true,
			Confirmed:           false,
			Source:              "Convention de stage tripartite (école/entreprise/étudiant) ; portée de CGI art. 57-16° après LF 2025 — NON vérifié",
			Note:                "indéterminé : la LF 2025 a élargi l'exonération à tous les stagiaires ; son application à une convention purement académique (hors ANAPEC) et l'existence d'un minimum de gratification restent à confirmer. Pas de minimum légal connu.",
		}
	case RegimePreEmploi:
		// An application category (not a distinct legal regime): a pre-hiring /
		// observation period outside any school convention or ANAPEC contract.
		return StageTaxRule{
			Regime:              RegimePreEmploi,
			IRExempt:            false,
			ATInsuranceRequired: true,
			Confirmed:           false,
			Source:              "Catégorie applicative (pas un régime légal distinct) : stage pré-embauche hors convention école et hors ANAPEC — NON vérifié",
			Note:                "indéterminé : hors dispositif légal identifié, l'indemnité risque d'être traitée comme un revenu imposable et une requalification pourrait entraîner l'assujettissement CNSS. À valider par un expert-comptable.",
		}
	default:
		return StageTaxRule{
			Regime:    RegimeNone,
			Confirmed: true, // "no stage, no indemnité treatment" is certain.
			Source:    "Talent du vivier : aucune indemnité, aucun traitement fiscal/social.",
		}
	}
}
