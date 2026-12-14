package main

import (
	"context"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// employeeSite is the site of an employee as the payroll pages show it (a
// blank site is the main site, "SITE-01").
func employeeSite(e payroll.Employee) string {
	if site := strings.TrimSpace(e.SiteID); site != "" {
		return site
	}
	return "SITE-01"
}

// exportWalker yields the calculated payroll rows of the streaming export:
// one period (or the master file when period is blank), limited to one site
// unless site is blank or "ALL".
func (app *App) exportWalker(period, site string) func(context.Context, func(payroll.Result) error) error {
	walker := app.store.WalkPayroll
	if period = strings.TrimSpace(period); period != "" {
		walker = func(ctx context.Context, yield func(payroll.Result) error) error {
			return app.store.WalkPeriodEmployees(ctx, period, func(emp payroll.Employee) error {
				res, calcErr := payroll.Calculate(emp)
				if calcErr != nil {
					return calcErr
				}
				return yield(res)
			})
		}
	}
	if site = strings.TrimSpace(site); site == "" || site == "ALL" {
		return walker
	}
	return func(ctx context.Context, yield func(payroll.Result) error) error {
		return walker(ctx, func(row payroll.Result) error {
			if employeeSite(row.Employee) != site {
				return nil
			}
			return yield(row)
		})
	}
}
