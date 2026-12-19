// « Préparer la paie » roster tools and the Collaborateurs directory.
//
// One place per action:
// - Collaborateurs (EmployeesDirectory) creates, imports and edits the fiches;
// - Préparer la paie (AddToPeriodDialog) only picks existing collaborateurs
//   for the month, it never creates an employee.
import { useDeferredValue, useEffect, useMemo, useState } from "react";
import { exitMonth, type Employee } from "./employee-validation";
import { VirtualTable } from "./virtual-rows";
import { SortableTh, useSort, useSortedRows } from "./sortable-table";
import { siteColorOf, siteStyle } from "./site-colors";
import { t } from "./i18n";
import { Select } from "./ds-select";
import { BusyButton, SearchInput } from "./form-controls";
import { reminderStatus, useAnnualReminders, type AnnualReminder } from "./notifications/annual-reminders";
import { PersonAvatar, PhotoLightbox, photoSrc } from "./picture";
import { fetchEmployeePhoto, useEmployeeThumbLookup } from "./employee-photos";

export type RosterSite = { id: string; name: string; color?: string };

export type CandidateFilter = {
  query: string;
  /** "ALL" or a site id. */
  siteId: string;
  /** "" = every department. */
  department: string;
};

const siteOf = (employee: Employee) => employee.siteId || "SITE-01";

function fold(value: string) {
  return value.normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase();
}

/**
 * Collaborateurs that are not in the month yet, filtered and sorted by name.
 * With a month, those who left before it are left out (the server refuses them).
 */
export function rosterCandidates(all: Employee[], inPeriod: ReadonlySet<string>, filter: CandidateFilter, period = ""): Employee[] {
  const query = fold(filter.query.trim());
  return all
    .filter((employee) => !inPeriod.has(employee.id))
    .filter((employee) => !period || !exitMonth(employee) || exitMonth(employee) >= period)
    .filter((employee) => filter.siteId === "ALL" || siteOf(employee) === filter.siteId)
    .filter((employee) => !filter.department || (employee.department || "") === filter.department)
    .filter(
      (employee) =>
        !query ||
        fold(`${employee.firstName} ${employee.lastName} ${employee.lastName} ${employee.firstName} ${employee.id} ${employee.cin} ${employee.cnss}`).includes(query),
    )
    .sort((a, b) => `${a.lastName} ${a.firstName}`.localeCompare(`${b.lastName} ${b.firstName}`, "fr") || a.id.localeCompare(b.id));
}

/** Department names present in a list (for the filter). */
export function departmentsOf(employees: Employee[]): string[] {
  return [...new Set(employees.map((e) => (e.department || "").trim()).filter(Boolean))].sort((a, b) => a.localeCompare(b, "fr"));
}

const shownMax = 300;

export function AddToPeriodDialog({
  period,
  load,
  rosterIds,
  sites,
  initialSiteId,
  add,
  close,
  goToEmployees,
}: {
  period: string;
  /** Every collaborateur the user may see (master records). */
  load: () => Promise<Employee[]>;
  rosterIds: ReadonlySet<string>;
  sites: RosterSite[];
  /** Site selected in the header ("ALL" = every site). */
  initialSiteId: string;
  /** Adds the ids to the month; resolves with the number added. */
  add: (ids: string[]) => Promise<number>;
  close: () => void;
  goToEmployees: () => void;
}) {
  const [all, setAll] = useState<Employee[] | null>(null),
    [loadError, setLoadError] = useState(""),
    [filter, setFilter] = useState<CandidateFilter>({ query: "", siteId: initialSiteId || "ALL", department: "" }),
    [selected, setSelected] = useState<Set<string>>(() => new Set()),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  useEffect(() => {
    let alive = true;
    load()
      .then((list) => alive && setAll(list))
      .catch((reason) => alive && setLoadError(String((reason as Error)?.message ?? reason)));
    return () => {
      alive = false;
    };
  }, [load]);
  const outside = useMemo(() => (all ?? []).filter((e) => !rosterIds.has(e.id)), [all, rosterIds]);
  const departments = useMemo(
    () => departmentsOf(outside.filter((e) => filter.siteId === "ALL" || siteOf(e) === filter.siteId)),
    [outside, filter.siteId],
  );
  const deferredFilter = useDeferredValue(filter);
  const candidates = useMemo(() => rosterCandidates(outside, rosterIds, deferredFilter, period), [outside, rosterIds, deferredFilter, period]);
  const allFilteredSelected = candidates.length > 0 && candidates.every((e) => selected.has(e.id));
  const siteName = (id: string) => sites.find((s) => s.id === id)?.name || id;
  const scopeLabel =
    filter.siteId === "ALL" ? t("pr.tousLesSites") : siteName(filter.siteId);
  function toggle(id: string) {
    setSelected((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }
  function toggleFiltered() {
    setSelected((current) => {
      const next = new Set(current);
      if (allFilteredSelected) candidates.forEach((e) => next.delete(e.id));
      else candidates.forEach((e) => next.add(e.id));
      return next;
    });
  }
  async function submit() {
    if (!selected.size) return;
    setBusy(true);
    setError("");
    try {
      await add([...selected]);
      close();
    } catch (reason) {
      setError(String((reason as Error)?.message ?? reason));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="backdrop" role="dialog" aria-modal="true" aria-label={t("pr.ajouterDesCollaborateursALa", { period })} onMouseDown={close}>
      <div className="dialog roster-dialog" onMouseDown={(event) => event.stopPropagation()}>
        <div className="dialog-head">
          <div>
            <span className="eyebrow">{t("pr.eyebrowExisting", { period })}</span>
            <h2>{t("app.ajouterDesCollaborateurs")}</h2>
          </div>
          <button type="button" onClick={close} aria-label={t("common.closeWindow")} data-dialog-close>
            ×
          </button>
        </div>
        <div className="roster-filters">
          <SearchInput
            className="compact"
            label={t("common.search")}
            value={filter.query}
            set={(query) => setFilter({ ...filter, query })}
            placeholder={t("pr.nomMatriculeCinOuCnss")}
            autoFocus
          />
          <label className="field pm-control compact-control">
            <span className="control-label">{t("field.siteId")}</span>
            <span className="control-shell">
              <Select value={filter.siteId} onChange={(e) => setFilter({ ...filter, siteId: e.target.value, department: "" })}>
                <option value="ALL">{t("app.tousLesSites")}</option>
                {sites.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name} ({s.id})
                  </option>
                ))}
              </Select>
            </span>
          </label>
          <label className="field pm-control compact-control">
            <span className="control-label">{t("pr.departement")}</span>
            <span className="control-shell">
              <Select value={filter.department} onChange={(e) => setFilter({ ...filter, department: e.target.value })} disabled={!departments.length}>
                <option value="">{t("pr.tousLesDepartements")}</option>
                {departments.map((d) => (
                  <option key={d} value={d}>
                    {d}
                  </option>
                ))}
              </Select>
            </span>
          </label>
        </div>
        {loadError ? (
          <p className="form-error" role="alert">{loadError}</p>
        ) : all === null ? (
          <p className="muted roster-empty"><span className="spinner" /> {t("pr.chargementDesCollaborateurs")}</p>
        ) : outside.length === 0 ? (
          <div className="roster-empty">
            <p>{t("pr.allInPayroll", { period })}</p>
            <p className="muted">
              Pour une nouvelle embauche, créez d’abord la fiche dans{" "}
              <button type="button" className="link-button" onClick={goToEmployees}>{t("nav.employees")}</button>.
            </p>
          </div>
        ) : (
          <>
            <div className="roster-bulk">
              <label>
                <input type="checkbox" checked={allFilteredSelected} onChange={toggleFiltered} disabled={!candidates.length} />{" "}
                {filter.query || filter.department
                  ? t("pr.selectionnerLesResultatS", { candidatesCount: candidates.length })
                  : t("pr.tousLesCollaborateursHorsPaie", { scopeLabel, candidatesCount: candidates.length })}
              </label>
              <span className="muted">{selected.size} sélectionné(s)</span>
            </div>
            <ul className="roster-list" aria-label={t("pr.collaborateursHorsDeLaPaie")}>
              {candidates.slice(0, shownMax).map((employee) => (
                <li key={employee.id} className="site-framed" style={siteStyle(siteColorOf(sites, siteOf(employee)))}>
                  <label>
                    <input type="checkbox" checked={selected.has(employee.id)} onChange={() => toggle(employee.id)} />
                    <span>
                      <strong>
                        {employee.lastName} {employee.firstName}
                      </strong>
                      <small>
                        <bdi>{employee.id}</bdi> · {siteName(siteOf(employee))}
                        {employee.department ? ` · ${employee.department}` : ""}
                        {employee.jobTitle ? ` · ${employee.jobTitle}` : ""}
                      </small>
                    </span>
                  </label>
                </li>
              ))}
              {candidates.length === 0 && <li className="muted">{t("pr.aucunCollaborateurNeCorrespondA")}</li>}
            </ul>
            {candidates.length > shownMax && (
              <p className="muted">
                {candidates.length - shownMax} autre(s) non affiché(s) : affinez la recherche (la case ci-dessus les sélectionne tous).
              </p>
            )}
            <p className="muted roster-note">
              Un nouveau collaborateur se crée dans{" "}
              <button type="button" className="link-button" onClick={goToEmployees}>{t("nav.employees")}</button>; il est ensuite proposé ici.
            </p>
          </>
        )}
        {error && <p className="form-error dialog-error" role="alert">{error}</p>}
        <div className="dialog-actions">
          <button type="button" className="button secondary" onClick={close}>
            {t("common.cancel")}
          </button>
          <BusyButton busy={busy} busyText={t("pr.ajout")} type="button" className="button primary" disabled={busy || !selected.size} onClick={() => void submit()}>
            {t("pr.ajouterALaPaie", { size: selected.size || "", period }).replace("  ", " ")}
          </BusyButton>
        </div>
      </div>
    </div>
  );
}

/** Collaborateurs: the master list (fiches), whatever the month. */
export function EmployeesDirectory({
  employees,
  loading,
  rosterIds,
  period,
  sites,
  canEdit,
  onCreate,
  onImport,
  onExport,
  onEdit,
  onOpen,
}: {
  employees: Employee[];
  loading: boolean;
  rosterIds: ReadonlySet<string>;
  /** Active month ("" when none). */
  period: string;
  sites: RosterSite[];
  canEdit: boolean;
  onCreate: () => void;
  onImport: () => void;
  /** Saves the register as a CSV the import reads back (desktop only). */
  onExport?: () => void;
  onEdit: (employee: Employee) => void;
  onOpen?: (employee: Employee) => void;
}) {
  const [query, setQuery] = useState("");
  // Typing stays responsive: the filter + sort of thousands of fiches re-runs at lower priority.
  const deferredQuery = useDeferredValue(query);
  // « Rappels annuels »: reminders by employee; the filter keeps only those.
  const [remindersOnly, setRemindersOnly] = useState(false);
  const reminderList = useAnnualReminders(true, "ALL", "radex:data-changed");
  const remindersOf = useMemo(() => {
    const map = new Map<string, AnnualReminder[]>();
    for (const reminder of reminderList.items) map.set(reminder.employeeId, [...(map.get(reminder.employeeId) ?? []), reminder]);
    return map;
  }, [reminderList]);
  const reminderCount = useMemo(() => employees.filter((e) => remindersOf.has(e.id)).length, [employees, remindersOf]);
  const filtered = useMemo(() => {
    const matches = rosterCandidates(employees, new Set(), { query: deferredQuery, siteId: "ALL", department: "" });
    return remindersOnly ? matches.filter((e) => remindersOf.has(e.id)) : matches;
  }, [employees, deferredQuery, remindersOnly, remindersOf]);
  const siteName = (id: string) => sites.find((s) => s.id === id)?.name || id;
  const { sort, onSort } = useSort();
  const rows = useSortedRows(filtered, sort, {
    name: (e) => `${e.firstName} ${e.lastName}`,
    site: (e) => siteName(siteOf(e)),
    job: (e) => [e.jobTitle, e.department].filter(Boolean).join(" · "),
    hire: (e) => e.hireDate,
    payroll: (e) => (rosterIds.has(e.id) ? 0 : 1),
  });
  // Photos: thumbnails of the rendered rows; the zoom view (full photo) lives
  // here, outside the virtual rows.
  const thumbOf = useEmployeeThumbLookup();
  const [zoom, setZoom] = useState<{ id: string; name: string; src: string } | null>(null);
  const openZoom = (id: string, name: string) => {
    setZoom({ id, name, src: photoSrc(thumbOf(id)) ?? "" });
    void fetchEmployeePhoto(id)
      .then((photo) => photo && setZoom((current) => (current?.id === id ? { ...current, src: photoSrc(photo) ?? current.src } : current)))
      .catch(() => undefined);
  };
  return (
    <section className="panel table-panel" data-tour="payroll-table">
      <div className="panel-head">
        <div>
          <h2>{t("pr.fichesCollaborateurs")}</h2>
        </div>
        <div className="table-actions" data-tour="payroll-add">
          <SearchInput label={t("app.rechercherUnSalarie")} value={query} set={setQuery} placeholder={t("pr.nomMatriculeCinOuCnss")} />
          <button
            type="button"
            className={`button secondary reminder-filter${remindersOnly ? " active" : ""}`}
            aria-pressed={remindersOnly}
            data-testid="reminder-filter"
            onClick={() => setRemindersOnly(!remindersOnly)}
          >
            {t("reminder.filter", { count: reminderCount })}
          </button>
          <button className="button secondary" onClick={onImport} disabled={!canEdit}>
            {t("ng.importerCsv")}
          </button>
          {onExport && (
            <button className="button secondary" onClick={onExport}>
              {t("emp.exportCsv")}
            </button>
          )}
          <button className="button primary" onClick={onCreate} disabled={!canEdit}>
            {t("app.nouveauCollaborateur")}
          </button>
        </div>
      </div>
      <VirtualTable
        scrollClassName="table-scroll tall"
        tableClassName="payroll-table directory-table"
        colSpan={6}
        count={rows.length}
        estimate={57}
        head={
          <thead>
            <tr>
              <SortableTh sortKey="name" sort={sort} onSort={onSort}>{t("app.collaborateur")}</SortableTh>
              <SortableTh sortKey="site" sort={sort} onSort={onSort}>{t("pr.col.site")}</SortableTh>
              <SortableTh sortKey="job" sort={sort} onSort={onSort}>{t("pr.posteDepartement")}</SortableTh>
              <SortableTh sortKey="hire" sort={sort} onSort={onSort}>{t("pr.embauche")}</SortableTh>
              <SortableTh sortKey="payroll" sort={sort} onSort={onSort}>{period ? t("pr.col.payroll", { period }) : t("app.paie").toUpperCase()}</SortableTh>
              <th><span className="visually-hidden">{t("app.actions")}</span></th>
            </tr>
          </thead>
        }
        renderRow={(index, rowProps) => {
          const employee = rows[index];
          const name = `${employee.firstName} ${employee.lastName}`;
          return (
            <tr key={employee.id} {...rowProps}>
              <td>
                <div className="person-cell site-framed" style={siteStyle(siteColorOf(sites, siteOf(employee)))}>
                  <PersonAvatar name={name} src={photoSrc(thumbOf(employee.id))} onZoom={() => openZoom(employee.id, name)} />
                  <span>
                    {onOpen ? (
                      <button type="button" className="person-open" onClick={() => onOpen(employee)} title={t("app.ouvrirLaFicheEtLhistorique")}>
                        <strong>{name}</strong>
                      </button>
                    ) : (
                      <strong>{name}</strong>
                    )}
                    <small>
                      <bdi>{employee.id}</bdi> {t("app.cnss")}{"\u00a0"}<bdi>{employee.cnss || "—"}</bdi>
                      {remindersOnly && remindersOf.has(employee.id) && (
                        <span className="reminder-status" data-testid="reminder-status" title={(remindersOf.get(employee.id) ?? []).map(reminderStatus).join("\n")}>
                          {" · "}
                          {(remindersOf.get(employee.id) ?? []).map(reminderStatus).join(" · ")}
                        </span>
                      )}
                    </small>
                  </span>
                </div>
              </td>
              <td>{siteName(siteOf(employee))}</td>
              <td>{[employee.jobTitle, employee.department].filter(Boolean).join(" · ") || "—"}</td>
              <td>{employee.hireDate || "—"}</td>
              <td>
                {!period ? (
                  "—"
                ) : rosterIds.has(employee.id) ? (
                  <em className="badge success">{t("pr.inclus")}</em>
                ) : (
                  <em className="badge" title={t("pr.ajoutezLeDepuisPreparerLa")}>{t("pr.horsPaie")}</em>
                )}
              </td>
              <td>
                <div className="row-actions">
                  <button className="button secondary small" disabled={!canEdit} onClick={() => onEdit(employee)} title={t("pr.modifierLaFiche")}>
                    {t("common.edit")}
                  </button>
                </div>
              </td>
            </tr>
          );
        }}
        after={
          loading ? (
            <div className="empty-table">{t("common.loading")}</div>
          ) : (
            rows.length === 0 && <div className="empty-table">{query ? t("pr.aucunCollaborateurNeCorrespond") : t("pr.aucunCollaborateurCreezLaPremiere")}</div>
          )
        }
      />
      <div className="panel-foot">
        <span>
          {t("app.shownOf", { count: rows.length, total: employees.length })}
        </span>
        {period && <span>{t("app.inPayroll", { count: employees.filter((e) => rosterIds.has(e.id)).length, period })}</span>}
      </div>
      {zoom && zoom.src && <PhotoLightbox src={zoom.src} name={zoom.name} onClose={() => setZoom(null)} />}
    </section>
  );
}
