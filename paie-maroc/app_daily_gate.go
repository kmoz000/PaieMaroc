package main

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Daily pay (« payé à la journée ») and the prime d'ancienneté set aside
// (fiche « Non appliquée », company default off) are model-v4 data: a poste
// of an older version drops them and computes another pay (no base, or the
// bonus added back when it recomputes an open month). Like hourly pay they
// are refused while a poste of the sync group did not announce version 4
// (HourlyPayStatus.DailyBlocked); what is already set is kept.

func errDailyPayBlocked(postes []string) error {
	return errors.New("dailyRateCentimes: paiement à la journée indisponible tant que ces postes du groupe ne sont pas mis à jour : " +
		strings.Join(postes, ", ") + ".")
}

func errSeniorityOffBlocked(field string, postes []string) error {
	return errors.New(field + ": choix de la prime d'ancienneté indisponible tant que ces postes du groupe ne sont pas mis à jour : " +
		strings.Join(postes, ", ") + ".")
}

// refuseNewDailyChoicesWith refuses making an employee daily-paid, or
// changing the fiche's prime d'ancienneté choice (« Non appliquée », and
// « Appliquée » too: an older poste drops the field, so its records and
// digests would differ for good), while blocked; kept when the stored fiche
// already has it.
func (app *App) refuseNewDailyChoicesWith(ctx context.Context, employee payroll.Employee, gate HourlyPayStatus) error {
	mode := payroll.NormalizeSeniorityMode(employee.SeniorityMode)
	restNone := isRestDayNone(employee.RestDay)
	if !gate.DailyBlocked || (!employee.DailyPaid && mode == "" && !restNone) {
		return nil
	}
	var stored payroll.Employee
	if id := strings.TrimSpace(employee.ID); id != "" && app.store != nil {
		stored, _ = app.store.GetEmployee(ctx, id)
	}
	if employee.DailyPaid && !stored.DailyPaid {
		return errDailyPayBlocked(gate.DailyPostes)
	}
	if mode != "" && payroll.NormalizeSeniorityMode(stored.SeniorityMode) != mode {
		return errSeniorityOffBlocked("seniorityMode", gate.DailyPostes)
	}
	if restNone && !isRestDayNone(stored.RestDay) {
		return errRestDayNoneBlocked(gate.DailyPostes)
	}
	return nil
}

// « Aucun » rest day (store.RestDayNone, model v4): a poste of an older
// version reads it as Sunday and pre-fills REPO on Sundays in its navette.
func isRestDayNone(day string) bool {
	return strings.EqualFold(strings.TrimSpace(day), store.RestDayNone)
}

func errRestDayNoneBlocked(postes []string) error {
	return errors.New("restDay: jour de repos « Aucun » indisponible tant que ces postes du groupe ne sont pas mis à jour : " +
		strings.Join(postes, ", ") + ".")
}

// refuseSeniorityDefaultOff refuses turning the company's prime
// d'ancienneté off while blocked (kept when already off).
func (app *App) refuseSeniorityDefaultOff(ctx context.Context, settings store.CompanySettings) error {
	if !settings.SeniorityBonusOff || app.store == nil {
		return nil
	}
	return app.refuseSeniorityDefaultOffWith(ctx, settings, app.hourlyPayStatus(ctx))
}

func (app *App) refuseSeniorityDefaultOffWith(ctx context.Context, settings store.CompanySettings, gate HourlyPayStatus) error {
	if !settings.SeniorityBonusOff || !gate.DailyBlocked {
		return nil
	}
	if current, err := app.store.GetCompanySettings(ctx); err == nil && current.SeniorityBonusOff {
		return nil
	}
	return errSeniorityOffBlocked("seniorityBonusOff", gate.DailyPostes)
}

// dailyPayNotice warns, while blocked, about the employees already paid by
// the day or with the prime d'ancienneté set aside: kept here, but an older
// poste of the group computes another pay.
func (app *App) dailyPayNotice(sites []string) (store.DataNotice, bool) {
	gate := app.hourlyPayStatus(app.ctx)
	if !gate.DailyBlocked {
		return store.DataNotice{}, false
	}
	daily, err := app.store.DailyEmployees(app.ctx, sites)
	if err != nil {
		return store.DataNotice{}, false
	}
	off, err := app.store.SeniorityOffEmployees(app.ctx, sites)
	if err != nil {
		return store.DataNotice{}, false
	}
	restNone, err := app.store.RestDayNoneEmployees(app.ctx, sites)
	if err != nil {
		return store.DataNotice{}, false
	}
	notice := store.DataNotice{ID: "daily-pay-postes", Scope: "company", EntityID: "daily-pay", Label: "Paiement à la journée, prime d'ancienneté et repos « Aucun »",
		Severity: store.NoticeTodo}
	postes := strings.Join(gate.DailyPostes, ", ")
	if len(daily) > 0 {
		notice.Fields = append(notice.Fields, store.DataNoticeField{Field: "dailyPaid", Label: countLabel(len(daily), "salarié payé à la journée", "salariés payés à la journée"),
			Message: "Payé à la journée conservé, mais ces postes du groupe ne connaissent pas ce mode et calculent une autre paie : " +
				postes + ". Mettez-les à jour. (" + strings.Join(daily, ", ") + ")", Severity: store.NoticeTodo})
	}
	if len(off) > 0 {
		notice.Fields = append(notice.Fields, store.DataNoticeField{Field: "seniorityMode", Label: countLabel(len(off), "salarié sans prime d'ancienneté", "salariés sans prime d'ancienneté"),
			Message: "Prime d'ancienneté non appliquée conservée, mais ces postes du groupe l'ajoutent quand ils recalculent un mois : " +
				postes + ". Mettez-les à jour. (" + strings.Join(off, ", ") + ")", Severity: store.NoticeTodo})
	}
	if len(restNone) > 0 {
		notice.Fields = append(notice.Fields, store.DataNoticeField{Field: "restDay", Label: countLabel(len(restNone), "salarié sans jour de repos fixe", "salariés sans jour de repos fixe"),
			Message: "Jour de repos « Aucun » conservé, mais ces postes du groupe le lisent comme le dimanche et pré-remplissent le repos dans leur navette : " +
				postes + ". Mettez-les à jour. (" + strings.Join(restNone, ", ") + ")", Severity: store.NoticeTodo})
	}
	return notice, len(notice.Fields) > 0
}

func countLabel(count int, one, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return strconv.Itoa(count) + " " + many
}
