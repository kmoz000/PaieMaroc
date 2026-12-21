import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { GetDashboard } from "../wailsjs/go/main/App";
import {
  formatInt,
  formatMAD,
  formatMADShort,
  formatPercent,
  formatPeriodShort,
} from "./format";
import { siteColorOf, siteStyle } from "./site-colors";
import { intlLocale, t } from "./i18n";

// ---------- Types (mirror store.Dashboard; Go nil slices may arrive as null) ----------

export type Bucket = { label: string; count: number; gross: number };
export type PeriodTrend = {
  period: string;
  status: string;
  headcount: number;
  gross: number;
  net: number;
  incomeTax: number;
  employeeSocial: number;
  employerCharges: number;
  employerCost: number;
  overtime: number;
  advances: number;
  errors: number;
};
export type DashboardData = {
  generatedAt: string;
  headcount: number;
  averageGross: number;
  medianGross: number;
  trend: PeriodTrend[] | null;
  bySite: Bucket[] | null;
  byDepartment: Bucket[] | null;
  byContract: Bucket[] | null;
  byGender: Bucket[] | null;
  byAge: Bucket[] | null;
  bySeniority: Bucket[] | null;
  bySalaryBand: Bucket[] | null;
  missingCnss: number;
  missingBirthDate: number;
  missingHireDate: number;
  leaveDaysYear: number;
};

export type DashboardRoute = "employees" | "periods" | "payroll" | "attendance";

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

// ---------- Pure helpers ----------

/** Splits a month's employer cost into stacked components that add up to employerCost. */
export function costSegments(month: PeriodTrend) {
  const net = Math.max(0, month.net);
  const incomeTax = Math.max(0, month.incomeTax);
  const employeeSocial = Math.max(0, month.employeeSocial);
  const employerCharges = Math.max(0, month.employerCharges);
  const other = Math.max(0, month.gross - net - incomeTax - employeeSocial);
  return [
    { key: "net", label: t("dash.seg.net"), value: net },
    { key: "ir", label: t("dash.seg.ir"), value: incomeTax },
    { key: "social", label: t("dash.seg.social"), value: employeeSocial },
    { key: "employer", label: t("dash.seg.employer"), value: employerCharges },
    { key: "other", label: t("dash.seg.other"), value: other },
  ];
}

/**
 * Display text of a bucket label computed by Go in French (store/dashboard.go):
 * « Non renseigné », « Femmes », « < 25 ans », « 25-34 ans », « 55 ans et + ».
 * Anything else (sites, departments, contract types) is user data, shown as is.
 */
const UNKNOWN_BUCKET = "Non renseigné"; // i18n-ignore (key computed by Go)

export function bucketLabel(label: string): string {
  if (label === UNKNOWN_BUCKET) return t("dash.bucket.unknown");
  if (label === "Femmes") return t("dash.bucket.women");
  if (label === "Hommes") return t("dash.bucket.men");
  let m = /^< (\d+) ans$/.exec(label);
  if (m) return t("dash.bucket.under", { n: m[1] });
  m = /^(\d+)-(\d+) ans$/.exec(label);
  if (m) return t("dash.bucket.range", { from: m[1], to: m[2] });
  m = /^(\d+) ans et \+$/.exec(label);
  if (m) return t("dash.bucket.over", { n: m[1] });
  return label;
}

export function percentDelta(current: number, previous: number | undefined) {
  if (previous === undefined || previous === 0) return undefined;
  return ((current - previous) / previous) * 100;
}

/** Rounded "nice" axis maximum. */
export function niceMax(value: number) {
  if (value <= 0) return 1;
  const magnitude = 10 ** Math.floor(Math.log10(value));
  for (const step of [1, 2, 2.5, 5, 10]) {
    if (value <= step * magnitude) return step * magnitude;
  }
  return 10 * magnitude;
}

const list = <T,>(value: T[] | null | undefined): T[] => value ?? [];

// ---------- Container ----------

export default function DashboardScreen({
  navigate,
  sites,
}: {
  navigate?: (route: DashboardRoute) => void;
  /** Sites with their frame colours: per-site bars and legend use them. */
  sites?: { id: string; name: string; color?: string }[];
}) {
  const [months, setMonths] = useState(12);
  const [data, setData] = useState<DashboardData | null>(null);
  const [loading, setLoading] = useState(isNative());
  const [error, setError] = useState("");

  useEffect(() => {
    if (!isNative()) return;
    let cancelled = false;
    setLoading(true);
    setError("");
    GetDashboard(months)
      .then((result) => {
        if (!cancelled) setData(result as unknown as DashboardData);
      })
      .catch((err) => {
        if (!cancelled) setError(String(err).replace(/^Error:\s*/, ""));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [months]);

  return (
    <DashboardView
      data={data}
      months={months}
      setMonths={setMonths}
      loading={loading}
      error={error}
      navigate={navigate}
      sites={sites}
    />
  );
}

// ---------- View ----------

export function DashboardView({
  data,
  months,
  setMonths,
  loading = false,
  error = "",
  navigate,
  sites,
}: {
  data: DashboardData | null;
  months: number;
  setMonths: (value: number) => void;
  loading?: boolean;
  error?: string;
  navigate?: (route: DashboardRoute) => void;
  sites?: { id: string; name: string; color?: string }[];
}) {
  const trend = list(data?.trend);
  const latest = trend[trend.length - 1];
  const previous = trend[trend.length - 2];

  return (
    <div className="dash">
      <div className="page-title">
        <div>
          <span className="eyebrow">{t("dash.tableauDeBordRhPaie")}</span>
          <h1>{t("nav.overview")}</h1>
          <p>
            {latest
              ? t("dash.dernierePaie", { period: latest.period, status: latest.status === "closed" ? t("dash.cloturee") : t("dash.enBrouillon") })
              : t("dash.indicateursDeLeffectifEtDe")}
          </p>
        </div>
        <div className="dash-range" role="group" aria-label={t("dash.periodeDanalyse")}>
          {[6, 12, 24].map((value) => (
            <button
              key={value}
              type="button"
              className={months === value ? "active" : ""}
              aria-pressed={months === value}
              onClick={() => setMonths(value)}
            >
              {t("dash.monthsRange", { count: value })}
            </button>
          ))}
        </div>
      </div>

      {error && (
        <div className="rx-alert warning" role="alert">
          <strong>{t("dash.tableauDeBordIndisponible")}</strong>
          <p>{error}</p>
        </div>
      )}

      {loading && !data ? (
        <div className="panel loading" aria-busy="true">
          <span className="spinner" />
          {t("dash.calculDesIndicateurs")}
        </div>
      ) : !data ? (
        <section className="panel dash-empty">
          <h2>{t("dash.aucuneDonneeAAfficher")}</h2>
          <p>{t("dash.leTableauDeBordSe")}</p>
        </section>
      ) : (
        <>
          <KpiRow data={data} latest={latest} previous={previous} />

          <div className="dash-grid">
            <Card className="span-2" title={t("dash.evolutionDuCoutEmployeur")} subtitle={t("dash.moisNetIrCotisationsCharges", { trendCount: trend.length })}>
              {trend.length ? (
                <TrendChart trend={trend} />
              ) : (
                <EmptyChart text={t("dash.noMonthYet")} />
              )}
            </Card>
            <Card title={t("dash.repartitionDuCout")} subtitle={latest ? t("dash.monthOf", { period: latest.period }) : t("dash.dernierMois")}>
              {latest && latest.employerCost > 0 ? (
                <Donut
                  label={t("dash.repartitionDuCoutEmployeur", { period: latest.period })}
                  centerValue={formatMADShort(latest.employerCost)}
                  centerLabel={t("dash.totalCost")}
                  items={costSegments(latest).map((s, i) => ({ label: s.label, value: s.value, series: i + 1 }))}
                  format={formatMAD}
                />
              ) : (
                <EmptyChart text={t("dash.noPayrollYet")} />
              )}
            </Card>

            <Card title={t("dash.effectifParSite")}>
              <HBarChart label={t("dash.effectifParSite")} buckets={list(data.bySite)} sites={sites} />
            </Card>
            <Card title={t("dash.effectifParDepartement")}>
              <HBarChart label={t("dash.effectifParDepartement")} buckets={list(data.byDepartment)} />
            </Card>
            <Card title={t("dash.repartitionParGenre")}>
              <Donut
                label={t("dash.repartitionDeLeffectifParGenre")}
                centerValue={formatInt(data.headcount)}
                centerLabel={t("dash.employeesLower")}
                items={list(data.byGender).map((b, i) => ({ label: bucketLabel(b.label), value: b.count, series: i + 1 }))}
                format={(v) => t("dash.salarieS", { v: formatInt(v) })}
              />
            </Card>

            <Card title={t("dash.pyramideDesAges")}>
              <Histogram label={t("dash.effectifParTrancheDage")} buckets={list(data.byAge)} />
            </Card>
            <Card title={t("dash.anciennete")}>
              <Histogram label={t("dash.effectifParAnciennete")} buckets={list(data.bySeniority)} />
            </Card>
            <Card title={t("dash.tranchesDeSalaireBrutMad")}>
              <Histogram label={t("dash.effectifParTrancheDeSalaire")} buckets={list(data.bySalaryBand)} />
            </Card>

            <Card title={t("dash.typesDeContrat")}>
              <HBarChart label={t("dash.effectifParTypeDeContrat")} buckets={list(data.byContract)} showGross />
            </Card>
            <Card title={t("dash.qualiteDesDonnees")}>
              <DataQuality data={data} trend={trend} navigate={navigate} />
            </Card>
            <Card title={t("dash.congesPrisCetteAnnee")}>
              <div className="dash-stat">
                <strong>{formatInt(data.leaveDaysYear)}</strong>
                <span>{t("dash.jourSDeCongePaye")}</span>
                <small>
                  {data.headcount > 0
                    ? t("dash.soitJourSParSalarie", { headcount: new Intl.NumberFormat("fr-FR", { maximumFractionDigits: 1 }).format(data.leaveDaysYear / data.headcount) })
                    : t("dash.aucunSalarie")}
                </small>
                {navigate && (
                  <button type="button" className="dash-link" onClick={() => navigate("attendance")}>
                    {t("dash.manageLeave")}
                  </button>
                )}
              </div>
            </Card>
          </div>
          <p className="dash-foot">
            {t("dash.footer", { at: data.generatedAt ? new Date(data.generatedAt).toLocaleString(intlLocale()) : "—" })}
          </p>
        </>
      )}
    </div>
  );
}

function Card({
  title,
  subtitle,
  className = "",
  children,
}: {
  title: string;
  subtitle?: string;
  className?: string;
  children: ReactNode;
}) {
  return (
    <section className={`panel dash-card ${className}`}>
      <header>
        <h2>{title}</h2>
        {subtitle && <p>{subtitle}</p>}
      </header>
      {children}
    </section>
  );
}

function EmptyChart({ text }: { text: string }) {
  return <p className="dash-empty-chart">{text}</p>;
}

function DataTable({ caption, headers, rows }: { caption: string; headers: string[]; rows: (string | number)[][] }) {
  // The clip sits on a wrapper: a table ignores width: 1px and lays out at
  // its content width, which scrolled the whole window sideways.
  return (
    <div className="visually-hidden">
      <table>
        <caption>{caption}</caption>
        <thead>
          <tr>
            {headers.map((h) => (
              <th key={h} scope="col">{h}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, i) => (
            <tr key={i}>
              {row.map((cell, j) => (j === 0 ? <th key={j} scope="row">{cell}</th> : <td key={j}>{cell}</td>))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// ---------- KPIs ----------

function KpiRow({ data, latest, previous }: { data: DashboardData; latest?: PeriodTrend; previous?: PeriodTrend }) {
  const delta = latest ? percentDelta(latest.gross, previous?.gross) : undefined;
  const sign = Math.sign(delta ?? 0) + 1; // 0 down, 1 flat, 2 up
  const tiles: { label: string; value: string; detail: ReactNode }[] = [
    {
      label: t("dash.kpi.headcount"),
      value: formatInt(data.headcount),
      detail: latest ? t("dash.payeSEn", { headcount: formatInt(latest.headcount), period: latest.period }) : t("dash.fichesSalaries"),
    },
    {
      label: t("dash.kpi.gross"),
      value: latest ? formatMAD(latest.gross) : "—",
      detail:
        delta === undefined ? (
          latest ? t("dash.monthOf", { period: latest.period }) : t("dash.aucunMois")
        ) : (
          <span className={`dash-delta ${["down", "", "up"][sign]}`}>
            <span aria-hidden="true">{["▼", "■", "▲"][sign]}</span>{" "}
            {t("dash.vsPrevious", { delta: `${sign === 2 ? "+" : ""}${formatPercent(delta)}`, period: previous?.period })}
          </span>
        ),
    },
    {
      label: t("dash.kpi.cost"),
      value: latest ? formatMAD(latest.employerCost) : "—",
      detail: latest ? t("dash.dontDeCharges", { employerCharges: formatMAD(latest.employerCharges) }) : "—",
    },
    {
      label: t("dash.kpi.net"),
      value: latest ? formatMAD(latest.net) : "—",
      detail: latest && latest.advances ? t("dash.apresDavances", { advances: formatMAD(latest.advances) }) : t("app.virementsDuMois"),
    },
    {
      label: t("dash.kpi.ir"),
      value: latest ? formatMAD(latest.incomeTax) : "—",
      detail: latest && latest.gross ? t("dash.duBrut", { gross: formatPercent((latest.incomeTax / latest.gross) * 100) }) : "—",
    },
    {
      label: t("dash.kpi.avg"),
      value: formatMAD(data.averageGross),
      detail: t("dash.median", { medianGross: formatMAD(data.medianGross) }),
    },
  ];
  return (
    <div className="dash-kpis">
      {tiles.map((tile) => (
        <article key={tile.label} className="dash-kpi">
          <span>{tile.label}</span>
          <strong>{tile.value}</strong>
          <small>{tile.detail}</small>
        </article>
      ))}
    </div>
  );
}

// ---------- Trend (stacked bars + gross line) ----------

const SERIES_COUNT = 5;

/**
 * Width of an element in CSS pixels, measured before paint and on resize.
 * The trend chart sizes its viewBox from it so 1 SVG unit = 1 px: the axis
 * labels keep their CSS font size (12 px) whatever the window width.
 */
function useElementWidth<T extends HTMLElement>(fallback: number) {
  const ref = useRef<T>(null);
  const [width, setWidth] = useState(fallback);
  useLayoutEffect(() => {
    const node = ref.current;
    if (!node) return;
    const measure = () => {
      const next = Math.round(node.getBoundingClientRect().width);
      if (next > 0) setWidth((current) => (current === next ? current : next));
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  return [ref, width] as const;
}

/** Height of the trend plot in px (fixed: only the width follows the card). */
export const TREND_HEIGHT = 260;

function TrendChart({ trend }: { trend: PeriodTrend[] }) {
  const [hover, setHover] = useState<number | null>(null);
  const [plotRef, measured] = useElementWidth<HTMLDivElement>(720);
  const width = Math.max(280, measured),
    height = TREND_HEIGHT,
    padL = 56,
    padR = 12,
    padT = 14,
    padB = 30;
  const plotW = width - padL - padR,
    plotH = height - padT - padB;
  const max = niceMax(Math.max(...trend.map((t) => Math.max(t.employerCost, t.gross)), 0));
  const slot = plotW / trend.length;
  const barW = Math.max(4, Math.min(36, slot * 0.6));
  const y = (v: number) => padT + plotH - (v / max) * plotH;
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((f) => f * max);
  const linePoints = trend.map((t, i) => `${padL + slot * i + slot / 2},${y(t.gross)}`).join(" ");
  // A month label needs about 56 px: skip labels on narrow cards, never shrink them.
  const labelEvery = Math.max(1, Math.ceil(trend.length / Math.max(1, Math.floor(plotW / 56))));
  const first = trend[0],
    last = trend[trend.length - 1];
  const summary = t("dash.trendSummary", { from: first.period, to: last.period, fromCost: formatMAD(first.employerCost), toCost: formatMAD(last.employerCost), gross: formatMAD(last.gross) });
  const segmentsLegend = costSegments(last);
  const hovered = hover === null ? null : trend[hover];

  return (
    <div className="dash-trend">
      <ul className="dash-legend" aria-hidden="true">
        {segmentsLegend.map((s, i) => (
          <li key={s.key}>
            <i className={`dash-swatch s${i + 1}`} />
            {s.label}
          </li>
        ))}
        <li>
          <i className="dash-swatch line" />
          {t("dash.brut")}
        </li>
      </ul>
      <div className="dash-plot" ref={plotRef}>
        <svg viewBox={`0 0 ${width} ${height}`} width={width} height={height} role="img" aria-label={summary} onMouseLeave={() => setHover(null)}>
          {ticks.map((t) => (
            <g key={t} className="dash-grid-line">
              <line x1={padL} x2={width - padR} y1={y(t)} y2={y(t)} />
              <text x={padL - 6} y={y(t) + 4} textAnchor="end">
                {formatMADShort(t)}
              </text>
            </g>
          ))}
          {trend.map((t, i) => {
            const x = padL + slot * i + (slot - barW) / 2;
            let acc = 0;
            return (
              <g key={t.period} className={hover !== null && hover !== i ? "dim" : ""}>
                {costSegments(t).map((s, k) => {
                  const h = (s.value / max) * plotH;
                  const top = y(acc + s.value);
                  acc += s.value;
                  if (h <= 0) return null;
                  return (
                    <rect
                      key={s.key}
                      className={`dash-seg s${(k % SERIES_COUNT) + 1}`}
                      x={x}
                      y={top}
                      width={barW}
                      height={Math.max(0, h - (k > 0 ? 1 : 0))}
                      rx={k === 0 ? 0 : 0}
                    />
                  );
                })}
                {t.errors > 0 && (
                  <text className="dash-error-mark" x={x + barW / 2} y={y(acc) - 4} textAnchor="middle">
                    !
                  </text>
                )}
                {i % labelEvery === 0 && (
                  <text className="dash-axis-label" x={x + barW / 2} y={height - 10} textAnchor="middle">
                    {formatPeriodShort(t.period)}
                  </text>
                )}
              </g>
            );
          })}
          <polyline className="dash-line" points={linePoints} fill="none" />
          {trend.map((t, i) => (
            <circle key={t.period} className="dash-dot" cx={padL + slot * i + slot / 2} cy={y(t.gross)} r={hover === i ? 5 : 3} />
          ))}
          {trend.map((t, i) => (
            <rect
              key={`hit-${t.period}`}
              className="dash-hit"
              x={padL + slot * i}
              y={padT}
              width={slot}
              height={plotH}
              onMouseEnter={() => setHover(i)}
            />
          ))}
        </svg>
        {hovered && hover !== null && (
          <div
            className="dash-tooltip"
            role="status"
            style={{ left: `${((padL + slot * hover + slot / 2) / width) * 100}%` }}
          >
            <strong>
              {hovered.period} · {hovered.status === "closed" ? t("dash.cloturee") : t("dash.draft")}
            </strong>
            <dl>
              {costSegments(hovered).map((s, i) => (
                <div key={s.key}>
                  <dt>
                    <i className={`dash-swatch s${i + 1}`} /> {s.label}
                  </dt>
                  <dd>{formatMAD(s.value)}</dd>
                </div>
              ))}
              <div className="total">
                <dt>{t("dash.coutEmployeur")}</dt>
                <dd>{formatMAD(hovered.employerCost)}</dd>
              </div>
              <div>
                <dt>
                  <i className="dash-swatch line" /> {t("dash.brut")}
                </dt>
                <dd>{formatMAD(hovered.gross)}</dd>
              </div>
              <div>
                <dt>{t("dash.effectifPaye")}</dt>
                <dd>{formatInt(hovered.headcount)}</dd>
              </div>
              {hovered.errors > 0 && (
                <div className="warn">
                  <dt>{t("dash.erreursDeCalcul")}</dt>
                  <dd>{hovered.errors}</dd>
                </div>
              )}
            </dl>
          </div>
        )}
      </div>
      <DataTable
        caption={t("dash.trendCaption")}
        headers={[t("dash.col.month"), t("dash.col.headcount"), t("dash.col.gross"), t("dash.col.net"), t("dash.seg.ir"), t("dash.seg.social"), t("dash.seg.employer"), t("dash.kpi.cost"), t("dash.col.errors")]}
        rows={trend.map((month) => [
          month.period,
          month.headcount,
          formatMAD(month.gross),
          formatMAD(month.net),
          formatMAD(month.incomeTax),
          formatMAD(month.employeeSocial),
          formatMAD(month.employerCharges),
          formatMAD(month.employerCost),
          month.errors,
        ])}
      />
    </div>
  );
}

// ---------- Donut ----------

function Donut({
  label,
  items,
  centerValue,
  centerLabel,
  format,
}: {
  label: string;
  items: { label: string; value: number; series: number }[];
  centerValue: string;
  centerLabel: string;
  format: (value: number) => string;
}) {
  const [hover, setHover] = useState<number | null>(null);
  const total = items.reduce((sum, item) => sum + Math.max(0, item.value), 0);
  if (total <= 0) return <EmptyChart text={t("dash.noData")} />;
  const r = 52,
    c = 2 * Math.PI * r;
  let offset = 0;
  const share = (v: number) => (v / total) * 100;
  const summary = `${label} : ${items.map((i) => `${i.label} ${formatPercent(share(i.value))}`).join(", ")}.`;
  const shown = hover === null ? null : items[hover];
  return (
    <div className="dash-donut">
      <svg viewBox="0 0 140 140" width="140" height="140" role="img" aria-label={summary} onMouseLeave={() => setHover(null)}>
        <g transform="rotate(-90 70 70)">
          {items.map((item, i) => {
            const len = (Math.max(0, item.value) / total) * c;
            const gap = items.length > 1 && len > 2 ? 1.5 : 0;
            const el = (
              <circle
                key={item.label}
                className={`dash-arc s${((item.series - 1) % SERIES_COUNT) + 1} ${hover !== null && hover !== i ? "dim" : ""}`}
                cx="70"
                cy="70"
                r={r}
                fill="none"
                strokeWidth={hover === i ? 20 : 16}
                strokeDasharray={`${Math.max(0, len - gap)} ${c}`}
                strokeDashoffset={-offset}
                onMouseEnter={() => setHover(i)}
              />
            );
            offset += len;
            return el;
          })}
        </g>
        <text x="70" y="68" textAnchor="middle" className="dash-donut-value">
          {shown ? formatPercent(share(shown.value), 0) : centerValue}
        </text>
        <text x="70" y="84" textAnchor="middle" className="dash-donut-label">
          {shown ? shown.label.slice(0, 18) : centerLabel}
        </text>
      </svg>
      <ul className="dash-legend vertical">
        {items.map((item) => (
          <li key={item.label}>
            <i className={`dash-swatch s${((item.series - 1) % SERIES_COUNT) + 1}`} aria-hidden="true" />
            <span>{item.label}</span>
            <b>{formatPercent(share(item.value), 0)}</b>
            <small>{format(item.value)}</small>
          </li>
        ))}
      </ul>
      <DataTable caption={label} headers={[t("dash.col.category"), t("dash.col.value"), t("dash.col.share")]} rows={items.map((i) => [i.label, format(i.value), formatPercent(share(i.value))])} />
    </div>
  );
}

// ---------- Horizontal bars ----------

function HBarChart({
  label,
  buckets,
  showGross = false,
  sites,
}: {
  label: string;
  buckets: Bucket[];
  showGross?: boolean;
  /** When set, labels are site ids: each bar wears its site colour and name. */
  sites?: { id: string; name: string; color?: string }[];
}) {
  const rows = useMemo(() => {
    const sorted = [...buckets].sort((a, b) => b.count - a.count);
    if (sorted.length <= 8) return sorted;
    // "Autres" is the internal key of the folded rows; its text is translated at render.
    const rest = sorted.slice(7).reduce((acc, b) => ({ label: "Autres", count: acc.count + b.count, gross: acc.gross + b.gross }), { label: "Autres", count: 0, gross: 0 }); // i18n-ignore
    return [...sorted.slice(0, 7), rest];
  }, [buckets]);
  if (!rows.length) return <EmptyChart text={t("dash.noData")} />;
  const max = Math.max(...rows.map((r) => r.count), 1);
  const total = rows.reduce((s, r) => s + r.count, 0);
  const summary = `${label} : ${rows.map((r) => `${r.label === "Autres" ? t("dash.others") : bucketLabel(r.label)} ${r.count}`).join(", ")}.`;
  return (
    <div className="dash-hbars">
      <div role="img" aria-label={summary}>
        {rows.map((row) => (
          <div
            key={row.label}
            className={`dash-hbar${sites && row.label !== "Autres" ? " site-bar" : ""}`}
            style={sites && row.label !== "Autres" ? siteStyle(siteColorOf(sites, row.label)) : undefined}
            title={t("dash.salarieSBrut", { rowLabel: row.label, count: row.count, gross: formatMAD(row.gross) })}
          >
            <span className="name">
              {sites && row.label !== "Autres" && <i className="site-dot" aria-hidden="true" />}
              {sites?.find((site) => site.id === row.label)?.name || (row.label === "Autres" ? t("dash.others") : bucketLabel(row.label))}
            </span>
            <span className="track">
              <span className="fill" style={{ width: `${(row.count / max) * 100}%` }} />
            </span>
            <span className="value">
              {row.count}
              <small>{showGross ? formatMADShort(row.gross) : formatPercent((row.count / total) * 100, 0)}</small>
            </span>
          </div>
        ))}
      </div>
      <DataTable caption={label} headers={[t("dash.col.category"), t("dash.col.headcount"), t("dash.col.grossMass")]} rows={rows.map((r) => [r.label === "Autres" ? t("dash.others") : bucketLabel(r.label), r.count, formatMAD(r.gross)])} />
    </div>
  );
}

// ---------- Histogram ----------

function Histogram({ label, buckets }: { label: string; buckets: Bucket[] }) {
  const total = buckets.reduce((s, b) => s + b.count, 0);
  if (!buckets.length || total === 0) return <EmptyChart text={t("dash.noData")} />;
  const max = Math.max(...buckets.map((b) => b.count), 1);
  const summary = `${label} : ${buckets.map((b) => `${bucketLabel(b.label)} ${b.count}`).join(", ")}.`;
  return (
    <div className="dash-histo">
      <div className="bars" role="img" aria-label={summary}>
        {buckets.map((b) => (
          <div key={b.label} className={`col ${b.label === UNKNOWN_BUCKET ? "unknown" : ""}`} title={t("dash.bucketTitle", { label: bucketLabel(b.label), count: b.count, gross: formatMAD(b.gross) })}>
            <span className="count">{b.count || ""}</span>
            <span className="bar" style={{ height: `${(b.count / max) * 100}%` }} />
            <span className="label">{bucketLabel(b.label)}</span>
          </div>
        ))}
      </div>
      <DataTable caption={label} headers={[t("dash.col.band"), t("dash.col.headcount"), t("dash.col.grossMass")]} rows={buckets.map((b) => [bucketLabel(b.label), b.count, formatMAD(b.gross)])} />
    </div>
  );
}

// ---------- Data quality ----------

function DataQuality({
  data,
  trend,
  navigate,
}: {
  data: DashboardData;
  trend: PeriodTrend[];
  navigate?: (route: DashboardRoute) => void;
}) {
  const errorMonths = trend.filter((t) => t.errors > 0);
  const items: { label: string; count: number; route: DashboardRoute; action: string; detail?: string }[] = [
    { label: t("dash.q.cnss"), count: data.missingCnss, route: "employees", action: t("dash.q.fixRecords") },
    { label: t("dash.q.birth"), count: data.missingBirthDate, route: "employees", action: t("dash.q.fixRecords") },
    { label: t("dash.q.hire"), count: data.missingHireDate, route: "employees", action: t("dash.q.fixRecords") },
    {
      label: t("dash.q.errors"),
      count: errorMonths.length,
      route: "periods",
      action: t("dash.q.viewMonths"),
      detail: errorMonths.length ? errorMonths.map((month) => `${month.period} (${month.errors})`).join(", ") : undefined,
    },
  ];
  const issues = items.reduce((s, i) => s + i.count, 0);
  return (
    <div className="dash-quality">
      <p className={`dash-quality-status ${issues ? "warn" : "ok"}`}>
        <span aria-hidden="true">{issues ? "⚠" : "✓"}</span> {issues ? t("dash.pointSACorriger", { issues }) : t("dash.donneesCompletes")}
      </p>
      <ul>
        {items.map((item) => (
          <li key={item.label} className={item.count ? "warn" : "ok"}>
            <b>{item.count}</b>
            <span>
              {item.label}
              {item.detail && <small>{item.detail}</small>}
            </span>
            {item.count > 0 && navigate && (
              <button type="button" className="dash-link" onClick={() => navigate(item.route)}>
                {item.action}
              </button>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}
