import { Suspense, lazy, memo, startTransition, useCallback, useDeferredValue, useEffect, useId, useMemo, useRef, useState } from "react";
import { StartupScreen } from "./startup-screen";
import type { FormEvent, MouseEvent as ReactMouseEvent, ReactElement, ReactNode } from "react";
import { enableTitleBarDoubleClick } from "./titlebar";
import {
  ExportEmployeesCSV,
  RemoveEmployeeFromPeriod,
  AddEmployeesToPeriod,
  AttendanceProfiles,
  CalculatePayroll,
  ClosePeriod,
  CreateEmployee,
  CreatePeriod,
  CreateUser,
  DeleteAttendanceHoliday,
  DeleteAttendancePunch,
  DeleteEmployeeLeave,
  DeletePeriod,
  DeleteSite,
  GenerateCNSSBDS,
  GeneratePointerWireGuardIdentity,
  GetAttendanceWorkPolicy,
  GetAuthState,
  GetLeaveBalance,
  GetPointerConnectivity,
  ImportEmployeesCSV,
  ImportEmployeesCSVToPeriod,
  LinkAttendanceEmployee,
  ListEmployees,
  SearchEmployees,
  ListAttendanceDevices,
  ListAttendanceHolidays,
  ListAttendancePunchChanges,
  ListAttendancePunches,
  ListEmployeeLeaves,
  ListNavette,
  ListPeriodEmployees,
  ListPeriods,
  ListSites,
  ListUsers,
  Logout,
  PeekMatricule,
  PreviewExport,
  ReopenPeriod,
  ResolvePeriodEmployeeID,
  ResetUserPassword,
  SaveAllEmployeesExport,
  SaveAttendanceDevice,
  SaveAttendanceExport,
  SaveAttendanceHoliday,
  SaveAttendancePunch,
  SaveAttendanceWorkPolicy,
  SaveEmployee,
  SaveEmployeeEdit,
  SaveSiteEdit,
  SaveEmployeeLeave,
  SaveExport,
  SavePeriodEmployee,
  GetCompanySettings,
  GetEmployeeCumuls,
  SaveAnnualSummary,
  SavePointerConnectivity,
  SaveSite,
  SetSiteLogo,
  GetSiteLetterheadLogos,
  SetEmployeePhoto,
  SetUserEnabled,
  SetUserPaused,
  SetUserPermissions,
  DeleteUser,
  SummarizeAttendancePeriod,
  SyncAttendanceDevice,
  SyncWithRemoteSite,
  TestAttendanceDevice,
  TestPointerWireGuard,
  ValidatePayroll,
  SetMyLanguage,
} from "../wailsjs/go/main/App";
import { loadAllPages } from "./period-employees";
import { SnapshotWarningHost } from "./snapshot-warning";
import { AddToPeriodDialog, EmployeesDirectory } from "./period-roster";
import { ChangePasswordScreen, RemoteUsersPanel } from "./remote-users";
import {
  EventsOn,
  Quit,
  WindowMinimise,
  WindowToggleMaximise,
} from "../wailsjs/runtime/runtime";
import { SitePicker, siteLogoSrc, withLetterheadLogos } from "./site-picker";
import { subscribeDataReload } from "./relay-data-reload";
import { PersonAvatar, PhotoLightbox, PictureField, photoSrc } from "./picture";
import { fetchEmployeePhoto, forgetEmployeeThumb, useEmployeeThumbLookup } from "./employee-photos";
import brandLogo from "./assets/radex-paierh-logo.png";
import whiteBrandLogo from "./assets/radex-paierh-logo-white.png";
import {
  buildCNSSReadiness,
  describeCNSSError,
  type CNSSErrorNotice,
  type CNSSReadiness,
} from "./cnss-guidance";
import {
  annualLeaveEntitlement,
  defaultCategories,
  employeePatterns,
  exitMonth,
  exitReasons,
  isMoroccan,
  nextEmployeeID,
  seniorityRatePercent,
  seniorityYears,
  validateEmployee,
} from "./employee-validation";
import type { Employee, Severity } from "./employee-validation";
import { exactDaysWorked, isItemized, withExactDays } from "./employee-validation";
import {
  checkCIMR,
  checkCIN,
  checkCNSSAffiliate,
  checkCNSSNumber,
  checkEmail,
  checkMutuelle,
  checkPassport,
  checkPhone,
  checkResidenceCard,
  checkRIB,
  checkText,
  maInputMax,
  maLimits,
  type Checked,
} from "./ma-validation";
import {DateField, MonthField} from "./date-picker";
import { Combobox, SearchSelect, employeeOptions, resetSuggestionCache } from "./combobox";
import { parseWireGuardConfig } from "./wireguard-config";
import { PayItemsEditor, seniorityWaived } from "./pay-items-editor";
import { useHourlyGate, useHourlyGatePolling } from "./hourly-gate";
import { formatMAD } from "./format";
import { PayslipExportActions, PayslipWithData, loadPayslipView } from "./payslip";
import { LivreExportActions } from "./livre-export";
import { BatchExportActions } from "./multi-period-export";
import type { PayslipCompany, PayslipCumuls, PayslipRow, PayslipView } from "./payslip";
import { NavetteGrid } from "./navette-grid";
import { VirtualTable } from "./virtual-rows";
import { fetchEmployeeById, patchPeriodRow, removePeriodRow, replaceEmployee } from "./period-patch";
import { SortableTh, useSort, useSortedRows } from "./sortable-table";
import { applySiteTheme, defaultSiteColor, siteColorOf, siteStyle } from "./site-colors";
import { confirmDialog } from "./ui-dialogs";
import { RememberedSessionsPanel } from "./remembered-sessions";
import { removeUserState } from "./user-actions";
import { SiteChip, SiteColorPicker, firstSiteDefaults } from "./site-ui";
import { UpdateBanner, UpgradeBackupNoticeBanner } from "./updates";
import { DatabaseNoticeBanner } from "./database-notice";
import { TelemetryConsentBanner } from "./privacy-settings";
import { trackFeature } from "./telemetry";
import { SiteIdentityPanel } from "./site-identity";
import { DiscoverDevicesButton, DiscoveredDevicesList, useDeviceDiscovery } from "./device-discovery";
import { CnssExportOptions } from "./cnss-export-options";
import { TransferSliceControl, WHOLE_MONTH, sliceDays, transferSliceDays, type TransferSlice } from "./transfer-slice";
import { LoginScreen } from "./login-screen";
import { GuideProvider, GuideButton } from "./guide/guide-context";
import { SetupChecklistPanel, SiteSetupButton } from "./guide/setup-checklist";
import { BlockingNoticesBanner, NotificationBell, focusFieldWhenReady, notifyDataChanged, onNoticeTarget, sendNoticeTarget } from "./notifications/data-notices";
import type { NoticeTarget } from "./notifications/data-notices";
import { LegalTip, LegalTips } from "./rules/legal-tip";
import { FieldLabel, FieldRoot } from "./rules/rule-field";
import { CommandPaletteHost } from "./command-palette/palette-host";
import { matchScore } from "./command-palette/search-match";
import { ENGINE_RULES } from "./rules/engine-values.generated";
import { formatRate, ruleForExportFormat, ruleForIssue, setLegalPeriod, type RuleId } from "./rules/legal-catalog";
import { BANK_TRANSFER_FORMATS, employeeSiteId, exportCompanyFor, exportSavedMessage, exportScope, exportTotalLabel, scopeTotals } from "./payroll-export";
import { ExportFeedback, formatExportWarning, useExportFeedback, type ExportWarning } from "./export-feedback";
import { CNSSSituations, type PreEstablishedLine } from "./cnss-situations";
import { guardLeave, useUnsavedGuard } from "./unsaved-changes";
import { applyUserLocale, formatAmount, intlLocale, setUserLanguageSaver, t, useLocale, type MessageKey } from "./i18n";
import { translateError, translateKnown } from "./i18n/errors";
import "./App.css";
import "./motion.css";
import { SIDEBAR_ID, SidebarToggleButton, useSidebarController } from "./sidebar-toggle";
import { Select } from "./ds-select";
import { BusyButton, SearchInput } from "./form-controls";
import { useFormValidation } from "./form-validation";
import { employeeImportNotice } from "./import-summary";
import { WarningsHost, clearWarnings, showWarnings } from "./warnings-list";

// Page de signature chargée à la demande : ses bibliothèques (rendu PDF,
// nettoyage d'image) ne pèsent pas sur le démarrage de l'application.
const SignaturePage = lazy(() => import("./signature-page"));
// First run only: keeps the wizard (and the relay / company settings it pulls) out of the startup bundle.
const FirstRunWizard = lazy(() => import("./first-run-wizard").then((m) => ({ default: m.FirstRunWizard })));
/** One shared promise per lazy page: the idle prefetch and React.lazy use the
 * same load, so a prefetched page renders without a loading panel. */
function preloadable<T>(load: () => Promise<T>) {
  let promise: Promise<T> | undefined;
  return () => (promise ??= load());
}
const loadDashboard = preloadable(() => import("./dashboard"));
const loadSettings = preloadable(() => import("./settings-hub"));
const loadHRDocuments = preloadable(() => import("./hr-documents"));
const loadEmployeeFile = preloadable(() => import("./employee-file"));
const loadTalents = preloadable(() => import("./talents-page"));
const DashboardScreen = lazy(loadDashboard);
const CompanySettingsPage = lazy(loadSettings);
const HRDocumentsPage = lazy(loadHRDocuments);
const EmployeeFilePage = lazy(loadEmployeeFile);
const TalentsPage = lazy(loadTalents);
/** Scrolls the workspace scroll box (scrollTop also works where scrollTo does not). */
function scrollMainTo(top: number) {
  const main = document.querySelector<HTMLElement>(".app-main");
  if (main) main.scrollTop = top;
}
const prefetchPages = () => Promise.all([loadDashboard(), loadSettings(), loadHRDocuments(), loadEmployeeFile()]);

type User = {
  id: number;
  username: string;
  displayName: string;
  role: string;
  enabled: boolean;
  paused?: boolean;
  allowedModules?: string[];
  siteIds?: string[];
  createdAt: string;
  lastLoginAt: string;
  /** Administered by the main site of the sync group: read-only here. */
  managedByMain?: boolean;
  /** Temporary password: the user must choose a new one first. */
  mustChangePassword?: boolean;
  /** Interface language saved for this user ("" until they choose). */
  language?: string;
};
type Site = {
  id: string;
  name: string;
  address: string;
  cnssAffiliate: string;
  rib: string;
  isLocal: boolean;
  syncEndpoint: string;
  syncToken?: string;
  useWireGuard: boolean;
  enabled: boolean;
  lastSyncAt: string;
  lastSyncStatus: string;
  /** Frame colour (site-colors.ts palette); "" lets the server assign one. */
  color: string;
  tokenCheckedAt?: string;
  tokenCheckStatus?: string;
  hasSyncToken?: boolean;
  /** Picker logo (base64 PNG, 128 px square); set with SetSiteLogo, never by SaveSite. */
  logo?: string;
};
type NavetteRow = {
  employeeId: string;
  employeeName: string;
  siteId: string;
  restDay: string;
  days: Record<number, string>;
  present: number;
  rcp: number;
  cge: number;
  jf: number;
  repos: number;
  cgs: number;
  mal: number;
  abs: number;
  paidDays: number;
  total: number;
};
type AuthState = {
  setupRequired: boolean;
  authenticated: boolean;
  user?: User;
  /** "other_poste": the same user signed in on another poste of the group. */
  sessionEnded?: string;
};
type EmployeeErrors = Partial<Record<keyof Employee, string>>;
type EmployeeDialogMode = "month" | "fiche";
type Row = {
  employee: Employee;
  taxableGross?: number;
  employeeCnss: number;
  employeeAmo: number;
  employeeCimr?: number;
  professionalExpense?: number;
  incomeTax: number;
  netPay: number;
  employerCnss?: number;
  employerAmo?: number;
  employerCimr?: number;
  familyAllowance?: number;
  trainingTax?: number;
  employerCost: number;
  seniorityYears?: number;
  seniorityRateBp?: number;
  /** Legal seniority rate set aside (fiche or company setting); 0 when applied. */
  seniorityWaivedBp?: number;
  rulesVersion?: string;
  /** Rules file applied (MA-<effective date>) and, when its year is unconfirmed, the warning. */
  rulesId?: string;
  rulesWarning?: string;
};
type LeaveRecord = {
  id: number;
  employeeId: string;
  employeeName: string;
  leaveType: "conge_paye" | "maladie" | "maternite" | "exceptionnel" | "sans_solde";
  startDate: string;
  endDate: string;
  days: number;
  status: "pending" | "approved" | "rejected";
  note: string;
  createdAt: string;
};
type LeaveBalance = {
  employeeId: string;
  hireDate: string;
  seniorityYears: number;
  annualEntitlement: number;
  accruedDays: number;
  takenPaidDays: number;
  remainingDays: number;
};
type PeriodSummaryRow = {
  employeeId: string;
  employeeName: string;
  daysWorked: number;
  workedMinutes: number;
  lateMinutes: number;
  overtimeMinutes: number;
  holidayMinutes: number;
  anomalyCount: number;
  suggestedDaysCount: number;
};
type Batch = {
  rows: Row[];
  grossTotalCentimes: number;
  netTotalCentimes: number;
  employeeSocialTotal: number;
  incomeTaxTotal: number;
  employerChargesTotal: number;
  employerCostCentimes: number;
  rulesVersion: string;
  /** « Barème AAAA non confirmé : règles de … appliquées » (warn, never block). */
  rulesWarnings?: string[];
};
type CNSSResult = {
  path: string;
  imported: number;
  existingCount: number;
  entrantCount: number;
  employeeCount: number;
  grossCentimes: number;
  cappedCentimes: number;
  daysCapped?: string[];
  /** Employee lines left out of the declaration (the file stays valid). */
  warnings?: ExportWarning[] | null;
  /** Préétabli employees the payroll could not declare (a situation can be chosen for each). */
  preEstablished?: PreEstablishedLine[] | null;
};
type Period = {
  period: string;
  status: string;
  copiedFrom: string;
  employeeCount: number;
  grossCentimes: number;
  createdAt: string;
  closedAt: string;
};
type Device = {
  id: number;
  name: string;
  model: string;
  protocol: string;
  transport: "lan" | "wireguard";
  serialNumber: string;
  host: string;
  port: number;
  enabled: boolean;
  lastStatus: string;
  lastCheckedAt: string;
  linkedUsers: number;
};
type PointerConnectivityConfig = {
  hook: {
    enabled: boolean;
    bindAddress: string;
    port: number;
    allowedNetworks: string[];
    firewallConsent: boolean;
  };
  wireGuard: {
    enabled: boolean;
    address: string;
    privateKey?: string;
    peerPublicKey: string;
    presharedKey?: string;
    endpoint: string;
    allowedIPs: string[];
    persistentKeepaliveSeconds: number;
    mtu: number;
  };
};
type PointerConnectivityStatus = {
  collectorActive: boolean;
  wireGuardActive: boolean;
  wireGuardHandshake: boolean;
  wireGuardResolvedEndpoint: string;
  wireGuardLastHandshakeAt: string;
  wireGuardReceivedBytes: number;
  wireGuardSentBytes: number;
  lanAddress: string;
  tunnelAddress: string;
  firewallGuidance: string;
  lastError: string;
  config: {
    hook: PointerConnectivityConfig["hook"];
    wireGuard: Omit<PointerConnectivityConfig["wireGuard"], "privateKey" | "presharedKey"> & {
      hasPrivateKey: boolean;
      publicKey: string;
      hasPresharedKey: boolean;
    };
  };
};
type PointerConnectivityTest = {
  target: string;
  reachable: boolean;
  latencyMilliseconds: number;
  handshakeEstablished: boolean;
  lastHandshakeAt: string;
  resolvedEndpoint: string;
  receivedBytes: number;
  sentBytes: number;
  message: string;
};
type Punch = {
  id: number;
  employeeId: string;
  employeeName: string;
  deviceId: number;
  deviceName: string;
  deviceUserId: string;
  occurredAt: string;
  direction: "entry" | "exit" | "unknown";
  verification: string;
  source: "device" | "manual";
  note: string;
  edited: boolean;
  updatedAt: string;
  unlinked: boolean;
  deleted?: boolean;
  deletedAt?: string;
  deletedBy?: string;
  deleteReason?: string;
};
type PunchFilter = {
  from: string;
  to: string;
  employeeId: string;
  deviceId: number;
  query: string;
  cursor: number;
  limit: number;
  showDeleted?: boolean;
};
type PunchPage = {
  items: Punch[];
  nextCursor: number;
  total: number;
  unlinked: number;
};
type Holiday = {
  date: string;
  name: string;
  kind: "national" | "religious" | "company";
  paid: boolean;
  premiumBasisPoints: number;
  status: "confirmed" | "provisional";
  source: string;
};
type WorkPolicy = {
  sector: "non_agricultural" | "agricultural";
  weeklyMinutes: number;
  dayStart: string;
  dayEnd: string;
  breakMinutes: number;
  graceMinutes: number;
  dayPremiumBasisPoints: number;
  nightPremiumBasisPoints: number;
  restDayPremiumBasisPoints: number;
  restNightPremiumBasisPoints: number;
  rulesVersion: string;
};
type Route =
  | "signature"
  | "overview"
  | "employees"
  | "payroll"
  | "cnss"
  | "exports"
  | "periods"
  | "attendance"
  | "devices"
  | "sites"
  | "access"
  | "settings"
  | "hrdocs"
  | "talents";

const isNative = Boolean((window as unknown as { go?: unknown }).go);
const isMac = /Mac/i.test(navigator.platform);
const demoEmployees: Employee[] = [
  {
    id: "AT-0018",
    firstName: "Lina",
    lastName: "Benjelloun",
    cin: "BE152487",
    cnss: "168764720",
    rib: "011780000012345678901393",
    daysWorked: 26,
    dependants: 2,
    grossCentimes: 1280000,
    exemptCentimes: 50000,
    advanceCentimes: 0,
    hireDate: "2020-03-01",
    jobTitle: "Responsable Comptable",
  },
  {
    id: "AT-0024",
    firstName: "Yassine",
    lastName: "El Mansouri",
    cin: "BK652143",
    cnss: "123456784",
    rib: "022780000098765432109887",
    daysWorked: 26,
    dependants: 1,
    grossCentimes: 940000,
    exemptCentimes: 0,
    advanceCentimes: 100000,
    hireDate: "2023-06-15",
    jobTitle: "Développeur",
  },
  {
    id: "AT-0031",
    firstName: "Salma",
    lastName: "Alaoui",
    cin: "AB782145",
    cnss: "987654326",
    rib: "007780000055555555555546",
    daysWorked: 24,
    dependants: 0,
    grossCentimes: 760000,
    exemptCentimes: 0,
    advanceCentimes: 0,
    hireDate: "2025-01-10",
    jobTitle: "Chargée RH",
  },
];

type SiteField = "name" | "address" | "cnssAffiliate" | "rib";
/** Site identity formats, mirrored in Go by store.validateSiteIdentity. */
function validateSiteDraft(site: Pick<Site, SiteField>): Partial<Record<SiteField, string>> {
  const issues: Partial<Record<SiteField, string>> = {};
  const checks: [SiteField, Checked][] = [
    ["name", checkText(site.name, maLimits.name)],
    ["address", checkText(site.address, maLimits.address)],
    ["cnssAffiliate", checkCNSSAffiliate(site.cnssAffiliate)],
    ["rib", checkRIB(site.rib)],
  ];
  for (const [field, result] of checks) if (result.error) issues[field] = result.error;
  return issues;
}
function employeeFieldFromError(message: string): keyof Employee | undefined {
  const field = message.match(
    /^(id|firstName|lastName|cin|cnss|rib|daysWorked|dependants|grossCentimes|exemptCentimes|advanceCentimes|hireDate|birthDate|jobTitle|department|bankName|phone|email|cimrNumber|mutuelleNumber|address|childrenCount):/,
  )?.[1];
  return field as keyof Employee | undefined;
}
const demoUser: User = {
  id: 1,
  username: "admin.paie",
  displayName: "Karim Benali",
  role: "admin",
  enabled: true,
  createdAt: "",
  lastLoginAt: "",
};
const blankBatch: Batch = {
  rows: [],
  grossTotalCentimes: 0,
  netTotalCentimes: 0,
  employeeSocialTotal: 0,
  incomeTaxTotal: 0,
  employerChargesTotal: 0,
  employerCostCentimes: 0,
  rulesVersion: "MA-2026.2",
};
const blankDevice: Device = {
  id: 0,
  name: "Entrée principale",
  model: "MB10-VL",
  protocol: "standalone",
  transport: "lan",
  serialNumber: "",
  host: "192.168.1.201",
  port: 4370,
  enabled: true,
  lastStatus: "never",
  lastCheckedAt: "",
  linkedUsers: 0,
};
const defaultWorkPolicy: WorkPolicy = {
  sector: "non_agricultural",
  weeklyMinutes: ENGINE_RULES.workTime.legalWeeklyHours * 60,
  dayStart: "06:00",
  dayEnd: "21:00",
  breakMinutes: 60,
  graceMinutes: 5,
  dayPremiumBasisPoints: ENGINE_RULES.attendancePremiums.dayBp,
  nightPremiumBasisPoints: ENGINE_RULES.attendancePremiums.nightBp,
  restDayPremiumBasisPoints: ENGINE_RULES.attendancePremiums.restDayBp,
  restNightPremiumBasisPoints: ENGINE_RULES.attendancePremiums.restNightBp,
  rulesVersion: ENGINE_RULES.attendanceRulesVersion,
};
// One amount format everywhere: "8 589,02 MAD" (see format.ts).
const money = (value: number) => formatMAD(value);
// Server errors in the interface language (known French messages → codes).
const friendlyError = (error: unknown) => translateError(error);
const initials = (name: string) =>
  name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((part) => part[0])
    .join("")
    .toUpperCase();
const roleName = (role: string) =>
  role === "admin" ? t("role.admin") : t("role.payroll");

function Icon({ name, size = 18 }: { name: string; size?: number }) {
  const p: Record<string, ReactElement> = {
    grid: (
      <>
        <rect x="3" y="3" width="7" height="7" rx="2" />
        <rect x="14" y="3" width="7" height="7" rx="2" />
        <rect x="3" y="14" width="7" height="7" rx="2" />
        <rect x="14" y="14" width="7" height="7" rx="2" />
      </>
    ),
    users: (
      <>
        <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
        <circle cx="9" cy="7" r="4" />
        <path d="M22 21v-2a4 4 0 0 0-3-3.9M16 3.1a4 4 0 0 1 0 7.8" />
      </>
    ),
    calc: (
      <>
        <rect x="4" y="2" width="16" height="20" rx="2" />
        <path d="M8 6h8M8 10h.01M12 10h.01M16 10h.01M8 14h.01M12 14h.01M16 14h.01M8 18h.01M12 18h.01M16 18h.01" />
      </>
    ),
    shield: (
      <>
        <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10" />
        <path d="m9 12 2 2 4-4" />
      </>
    ),
    check: <path d="M20 6 9 17l-5-5" />,
    send: (
      <>
        <path d="m22 2-7 20-4-9-9-4Z" />
        <path d="M22 2 11 13" />
      </>
    ),
    plus: <path d="M12 5v14M5 12h14" />,
    search: (
      <>
        <circle cx="11" cy="11" r="8" />
        <path d="m21 21-4.3-4.3" />
      </>
    ),
    lock: (
      <>
        <rect x="3" y="11" width="18" height="10" rx="2" />
        <path d="M7 11V7a5 5 0 0 1 10 0v4" />
      </>
    ),
    arrow: (
      <>
        <path d="M5 12h14M13 6l6 6-6 6" />
      </>
    ),
    database: (
      <>
        <ellipse cx="12" cy="5" rx="9" ry="3" />
        <path d="M3 5v14c0 1.7 4 3 9 3s9-1.3 9-3V5M3 12c0 1.7 4 3 9 3s9-1.3 9-3" />
      </>
    ),
    calendar: (
      <>
        <rect x="3" y="5" width="18" height="16" rx="2" />
        <path d="M16 3v4M8 3v4M3 11h18" />
      </>
    ),
    clock: (
      <>
        <circle cx="12" cy="12" r="9" />
        <path d="M12 7v5l3 2" />
      </>
    ),
    device: (
      <>
        <rect x="5" y="2" width="14" height="20" rx="2" />
        <circle cx="12" cy="17" r="2" />
        <path d="M9 6h6" />
      </>
    ),
    // Solde de tout compte: a closing receipt (torn edge) with a settled tick.
    stc: (
      <>
        <path d="M6 3h12v17l-2-1.5-2 1.5-2-1.5-2 1.5-2-1.5L6 20z" />
        <path d="M9 7.5h6M9 10.5h3.5M9.5 14.5l1.8 1.8 3.4-3.6" />
      </>
    ),
    logout: (
      <>
        {/* Radex exit: an open doorway with the arrow stepping out of it. */}
        <path d="M13 4.5H8.5A2.5 2.5 0 0 0 6 7v10a2.5 2.5 0 0 0 2.5 2.5H13" />
        <path d="M11 12h9M16.5 8.5 20 12l-3.5 3.5" />
      </>
    ),
    key: (
      <>
        <circle cx="8" cy="15" r="4" />
        <path d="m11 12 9-9M18 5l2 2M15 8l2 2" />
      </>
    ),
    warning: (
      <>
        <path d="M12 3 2.7 20h18.6Z" />
        <path d="M12 9v4M12 17h.01" />
      </>
    ),
    trash: (
      <>
        <path d="M3 6h18M8 6V4h8v2M19 6l-1 15H6L5 6M10 11v6M14 11v6" />
      </>
    ),
    more: (
      <>
        <circle cx="5" cy="12" r="1" />
        <circle cx="12" cy="12" r="1" />
        <circle cx="19" cy="12" r="1" />
      </>
    ),
    // Sidebar: one distinct glyph per page (same 24-px stroke style).
    signature: (
      <>
        <path d="M3 17c3-1 4.5-5 6-9 1-2.6 3-2.4 3 0 0 3-2 6-1 7s2.5-2.5 4-2.5c1 0 1 1.5 2 1.5s1.5-.8 3-1.5" />
        <path d="M3 21h18" />
      </>
    ),
    file: (
      <>
        <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" />
        <path d="M14 2v6h6M8 13h8M8 17h8M8 9h2" />
      </>
    ),
    graduation: (
      <>
        <path d="M22 10 12 5 2 10l10 5z" />
        <path d="M6 12v5c0 1.7 2.7 3 6 3s6-1.3 6-3v-5M22 10v6" />
      </>
    ),
    bank: (
      <>
        <path d="M3 21h18M5 18v-7M9.5 18v-7M14.5 18v-7M19 18v-7" />
        <path d="M12 3 3 8h18z" />
      </>
    ),
    network: (
      <>
        <rect x="9" y="2" width="6" height="6" rx="1" />
        <rect x="2" y="16" width="6" height="6" rx="1" />
        <rect x="16" y="16" width="6" height="6" rx="1" />
        <path d="M12 8v4M5 16v-2a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v2" />
      </>
    ),
    gear: (
      <>
        <circle cx="12" cy="12" r="3" />
        <path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z" />
      </>
    ),
    pen: (
      <>
        <path d="M12 19l7-7 3 3-7 7-3-3z" />
        <path d="M18 13l-1.5-7.5L2 2l3.5 14.5L13 18l5-5z" />
        <path d="M2 2l7.586 7.586" />
        <circle cx="11" cy="11" r="2" />
      </>
    ),
  };

  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      // Arrows point the other way in Arabic (RTL); see .icon-directional.
      className={name === "arrow" || name === "logout" || name === "send" ? "icon-directional" : undefined}
    >
      {p[name]}
    </svg>
  );
}

/** Same function identity on every render, always calling the latest closure. */
function useStableHandler<A extends unknown[], R>(handler: (...args: A) => R): (...args: A) => R {
  const ref = useRef(handler);
  ref.current = handler;
  return useCallback((...args: A) => ref.current(...args), []);
}

function loadAllPeriodEmployees(period: string): Promise<Employee[]> {
  return loadAllPages<Employee>(
    async (cursor) =>
      (await ListPeriodEmployees(period, cursor, "", 200)) as unknown as {
        items: Employee[];
        nextCursor: string;
      },
  );
}

/** Collaborateurs known in the browser preview but not in its demo month. */
const demoOutsideMonth: Employee[] = [
  {
    id: "AT-0040",
    firstName: "Omar",
    lastName: "Chraibi",
    cin: "BH334455",
    cnss: "",
    rib: "",
    daysWorked: 26,
    dependants: 0,
    grossCentimes: 520000,
    exemptCentimes: 0,
    advanceCentimes: 0,
    hireDate: "2026-10-01",
    jobTitle: "Magasinier",
    department: "Logistique",
  },
];

/** Every collaborateur (fiches), all cursor pages. */
function loadAllEmployees(): Promise<Employee[]> {
  if (!isNative) return Promise.resolve([...demoEmployees, ...demoOutsideMonth]);
  return loadAllPages<Employee>(
    async (cursor) => (await ListEmployees(cursor, "", 200)) as unknown as { items: Employee[]; nextCursor: string },
  );
}

function localCalc(employees: Employee[]): Batch {
  // Browser preview only (the app calculates in Go); rates from the engine snapshot.
  const pct = (v: number, bp: number) => Math.round((v * bp) / 10_000);
  const { cnss, amo, employerOnly } = ENGINE_RULES;
  const rows = employees.map((employee) => {
    const taxable = employee.grossCentimes - employee.exemptCentimes,
      cnssBase = Math.min(taxable, cnss.monthlyCeilingCentimes),
      employeeCnss = pct(cnssBase, cnss.employeeRateBp),
      employeeAmo = pct(taxable, amo.employeeRateBp),
      netPay =
        employee.grossCentimes -
        employeeCnss -
        employeeAmo -
        employee.advanceCentimes,
      charges = pct(cnssBase, cnss.employerRateBp) + pct(taxable, amo.employerRateBp + employerOnly.familyAllowanceRateBp + employerOnly.trainingTaxRateBp);
    // Prime d'ancienneté set aside on the fiche: the legal rate it would have (pay-line warning).
    const years = employee.hireDate ? Math.floor((Date.now() - Date.parse(employee.hireDate)) / (365.25 * 86_400_000)) : 0;
    const legalBp = ENGINE_RULES.seniority.reduce((rate, tier) => (years >= tier.minYears ? tier.rateBp : rate), 0);
    return {
      employee,
      employeeCnss,
      employeeAmo,
      incomeTax: 0,
      netPay,
      employerCost: employee.grossCentimes + charges,
      seniorityWaivedBp: seniorityWaived(employee) && isItemized(employee) ? legalBp : 0,
    };
  });
  return {
    ...blankBatch,
    rows,
    grossTotalCentimes: employees.reduce((s, e) => s + e.grossCentimes, 0),
    netTotalCentimes: rows.reduce((s, r) => s + r.netPay, 0),
    employerChargesTotal: rows.reduce(
      (s, r) => s + r.employerCost - r.employee.grossCentimes,
      0,
    ),
  };
}

/** Employee search of the command palette (browser preview: the demo roster). */
function searchEmployeesForPalette(query: string, siteId: string, cursor: string) {
  if (isNative) return SearchEmployees(query, siteId, cursor, 20);
  const items = demoEmployees.filter(
    (e) =>
      (siteId === "ALL" || (e.siteId || "SITE-01") === siteId) &&
      matchScore(query, `${e.firstName} ${e.lastName}`, `${e.id} ${e.jobTitle ?? ""}`) !== null,
  );
  return Promise.resolve({ items, nextCursor: "" });
}

export default function App() {
  const [state, setState] = useState<AuthState | null>(null),
    [startupError, setStartupError] = useState(""),
    [bootReady, setBootReady] = useState(false),
    [databaseReady, setDatabaseReady] = useState(!isNative),
    [authAttempt, setAuthAttempt] = useState(0);
  const onDatabaseReady = useCallback(() => setDatabaseReady(true), []);
  // The whole tree re-renders when the interface language changes (t() reads
  // the current language at render time).
  useLocale();
  const signedInAs = state?.authenticated ? (state.user?.username ?? "") : "";
  // Hourly pay gate (older postes in the sync group), read ahead of the fiche.
  useHourlyGatePolling(Boolean(signedInAs) || !isNative);
  // Each user keeps their own language; signed out, the device default applies.
  // Applied at sign-in only (a later state refresh never flips the language);
  // a choice made while signed in is saved in the database.
  const signedInLanguage = state?.authenticated ? (state.user?.language ?? "") : "";
  const signedInLanguageRef = useRef(signedInLanguage);
  signedInLanguageRef.current = signedInLanguage;
  useEffect(() => {
    setUserLanguageSaver(isNative && signedInAs ? (locale) => SetMyLanguage(locale) : null);
    applyUserLocale(signedInAs, signedInLanguageRef.current);
  }, [signedInAs]);
  useEffect(() => {
    const timer = window.setTimeout(() => setBootReady(true), 720);
  
  return () => window.clearTimeout(timer);
  }, []);
  useEffect(() => {
    if (!isNative) {
      setState({ setupRequired: false, authenticated: true, user: demoUser });
      return;
    }
    if (!databaseReady) return;
    setStartupError("");
    GetAuthState()
      .then((value) => setState(value as AuthState))
      .catch((error) => setStartupError(friendlyError(error)));
  }, [databaseReady, authAttempt]);
  // One session per user across the sync group: a sign-in of this user on
  // another poste ends this one (app_session_group.go); the login screen says why.
  useEffect(() => {
    if (!isNative) return;
    return EventsOn("auth:session-ended", () => setAuthAttempt((n) => n + 1));
  }, []);
  if (isNative && !databaseReady)

  return (
      <DesktopFrame>
        <StartupScreen onReady={onDatabaseReady} />
      </DesktopFrame>
    );
  if (startupError)
  
  return (
      <DesktopFrame>
        <CenteredError message={startupError} onRetry={() => setAuthAttempt((n) => n + 1)} />
      </DesktopFrame>
    );
  // Signed in: the workspace mounts under the boot animation, so its data
  // loads during those 720 ms instead of after them.
  const signedIn = !!state && !state.setupRequired && state.authenticated && !!state.user && !state.user.mustChangePassword;
  if (!state || (!bootReady && !signedIn))
  
  return (
      <DesktopFrame>
        <BootSequence />
      </DesktopFrame>
    );
  if (state.setupRequired)
  
  return (
      <DesktopFrame>
        <DatabaseNoticeBanner />
        <Suspense fallback={<BootSequence />}>
          <FirstRunWizard onSuccess={(next) => setState(next as AuthState)} />
        </Suspense>
      </DesktopFrame>
    );
  if (!state.authenticated || !state.user)
  
  return (
      <DesktopFrame>
        <DatabaseNoticeBanner />
        <LoginScreen
          notice={state.sessionEnded === "other_poste" ? t("auth.sessionOtherPoste") : ""}
          onSuccess={(next) => setState(next as AuthState)}
        />
      </DesktopFrame>
    );

  if (state.user.mustChangePassword)
    return (
      <DesktopFrame>
        <ChangePasswordScreen<AuthState>
          displayName={state.user.displayName}
          onChanged={(next) => setState(next)}
          onLogout={async () => {
            if (isNative) await Logout();
            setState({ setupRequired: false, authenticated: false });
          }}
        />
      </DesktopFrame>
    );

  return (
    <DesktopFrame>
      <Workspace
        user={state.user}
        onLogout={async () => {
          if (isNative) await Logout();
          setState({ setupRequired: false, authenticated: false });
        }}
      />
      {!bootReady && (
        <div className="boot-overlay">
          <BootSequence />
        </div>
      )}
    </DesktopFrame>
  );
}

function DesktopFrame({ children }: { children: ReactNode }) {
  useEffect(() => enableTitleBarDoubleClick(), []);
  const toggleMaximise = (event: ReactMouseEvent<HTMLElement>) => {
    // Double-clicking a window button (minimise, close…) is not a title-bar
    // double-click.
    if ((event.target as HTMLElement).closest("button")) return;
    if (isNative) WindowToggleMaximise();
  };

  return (
    <div className={`desktop-window ${isMac ? "platform-mac" : ""}`}>
      <header className="desktop-titlebar" onDoubleClick={toggleMaximise}>
        <div className="frame-origin">
          <strong>Radex Paie & RH</strong>
          <SidebarToggleButton mac={isMac} />
        </div>
        <div className="frame-center">
          <Icon name="lock" size={11} />
          {t("app.espaceDePaieSecurise")}
        </div>
        {isNative && !isMac && (
          <div className="window-controls">
            <button
              type="button"
              onClick={() => WindowMinimise()}
              aria-label={t("app.reduireLaFenetre")}
            >
              <i className="minimise" />
            </button>
            <button
              type="button"
              onClick={() => WindowToggleMaximise()}
              aria-label={t("app.agrandirOuRestaurerLaFenetre")}
            >
              <i className="maximise" />
            </button>
            <button
              type="button"
              className="close-window"
              onClick={() => Quit()}
              aria-label={t("app.fermerRadexPaieRh")}
            >
              <i className="close" />
            </button>
          </div>
        )}
      </header>
      <div className="desktop-body">{children}</div>
      <SnapshotWarningHost />
    </div>
  );
}

function BootSequence() {

  return (
    <div className="boot">
      <div className="boot-emblem">
        <img
          src={brandLogo}
          alt="Radex Paie & RH — Gestion des Ressources Humaines"
        />
      </div>
      <div className="boot-progress" aria-label={t("app.chargementDeRadexPaieRh")}>
        <i />
      </div>
      <div className="boot-stages">
        <span>{t("app.baseLocale")}</span>
        <span>{t("app.reglesDePaie")}</span>
        <span>{t("app.espacePret")}</span>
      </div>
      <p>{t("app.preparationDeVotrePosteDe")}</p>
    </div>
  );
}

// Mirrors the Go module policy (app_access.go): screens allowed to run payroll calculations.
const payrollCalcModules = ["employees", "payroll", "periods", "cnss", "exports", "hrdocs"];

// Company-wide screens (dashboard, period lifecycle, declarations, exports) are
// refused server-side for accounts limited to some sites.
const allSitesModules = ["overview", "periods", "cnss", "exports"];

function userLimitedToSites(user: User) {
  const sites = user.siteIds;
  return user.role !== "admin" && Boolean(sites?.length) && !sites!.includes("*");
}

function userHasModule(user: User, module: string) {
  if (user.role === "admin") return true;
  if (userLimitedToSites(user) && allSitesModules.includes(module)) return false;
  const allowed = user.allowedModules;
  if (!allowed || allowed.length === 0 || allowed.includes("*")) return true;
  return allowed.includes(module);
}

function Workspace({ user, onLogout }: { user: User; onLogout: () => void }) {
  const canCalculate = payrollCalcModules.some((module) => userHasModule(user, module));
  const [route, setRoute] = useState<Route>("overview"),
    [periods, setPeriods] = useState<Period[]>([]),
    [activePeriod, setActivePeriod] = useState(""),
    [employees, setEmployees] = useState<Employee[]>([]),
    [batch, setBatch] = useState<Batch>(blankBatch),
    [loading, setLoading] = useState(true),
    // "" = the default line, translated at render (the language may change after mount).
    [message, setStatusText] = useState(""),
    [sites, setSites] = useState<Site[]>([
      {
        id: "SITE-01",
        name: "Siège principal",
        address: "",
        cnssAffiliate: "6389408",
        rib: "",
        isLocal: true,
        syncEndpoint: "",
        useWireGuard: true,
        enabled: true,
        lastSyncAt: "",
        color: "#02522A",
        tokenCheckedAt: "",
        tokenCheckStatus: "",
        hasSyncToken: false,
        lastSyncStatus: "local",
      },
    ]),
    [activeSiteId, setActiveSiteId] = useState(() =>
      userLimitedToSites(user) ? user.siteIds![0] : "ALL",
    ),
    // "month": the month's variables (Préparer la paie); "fiche": identity and
    // contract (Collaborateurs).
    // focus: form field opened from the notifications centre (« Compléter »).
    [editing, setEditing] = useState<{ value: Employee; mode: EmployeeDialogMode; focus?: string } | null>(null),
    // Collaborateurs: master records, whatever the month (null = not loaded).
    [directory, setDirectory] = useState<Employee[] | null>(null),
    [directoryLoading, setDirectoryLoading] = useState(false),
    [addingToPeriod, setAddingToPeriod] = useState(false),
    // Solde de tout compte to open prefilled in Documents RH (leaver of the month).
    [stcPrefill, setStcPrefill] = useState<{ employeeId: string; nonce: number } | null>(null),
    // Last collaborateur taken out of the month (« Réintégrer » banner).
    [lastRemoved, setLastRemoved] = useState<{ employee: Employee; period: string } | null>(null),
    // Fiche collaborateur opened from the list of this route (null = the list).
    [employeeFile, setEmployeeFile] = useState<{ employee: Employee; route: Route; scrollTop: number; opener: HTMLElement | null } | null>(null),
    [periodDialog, setPeriodDialog] = useState(false),
    // Full roster reload + recalculation (period switch, import, bulk add…).
    [refresh, setRefresh] = useState(0),
    // Re-checks the blocking notices after any change (full or one-row update).
    [noticesNonce, setNoticesNonce] = useState(0);
  // A new status message makes the « Voir le détail » toast of an earlier save stale.
  const setMessage = useCallback((text: string) => {
    clearWarnings();
    setStatusText(text);
  }, []);
  // The batch is the engine's exact result for the whole roster (see period-patch.ts).
  const batchExactRef = useRef(false),
    // Latest roster/batch and full-load generation, read after the awaits of a
    // one-row update so it never publishes over a newer load or another month.
    rosterRef = useRef<{ employees: Employee[]; batch: Batch; period: string; generation: number }>({
      employees: [],
      batch: blankBatch,
      period: "",
      generation: 0,
    });
  rosterRef.current.employees = employees;
  rosterRef.current.batch = batch;
  rosterRef.current.period = activePeriod;
  const period = periods.find((item) => item.period === activePeriod),
    canEdit = period?.status === "draft";
  async function loadPeriods(select?: string) {
    if (!isNative) {
      const demo = [
        {
          period: "2026-10",
          status: "draft",
          copiedFrom: "2026-09",
          employeeCount: 3,
          grossCentimes: 2980000,
          createdAt: "",
          closedAt: "",
        },
      ];
      setPeriods(demo);
      setActivePeriod("2026-10");
      return;
    }
    const result = (await ListPeriods()) as Period[];
    setPeriods(result);
    setActivePeriod(select || activePeriod || result[0]?.period || "");
  }
  // Anonymous page counts (dropped unless usage statistics are on).
  useEffect(() => trackFeature(`page:${route}`), [route]);
  // Legal tooltips quote the rules of the selected month's year.
  useEffect(() => setLegalPeriod(activePeriod), [activePeriod]);
  // Repaint the app accent to the active site's colour; the "ALL" view and
  // unknown colours fall back to the brand default.
  useEffect(() => {
    applySiteTheme(activeSiteId === "ALL" ? null : siteColorOf(sites, activeSiteId));
  }, [activeSiteId, sites]);
  useEffect(() => {
    const idle = (window as { requestIdleCallback?: (fn: () => void, options?: { timeout: number }) => number }).requestIdleCallback;
    const start = () => void prefetchPages().catch(() => undefined);
    const handle = idle ? idle(start, { timeout: 1500 }) : window.setTimeout(start, 1500);
    return () => (idle ? (window as { cancelIdleCallback?: (id: number) => void }).cancelIdleCallback?.(handle) : window.clearTimeout(handle));
  }, []);
  // A page change starts at the top instead of keeping the previous page's scroll.
  useEffect(() => {
    scrollMainTo(0);
    setEmployeeFile((current) => (current && current.route !== route ? null : current));
  }, [route]);
  // Page changes are transitions: the current page stays on screen until a
  // lazy page is ready, instead of flashing a loading panel of another size.
  // Leaving a settings form with unsaved changes asks first (unsaved-changes.ts).
  const goTo = useCallback((next: Route) => guardLeave(() => startTransition(() => setRoute(next))), []);
  // « Compléter » in the notifications centre: open the record and its field.
  async function completeNotice(target: NoticeTarget) {
    if (target.scope === "employee") {
      const page = isNative ? ((await ListEmployees("", target.entityId, 5)) as unknown as { items: Employee[] }) : { items: [] };
      const found = page.items.find((item) => item.id === target.entityId);
      if (!found) return setMessage(t("app.salarieIntrouvable", { entityId: target.entityId }));
      goTo("employees");
      setEditing({ mode: "fiche", value: found, focus: target.field });
    } else if (target.scope === "company") {
      goTo("settings");
      focusFieldWhenReady(target.field);
    } else if (target.scope === "system") {
      goTo("settings");
      sendNoticeTarget(target);
    } else if (target.scope === "site") {
      goTo("sites");
      sendNoticeTarget(target);
    } else {
      setActivePeriod(target.entityId);
      goTo(target.field === "attendance" ? "attendance" : "payroll");
    }
  }
  const fileOpen = employeeFile !== null && employeeFile.route === route;
  useEffect(() => {
    if (fileOpen) scrollMainTo(0);
  }, [fileOpen]);
  function openEmployeeFile(employee: Employee) {
    const main = document.querySelector(".app-main");
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    // A transition keeps the list on screen until the (prefetched) file renders.
    startTransition(() => setEmployeeFile({ employee, route, scrollTop: main?.scrollTop ?? 0, opener }));
  }
  /** « Nouveau collaborateur » (Collaborateurs page and command palette). */
  function createEmployee() {
    setEditing({
      mode: "fiche",
      value: {
        id: nextEmployeeID([...(directory ?? []), ...employees]),
        firstName: "",
        lastName: "",
        cin: "",
        cnss: "",
        rib: "",
        daysWorked: 26,
        dependants: 0,
        grossCentimes: 600000,
        exemptCentimes: 0,
        advanceCentimes: 0,
        siteId: activeSiteId === "ALL" ? undefined : activeSiteId,
      },
    });
  }
  /** Opens the fiche of an employee by matricule (command palette, recents). */
  async function openEmployeeById(id: string) {
    try {
      const found = isNative
        ? ((await ListEmployees("", id, 5)) as unknown as { items: Employee[] }).items.find((item) => item.id === id)
        : [...(directory ?? []), ...employees, ...demoEmployees].find((item) => item.id === id);
      if (!found) return setMessage(`Salarié ${id} introuvable.`);
      // Route and fiche change together: the file belongs to the route it opened on.
      // Only the employees / payroll pages render a fiche.
      const target = (["employees", "payroll", "cnss", "exports"] as Route[]).find(hasModuleAccess);
      if (!target) return setMessage(`Fiche de ${found.firstName} ${found.lastName} : accès restreint au module Collaborateurs.`);
      const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      guardLeave(() =>
        startTransition(() => {
          setRoute(target);
          setEmployeeFile({ employee: found, route: target, scrollTop: 0, opener });
        }),
      );
    } catch (error) {
      setMessage(friendlyError(error));
    }
  }
  function closeEmployeeFile() {
    const scrollTop = employeeFile?.scrollTop ?? 0;
    const opener = employeeFile?.opener;
    setEmployeeFile(null);
    // Back to the list exactly where it was, focus on the name that opened it.
    requestAnimationFrame(() => {
      scrollMainTo(scrollTop);
      if (opener?.isConnected) opener.focus({ preventScroll: true });
    });
  }
  useEffect(() => {
    loadPeriods()
      .catch((error) => setMessage(friendlyError(error)))
      .finally(() => setLoading(false));
    if (isNative) {
      ListSites()
        .then((res) => {
          if (Array.isArray(res) && res.length > 0) setSites(res as Site[]);
        })
        .catch(() => {});
    }
  }, []);
  // A group join emptied, merged or replaced the data (no restart): reload
  // the sites, the site picker, the months, the lists and the dashboard
  // (throttled). The settings page is not remounted (join progress stays).
  const [dataEpoch, setDataEpoch] = useState(0);
  useEffect(() => {
    if (!isNative) return;
    return subscribeDataReload(async () => {
      const res = (await ListSites()) as Site[];
      if (Array.isArray(res) && res.length > 0) {
        setSites(res);
        // A site-limited account keeps its site (its list is reloaded at the next sign-in).
        setActiveSiteId((current) =>
          current === "ALL" || userLimitedToSites(user) || res.some((site) => site.id === current) ? current : "ALL");
      }
      const result = (await ListPeriods()) as Period[];
      setPeriods(result);
      setActivePeriod((current) => (result.some((item) => item.period === current) ? current : result[0]?.period || ""));
      setDirectory(null);
      setRefresh((value) => value + 1);
      setDataEpoch((value) => value + 1);
      window.dispatchEvent(new Event("site-identities-changed"));
    });
  }, []);
  // Sites without a picker logo show their letterhead logo (Sites → identité).
  // Reloaded when the site list changes (sync, new site) and after a local save.
  const [letterheadLogos, setLetterheadLogos] = useState<Record<string, string>>({});
  useEffect(() => {
    if (!isNative) return;
    let alive = true;
    const load = () =>
      GetSiteLetterheadLogos()
        .then((res) => alive && setLetterheadLogos(res ?? {}))
        .catch(() => {});
    load();
    window.addEventListener("site-identities-changed", load);
    return () => {
      alive = false;
      window.removeEventListener("site-identities-changed", load);
    };
  }, [sites]);
  const pickerSites = useMemo(
    () => withLetterheadLogos(sites, letterheadLogos),
    [sites, letterheadLogos],
  );
  useEffect(() => {
    batchExactRef.current = false;
    rosterRef.current.generation++;
    if (!activePeriod) {
      setEmployees([]);
      setBatch(blankBatch);
      return;
    }
    // A period switch during a multi-page load must not publish the stale roster.
    let cancelled = false;
    const load = async () => {
      const list = !isNative
        ? demoEmployees
        : await loadAllPeriodEmployees(activePeriod);
      if (cancelled) return;
      setEmployees(list);
      if (!list.length) {
        batchExactRef.current = true;
        setBatch(blankBatch);
        return;
      }
      if (isNative && !canCalculate) {
        setBatch(blankBatch);
        return;
      }
      try {
        const next = (isNative
          ? await CalculatePayroll(list as never)
          : localCalc(list)) as Batch;
        if (!cancelled) {
          // Exact engine result: a later edit may patch one row (period-patch.ts).
          batchExactRef.current = isNative;
          setBatch(next);
        }
      } catch (error) {
        if (cancelled) return;
        setMessage(friendlyError(error));
        setBatch(localCalc(list));
      }
    };
    load().catch((error) => !cancelled && setMessage(friendlyError(error)));
    return () => {
      cancelled = true;
    };
  }, [activePeriod, refresh]);
  async function reloadDirectory() {
    setDirectoryLoading(true);
    try {
      setDirectory(await loadAllEmployees());
    } catch (error) {
      setMessage(friendlyError(error));
    } finally {
      setDirectoryLoading(false);
    }
  }
  // Collaborateurs lists the fiches (master records), loaded on first visit.
  useEffect(() => {
    if (route === "employees" && directory === null) void reloadDirectory();
  }, [route, directory]);
  /**
   * After one save: fetches only that collaborateur's month row, recalculates
   * it alone and patches the totals; any doubt falls back to the full reload.
   */
  async function patchMonthRow(month: string, id: string) {
    const generation = rosterRef.current.generation;
    const current = () => rosterRef.current.period === month && rosterRef.current.generation === generation;
    let patched: { employees: Employee[]; batch: Batch } | null = null,
      base: { employees: Employee[]; batch: Batch } | null = null;
    try {
      const fresh = await fetchEmployeeById<Employee>(
        (cursor, prefix, limit) => ListPeriodEmployees(month, cursor, prefix, limit) as unknown as Promise<{ items: Employee[]; nextCursor: string }>,
        id,
      );
      base = { employees: rosterRef.current.employees, batch: rosterRef.current.batch };
      if (fresh && current())
        patched = await patchPeriodRow<Employee, Row, Batch>({
          employees: base.employees,
          batch: base.batch,
          batchExact: batchExactRef.current,
          employee: fresh,
          calculate: canCalculate ? (list) => CalculatePayroll(list as never) as unknown as Promise<Batch> : null,
        });
    } catch {
      patched = null;
    }
    // A full load started meanwhile (or another month is open): it has the new values.
    if (rosterRef.current.period !== month) return;
    if (!patched || !current()) {
      setRefresh((value) => value + 1);
      return;
    }
    // The single calculation ran on the roster read above: another update in
    // the meantime (a second quick save) means the full reload decides.
    const latest = rosterRef.current;
    if (!base || latest.employees !== base.employees || latest.batch !== base.batch) {
      setRefresh((value) => value + 1);
      return;
    }
    latest.employees = patched.employees;
    latest.batch = patched.batch;
    setEmployees(patched.employees);
    setBatch(patched.batch);
    setNoticesNonce((value) => value + 1);
  }
  /** Collaborateurs: refreshes only the saved fiche (full reload if not found). */
  async function patchDirectoryRow(id: string) {
    try {
      const fresh = await fetchEmployeeById<Employee>(
        (cursor, prefix, limit) => ListEmployees(cursor, prefix, limit) as unknown as Promise<{ items: Employee[]; nextCursor: string }>,
        id,
      );
      if (!fresh) return reloadDirectory();
      // A new fiche goes through the full reload (server order by matricule).
      const replaced = directory && replaceEmployee(directory, fresh);
      if (!replaced) return reloadDirectory();
      setDirectory((current) => (current === null ? current : replaceEmployee(current, fresh)?.list ?? current));
    } catch {
      return reloadDirectory();
    }
  }
  /**
   * Saves from the month (variables) or from Collaborateurs (fiche). A fiche
   * already in the draft month, or a new one while a month is in draft, is
   * saved with the month (the new hire is paid this month); otherwise only the
   * fiche changes.
   */
  async function saveEmployee(employee: Employee, mode: EmployeeDialogMode, created = false, base?: Employee) {
    const inMonth = !created && employees.some((item) => item.id === employee.id);
    const isNew = created || (!inMonth && !(directory ?? []).some((item) => item.id === employee.id));
    const toMonth = Boolean(activePeriod && canEdit && (mode === "month" || inMonth || isNew));
    if (mode === "month" && !toMonth) {
      const reason = t("app.selectDraftMonth");
      setMessage(reason);
      throw new Error(reason);
    }
    const saveWarnings: { field: string; message: string }[] = [];
    try {
      if (isNative) {
        // A creation never overwrites: the server numbers an empty matricule
        // (Paramètres › Numérotation) and refuses one already attributed.
        if (created) {
          const result = (await CreateEmployee(employee as never)) as unknown as { employee: Employee; warnings?: { field: string; message: string }[] };
          employee = { ...employee, ...result.employee };
          saveWarnings.push(...(result.warnings ?? []));
        }
        if (toMonth) {
          try {
            const result = (await SavePeriodEmployee(activePeriod, employee as never)) as unknown as { warnings?: { field: string; message: string }[] };
            saveWarnings.push(...(result.warnings ?? []));
          } catch (monthError) {
            if (!created) throw monthError;
            // The fiche exists now: retrying the creation would be refused.
            void reloadDirectory();
            setEditing(null);
            setMessage(t("app.creeeMatriculeNonAjouteeA", { firstName: employee.firstName, lastName: employee.lastName, id: employee.id, activePeriod, monthError: friendlyError(monthError) }));
            return;
          }
        } else if (!created) {
          // Only the fields changed in this form go over the stored fiche
          // (a change received meanwhile on another field is kept).
          const result = (await (base && base.id === employee.id
            ? SaveEmployeeEdit(base as never, employee as never)
            : SaveEmployee(employee as never))) as unknown as { warnings?: { field: string; message: string }[] };
          saveWarnings.push(...(result.warnings ?? []));
        }
        resetSuggestionCache();
        notifyDataChanged(); // the bell re-checks (a fixed field clears its notice)
      }
      if (toMonth) {
        const updatedEmployees = inMonth
          ? employees.map((item) => (item.id === employee.id ? employee : item))
          : [...employees, employee];
        setEmployees(updatedEmployees);
        rosterRef.current.employees = updatedEmployees; // same array the next render publishes
        if (isNative && inMonth) {
          // Only this row and the totals: no full roster round-trip (period-patch.ts).
          await Promise.all([loadPeriods(activePeriod), patchMonthRow(activePeriod, employee.id)]);
        } else if (isNative) {
          // A new row of the month: the server gives its place in the roster.
          await loadPeriods(activePeriod);
          setRefresh((value) => value + 1);
        } else {
          setBatch(localCalc(updatedEmployees));
          if (!inMonth) {
            setPeriods((current) =>
              current.map((item) =>
                item.period === activePeriod
                  ? { ...item, employeeCount: item.employeeCount + 1 }
                  : item,
              ),
            );
          }
        }
      }
      if (directory !== null) {
        if (isNative) void patchDirectoryRow(employee.id);
        else
          setDirectory((current) =>
            (current ?? []).some((item) => item.id === employee.id)
              ? (current ?? []).map((item) => (item.id === employee.id ? employee : item))
              : [...(current ?? []), employee],
          );
      }
      const name = `${employee.firstName} ${employee.lastName}${created ? ` (matricule ${employee.id})` : ""}`;
      const savedMessage =
        mode === "month"
          ? t("app.variablesDeEnregistreesDans", { name, activePeriod })
          : toMonth && isNew
            ? t("app.creeeEtAjouteeALa", { name, activePeriod })
            : toMonth
              ? t("app.ficheDeEnregistreePaieRecalculee", { name, activePeriod })
              : t("app.ficheDeEnregistree", { name });
      // Surface the non-blocking warnings the server returned (saved anyway):
      // a count in the status bar, the list behind « Voir le détail ».
      setMessage(saveWarnings.length ? `${savedMessage} · ${t("warn.count", { count: saveWarnings.length })}` : savedMessage);
      if (saveWarnings.length) {
        const who = `${employee.firstName} ${employee.lastName}`.trim() + (employee.id ? ` (${employee.id})` : "");
        showWarnings({ text: savedMessage, items: saveWarnings.map((warning) => ({ employee: who, reason: warning.message })) });
      }
      setEditing(null);
    } catch (error) {
      const reason = friendlyError(error);
      setMessage(reason);
      throw new Error(reason);
    }
  }
  async function addToPeriod(ids: string[]) {
    if (!activePeriod || !canEdit) throw new Error("Choisissez un mois en brouillon.");
    let added = ids.length;
    if (isNative) {
      added = await AddEmployeesToPeriod(activePeriod, ids);
      await loadPeriods(activePeriod);
      setRefresh((value) => value + 1);
    } else {
      const picked = (directory ?? (await loadAllEmployees())).filter(
        (item) => ids.includes(item.id) && !employees.some((e) => e.id === item.id),
      );
      const updated = [...employees, ...picked];
      added = picked.length;
      setEmployees(updated);
      setBatch(localCalc(updated));
      setPeriods((current) =>
        current.map((item) => (item.period === activePeriod ? { ...item, employeeCount: item.employeeCount + added } : item)),
      );
    }
    setMessage(t("app.collaborateurSAjouteSA", { added, activePeriod }));
    return added;
  }
  /** « Retirer de ce mois »: confirmed; « Réintégrer » is the picker (or the toast action). */
  async function removeFromPeriod(employee: Employee) {
    if (!activePeriod || !canEdit) return;
    const name = `${employee.firstName} ${employee.lastName}`.trim();
    if (!(await confirmDialog({ message: t("roster.removeConfirm", { name, period: activePeriod }), danger: true }))) return;
    try {
      if (isNative) {
        const month = activePeriod, generation = rosterRef.current.generation;
        await RemoveEmployeeFromPeriod(month, employee.id);
        await loadPeriods(month);
        const latest = rosterRef.current;
        const patched =
          latest.period === month && latest.generation === generation
            ? removePeriodRow<Employee, Row, Batch>({
                employees: latest.employees,
                batch: latest.batch,
                batchExact: batchExactRef.current,
                id: employee.id,
                calculated: canCalculate,
              })
            : null;
        if (!patched) {
          if (latest.period === month) setRefresh((value) => value + 1);
        } else {
          latest.employees = patched.employees;
          latest.batch = patched.batch;
          setEmployees(patched.employees);
          setBatch(patched.employees.length ? patched.batch : blankBatch);
          setNoticesNonce((value) => value + 1);
        }
      } else {
        const updated = employees.filter((item) => item.id !== employee.id);
        setEmployees(updated);
        setBatch(localCalc(updated));
      }
      setMessage(t("roster.removed", { name, period: activePeriod }));
      setLastRemoved({ employee, period: activePeriod });
    } catch (error) {
      setMessage(friendlyError(error));
    }
  }
  async function reintegrate() {
    if (!lastRemoved) return;
    const { employee, period: month } = lastRemoved;
    setLastRemoved(null);
    try {
      if (month === activePeriod) await addToPeriod([employee.id]);
    } catch (error) {
      setMessage(friendlyError(error));
    }
  }
  function prepareSTC(employee: Employee) {
    setStcPrefill({ employeeId: employee.id, nonce: Date.now() });
    goTo("hrdocs");
  }
  async function exportEmployees() {
    if (!isNative) return;
    try {
      const count = await ExportEmployeesCSV();
      setMessage(t("emp.exported", { count }));
    } catch (error) {
      if (!/annul/i.test(String(error))) setMessage(friendlyError(error));
    }
  }
  async function importEmployees() {
    try {
      if (!isNative) {
        setMessage(t("app.importCsvDisponibleDansLapplication"));
        return;
      }
      const result = canEdit && activePeriod ? await ImportEmployeesCSVToPeriod(activePeriod) : await ImportEmployeesCSV();
      const notice = employeeImportNotice(result, canEdit && activePeriod ? activePeriod : "");
      setMessage(notice.total ? `${notice.text} · ${t("warn.count", { count: notice.total })}` : notice.text);
      if (notice.items.length) showWarnings(notice);
      setRefresh((value) => value + 1);
      await loadPeriods(activePeriod);
      void reloadDirectory();
    } catch (error) {
      const reason = friendlyError(error);
      // Cancellation is detected on the server text (French), not the translation.
      if (!/annul/i.test(String(error))) setMessage(reason);
    }
  }
  async function createPeriod(value: string, copyFrom: string) {
    try {
      if (isNative) await CreatePeriod({ period: value, copyFrom } as never);
      await loadPeriods(value);
      setPeriodDialog(false);
      setMessage(
        copyFrom
          ? t("toast.periodCreatedFrom", { period: value, from: copyFrom })
          : t("toast.periodCreated", { period: value }),
      );
    } catch (error) {
      setMessage(friendlyError(error));
    }
  }
  async function close() {
    if (!period) return;
    try {
      if (isNative) await ClosePeriod(period.period);
      await loadPeriods(period.period);
      setMessage(t("toast.periodClosed", { period: period.period }));
    } catch (error) {
      setMessage(friendlyError(error));
    }
  }
  async function reopen() {
    if (!period) return;
    try {
      if (isNative) await ReopenPeriod(period.period);
      await loadPeriods(period.period);
      setMessage(t("toast.periodReopened", { period: period.period }));
    } catch (error) {
      setMessage(friendlyError(error));
    }
  }
  async function removePeriod() {
    if (!period) return;
    if (!(await confirmDialog({ message: t("confirm.deletePeriod", { period: period.period }), danger: true }))) return;
    try {
      if (isNative) await DeletePeriod(period.period);
      setActivePeriod("");
      await loadPeriods();
      setMessage(t("toast.periodDeleted", { period: period.period }));
    } catch (error) {
      setMessage(friendlyError(error));
    }
  }
  const navSections: {
    label: string;
    items: [Route, string, string][];
  }[] = [
    {
      label: t("nav.section.documents"),
      items: [
        ["signature", t("nav.signature"), "signature"],
        ["hrdocs", t("nav.hrdocs"), "file"],
      ],
    },
    {
      label: t("nav.section.steering"),
      items: [
        ["overview", t("nav.overview"), "grid"],
        ["employees", t("nav.employees"), "users"],
        ["talents", t("nav.talents"), "graduation"],
        ["payroll", t("nav.payroll"), "calc"],
        ["periods", t("nav.periods"), "calendar"],
      ],
    },
    {
      label: t("nav.section.compliance"),
      items: [
        ["cnss", t("nav.cnss"), "shield"],
        ["exports", t("nav.exports"), "bank"],
      ],
    },
    {
      label: t("nav.section.workshop"),
      items: [
        ["attendance", t("nav.attendance"), "clock"],
        ["devices", t("nav.devices"), "device"],
      ],
    },
  ];
  if (user.role === "admin") {
    navSections[3].items.push(["sites", t("nav.sites"), "network"]);
    navSections[3].items.push(["access", t("nav.access"), "key"]);
  }
  navSections[3].items.push(["settings", t("nav.settings"), "gear"]);
  // Talents has no Go module of its own: gated like employees (modulesEmployeeData).
  const hasModuleAccess = (mod: Route) => (mod === "talents" ? userHasModule(user, "employees") : userHasModule(user, mod));
  const visibleSections = navSections
    .map((s) => ({ ...s, items: s.items.filter(([v]) => hasModuleAccess(v)) }))
    .filter((s) => s.items.length > 0);
  const nav = visibleSections.flatMap((section) => section.items);
  const visibleEmployees = useMemo(
    () =>
      activeSiteId === "ALL"
        ? employees
        : employees.filter((e) => (e.siteId || "SITE-01") === activeSiteId),
    [employees, activeSiteId],
  );
  const visibleDirectory = useMemo(
    () =>
      activeSiteId === "ALL"
        ? (directory ?? [])
        : (directory ?? []).filter((e) => (e.siteId || "SITE-01") === activeSiteId),
    [directory, activeSiteId],
  );
  const rosterIds = useMemo(() => new Set(employees.map((e) => e.id)), [employees]);
  // Stable handlers for the memoised payroll table (a toast no longer re-renders it).
  const editMonth = useStableHandler((value: Employee) => setEditing({ value, mode: "month" }));
  // A closed month's line keeps the matricule it was issued with: its fiche
  // is that of the person, under the matricule they hold now.
  const openFileStable = useStableHandler(async (value: Employee) => {
    if (!isNative || period?.status !== "closed") return openEmployeeFile(value);
    try {
      const current = await ResolvePeriodEmployeeID(period.period, value.id);
      if (!current) {
        setMessage(t("mat.renumberDetached", { id: value.id }));
        return;
      }
      openEmployeeFile(current === value.id ? value : { ...value, id: current });
    } catch {
      openEmployeeFile(value);
    }
  });
  const removeStable = useStableHandler((value: Employee) => void removeFromPeriod(value));
  const prepareSTCStable = useStableHandler(prepareSTC);
  const firstAllowedRoute = nav[0]?.[0];
  const routeAllowed = nav.some((item) => item[0] === route);
  useEffect(() => {
    if (!routeAllowed && firstAllowedRoute) setRoute(firstAllowedRoute);
  }, [routeAllowed, firstAllowedRoute]);
  const activeLabel = nav.find((item) => item[0] === route)?.[1] || "";
  const activeIndex = nav.findIndex((item) => item[0] === route) + 1;
  const sidebarOpen = useSidebarController(user.username, isMac);

  return (
    <GuideProvider page={route} username={user.username} navigate={(next: Route) => guardLeave(() => setRoute(next))}>
    <div className={sidebarOpen ? "app-shell" : "app-shell sidebar-closed"}>
      <aside id={SIDEBAR_ID} className="sidebar">
        <nav aria-label={t("nav.aria")} data-tour="nav">
          {visibleSections.map((section) => (
            <section key={section.label}>
              <small>{section.label}</small>
              {section.items.map(([value, label, icon]) => (
                <button
                  key={value}
                  className={route === value ? "active" : ""}
                  onClick={() => goTo(value)}
                  // Icon rail (sidebar closed): the label is hidden, so it
                  // becomes the tooltip and the accessible name.
                  title={sidebarOpen ? undefined : label}
                  aria-label={sidebarOpen ? undefined : label}
                  aria-current={route === value ? "page" : undefined}
                >
                  <span className="nav-code">
                    {String(
                      nav.findIndex((item) => item[0] === value) + 1,
                    ).padStart(2, "0")}
                  </span>
                  <Icon name={icon} />
                  <span>{label}</span>
                </button>
              ))}
            </section>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <button
            className="account"
            onClick={() => goTo("settings")}
            title={sidebarOpen ? t("nav.settings") : `${user.displayName} · ${roleName(user.role)}`}
            aria-label={sidebarOpen ? undefined : `${user.displayName} · ${roleName(user.role)} — ${t("nav.settings")}`}
          >
            <b>{initials(user.displayName)}</b>
            <span>
              <strong>{user.displayName}</strong>
              <small>{roleName(user.role)}</small>
            </span>
          </button>
          <button
            className="account-logout"
            onClick={onLogout}
            title={t("shell.logout")}
            aria-label={t("shell.logout")}
          >
            <Icon name="logout" />
          </button>
        </div>
      </aside>
      <main className="app-main">
        <header className="topbar">
          <div className="workspace-title">
            <span>RX/{String(activeIndex).padStart(2, "0")}</span>
            <strong>{activeLabel}</strong>
            <small>{t("shell.tagline")}</small>
          </div>
          <div className="topbar-search">
            <CommandPaletteHost
              username={user.username}
              siteId={activeSiteId}
              isAdmin={user.role === "admin"}
              pages={nav.map(([value, label]) => ({ route: value, label }))}
              periods={periods}
              activePeriod={activePeriod}
              sites={userLimitedToSites(user) ? sites.filter((site) => user.siteIds!.includes(site.id)) : sites}
              searchEmployees={searchEmployeesForPalette}
              openEmployee={(id) => void openEmployeeById(id)}
              newEmployee={() => {
                goTo("employees");
                createEmployee();
              }}
              newPeriod={() => setPeriodDialog(true)}
              selectPeriod={setActivePeriod}
              selectSite={setActiveSiteId}
              goTo={(next) => goTo(next as Route)}
            />
          </div>
          <div className="top-actions">
            <span className="save-status">
              <Icon name="check" size={12} />
              <span className="save-status-text">{t("shell.saved")}</span>
            </span>
            {sites.length > 0 && (
              <SitePicker sites={pickerSites} value={activeSiteId} onChange={setActiveSiteId} />
            )}
            <div className="tour-anchor topbar-period" data-tour="period-select">
            <SelectField
              label={t("shell.activePeriod")}
              value={activePeriod}
              set={setActivePeriod}
              compact
              required={false}
            >
              <option value="">{t("shell.choosePeriod")}</option>
              {periods.map((item) => (
                <option key={item.period} value={item.period}>
                  {item.period} ·{" "}
                  {item.status === "closed" ? t("common.closed") : t("common.draft")}
                </option>
              ))}
            </SelectField>
            </div>
            <NotificationBell activeSiteId={activeSiteId} onComplete={(target) => void completeNotice(target)} />
            {/* Fixed slot: the guide button exists on some pages only, the bar must not move. */}
            <span className="topbar-guide-slot">
              <GuideButton />
            </span>
            <button
              className="button primary topbar-new-month"
              data-tour="new-month"
              title={t("shell.newMonth")}
              onClick={() => setPeriodDialog(true)}
            >
              <Icon name="plus" />
              <span className="topbar-button-text">{t("shell.newMonth")}</span>
            </button>
          </div>
        </header>
        <UpdateBanner />
        <UpgradeBackupNoticeBanner />
        <DatabaseNoticeBanner />
        <TelemetryConsentBanner isAdmin={user.role === "admin"} />
        <div className="workspace">
          {loading ? (
            <div className="panel loading">
              <span className="spinner" />
              Chargement…
            </div>
          ) : route === "signature" ? (
            <Suspense
              fallback={
                <div className="panel loading">
                  <span className="spinner" />
                  {t("shell.openingSignature")}
                </div>
              }
            >
              <SignaturePage notify={setMessage} />
            </Suspense>
          ) : route === "sites" ? (
            <SitesPage
              sites={sites}
              reload={async () => {
                if (!isNative) return;
                const res = await ListSites();
                setSites(res as Site[]);
              }}
              notify={setMessage}
            />
          ) : route === "talents" ? (
            <Suspense fallback={<div className="panel loading"><span className="spinner" />{t("common.loading")}</div>}>
              <TalentsPage
                sites={sites}
                activeSiteId={activeSiteId}
                notify={setMessage}
                canEdit={userHasModule(user, "employees") || userHasModule(user, "payroll")}
                canDocs={userHasModule(user, "hrdocs")}
              />
            </Suspense>
          ) : route === "overview" || route === "settings" || route === "hrdocs" ? (
            <Suspense fallback={<div className="panel loading"><span className="spinner" />{t("common.loading")}</div>}>
              {route === "overview" ? (
                <>
                  {user.role === "admin" && <SetupChecklistPanel placement="overview" />}
                  <DashboardScreen key={dataEpoch} navigate={goTo} sites={sites} />
                </>
              ) : route === "settings" ? (
                <CompanySettingsPage isAdmin={user.role === "admin"} notify={setMessage} />
              ) : (
                <HRDocumentsPage employees={visibleEmployees} notify={setMessage} stcPrefill={stcPrefill} />
              )}
            </Suspense>
          ) : route === "access" ? (
            <AccessPage current={user} sites={sites} notify={setMessage} />
          ) : route === "devices" ? (
            <DevicesPage
              employees={visibleEmployees}
              isAdmin={user.role === "admin"}
              notify={setMessage}
            />
          ) : route === "attendance" ? (
            <AttendancePage
              employees={visibleEmployees}
              sites={sites}
              activeSiteId={activeSiteId}
              activePeriod={activePeriod}
              isAdmin={user.role === "admin"}
              notify={setMessage}
              onPayrollChanged={() => {
                // Navette days applied to the month: the roster must not stay stale.
                setRefresh((value) => value + 1);
                loadPeriods(activePeriod).catch((error) => setMessage(friendlyError(error)));
              }}
            />
          ) : route === "periods" ? (
            <PeriodsPage
              periods={periods}
              active={activePeriod}
              select={setActivePeriod}
              create={() => setPeriodDialog(true)}
              reopen={reopen}
              remove={removePeriod}
              open={(target) => goTo(target)}
              canOpen={(target) => nav.some(([id]) => id === target)}
            />
          ) : (
            <>
              {fileOpen && employeeFile && (
                <Suspense fallback={<div className="panel loading employee-file-loading"><span className="spinner" />{t("app.ouvertureDeLaFiche")}</div>}>
                  <EmployeeFilePage
                    employee={employeeFile.employee}
                    siteName={(siteId) => {
                      const site = sites.find((item) => item.id === (siteId || "SITE-01"));
                      return site ? `${site.name} (${site.id})` : siteId || "SITE-01";
                    }}
                    onBack={closeEmployeeFile}
                    notify={setMessage}
                  />
                </Suspense>
              )}
              {/* The list stays mounted (search, scroll) while a file is open. */}
              <div className="page-keep" hidden={fileOpen}>
                {route === "employees" ? (
                  <>
                    <div className="page-title">
                      <div>
                        <span className="eyebrow">{t("app.referentielDuPersonnel")}</span>
                        <h1>{t("nav.employees")}</h1>
                        <p>{t("app.employeesLead")}</p>
                      </div>
                      <div aria-hidden="true" />
                    </div>
                    <EmployeesDirectory
                      employees={visibleDirectory}
                      loading={directoryLoading}
                      rosterIds={rosterIds}
                      period={activePeriod}
                      sites={sites}
                      canEdit
                      onCreate={createEmployee}
                      onImport={() => void importEmployees()}
                      onExport={isNative ? () => void exportEmployees() : undefined}
                      onEdit={(employee) =>
                        // In the draft month, edit the month's row so its values are kept.
                        setEditing({ mode: "fiche", value: (canEdit && employees.find((e) => e.id === employee.id)) || employee })
                      }
                      onOpen={openEmployeeFile}
                    />
                  </>
                ) : (
                <>
                {(route === "payroll" || route === "exports" || route === "cnss") && (
                  <BlockingNoticesBanner
                    key={`${route}-${activeSiteId}-${refresh}-${noticesNonce}`}
                    siteId={activeSiteId}
                    action={route === "payroll" ? t("app.leCalculDeLaPaie") : route === "cnss" ? t("app.laDeclarationCnss") : t("app.lesExports")}
                  />
                )}
                {route === "payroll" && lastRemoved && lastRemoved.period === activePeriod && (
                  // Floating undo toast: appearing/disappearing never pushes the payroll table.
                  <div className="banner action-toast" role="status" data-testid="reintegrate-banner">
                    <div>
                      <strong>
                        {t("roster.removed", {
                          name: `${lastRemoved.employee.firstName} ${lastRemoved.employee.lastName}`.trim(),
                          period: lastRemoved.period,
                        })}
                      </strong>
                    </div>
                    <button type="button" className="button secondary small" onClick={() => void reintegrate()}>
                      {t("roster.reintegrate")}
                    </button>
                    <button type="button" className="button ghost small icon" aria-label={t("common.close")} onClick={() => setLastRemoved(null)}>
                      ×
                    </button>
                  </div>
                )}
                <PayrollPage
                  sites={sites}
                  activeSiteId={activeSiteId}
                  route={route}
                  period={period}
                  employees={employees}
                  batch={batch}
                  canEdit={Boolean(canEdit)}
                  edit={editMonth}
                  open={openFileStable}
                  close={close}
                  reopen={reopen}
                  notify={setMessage}
                  addEmployees={() => setAddingToPeriod(true)}
                  navigate={goTo}
                  removeEmployee={removeStable}
                  prepareSTC={prepareSTCStable}
                />
                </>
                )}
              </div>
            </>
          )}
          <footer className="statusbar">
            <span>
              {t("app.postgresqlPaginationBorneeCalculGo")}
            </span>
            <strong title={message || undefined}>{message || t("shell.privateData")}</strong>
          </footer>
          <WarningsHost />
        </div>
      </main>
      {editing && (
        <EmployeeDialog
          value={editing.value}
          mode={editing.mode}
          focus={editing.focus}
          period={activePeriod}
          sites={sites}
          close={() => setEditing(null)}
          save={(value, created) => saveEmployee(value, editing.mode, created, editing.value)}
          openFiche={
            editing.mode === "month"
              ? () => {
                  const value = editing.value;
                  setEditing(null);
                  goTo("employees");
                  setEditing({ mode: "fiche", value });
                }
              : undefined
          }
        />
      )}{" "}
      {addingToPeriod && period && (
        <AddToPeriodDialog
          period={period.period}
          load={loadAllEmployees}
          rosterIds={rosterIds}
          sites={sites}
          initialSiteId={activeSiteId}
          add={addToPeriod}
          close={() => setAddingToPeriod(false)}
          goToEmployees={() => {
            setAddingToPeriod(false);
            goTo("employees");
          }}
        />
      )}
      {periodDialog && (
        <PeriodDialog
          periods={periods}
          close={() => setPeriodDialog(false)}
          create={createPeriod}
        />
      )}
    </div>
    </GuideProvider>
  );
}

/**
 * Collaborateurs table: virtualised (see virtual-rows) once it holds many employees.
 * Memoised: a keystroke in the search (urgent render) or a toast no longer
 * re-renders and re-sorts the 2,000 rows; it renders again when its rows change.
 */
export const PayrollEmployeeTable = memo(function PayrollEmployeeTable({
  rows,
  canEdit,
  onPayslip,
  onEdit,
  onOpen,
  sites,
  status,
  period,
  onRemove,
  onSTC,
  emptyText,
}: {
  rows: Row[];
  canEdit: boolean;
  /** Text of the empty table (default: no employee in this month). */
  emptyText?: string;
  onPayslip: (row: Row) => void;
  /** Opens the month's variables of the row. */
  onEdit: (employee: Employee) => void;
  /** AAAA-MM of the month shown (exit badge of the leavers of this month). */
  period?: string;
  /** « Retirer de ce mois » (draft month only). */
  onRemove?: (employee: Employee) => void;
  /** Opens the solde de tout compte prefilled for a leaver of this month. */
  onSTC?: (employee: Employee) => void;
  /** Opens the fiche collaborateur (history) when set. */
  onOpen?: (employee: Employee) => void;
  sites?: Site[];
  /** State of a row after « Contrôler » (default: not checked yet). */
  status?: (employeeId: string) => "unchecked" | "ok" | "issue" | "closed";
}) {
  useLocale(); // memo: still re-renders when the interface language changes
  const { sort, onSort } = useSort();
  const sortedRows = useSortedRows(rows, sort, {
    name: (r) => `${r.employee.firstName} ${r.employee.lastName}`,
    days: (r) => r.employee.daysWorked,
    gross: (r) => r.employee.grossCentimes,
    retenues: (r) => r.employeeCnss + r.employeeAmo + r.incomeTax + r.employee.advanceCentimes,
    net: (r) => r.netPay,
    status: (r) => status?.(r.employee.id) ?? "unchecked",
  });
  // Photos: list thumbnails by id; the zoom view lives here, outside the
  // virtual rows, and loads the full-size photo.
  const thumbOf = useEmployeeThumbLookup();
  const [zoom, setZoom] = useState<{ id: string; name: string; src: string } | null>(null);
  const openZoom = (id: string, name: string) => {
    setZoom({ id, name, src: photoSrc(thumbOf(id)) ?? "" });
    void fetchEmployeePhoto(id)
      .then((photo) => photo && setZoom((current) => (current?.id === id ? { ...current, src: photoSrc(photo) ?? current.src } : current)))
      .catch(() => undefined);
  };
  return (
    <>
    <VirtualTable
      scrollClassName="table-scroll tall"
      tableClassName="payroll-table"
      colSpan={7}
      count={sortedRows.length}
      estimate={57}
      head={
        <thead>
          <tr>
            <SortableTh sortKey="name" sort={sort} onSort={onSort}>{t("app.collaborateur")}</SortableTh>
            <SortableTh sortKey="days" className="num col-optional" sort={sort} onSort={onSort}>{t("app.col.days")}</SortableTh>
            <SortableTh sortKey="gross" className="num" sort={sort} onSort={onSort}>{t("app.col.gross")}</SortableTh>
            <SortableTh
              sortKey="retenues"
              className="num"
              sort={sort}
              onSort={onSort}
              after={<LegalTips rules={["cnss", "amo", "irScale"]} />}
            >
              {t("app.retenues")}
            </SortableTh>
            <SortableTh sortKey="net" className="num" sort={sort} onSort={onSort}>{t("app.col.net")}</SortableTh>
            <SortableTh sortKey="status" className="col-status" sort={sort} onSort={onSort}>{t("app.etat")}</SortableTh>
            <th className="col-actions"><span className="visually-hidden">{t("app.actions")}</span></th>
          </tr>
        </thead>
      }
      renderRow={(index, rowProps) => {
        const row = sortedRows[index];
        return (
          <tr key={row.employee.id} {...rowProps}>
            <td>
              <div className="person-cell site-framed" style={siteStyle(siteColorOf(sites, row.employee.siteId))}>
                <PersonAvatar
                  name={`${row.employee.firstName} ${row.employee.lastName}`}
                  src={photoSrc(thumbOf(row.employee.id))}
                  onZoom={() => openZoom(row.employee.id, `${row.employee.firstName} ${row.employee.lastName}`)}
                />
                <span>
                  {onOpen ? (
                    <button
                      type="button"
                      className="person-open"
                      onClick={() => onOpen(row.employee)}
                      title={t("app.ouvrirLaFicheEtLhistorique")}
                    >
                      <strong>
                        {row.employee.firstName} {row.employee.lastName}
                      </strong>
                    </button>
                  ) : (
                    <strong>
                      {row.employee.firstName} {row.employee.lastName}
                    </strong>
                  )}
                  <small>
                    <bdi>{row.employee.id}</bdi> {t("app.cnss")}{"\u00a0"}<bdi>{row.employee.cnss}</bdi>
                    {sites && sites.length > 1 && <> · <SiteChip sites={sites} siteId={row.employee.siteId} /></>}
                    {period && exitMonth(row.employee) === period && (
                      <> · <em className="badge warning" data-testid="exit-badge">{t("roster.exitBadge", { date: formatDisplayDate(row.employee.exitDate ?? "") })}</em></>
                    )}
                    {(row.seniorityWaivedBp ?? 0) > 0 && (
                      <> · <em className="badge warning" data-testid="seniority-waived-badge">{t("pie.seniorityWaivedShort")}</em></>
                    )}
                  </small>
                </span>
              </div>
            </td>
            <td className="num col-optional">{exactDaysWorked(row.employee)}</td>
            <td className="num">{money(row.employee.grossCentimes)}</td>
            <td className="num negative">
              −{" "}
              {money(
                row.employeeCnss +
                  row.employeeAmo +
                  row.incomeTax +
                  row.employee.advanceCentimes,
              )}
            </td>
            <td className="num">
              <strong>{money(row.netPay)}</strong>
            </td>
            <td className="col-status">
              {(() => {
                switch (status?.(row.employee.id) ?? "unchecked") {
                  case "closed":
                    return <em className="badge neutral">{t("ef.closedBadge")}</em>;
                  case "ok":
                    return <em className="badge success">{t("app.controle")}</em>;
                  case "issue":
                    return <em className="badge warning">{t("app.aCorriger")}</em>;
                  default:
                    return <em className="badge neutral">{t("app.aControler")}</em>;
                }
              })()}
            </td>
            <td className="col-actions">
              {/* Fixed slots: secondary actions are icon buttons (label in the
                  tooltip and accessible name), and an absent one keeps its
                  place so the column never changes width from row to row. */}
              <div className="row-actions">
                <button
                  className="button secondary small"
                  onClick={() => onPayslip(row)}
                  title={t("app.afficherEtImprimerLeBulletin")}
                >
                  {t("app.bulletin")}
                </button>
                <button
                  className="button secondary small"
                  disabled={!canEdit}
                  onClick={() => onEdit(row.employee)}
                  title={t("app.joursHeuresSupplementairesPrimesEt")}
                >
                  {t("app.variables")}
                </button>
                {onSTC && period && exitMonth(row.employee) === period ? (
                  <button
                    type="button"
                    className="icon-button"
                    onClick={() => onSTC(row.employee)}
                    title={t("roster.prepareStc")}
                    aria-label={t("roster.prepareStc")}
                  >
                    <Icon name="stc" size={15} />
                  </button>
                ) : (
                  <span className="row-action-slot" aria-hidden="true" />
                )}
                {onRemove && canEdit ? (
                  <button
                    type="button"
                    className="icon-button"
                    onClick={() => onRemove(row.employee)}
                    title={t("roster.removeTitle")}
                    aria-label={t("roster.remove")}
                  >
                    <Icon name="trash" size={15} />
                  </button>
                ) : (
                  <span className="row-action-slot" aria-hidden="true" />
                )}
              </div>
            </td>
          </tr>
        );
      }}
      after={
        sortedRows.length === 0 && (
          <div className="empty-table">{emptyText ?? t("app.aucunSalarieDansCettePeriode")}</div>
        )
      }
    />
    {zoom && zoom.src && <PhotoLightbox src={zoom.src} name={zoom.name} onClose={() => setZoom(null)} />}
    </>
  );
});

function PayrollPage({
  route,
  period,
  employees,
  batch,
  canEdit,
  edit,
  open,
  close,
  reopen,
  notify,
  addEmployees,
  navigate,
  sites,
  activeSiteId,
  removeEmployee,
  prepareSTC,
}: {
  sites?: Site[];
  /** Site selector of the header ("ALL" = every site): scope of the exports. */
  activeSiteId?: string;
  /** « Retirer de ce mois » (confirmed, reversible with « Réintégrer »). */
  removeEmployee?: (value: Employee) => void;
  /** Opens the STC of a leaver of the month (Documents RH). */
  prepareSTC?: (value: Employee) => void;
  route: Route;
  period?: Period;
  employees: Employee[];
  batch: Batch;
  canEdit: boolean;
  edit: (value: Employee) => void;
  /** Opens the fiche collaborateur from the table. */
  open?: (value: Employee) => void;
  close: () => void;
  reopen: () => void;
  notify: (value: string) => void;
  /** Opens « Ajouter des collaborateurs » (existing fiches only). */
  addEmployees?: () => void;
  navigate?: (route: Route) => void;
}) {
  const [search, setSearch] = useState(""),
    // Result of « Contrôler » (null = not run since the last change).
    [issues, setIssues] = useState<{ employeeId: string; field: string; message: string }[] | null>(null),
    [confirmClose, setConfirmClose] = useState(false),
    [busy, setBusy] = useState(false),
    [format, setFormat] = useState("simt500"),
    [cnssResult, setCNSSResult] = useState<CNSSResult | null>(null),
    [cnssIssue, setCNSSIssue] = useState<CNSSErrorNotice | null>(null),
    [payslipRow, setPayslipRow] = useState<Row | null>(null),
    [showLivre, setShowLivre] = useState(false),
    // « Période du virement » (bank transfers only): back to the whole month for each pay month.
    [transferSlice, setTransferSlice] = useState<TransferSlice>(WHOLE_MONTH);
  useEffect(() => setTransferSlice(WHOLE_MONTH), [period?.period]);
  const exportFeedback = useExportFeedback(notify);
  // e-BDS: the lines left out are listed in the same panel (the status bar
  // message is the existing BDS summary, so no second notify here).
  const cnssFeedback = useExportFeedback();
  // Typing stays responsive: the 2000-row filter re-runs at lower priority.
  const deferredSearch = useDeferredValue(search);
  // « Préparer la paie » lists only the site picked in the header (all when « Tous les sites »).
  const siteOnly = route === "payroll" && activeSiteId && activeSiteId !== "ALL" ? activeSiteId : "";
  const scoped = useMemo(
    () => (siteOnly ? batch.rows.filter((row) => employeeSiteId(row.employee) === siteOnly) : batch.rows),
    [batch, siteOnly],
  );
  const siteRowCount = scoped.length;
  const rows = useMemo(() => {
    const query = deferredSearch.toLowerCase().trim();
    return query
      ? scoped.filter((row) =>
          `${row.employee.firstName} ${row.employee.lastName} ${row.employee.id}`
            .toLowerCase()
            .includes(query),
        )
      : scoped;
  }, [scoped, deferredSearch]);
  const cnssReadiness = useMemo(
    () =>
      buildCNSSReadiness(
        employees,
        period?.status ?? "open",
        period?.employeeCount ?? employees.length,
      ),
    [employees, period?.employeeCount, period?.status],
  );
  // Stable while the control result and the month status are unchanged (memoised table).
  const periodClosed = period?.status === "closed";
  const rowStatus = useMemo(() => {
    const flagged = new Set((issues ?? []).map((issue) => issue.employeeId));
    return (id: string): "unchecked" | "ok" | "issue" | "closed" =>
      periodClosed ? "closed" : issues === null ? "unchecked" : flagged.has(id) ? "issue" : "ok";
  }, [issues, periodClosed]);
  // A new roster or new values make the previous control result obsolete.
  useEffect(() => {
    setIssues(null);
    setConfirmClose(false);
  }, [employees]);
  async function validate() {
    setBusy(true);
    try {
      const found = isNative
        ? ((await ValidatePayroll(employees as never)) as { employeeId: string; field: string; message: string }[])
        : employees.flatMap((employee) =>
            validateEmployee(employee)
              .filter((issue) => issue.severity === "error")
              .map((issue) => ({ employeeId: employee.id, field: String(issue.field), message: issue.message })),
          );
      setIssues(found ?? []);
      notify(
        found?.length
          ? t("app.anomalieSACorrigerAvant", { foundCount: found.length })
          : t("app.salariesControlesAucuneAnomalie", { employeesCount: employees.length }),
      );
    } catch (error) {
      notify(friendlyError(error));
    } finally {
      setBusy(false);
    }
  }
  async function cnss() {
    if (!period) return;
    if (!cnssReadiness.canGenerate) {
      setCNSSIssue({
        code: "BDS-010",
        title: "Précontrôle bloquant",
        detail: t("app.corrigezAnomalieSAfficheeS", { errorsCount: cnssReadiness.errors.length }),
        cancelled: false,
      });
      notify(t("app.bdsBloqueCorrigezLesAnomalies"));
      return;
    }
    setBusy(true);
    setCNSSIssue(null);
    setCNSSResult(null);
    cnssFeedback.dismiss();
    try {
      if (!isNative) {
        setCNSSIssue({
          code: "BDS-DEMO",
          title: "Aperçu du parcours",
          detail:
            "La sélection du préétabli et l’écriture du fichier sont disponibles dans l’application bureau.",
          cancelled: true,
        });
        notify(t("app.assistantEBdsDisponibleDans"));
        return;
      }
      const result = (await GenerateCNSSBDS(period.period)) as CNSSResult;
      setCNSSResult(result);
      const left = result.warnings ?? [];
      if (left.length)
        cnssFeedback.show({
          tone: "warning",
          title: t("cnssopt.leftOutTitle", { count: left.length }),
          detail: t("cnssopt.leftOutDetail"),
          warnings: left,
        });
      if (!result.path) {
        // No file written (nobody declarable): the reason and the situation choice are shown.
        notify(left[0] ? formatExportWarning(left[0]) : t("err.unknown"));
        return;
      }
      const capped = result.daysCapped ?? [];
      notify(
        t("app.bdsGenereSalariesEntrantS", { employeeCount: result.employeeCount, entrantCount: result.entrantCount }) +
          (capped.length
            ? ` — ${t("cnssopt.daysCappedWarning", { count: capped.length, ids: capped.slice(0, 5).join(", ") + (capped.length > 5 ? "…" : "") })}`
            : ""),
      );
    } catch (error) {
      const issue = describeCNSSError(error);
      setCNSSIssue(issue);
      notify(`${issue.code} · ${issue.title}`);
    } finally {
      setBusy(false);
    }
  }
  // Exports follow the site selector of the header (payroll-export.ts).
  const scope = exportScope(employees, sites, activeSiteId);
  // On « Préparer la paie » and « Exports bancaires » the tiles show the picked site, not the company.
  const siteTiles = (route === "exports" || route === "payroll") && scope.siteId !== "ALL" ? scopeTotals(batch.rows, scope.siteId) : null;
  async function exportCompany(exportFormat: string) {
    const fallback = { name: "Mon entreprise", affiliateCnss: "", rib: "", participant: "" };
    if (!isNative) return fallback;
    return exportCompanyFor(await GetCompanySettings(), scope.site, BANK_TRANSFER_FORMATS.has(exportFormat));
  }
  // Every click ends in the floating result (export-feedback.tsx): success with
  // the warnings listed, cancelled, or the error — never nothing.
  const blocked = (title: string, detail?: string) => exportFeedback.show({ tone: "error", title, detail, warnings: [] });
  async function exportFile() {
    if (!period) return blocked("Aucune période de paie ouverte", "Créez ou ouvrez une période avant d’exporter.");
    if (!scope.employees.length) return blocked(t("app.aucunSalarieAExporterPour", { scopeLabel: scope.label, period: period.period }));
    const slice = transferSliceDays(transferSlice, format);
    if (slice.error) return blocked(slice.error);
    setBusy(true);
    try {
      await exportFeedback.run(
        async () => {
          const input = {
            format,
            company: await exportCompany(format),
            employees: scope.employees,
            period: period.period,
            executionDate: `${period.period}-28`,
            batchNumber: 1,
            startDay: slice.startDay,
            endDay: slice.endDay,
          };
          if (!isNative) return null;
          const preview = await PreviewExport(input as never);
          notify(t("app.controleLigneSChoisissezOu", { name: preview.name, scopeLabel: scope.label, recordCount: preview.recordCount, format: exportTotalLabel(format), totalCentimes: money(preview.totalCentimes) }));
          const saved = (await SaveExport(input as never)) as { path: string; recordCount: number; totalCentimes: number; warnings?: ExportWarning[] };
          return { name: preview.name, ...saved };
        },
        (saved) =>
          saved
            ? { title: exportSavedMessage(format, scope.label, saved), warnings: saved.warnings }
            : { title: t("app.apercuPret", { format: format.toUpperCase() }) },
      );
    } finally {
      setBusy(false);
    }
  }
  async function exportStream(streamFormat: "csv" | "simt500") {
    if (!period) return blocked("Aucune période de paie ouverte", "Créez ou ouvrez une période avant d’exporter.");
    setBusy(true);
    try {
      await exportFeedback.run(
        async () => {
          if (!isNative) return null;
          return (await SaveAllEmployeesExport({
            format: streamFormat,
            company: await exportCompany(streamFormat),
            period: period.period,
            executionDate: `${period.period}-28`,
            batchNumber: 1,
            siteId: scope.siteId,
          } as never)) as { recordCount?: number; totalCentimes?: number; warnings?: ExportWarning[] };
        },
        (res) =>
          res
            ? {
                title: t("app.exportMassifTermineLigneS", { scopeLabel: scope.label, recordCount: res.recordCount ?? 0, totalCentimes: money(res.totalCentimes ?? 0) }),
                warnings: res.warnings,
              }
            : { title: t("app.exportMassifPretPour", { streamFormat: streamFormat.toUpperCase(), period: period.period }) },
      );
    } finally {
      setBusy(false);
    }
  }
  if (!period) return <EmptyState />;
  const active = period.period;

  return (
    <>
      <div className="page-title">
        <div>
          <span className="eyebrow">{t("app.monthlyPayEyebrow", { period: active })}</span>
          <h1>
            {route === "overview"
              ? t("app.votrePaieEstPreteA", { active })
              : route === "employees"
                ? t("nav.employees")
                : route === "cnss"
                  ? t("app.declarationEBds")
                  : route === "exports"
                    ? t("nav.exports")
                    : t("nav.payroll")}
          </h1>
          <p>
            {period.status === "closed"
              ? t("app.cettePeriodeEstClotureeRouvrez")
              : t("app.lesModificationsSontEnregistreesUniqueme")}
            {(batch.rulesWarnings ?? []).map((warning) => (
              <span key={warning} className="rules-warning" role="note" data-testid="rules-warning">
                {" "}
                · {warning}
              </span>
            ))}
            {(() => {
              // Prime d'ancienneté set aside: warned, never blocked.
              const waived = batch.rows.filter((row) => (row.seniorityWaivedBp ?? 0) > 0).length;
              return waived > 0 ? (
                <span className="rules-warning" role="note" data-testid="seniority-waived-note">
                  {" "}
                  · {t("pay.seniorityWaivedCount", { count: waived })}
                </span>
              ) : null;
            })()}
          </p>
        </div>
        <div data-tour="payroll-actions">
          {period.status === "closed" ? (
            <button className="button secondary" onClick={reopen}>
              {t("app.rouvrirLaPeriode")}
            </button>
          ) : route === "payroll" && (
            // Contrôler and Clôturer belong to « Préparer la paie » only.
            confirmClose ? (
              <span className="close-confirm" role="group" aria-label={t("app.confirmerLaCloture")}>
                <small>
                  {issues?.length
                    ? t("app.anomalieSNonCorrigeeS", { issuesCount: issues.length })
                    : ""}
                  {period.employeeCount} bulletin(s) figés · net {money(batch.netTotalCentimes)}
                </small>
                <button className="button secondary" onClick={() => setConfirmClose(false)}>
                  {t("common.cancel")}
                </button>
                <button
                  className="button primary"
                  onClick={() => {
                    setConfirmClose(false);
                    close();
                  }}
                >
                  {t("app.confirmerLaCloture")}
                </button>
              </span>
            ) : (
              <>
                <button
                  className="button secondary"
                  onClick={validate}
                  disabled={busy}
                >
                  {t("app.controler")}
                </button>
                <button className="button primary" onClick={() => setConfirmClose(true)} disabled={!employees.length}>
                  {t("app.cloturerLeMois")}
                </button>
              </>
            )
          )}
        </div>
      </div>
      {route === "payroll" && period.status !== "closed" && (
        // Own reserved line under the title: the sentence never widens the actions
        // column, so picking a site moves neither the buttons nor the title text.
        <small className={`close-scope-note${siteOnly ? " is-visible" : ""}`} aria-hidden={!siteOnly} data-testid="close-scope-note">
          {siteOnly ? t("app.closeAllSites", { site: scope.label }) : " "}
        </small>
      )}
      {period.status === "closed" && (
        <div className="banner brand">
          <Icon name="lock" />
          <div>
            <strong>{t("app.periodeCloturee")}</strong>
            <small>
              Les exports restent accessibles; toute modification exige une
              réouverture.
            </small>
          </div>
        </div>
      )}
      <div className="metrics" data-tour="payroll-metrics">
        <Metric
          label={t("app.netAPayer")}
          value={money(siteTiles?.netCentimes ?? batch.netTotalCentimes)}
          detail={siteTiles ? `Virements · ${scope.label}` : t("app.virementsDuMois")}
        />
        <Metric
          label={t("app.masseSalariale")}
          value={money(siteTiles?.grossCentimes ?? batch.grossTotalCentimes)}
          detail={siteTiles ? `Brut · ${scope.label}` : t("app.brutMensuel")}
        />
        <Metric
          label={t("app.chargesEmployeur")}
          value={money(siteTiles?.employerChargesCentimes ?? batch.employerChargesTotal)}
          detail="CNSS · AMO · AF · TFP"
          rule="employerCharges"
        />
        <Metric
          label={t("app.collaborateurs")}
          value={String(siteTiles ? siteTiles.count : period.employeeCount || employees.length)}
          detail={siteTiles ? t("app.auTotal", { scopeLabel: scope.label, employeesCount: employees.length }) : t("app.chargeSALecran", { employeesCount: employees.length })}
        />
      </div>
      {route === "cnss" ? (
        <CNSSWorkbench
          period={period}
          employees={employees}
          readiness={cnssReadiness}
          result={cnssResult}
          issue={cnssIssue}
          busy={busy}
          generate={cnss}
          feedback={<ExportFeedback feedback={cnssFeedback.feedback} dismiss={cnssFeedback.dismiss} />}
        />
      ) : route === "exports" ? (
        <>
          <section className="panel export-panel" data-tour="export-formats">
            <div className="export-head">
              <div>
                <h2 className="export-title">
                  {t("app.remiseBancaireBordereaux")}
                  {/* Same line as the title: switching format never moves the cards below. */}
                  {ruleForExportFormat(format) && <LegalTip rule={ruleForExportFormat(format)!} />}
                </h2>
                <p>{t("app.choisissezLeFormatConfirmePar")}</p>
                <p className="export-scope" data-testid="export-scope">
                  Périmètre : <strong>{scope.label}</strong> · {scope.employees.length} salarié(s)
                  {scope.site?.rib ? t("app.ribDuSite2") : ""}
                </p>
              </div>
            </div>
            <div className="format-picker" role="group" aria-label={t("app.formatDexport")}>
              {[
                ["simt500", "SIMT 500", "TXT"],
                ["csv", "CSV universel", "CSV"],
                ["iso20022", "ISO 20022", "XML"],
                ["cnss-control", "Bordereau CNSS", "TXT"],
                ["sage100", "Sage 100 Compta i7", "TXT ANSI"],
                ["livre", "Livre de paie", "CSV"],
              ].map((item) => (
                <button
                  key={item[0]}
                  type="button"
                  className={format === item[0] ? "selected" : ""}
                  aria-pressed={format === item[0]}
                  onClick={() => setFormat(item[0])}
                >
                  <small>{item[2]}</small>
                  <span>{item[1]}</span>
                </button>
              ))}
            </div>
            <TransferSliceControl
              format={format}
              period={active}
              value={transferSlice}
              onChange={setTransferSlice}
              disabled={busy}
            />
            <div className="export-actions">
              <button
                className="button primary"
                onClick={exportFile}
                disabled={busy}
              >
                {t("app.controlerEtExporter")}
              </button>
              <button
                className="button secondary export-stream"
                onClick={() => exportStream(format === "simt500" ? "simt500" : "csv")}
                disabled={busy}
                title={t("app.exporteTouteLaPeriodeEn")}
              >
                Export massif ({format === "simt500" ? "SIMT500 ZIP" : t("app.csvStreaming")})
              </button>
              <button
                className="button secondary"
                disabled={busy || !period}
                title={t("app.cumulsAnnuelsParSalarieBase")}
                onClick={async () => {
                  if (!period) return;
                  const year = period.period.slice(0, 4);
                  setBusy(true);
                  try {
                    await exportFeedback.run(
                      async () => (isNative ? await SaveAnnualSummary(year) : null),
                      (path) => ({ title: path ? t("app.etatAnnuelEnregistre", { path }) : `Aperçu : état annuel ${year} disponible dans l’application bureau.` }),
                    );
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                État annuel {period ? period.period.slice(0, 4) : ""}
              </button>
              <button
                className="button secondary"
                onClick={() => setShowLivre((v) => !v)}
              >
                {showLivre ? t("app.masquerLeLivreDePaie") : t("app.livreDePaieArt370")}
              </button>
              <PayslipExportActions period={active} notify={notify} disabled={!batch.rows.length} />
            </div>
            <ExportFeedback feedback={exportFeedback.feedback} dismiss={exportFeedback.dismiss} />
            {siteTiles && (
              <p className="export-scope" data-testid="export-scope-note">
                « Contrôler et exporter » et l’export massif suivent le site sélectionné ; le Livre de paie, les bulletins et
                l’état annuel couvrent tous les sites autorisés.
              </p>
            )}
          </section>
          <BatchExportActions
            key={active}
            format={format}
            siteId={scope.siteId}
            scopeLabel={scope.label}
            defaultPeriod={active}
            resolveCompany={() => exportCompany(format)}
            notify={notify}
            feedback={exportFeedback}
          />
          {showLivre && (
            <section className="panel table-panel livre-panel">
              <div className="panel-head">
                <div>
                  <h2>Livre de paie MENSUEL · {active}{siteTiles ? t("app.tousLesSites2") : ""}</h2>
                  <p>Ventilation par salarié et rubriques Sage 100 Paie & RH ({batch.rulesVersion}) · Édition en MAD.</p>
                </div>
                <div className="table-actions">
                  <LivreExportActions period={active} notify={notify} disabled={!batch.rows.length} />
                </div>
              </div>
              <div className="table-scroll">
                <table className="livre-table">
                  <thead>
                    <tr>
                      <th>{t("app.rubriques")}</th>
                      {batch.rows.map((r) => (
                        <th key={r.employee.id}>
                          <div>{r.employee.id}</div>
                          <small>{r.employee.lastName} {r.employee.firstName}</small>
                        </th>
                      ))}
                      <th>{t("app.total")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr>
                      <td>10 · Jours travaillés <LegalTip rule="daysWorked" /></td>
                      {batch.rows.map((r) => <td key={r.employee.id}>{exactDaysWorked(r.employee).toFixed(2)}</td>)}
                      <td><strong>{batch.rows.reduce((s, r) => s + exactDaysWorked(r.employee), 0).toFixed(2)}</strong></td>
                    </tr>
                    <tr>
                      <td>30 · Salaire de Base</td>
                      {batch.rows.map((r) => <td key={r.employee.id}>{money(r.employee.grossCentimes - r.employee.exemptCentimes)}</td>)}
                      <td><strong>{money(batch.rows.reduce((s, r) => s + r.employee.grossCentimes - r.employee.exemptCentimes, 0))}</strong></td>
                    </tr>
                    <tr>
                      <td>5010 · Indemnité de Transport / Exonéré <LegalTip rule="exempt" /></td>
                      {batch.rows.map((r) => <td key={r.employee.id}>{money(r.employee.exemptCentimes)}</td>)}
                      <td><strong>{money(batch.rows.reduce((s, r) => s + r.employee.exemptCentimes, 0))}</strong></td>
                    </tr>
                    <tr className="subtotal">
                      <td><strong>{t("app.totalBrut")}</strong></td>
                      {batch.rows.map((r) => <td key={r.employee.id}><strong>{money(r.employee.grossCentimes)}</strong></td>)}
                      <td><strong>{money(batch.grossTotalCentimes)}</strong></td>
                    </tr>
                    <tr>
                      <td>7010 · Cotisation CNSS ({formatRate(ENGINE_RULES.cnss.employeeRateBp)}) <LegalTip rule="cnss" /></td>
                      {batch.rows.map((r) => <td key={r.employee.id}>{money(r.employeeCnss)}</td>)}
                      <td><strong>{money(batch.rows.reduce((s, r) => s + r.employeeCnss, 0))}</strong></td>
                    </tr>
                    <tr>
                      <td>7020 · Cotisation AMO ({formatRate(ENGINE_RULES.amo.employeeRateBp)}) <LegalTip rule="amo" /></td>
                      {batch.rows.map((r) => <td key={r.employee.id}>{money(r.employeeAmo)}</td>)}
                      <td><strong>{money(batch.rows.reduce((s, r) => s + r.employeeAmo, 0))}</strong></td>
                    </tr>
                    <tr>
                      <td>7950 · Frais Professionnels <LegalTip rule="professionalExpense" /></td>
                      {batch.rows.map((r) => <td key={r.employee.id}>{money(r.professionalExpense ?? 0)}</td>)}
                      <td><strong>{money(batch.rows.reduce((s, r) => s + (r.professionalExpense ?? 0), 0))}</strong></td>
                    </tr>
                    <tr>
                      <td>8010 · Prélèvement IGR / IR Net <LegalTips rules={["irScale", "family"]} /></td>
                      {batch.rows.map((r) => <td key={r.employee.id}>{money(r.incomeTax)}</td>)}
                      <td><strong>{money(batch.incomeTaxTotal)}</strong></td>
                    </tr>
                    <tr>
                      <td>9000 · Avance sur Salaire</td>
                      {batch.rows.map((r) => <td key={r.employee.id}>{r.employee.advanceCentimes > 0 ? `-${money(r.employee.advanceCentimes)}` : "0,00"}</td>)}
                      <td><strong>-{money(batch.rows.reduce((s, r) => s + r.employee.advanceCentimes, 0))}</strong></td>
                    </tr>
                    <tr className="subtotal">
                      <td><strong>90540 · Net à Payer</strong></td>
                      {batch.rows.map((r) => <td key={r.employee.id}><strong>{money(r.netPay)}</strong></td>)}
                      <td><strong>{money(batch.netTotalCentimes)}</strong></td>
                    </tr>
                    <tr>
                      <td>{t("app.cotisationsPatronalesSociales")} <LegalTip rule="employerCharges" /></td>
                      {batch.rows.map((r) => <td key={r.employee.id}>{money(r.employerCost - r.employee.grossCentimes)}</td>)}
                      <td><strong>{money(batch.employerChargesTotal)}</strong></td>
                    </tr>
                    <tr>
                      <td>{t("app.congesAcquisDansLeMois")} <LegalTip rule="leave" /></td>
                      {batch.rows.map((r) => <td key={r.employee.id}>{formatAmount(ENGINE_RULES.leave.daysPerMonth)}</td>)}
                      <td><strong>{formatAmount(batch.rows.length * ENGINE_RULES.leave.daysPerMonth)}</strong></td>
                    </tr>
                    <tr>
                      <td><strong>{t("app.coutTotalEmployeur")}</strong></td>
                      {batch.rows.map((r) => <td key={r.employee.id}><strong>{money(r.employerCost)}</strong></td>)}
                      <td><strong>{money(batch.employerCostCentimes)}</strong></td>
                    </tr>
                  </tbody>
                  <tfoot>
                    <tr>
                      <th>Nombre de salariés : {batch.rows.length}</th>
                      <th colSpan={batch.rows.length} />
                      <th>ETP : {batch.rows.length.toFixed(2)}</th>
                    </tr>
                  </tfoot>
                </table>
              </div>
            </section>
          )}
        </>
      ) : (
        <>
          <section className="panel table-panel" data-tour="payroll-table">
            <div className="panel-head">
              <div>
                <h2>{t("app.payOf", { period: active })}{siteOnly ? ` · ${scope.label}` : ""}</h2>
                <p>{t("app.joursHeuresSupplementairesPrimesEt2")}</p>
              </div>
              <div className="table-actions" data-tour="payroll-add">
                <SearchField value={search} set={setSearch} />
                <button
                  className="button primary"
                  onClick={addEmployees}
                  disabled={!canEdit || !addEmployees}
                  title={t("app.choisirDesCollaborateursExistantsLa")}
                >
                  {t("app.ajouterDesCollaborateurs")}
                </button>
              </div>
            </div>
            <PayrollEmployeeTable
              rows={rows}
              canEdit={canEdit}
              onPayslip={setPayslipRow}
              onEdit={edit}
              onOpen={open}
              sites={sites}
              period={period.period}
              onRemove={period.status === "draft" ? removeEmployee : undefined}
              onSTC={prepareSTC}
              status={rowStatus}
              emptyText={siteOnly && !siteRowCount ? t("ng.aucunSalariePourCeSite") : undefined}
            />
            <div className="panel-foot">
              <span>
                {t("app.shownOf", { count: rows.length, total: siteOnly ? siteRowCount : period.employeeCount })}
              </span>
              <span>{issues === null ? t("app.controlezAvantDeCloturer") : issues.length ? `${issues.length} anomalie(s)` : t("app.controleSansAnomalie")}</span>
            </div>
          </section>
          {/* Below the table: running « Contrôler » never pushes the table down. */}
          {issues && issues.length > 0 && (
            <section className="panel control-issues" role="region" aria-label={t("app.anomaliesDuControle")}>
              <div className="panel-head">
                <div>
                  <h2>{issues.length} anomalie(s) à corriger</h2>
                  <p>{t("app.cliquezSurUnCollaborateurPour")}</p>
                </div>
              </div>
              <ul>
                {issues.slice(0, 50).map((issue, index) => {
                  const employee = employees.find((e) => e.id === issue.employeeId);
                  return (
                    <li key={`${issue.employeeId}-${issue.field}-${index}`}>
                      <button
                        type="button"
                        className="link-button"
                        disabled={!employee || !canEdit}
                        onClick={() => employee && edit(employee)}
                      >
                        {employee ? `${employee.firstName} ${employee.lastName}` : issue.employeeId} ({issue.employeeId})
                      </button>{" "}
                      · {translateKnown(issue.message)}
                      {ruleForIssue(issue.field, issue.message) && <LegalTip rule={ruleForIssue(issue.field, issue.message)!} />}
                    </li>
                  );
                })}
              </ul>
            </section>
          )}
          <ol className="payroll-steps" aria-label={t("app.etapesDeLaPaie")}>
            <li className={employees.length ? "done" : ""}>
              <b>{t("app.step.employees")}</b>
              <span>{t("app.inPayroll", { count: period.employeeCount, period: active })}</span>
            </li>
            <li>
              <b>{t("app.step.attendance")}</b>
              <span>{t("app.navetteDuMoisPuisAppliquer")}</span>
              {navigate && <button type="button" className="link-button" onClick={() => navigate("attendance")}>{t("app.ouvrirLePointage")}</button>}
            </li>
            <li>
              <b>{t("app.step.variables")}</b>
              <span>{t("app.primesHeuresSupAvancesVariables")}</span>
            </li>
            <li className={issues !== null && issues.length === 0 ? "done" : ""}>
              <b>{t("app.step.control")}</b>
              <span>{issues === null ? t("app.pasEncoreControle") : issues.length ? `${issues.length} anomalie(s)` : t("app.aucuneAnomalie")}</span>
            </li>
            <li className={period.status === "closed" ? "done" : ""}>
              <b>{t("app.step.close")}</b>
              <span>{period.status === "closed" ? t("app.moisCloture") : t("app.cloturezPuisDeclarezEtVirez")}</span>
              {navigate && <button type="button" className="link-button" onClick={() => navigate("exports")}>{t("app.ouvrirLesExports")}</button>}
            </li>
          </ol>
        </>
      )}
      {payslipRow && (
        <PayslipDialog
          row={payslipRow}
          period={active}
          rulesVersion={batch.rulesVersion}
          close={() => setPayslipRow(null)}
          notify={notify}
        />
      )}
    </>
  );
}

async function loadPayslipCompany(): Promise<PayslipCompany> {
  if (!isNative) return { name: "" };
  const c = await GetCompanySettings();
  return { name: c.name, address: c.address, city: c.city, affiliateCnss: c.affiliateCnss, ice: c.ice };
}

async function loadPayslipCumuls(period: string, employeeId: string): Promise<PayslipCumuls> {
  if (!isNative) throw new Error("hors application");
  return GetEmployeeCumuls(period, employeeId);
}

function PayslipDialog({
  row,
  period,
  rulesVersion,
  close,
  notify,
}: {
  row: Row;
  period: string;
  rulesVersion: string;
  close: () => void;
  notify: (value: string) => void;
}) {
  const e = row.employee;
  // Part-month bulletin (desktop app): the backend prorates the month like the
  // part-month transfer; the whole month keeps the on-screen calculation.
  const [slice, setSlice] = useState<TransferSlice>(WHOLE_MONTH);
  const [preview, setPreview] = useState<{ key: string; view: PayslipView } | null>(null);
  const [viewError, setViewError] = useState("");
  const range = sliceDays(slice);
  const partial = Boolean(range.startDay && range.endDay);
  const rangeKey = `${period}:${range.startDay}-${range.endDay}`;
  // The last preview stays on screen while the next one loads (no flash).
  const view = partial && preview?.view.partial ? preview.view : null;
  useEffect(() => {
    setViewError(range.error ?? "");
    if (!isNative || !range.startDay || !range.endDay) return;
    let alive = true;
    const timer = window.setTimeout(() => {
      loadPayslipView(period, e.id, range.startDay!, range.endDay!)
        .then((next) => alive && setPreview({ key: `${period}:${range.startDay}-${range.endDay}`, view: next }))
        .catch((error) => alive && setViewError(friendlyError(error).replace(/^(startDay|endDay|period):\s*/, "")));
    }, 200);
    return () => {
      alive = false;
      window.clearTimeout(timer);
    };
  }, [period, e.id, range.startDay, range.endDay, range.error]);
  return (
    <div className="backdrop" role="dialog" aria-modal="true" aria-label={t("app.bulletinDePaie", { firstName: e.firstName, lastName: e.lastName })} onMouseDown={close}>
      <div className="dialog payslip-dialog" onMouseDown={(ev) => ev.stopPropagation()}>
        <DialogHead
          eyebrow={t("app.bulletinDePaie2", { period, rulesVersion: row.rulesVersion || rulesVersion })}
          title={`${e.gender === "F" ? "Mme" : "M."} ${e.lastName} ${e.firstName} · ${e.id}`}
          close={close}
        />
        <TransferSliceControl
          format=""
          available={isNative}
          name="payslip-slice"
          title={t("slice.payslipTitle")}
          warning={t("slice.payslipWarning")}
          period={period}
          value={slice}
          onChange={setSlice}
        />
        {/* Reserved line: an error never collapses the sheet below. */}
        <p className={`payslip-slice-error${viewError ? " is-visible" : ""}`} role={viewError ? "alert" : undefined} aria-hidden={!viewError}>
          {viewError || "\u00a0"}
        </p>
        <PayslipWithData
          row={row as PayslipRow}
          period={period}
          loadCompany={loadPayslipCompany}
          loadCumuls={loadPayslipCumuls}
          view={view}
        />
        <div className="dialog-foot">
          <button type="button" className="button secondary" onClick={close}>
            {t("common.close")}
          </button>
          <PayslipExportActions
            period={period}
            employeeIds={[e.id]}
            notify={notify}
            disabled={Boolean(viewError) || (partial && isNative && preview?.key !== rangeKey)}
            startDay={range.startDay}
            endDay={range.endDay}
          />
        </div>
      </div>
    </div>
  );
}

function PeriodsPage({
  periods,
  active,
  select,
  create,
  reopen,
  remove,
  open,
  canOpen,
}: {
  periods: Period[];
  active: string;
  select: (value: string) => void;
  create: () => void;
  reopen: () => void;
  open: (route: "payroll" | "exports") => void;
  canOpen: (route: "payroll" | "exports") => boolean;
  remove: () => void;
}) {
  const selected = periods.find((item) => item.period === active);

  return (
    <>
      <div className="page-title">
        <div>
          <span className="eyebrow">{t("app.historiqueDePaie")}</span>
          <h1>{t("nav.periods")}</h1>
          <p>
            {t("app.revenezSurNimporteQuelMois")}
          </p>
        </div>
        <button className="button primary" onClick={create}>
          {t("shell.newMonth")}
        </button>
      </div>
      <section className="period-layout">
        <div className="panel period-list">
          <div className="panel-head">
            <div>
              <h2>{t("app.historiqueDesMois")}</h2>
              <p>{periods.length} période(s) · sélectionnez un mois pour l’activer.</p>
            </div>
          </div>
          {periods.map((item) => (
            <button
              key={item.period}
              className={item.period === active ? "selected" : ""}
              onClick={() => select(item.period)}
            >
              <span>
                <strong>{item.period}</strong>
                <small>
                  {item.copiedFrom
                    ? t("app.reprisDepuis", { copiedFrom: item.copiedFrom })
                    : t("app.creeDepuisLeReferentiel")}
                </small>
              </span>
              <em
                className={`badge ${item.status === "closed" ? "neutral" : "success"}`}
              >
                {item.status === "closed" ? t("common.closed") : t("common.draft")}
              </em>
              <b>{money(item.grossCentimes)}</b>
            </button>
          ))}
        </div>
        {selected && (
          <aside className="panel period-detail">
            <span className="eyebrow">{t("app.periodeSelectionnee")}</span>
            <h2>{selected.period}</h2>
            <dl>
              <div>
                <dt>{t("app.etat2")}</dt>
                <dd>
                  {selected.status === "closed" ? t("common.closed") : t("common.draft")}
                </dd>
              </div>
              <div>
                <dt>{t("app.salaries")}</dt>
                <dd>{selected.employeeCount}</dd>
              </div>
              <div>
                <dt>{t("app.masseBrute")}</dt>
                <dd>{money(selected.grossCentimes)}</dd>
              </div>
              <div>
                <dt>{t("app.source")}</dt>
                <dd>{selected.copiedFrom || t("app.referentiel")}</dd>
              </div>
            </dl>
            <div className="period-detail-actions">
              {canOpen("exports") && (
                <button className="button primary wide" onClick={() => open("exports")}>
                  {t("app.ouvrirLesExports")}
                </button>
              )}
              {selected.status !== "closed" && canOpen("payroll") && (
                <button className="button secondary wide" onClick={() => open("payroll")}>
                  {t("nav.payroll")}
                </button>
              )}
            </div>
            {selected.status === "closed" && (
              <button className="button secondary wide" onClick={reopen}>
                {t("app.rouvrirPourModifier")}
              </button>
            )}
            <button className="button danger wide" onClick={remove}>
              {t("app.supprimerCeMois")}
            </button>
            <p className="danger-note">
              {t("app.deleteMonthNote")}
            </p>
          </aside>
        )}
      </section>
    </>
  );
}

export function SitesPage({
  sites,
  reload,
  notify,
}: {
  sites: Site[];
  reload: () => Promise<void>;
  notify: (value: string) => void;
}) {
  // The site as the form loaded it: only the fields changed from it are saved
  // over the stored site (a change received meanwhile is kept).
  const [loadedSite, setLoadedSite] = useState<Site | null>(null);
  const [draft, setDraft] = useState<Site>({
    id: "",
    name: "",
    address: "",
    cnssAffiliate: "",
    rib: "",
    isLocal: false,
    syncEndpoint: "",
    syncToken: "",
    useWireGuard: true,
    enabled: true,
    lastSyncAt: "",
    lastSyncStatus: "never",
    color: "",
    tokenCheckedAt: "",
    tokenCheckStatus: "",
    hasSyncToken: false,
  });
  const [syncingId, setSyncingId] = useState("");
  // Inline format errors (ma-validation.ts; the server re-checks in store.SaveSite).
  const [siteErrors, setSiteErrors] = useState<Partial<Record<SiteField, string>>>({});
  const siteForm = useFormValidation();
  const setSiteField = (field: SiteField, value: string) => {
    setDraft({ ...draft, [field]: value });
    setSiteErrors((current) => ({ ...current, [field]: undefined }));
  };
  const checkSiteOnBlur = (field: "cnssAffiliate" | "rib", check: (value: string) => Checked) => () => {
    const result = check(draft[field]);
    setDraft((current) => ({ ...current, [field]: result.value }));
    setSiteErrors((current) => ({ ...current, [field]: result.error || undefined }));
  };
  const editing = sites.some((s) => s.id === draft.id);
  // Colours other sites already wear (hint in the picker); a new site gets the
  // first free one, as the server would assign it.
  const usedBy = Object.fromEntries(sites.filter((s) => s.id !== draft.id && s.color).map((s) => [s.color.toUpperCase(), s.name]));
  const draftColor = draft.color || (editing ? siteColorOf(sites, draft.id) : defaultSiteColor(sites.map((s) => s.color)));
  // Company settings: fallback for « Reprendre les données du premier site ».
  const [company, setCompany] = useState<{ address?: string; city?: string; affiliateCnss?: string; rib?: string } | null>(null);
  // « Compléter » from the notifications centre: open that site on the field.
  useEffect(
    () =>
      onNoticeTarget("site", (target) => {
        const site = sites.find((item) => item.id === target.entityId);
        if (!site) return;
        const loaded = { ...site, syncToken: "", color: siteColorOf(sites, site.id) };
        setDraft(loaded);
        setLoadedSite(loaded);
        focusFieldWhenReady(target.field);
      }),
    [sites],
  );
  useEffect(() => {
    if (!isNative) return;
    let live = true;
    Promise.resolve()
      .then(() => GetCompanySettings())
      .then((c) => live && setCompany(c))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, []);
  const prefill = firstSiteDefaults(sites, company, draft.id);

  async function save(e: FormEvent) {
    e.preventDefault();
    if (!siteForm.validate()) return;
    const issues = validateSiteDraft(draft);
    if (Object.keys(issues).length) {
      setSiteErrors(issues);
      notify(Object.values(issues)[0] ?? t("app.corrigezLesChampsSignales"));
      return;
    }
    try {
      if (isNative) {
        const payload = { ...draft, color: draftColor };
        await (loadedSite && loadedSite.id === payload.id ? SaveSiteEdit(loadedSite as never, payload as never) : SaveSite(payload as never));
        setLoadedSite(null);
        await reload();
      }
      setDraft({ ...draft, id: "", name: "", address: "", cnssAffiliate: "", rib: "", syncEndpoint: "", syncToken: "", color: "" });
      setSiteErrors({});
      siteForm.reset();
      notify(t("app.siteEnregistre", { id: draft.id }));
    } catch (err) {
      const message = friendlyError(err);
      const field = message.match(/^(name|address|cnssAffiliate|rib):\s*/)?.[1] as SiteField | undefined;
      if (field) setSiteErrors({ [field]: message.replace(/^[^:]+:\s*/, "") });
      notify(message.replace(/^(name|address|cnssAffiliate|rib):\s*/, ""));
    }
  }

  // The logo is stored at once (not with « Enregistrer le site »): the
  // picture field is only offered for a site that already exists.
  async function setLogo(dataURL: string) {
    if (isNative) {
      await SetSiteLogo(draft.id, dataURL);
      await reload();
    }
    notify(dataURL ? t("pic.siteLogoSaved") : t("pic.siteLogoRemoved"));
  }

  async function syncNow(siteId: string) {
    setSyncingId(siteId);
    try {
      if (!isNative) {
        notify(t("app.synchroWireguardSimuleeAvec", { siteId }));
        return;
      }
      const msg = await SyncWithRemoteSite(siteId);
      await reload();
      notify(msg);
    } catch (err) {
      notify(friendlyError(err));
    } finally {
      setSyncingId("");
    }
  }

  async function remove(id: string) {
    try {
      if (isNative) {
        await DeleteSite(id);
        await reload();
      }
      notify(t("app.siteSupprime", { id }));
    } catch (err) {
      notify(friendlyError(err));
    }
  }


  return (
    <>
      <div className="page-title pm-solo-title">
        <div>
          <span className="eyebrow">{t("app.multiSitesWireguard")}</span>
          <h1>{t("app.sitesSynchroLive")}</h1>
          <p>{t("app.partagezLesFichesSalariesPointages")}</p>
        </div>
      </div>
      <div className="access-layout">
        <section className="panel users-panel">
          <div className="panel-head">
            <div>
              <h2>{t("app.sitesTitle", { count: sites.length })}</h2>
              <p>{t("app.chaqueSitePeutEtreSynchronise")}</p>
            </div>
          </div>
          {sites.map((s) => (
            <div className="user-row site-row" key={s.id} style={siteStyle(siteColorOf(sites, s.id))}>
              {s.logo ? (
                <b className="avatar large site-avatar site-avatar-logo">
                  <img src={siteLogoSrc(s.logo)} alt="" />
                </b>
              ) : (
                <b className="avatar large site-avatar">{s.id.slice(0, 2)}</b>
              )}
              <span>
                <strong>{s.name} {s.isLocal && <em>{t("app.local")}</em>}</strong>
                <small>{s.id} · CNSS {s.cnssAffiliate || "—"} · {s.syncEndpoint || t("app.localUniquement")}</small>
                <small>{t("app.synchroLabel")}{siteSyncLabel(s.lastSyncStatus)}{s.lastSyncAt && s.lastSyncStatus !== "never" ? ` · ${displayDateTime(s.lastSyncAt)}` : ""}</small>
                {/* Legacy per-site WireGuard/LAN sync token retired: all sync now
                    goes through the self-contained relay group keys (relay-sync). */}
              </span>
              {!s.isLocal && s.syncEndpoint && (
                <BusyButton
                  busy={syncingId === s.id}
                  busyText={t("app.synchro")}
                  className="button secondary small"
                  onClick={() => syncNow(s.id)}
                >
                  {t("app.synchroniser")}
                </BusyButton>
              )}
              <SiteSetupButton siteId={s.id} siteName={s.name} onSaved={reload} />
              <button
                className="button secondary small"
                onClick={() => {
                  const loaded = { ...s, syncToken: "", color: siteColorOf(sites, s.id) };
                  setDraft(loaded);
                  setLoadedSite(loaded);
                }}
                aria-label={`Modifier ${s.name}`}
              >
                {t("common.edit")}
              </button>
              {!s.isLocal && s.id !== "SITE-01" && (
                <button className="icon-button" onClick={() => remove(s.id)} aria-label={`Supprimer ${s.name}`}>
                  <Icon name="trash" />
                </button>
              )}
            </div>
          ))}
        </section>
        <form ref={siteForm.ref} className="panel invite-card pm-side-form" noValidate onSubmit={save}>
          <h2>{editing ? `Modifier le site ${draft.id}` : t("app.ajouterModifierUnSite")}</h2>
          <h3 className="pm-form-section">{t("wizard.identity")}</h3>
          <TextField name="id" label={t("app.codeSite")} value={draft.id} set={(v) => setDraft({ ...draft, id: v.toUpperCase() })} error={siteForm.errors.id} />
          <TextField name="name" label={t("wizard.siteName")} value={draft.name} set={(name) => setSiteField("name", name)} error={siteErrors.name || siteForm.errors.name} maxLength={maLimits.name} />
          <SiteColorPicker value={draftColor} onChange={(color) => setDraft({ ...draft, color })} usedBy={usedBy} />
          <PictureField
            label={t("pic.siteLogo")}
            hint={t("pic.siteLogoHint")}
            src={siteLogoSrc(editing ? sites.find((s) => s.id === draft.id)?.logo : undefined)}
            disabledReason={editing ? undefined : t("pic.siteLogoSaveFirst")}
            onPick={(dataURL) => setLogo(dataURL)}
            onRemove={() => setLogo("")}
          />
          <h3 className="pm-form-section">{t("app.coordonnees")}</h3>
          {prefill && (
            <div className="pm-prefill">
              <button type="button" className="button secondary small" onClick={() => setDraft({ ...draft, address: prefill.address, cnssAffiliate: prefill.cnssAffiliate, rib: prefill.rib })}>
                {t("app.reprendreLesDonneesDuPremier")}
              </button>
              <small>Adresse, n° CNSS et RIB de « {prefill.from} », modifiables ensuite.</small>
            </div>
          )}
          <TextField label={t("wizard.address")} value={draft.address} set={(address) => setSiteField("address", address)} required={false} error={siteErrors.address} maxLength={maLimits.address} />
          <TextField name="cnssAffiliate" rule="cnssAffiliate" label={t("app.nAffilieCnss")} value={draft.cnssAffiliate} set={(cnssAffiliate) => setSiteField("cnssAffiliate", cnssAffiliate)} hint={t("wizard.cnssHint")} required={false} error={siteErrors.cnssAffiliate} inputMode="numeric" maxLength={maInputMax.cnssAffiliate} onBlur={checkSiteOnBlur("cnssAffiliate", checkCNSSAffiliate)} />
          <TextField name="rib" rule="rib" label={t("app.ribDuSite")} value={draft.rib} set={(rib) => setSiteField("rib", rib)} hint={t("app.24Chiffres")} required={false} error={siteErrors.rib} inputMode="numeric" maxLength={maInputMax.rib} onBlur={checkSiteOnBlur("rib", checkRIB)} />
          <h3 className="pm-form-section">{t("settings.tab.sync")}</h3>
          <TextField label={t("app.endpointSynchroWireguardLan")} value={draft.syncEndpoint} set={(syncEndpoint) => setDraft({ ...draft, syncEndpoint })} required={false} />
          <label className="pm-check">
            <input type="checkbox" checked={draft.useWireGuard} onChange={(e) => setDraft({ ...draft, useWireGuard: e.target.checked })} />
            {t("app.passerParLeTunnelWireguard")}
          </label>
          <button className="button primary wide">{t("app.enregistrerLeSite")}</button>
        </form>
      </div>
      <SiteIdentityPanel sites={sites} notify={notify} />
    </>
  );
}

// Labels are i18n keys (resolved at render: the language can change).
const allModulesList: { id: Route; label: MessageKey }[] = [
  { id: "overview", label: "nav.overview" },
  { id: "employees", label: "nav.employees" },
  { id: "payroll", label: "nav.payroll" },
  { id: "periods", label: "nav.periods" },
  { id: "cnss", label: "nav.cnss" },
  { id: "exports", label: "nav.exportsSage" },
  { id: "attendance", label: "nav.attendanceNavette" },
  { id: "devices", label: "nav.devices" },
  { id: "signature", label: "nav.signature" },
  { id: "hrdocs", label: "nav.hrdocs" },
  { id: "settings", label: "nav.settings" },
];

export function AccessPage({
  current,
  sites,
  notify,
}: {
  current: User;
  sites: Site[];
  notify: (value: string) => void;
}) {
  const [users, setUsers] = useState<User[]>([]),
    [displayName, setDisplayName] = useState(""),
    [username, setUsername] = useState(""),
    [password, setPassword] = useState(""),
    [role, setRole] = useState("manager"),
    [reset, setReset] = useState<User | null>(null),
    [resetPassword, setResetPassword] = useState(""),
    [permUser, setPermUser] = useState<User | null>(null),
    [permModules, setPermModules] = useState<string[]>(["*"]),
    [permSites, setPermSites] = useState<string[]>(["*"]);
  const addForm = useFormValidation(),
    resetForm = useFormValidation();
  const load = () =>
    isNative
      ? ListUsers().then((value) => setUsers(value as User[]))
      : Promise.resolve(
          setUsers([
            demoUser,
            {
              ...demoUser,
              id: 2,
              username: "salma.rh",
              displayName: "Salma RH",
              role: "manager",
            },
          ]),
        );
  useEffect(() => {
    load().catch((error) => notify(friendlyError(error)));
  }, []);
  async function add(event: FormEvent) {
    event.preventDefault();
    if (!addForm.validate()) return;
    try {
      if (isNative)
        await CreateUser({ displayName, username, password, role } as never);
      const created = username;
      setDisplayName("");
      setUsername("");
      setPassword("");
      addForm.reset();
      await load();
      notify(t("app.compteCree", { created }));
    } catch (error) {
      notify(friendlyError(error));
    }
  }
  async function toggle(user: User) {
    try {
      if (isNative) await SetUserEnabled(user.id, !user.enabled);
      await load();
      notify(`${user.displayName} ${user.enabled ? t("app.desactive") : t("app.reactive")}`);
    } catch (error) {
      notify(friendlyError(error));
    }
  }
  async function remove(user: User) {
    const ok = await confirmDialog({
      title: t("app.supprimerUnCompte"),
      message: t("app.supprimerLeCompteConfirm", { displayName: user.displayName, username: user.username }),
      confirmLabel: t("common.delete"),
      danger: true,
    });
    if (!ok) return;
    try {
      if (isNative) await DeleteUser(user.id);
      else setUsers((cur) => cur.filter((u) => u.id !== user.id));
      await load();
      notify(t("app.compteSupprime", { displayName: user.displayName }));
    } catch (error) {
      notify(friendlyError(error));
    }
  }
  async function saveReset(event: FormEvent) {
    event.preventDefault();
    if (!reset || !resetForm.validate()) return;
    try {
      if (isNative) await ResetUserPassword(reset.id, resetPassword);
      notify(t("app.motDePasseDeReinitialise", { displayName: reset.displayName }));
      setReset(null);
      setResetPassword("");
    } catch (error) {
      notify(friendlyError(error));
    }
  }
  async function togglePause(user: User) {
    try {
      const nextPaused = !user.paused;
      if (isNative) await SetUserPaused(user.id, nextPaused);
      else setUsers((cur) => cur.map((u) => u.id === user.id ? { ...u, paused: nextPaused } : u));
      await load();
      notify(`${user.displayName} ${nextPaused ? t("app.misEnPause") : "repris"}`);
    } catch (error) {
      notify(friendlyError(error));
    }
  }
  async function savePermissions(event: FormEvent) {
    event.preventDefault();
    if (!permUser) return;
    try {
      if (isNative) await SetUserPermissions(permUser.id, permModules, permSites);
      else setUsers((cur) => cur.map((u) => u.id === permUser.id ? { ...u, allowedModules: permModules, siteIds: permSites } : u));
      await load();
      notify(t("app.droitsMisAJourPour", { displayName: permUser.displayName }));
      setPermUser(null);
    } catch (error) {
      notify(friendlyError(error));
    }
  }

  return (
    <>
      <div className="page-title pm-solo-title">
        <div>
          <span className="eyebrow">{t("app.administration")}</span>
          <h1>{t("nav.access")}</h1>
          <p>
            {t("app.accessLead")}
          </p>
        </div>
      </div>
      <div className="access-layout">
        <section className="panel users-panel">
          <div className="panel-head">
            <div>
              <h2>{t("app.utilisateurs")}</h2>
              <p>
                {users.filter((user) => user.enabled).length} compte(s) actif(s)
              </p>
            </div>
          </div>
          {users.map((user) => (
            <div className="user-row" key={user.id}>
              <b className="avatar large">{initials(user.displayName)}</b>
              <span>
                <strong>
                  {user.displayName}
                  {user.id === current.id && <em>{t("app.vous")}</em>}
                </strong>
                <small>
                  @{user.username} · {roleName(user.role)}
                  {user.managedByMain && " · géré par le site principal"}
                </small>
              </span>
              <div className="pm-row-actions">
              {user.managedByMain && (
                <em className="badge neutral" title={t("app.seulLadministrateurDuSitePrincipal")}>
                  {t("app.sitePrincipal")}
                </em>
              )}
              <em className={`badge user-status ${user.enabled && !user.paused ? "success" : "neutral"}`}>
                {!user.enabled ? t("app.desactive2") : user.paused ? t("app.enPause") : t("app.actif")}
              </em>
              <button
                className="button secondary small"
                disabled={user.managedByMain}
                onClick={() => {
                  setPermUser(user);
                  setPermModules(user.allowedModules?.length ? user.allowedModules : ["*"]);
                  setPermSites(user.siteIds?.length ? user.siteIds : ["*"]);
                }}
              >
                {t("app.modules")}
              </button>
              <button
                className="button secondary small"
                disabled={user.managedByMain}
                onClick={() => setReset(user)}
              >
                {t("auth.password")}
              </button>
              <button
                className="button secondary small user-toggle"
                disabled={user.id === current.id || user.managedByMain}
                onClick={() => togglePause(user)}
              >
                {user.paused ? t("app.reprendre") : t("app.pause")}
              </button>
              <button
                className="button secondary small user-toggle"
                disabled={user.id === current.id || user.managedByMain}
                onClick={() => toggle(user)}
              >
                {user.enabled ? t("app.desactiver") : t("app.reactiver")}
              </button>
              {removeUserState(current, user, users) !== "hidden" && (
                <button
                  className="button danger small user-remove"
                  disabled={removeUserState(current, user, users) === "disabled"}
                  onClick={() => remove(user)}
                >
                  {t("common.delete")}
                </button>
              )}
              </div>
            </div>
          ))}
        </section>
        <form ref={addForm.ref} className="panel invite-card pm-side-form" noValidate onSubmit={add}>
          <h2>{t("app.ajouterUnUtilisateur")}</h2>
          <p>
            {t("app.leMotDePasseTemporaire")}
          </p>
          <TextField
            name="displayName"
            label={t("wizard.fullName")}
            value={displayName}
            set={setDisplayName}
            error={addForm.errors.displayName}
          />
          <TextField
            name="username"
            label={t("auth.username")}
            value={username}
            set={setUsername}
            error={addForm.errors.username}
          />
          <TextField
            name="password"
            label={t("app.motDePasseTemporaire")}
            value={password}
            set={setPassword}
            error={addForm.errors.password}
            type="password"
            hint={t("app.12CaracteresMinimum")}
          />
          <SelectField label={t("app.role")} value={role} set={setRole}>
            <option value="manager">{t("role.payroll")}</option>
            <option value="admin">{t("role.admin")}</option>
          </SelectField>
          <button className="button primary wide">
            {t("app.creerLeCompte")}
          </button>
        </form>
        <RememberedSessionsPanel native={isNative} notify={notify} />
      </div>
      {reset && (
        <div className="backdrop">
          <form ref={resetForm.ref} className="dialog compact" noValidate onSubmit={saveReset}>
            <DialogHead
              eyebrow={t("app.securite")}
              title={t("app.reinitialiser", { displayName: reset.displayName })}
              close={() => setReset(null)}
            />
            <TextField
              name="resetPassword"
              label={t("app.nouveauMotDePasse")}
              value={resetPassword}
              set={setResetPassword}
              error={resetForm.errors.resetPassword}
              type="password"
              hint={t("app.12CaracteresMinimum")}
            />
            <div className="dialog-actions">
              <button
                type="button"
                className="button secondary"
                onClick={() => setReset(null)}
              >
                {t("common.cancel")}
              </button>
              <button className="button primary">{t("app.mettreAJour")}</button>
            </div>
          </form>
        </div>
      )}
      {permUser && (
        <div className="backdrop" onMouseDown={() => setPermUser(null)}>
          <form className="dialog compact" noValidate onSubmit={savePermissions} onMouseDown={(e) => e.stopPropagation()}>
            <DialogHead
              eyebrow={t("app.restrictionDesModulesSites")}
              title={permUser.displayName}
              close={() => setPermUser(null)}
            />
            <div style={{ display: "grid", gap: 10, fontSize: "var(--fs-sm)" }}>
              <label style={{ display: "flex", gap: 8, alignItems: "center", fontWeight: "var(--fw-semibold)" }}>
                <input
                  type="checkbox"
                  checked={permModules.includes("*")}
                  onChange={(e) => setPermModules(e.target.checked ? ["*"] : ["overview", "payroll", "attendance"])}
                />
                {t("app.accesCompletATousLes")}
              </label>
              {!permModules.includes("*") && (
                <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 6 }}>
                  {allModulesList.map((m) => (
                    <label key={m.id} style={{ display: "flex", gap: 6, alignItems: "center" }}>
                      <input
                        type="checkbox"
                        checked={permModules.includes(m.id)}
                        onChange={(e) =>
                          setPermModules((cur) =>
                            e.target.checked ? [...cur.filter((x) => x !== "*"), m.id] : cur.filter((x) => x !== m.id),
                          )
                        }
                      />
                      {t(m.label)}
                    </label>
                  ))}
                </div>
              )}
              <div style={{ borderTop: "1px solid var(--border, #e2e5e0)", paddingTop: 8 }}>
                <strong style={{ display: "block", marginBottom: 4 }}>{t("app.sitesAutorises")}</strong>
                <label style={{ display: "flex", gap: 6, alignItems: "center" }}>
                  <input
                    type="checkbox"
                    checked={permSites.includes("*")}
                    onChange={(e) => setPermSites(e.target.checked ? ["*"] : sites.slice(0, 1).map((s) => s.id))}
                  />
                  {t("app.tousLesSites")}
                </label>
                {!permSites.includes("*") && (
                  <div style={{ display: "flex", gap: 10, flexWrap: "wrap", marginTop: 4 }}>
                    {sites.map((s) => (
                      <label key={s.id} style={{ display: "flex", gap: 4, alignItems: "center" }}>
                        <input
                          type="checkbox"
                          checked={permSites.includes(s.id)}
                          onChange={(e) =>
                            setPermSites((cur) =>
                              e.target.checked ? [...cur, s.id] : cur.filter((x) => x !== s.id),
                            )
                          }
                        />
                        {s.name}
                      </label>
                    ))}
                  </div>
                )}
              </div>
            </div>
            <div className="dialog-actions">
              <button type="button" className="button secondary" onClick={() => setPermUser(null)}>{t("common.cancel")}</button>
              <button className="button primary">{t("app.enregistrerLesDroits")}</button>
            </div>
          </form>
        </div>
      )}
      {/* Main instance of a sync group only (renders nothing elsewhere). */}
      <RemoteUsersPanel notify={notify} />
    </>
  );
}

function AttendancePage({
  employees,
  sites,
  activeSiteId,
  activePeriod,
  isAdmin,
  notify,
  onPayrollChanged,
}: {
  employees: Employee[];
  sites: Site[];
  activeSiteId: string;
  activePeriod: string;
  isAdmin: boolean;
  notify: (value: string) => void;
  /** Navette applied to the month: the payroll roster must reload. */
  onPayrollChanged?: () => void;
}) {
  // Punches carry the employee, not the site: colour journal rows by the employee's site.
  const siteOfEmployee = useMemo(() => new Map(employees.map((e) => [e.id, e.siteId || "SITE-01"])), [employees]);
  const now = new Date(),
    month = activePeriod || `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}`,
    lastDay = new Date(Number(month.slice(0, 4)), Number(month.slice(5, 7)), 0).getDate(),
    monthEnd = `${month}-${String(lastDay).padStart(2, "0")}`,
    [view, setView] = useState<"journal" | "navette" | "leaves" | "calendar" | "rules">("journal"),
    [navetteRows, setNavetteRows] = useState<NavetteRow[]>([]),
    [journalMode, setJournalMode] = useState<"events" | "days" | "grid">("events"),
    [filter, setFilter] = useState<PunchFilter>({
      from: `${month}-01`,
      to: monthEnd,
      employeeId: "",
      deviceId: 0,
      query: "",
      cursor: 0,
      limit: 50,
    }),
    [page, setPage] = useState<PunchPage>({ items: [], nextCursor: 0, total: 0, unlinked: 0 }),
    [devices, setDevices] = useState<Device[]>([]),
    [holidays, setHolidays] = useState<Holiday[]>([]),
    [policy, setPolicy] = useState<WorkPolicy>(defaultWorkPolicy),
    // Last saved rules: leaving with other values asks first (unsaved-changes.ts).
    [savedPolicy, setSavedPolicy] = useState<WorkPolicy>(defaultWorkPolicy),
    [loadingJournal, setLoadingJournal] = useState(true),
    [syncing, setSyncing] = useState(false),
    [editing, setEditing] = useState<Punch | "new" | null>(null),
    [exportOpen, setExportOpen] = useState(false),
    [quickEmployeeId, setQuickEmployeeId] = useState(employees[0]?.id || ""),
    [quickDate, setQuickDate] = useState(`${month}-10`),
    [quickTime, setQuickTime] = useState("09:00"),
    [quickNote, setQuickNote] = useState(""),
    [gridWeekStart, setGridWeekStart] = useState(`${month}-07`),
    [selectedCell, setSelectedCell] = useState<{ employeeId: string; date: string } | null>(null),
    [periodSummary, setPeriodSummary] = useState<PeriodSummaryRow[]>([]),
    [leaves, setLeaves] = useState<LeaveRecord[]>([]),
    [leaveBalance, setLeaveBalance] = useState<LeaveBalance | null>(null),
    [leaveDraft, setLeaveDraft] = useState({
      employeeId: employees[0]?.id || "",
      leaveType: "conge_paye" as LeaveRecord["leaveType"],
      startDate: `${month}-15`,
      endDate: `${month}-17`,
      days: 3,
      note: "",
    }),
    [holidayDraft, setHolidayDraft] = useState<Holiday>({
      date: `${month}-01`,
      name: "",
      kind: "company",
      paid: true,
      premiumBasisPoints: 5000,
      status: "confirmed",
      source: "Décision interne DRH",
    });
  useUnsavedGuard("work-policy", t("app.tempsDeTravailEtMajorations"), JSON.stringify(policy) !== JSON.stringify(savedPolicy));

  const demoPunches: Punch[] = [
    { id: 3, employeeId: "AT-0018", employeeName: "Lina Benjelloun", deviceId: 1, deviceName: "Entrée principale", deviceUserId: "18", occurredAt: `${month}-10T17:34:00+01:00`, direction: "exit", verification: "face", source: "device", note: "", edited: false, updatedAt: "", unlinked: false },
    { id: 2, employeeId: "AT-0018", employeeName: "Lina Benjelloun", deviceId: 1, deviceName: "Entrée principale", deviceUserId: "18", occurredAt: `${month}-10T08:27:00+01:00`, direction: "entry", verification: "face", source: "device", note: "", edited: false, updatedAt: "", unlinked: false },
    { id: 1, employeeId: "", employeeName: "", deviceId: 1, deviceName: "Entrée principale", deviceUserId: "204", occurredAt: `${month}-09T08:11:00+01:00`, direction: "entry", verification: "fingerprint", source: "device", note: "", edited: false, updatedAt: "", unlinked: true },
  ];

  async function loadJournal(cursor = 0, append = false, current: PunchFilter = filter) {
    setLoadingJournal(true);
    try {
      const request = { ...current, cursor };
      const next = isNative
        ? ((await ListAttendancePunches(request as never)) as PunchPage)
        : { items: demoPunches, nextCursor: 0, total: 3, unlinked: 1 };
      setPage((current) => ({
        ...next,
        total: next.total < 0 ? current.total : next.total,
        unlinked: next.total < 0 ? current.unlinked : next.unlinked,
        items: append ? [...current.items, ...next.items] : next.items,
      }));
    } catch (error) {
      notify(friendlyError(error));
    } finally {
      setLoadingJournal(false);
    }
  }
  async function loadReferenceData() {
    try {
      if (isNative) {
        const [deviceRows, holidayRows, savedPolicy, leaveRows, summaryRows] = await Promise.all([
          ListAttendanceDevices(),
          ListAttendanceHolidays(month),
          GetAttendanceWorkPolicy(),
          ListEmployeeLeaves(""),
          SummarizeAttendancePeriod(month),
        ]);
        setDevices(deviceRows as Device[]);
        setHolidays(holidayRows as Holiday[]);
        setPolicy(savedPolicy as WorkPolicy);
        setSavedPolicy(savedPolicy as WorkPolicy);
        setLeaves(leaveRows as LeaveRecord[]);
        setPeriodSummary(summaryRows as PeriodSummaryRow[]);
      } else {
        setDevices([{ ...blankDevice, id: 1, lastStatus: "online", linkedUsers: 3 }]);
        setHolidays([
          { date: `${month}-06`, name: "Marche Verte", kind: "national", paid: true, premiumBasisPoints: 10000, status: "confirmed", source: "Calendrier légal intégré; contrôle annuel requis" },
        ]);
      }
    } catch (error) {
      notify(friendlyError(error));
    }
  }
  useEffect(() => {
    loadJournal();
    loadReferenceData();
  }, [month]);

  // Deleted punches (« Afficher supprimés ») are listed in the events only:
  // the daily view and the grid count the live journal.
  const livePunches = useMemo(() => page.items.filter((punch) => !punch.deleted), [page.items]);
  const dailyRows = useMemo(() => {
    const groups = new Map<string, Punch[]>();
    for (const punch of livePunches) {
      const key = `${punch.employeeId || `zk-${punch.deviceUserId}`}|${punch.occurredAt.slice(0, 10)}`;
      const group = groups.get(key);
      if (group) group.push(punch);
      else groups.set(key, [punch]);
    }
    return [...groups.values()].map((items) => {
      const ordered = [...items].sort((a, b) => a.occurredAt.localeCompare(b.occurredAt));
      let entry: Date | null = null,
        minutes = 0,
        anomalies = 0;
      for (const item of ordered) {
        const direction = item.direction === "unknown" ? (entry ? "exit" : "entry") : item.direction;
        if (direction === "entry") {
          if (entry) anomalies++;
          entry = new Date(item.occurredAt);
        } else if (!entry) anomalies++;
        else {
          minutes += Math.max(0, Math.round((new Date(item.occurredAt).getTime() - entry.getTime()) / 60000));
          entry = null;
        }
      }
      if (entry) anomalies++;
      return { items: ordered, minutes, anomalies };
    });
  }, [livePunches]);

  // Click-to-sort for the attendance data tables (shared primitive).
  const eventSort = useSort();
  const sortedEvents = useSortedRows(page.items, eventSort.sort, {
    salarie: (p) => p.employeeName || `ZK ${p.deviceUserId}`,
    when: (p) => p.occurredAt,
    sens: (p) => p.direction,
    pointeuse: (p) => p.deviceName,
  });
  const dailySort = useSort();
  const sortedDaily = useSortedRows(dailyRows, dailySort.sort, {
    salarie: (r) => r.items[0].employeeName || r.items[0].employeeId,
    date: (r) => r.items[0].occurredAt.slice(0, 10),
    worked: (r) => r.minutes,
    anomalies: (r) => r.anomalies,
  });
  const summarySort = useSort();
  const sortedSummary = useSortedRows(periodSummary, summarySort.sort, {
    salarie: (s) => s.employeeName || s.employeeId,
    days: (s) => s.daysWorked,
    worked: (s) => s.workedMinutes,
    late: (s) => s.lateMinutes,
    overtime: (s) => s.overtimeMinutes,
    holiday: (s) => s.holidayMinutes,
    anomalies: (s) => s.anomalyCount,
  });
  const leaveSort = useSort();
  const sortedLeaves = useSortedRows(leaves, leaveSort.sort, {
    salarie: (l) => l.employeeName,
    type: (l) => l.leaveType,
    period: (l) => l.startDate,
    days: (l) => l.days,
  });

  async function synchronize() {
    const targets = devices.filter((device) => device.enabled && device.protocol === "standalone");
    if (!targets.length) {
      notify(t("app.aucunePointeuseStandaloneActiveA"));
      return;
    }
    setSyncing(true);
    try {
      let imported = 0,
        ignored = 0,
        unlinked = 0;
      if (isNative) {
        for (const device of targets) {
          const result = await SyncAttendanceDevice(device.id);
          imported += result.imported;
          ignored += result.ignored;
          unlinked += result.unlinked;
        }
      }
      await loadJournal();
      notify(t("app.nouveauXPointageSDeja", { imported, ignored, unlinked }));
    } catch (error) {
      notify(friendlyError(error));
    } finally {
      setSyncing(false);
    }
  }

  const holidayForm = useFormValidation(),
    leaveForm = useFormValidation(),
    policyForm = useFormValidation();
  async function saveHoliday(event: FormEvent) {
    event.preventDefault();
    if (!holidayForm.validate()) return;
    try {
      if (isNative) await SaveAttendanceHoliday(holidayDraft as never);
      setHolidayDraft({ ...holidayDraft, name: "" });
      holidayForm.reset();
      await loadReferenceData();
      notify(t("app.jourSpecialEnregistreAvecSon"));
    } catch (error) {
      notify(friendlyError(error));
    }
  }
  async function removeHoliday(date: string) {
    try {
      if (isNative) await DeleteAttendanceHoliday(date);
      await loadReferenceData();
      notify(t("app.jourSpecialSupprime"));
    } catch (error) {
      notify(friendlyError(error));
    }
  }
  async function savePolicy(event: FormEvent) {
    event.preventDefault();
    if (!policyForm.validate()) return;
    try {
      if (isNative) await SaveAttendanceWorkPolicy(policy as never);
      setSavedPolicy(policy);
      notify(t("app.reglesDeTempsEnregistreesEt"));
    } catch (error) {
      notify(friendlyError(error));
    }
  }

  async function quickPoint(empId: string, date: string, timeStr: string, direction: "entry" | "exit", note = "") {
    if (!empId) {
      notify(t("app.selectionnezUnSalariePourPointer"));
      return;
    }
    const occurredAt = new Date(`${date}T${timeStr}:00`).toISOString();
    try {
      if (isNative) {
        await SaveAttendancePunch({
          id: 0,
          employeeId: empId,
          deviceId: 0,
          occurredAt,
          direction,
          verification: "manual",
          note: note || t("app.pointageManuelInteractif2"),
          reason: "Pointage manuel interactif",
        } as never);
        await loadJournal();
        const summaryRows = await SummarizeAttendancePeriod(month);
        setPeriodSummary(summaryRows as PeriodSummaryRow[]);
      } else {
        const emp = employees.find((e) => e.id === empId);
        setPage((cur) => ({
          ...cur,
          total: cur.total + 1,
          items: [
            {
              id: Date.now(),
              employeeId: empId,
              employeeName: emp ? `${emp.firstName} ${emp.lastName}` : empId,
              deviceId: 0,
              deviceName: "Saisie manuelle",
              deviceUserId: "",
              occurredAt,
              direction,
              verification: "manual",
              source: "manual",
              note: note || t("app.pointageManuelInteractif2"),
              edited: false,
              updatedAt: "",
              unlinked: false,
            },
            ...cur.items,
          ],
        }));
      }
      notify(t("app.enregistree", { direction: direction === "entry" ? t("app.entree") : t("app.sortie"), date, timeStr }));
    } catch (error) {
      notify(friendlyError(error));
    }
  }

  async function quickFullDay(empId: string, date: string) {
    await quickPoint(empId, date, "09:00", "entry", "Journée standard (entrée)");
    await quickPoint(empId, date, "18:00", "exit", "Journée standard (sortie)");
  }

  async function refreshLeaveBalance(empId: string) {
    if (!empId) return;
    if (!isNative) {
      setLeaveBalance({
        employeeId: empId,
        hireDate: employees.find((e) => e.id === empId)?.hireDate || "",
        seniorityYears: 3,
        annualEntitlement: 18,
        accruedDays: 15,
        takenPaidDays: leaves.filter((l) => l.employeeId === empId && l.leaveType === "conge_paye" && l.status === "approved").reduce((s, l) => s + l.days, 0),
        remainingDays: 15 - leaves.filter((l) => l.employeeId === empId && l.leaveType === "conge_paye" && l.status === "approved").reduce((s, l) => s + l.days, 0),
      });
      return;
    }
    try {
      const bal = await GetLeaveBalance(empId, monthEnd);
      setLeaveBalance(bal as LeaveBalance);
    } catch {
      setLeaveBalance(null);
    }
  }

  async function saveLeave(event: FormEvent) {
    event.preventDefault();
    if (!leaveForm.validate()) return;
    try {
      if (isNative) {
        await SaveEmployeeLeave({ id: 0, ...leaveDraft, status: "approved" } as never);
        const rows = await ListEmployeeLeaves("");
        setLeaves(rows as LeaveRecord[]);
      } else {
        const emp = employees.find((e) => e.id === leaveDraft.employeeId);
        setLeaves((cur) => [
          {
            id: Date.now(),
            employeeId: leaveDraft.employeeId,
            employeeName: emp ? `${emp.firstName} ${emp.lastName}` : leaveDraft.employeeId,
            leaveType: leaveDraft.leaveType,
            startDate: leaveDraft.startDate,
            endDate: leaveDraft.endDate,
            days: leaveDraft.days,
            status: "approved",
            note: leaveDraft.note,
            createdAt: new Date().toISOString(),
          },
          ...cur,
        ]);
      }
      await refreshLeaveBalance(leaveDraft.employeeId);
      setLeaveDraft({ ...leaveDraft, note: "" });
      leaveForm.reset();
      notify(t("app.congeAbsenceEnregistre"));
    } catch (error) {
      notify(friendlyError(error));
    }
  }

  async function removeLeave(id: number) {
    try {
      if (isNative) {
        await DeleteEmployeeLeave(id);
        const rows = await ListEmployeeLeaves("");
        setLeaves(rows as LeaveRecord[]);
      } else {
        setLeaves((cur) => cur.filter((l) => l.id !== id));
      }
      notify(t("app.congeSupprime"));
    } catch (error) {
      notify(friendlyError(error));
    }
  }

  const gridDays = useMemo(() => {
    const start = new Date(`${gridWeekStart}T12:00:00`);
    if (Number.isNaN(start.getTime())) return [];
    return Array.from({ length: 7 }, (_, i) => {
      const d = new Date(start);
      d.setDate(start.getDate() + i);
      return d.toISOString().slice(0, 10);
    });
  }, [gridWeekStart]);
  // Grid cells look punches/leaves up by key instead of scanning every punch per cell.
  const punchesByCell = useMemo(() => {
    const index = new Map<string, Punch[]>();
    for (const p of livePunches) {
      const key = `${p.employeeId}|${p.occurredAt.slice(0, 10)}`;
      const list = index.get(key);
      if (list) list.push(p);
      else index.set(key, [p]);
    }
    return index;
  }, [livePunches]);
  const approvedLeavesByEmployee = useMemo(() => {
    const index = new Map<string, typeof leaves>();
    for (const l of leaves) {
      if (l.status !== "approved") continue;
      const list = index.get(l.employeeId);
      if (list) list.push(l);
      else index.set(l.employeeId, [l]);
    }
    return index;
  }, [leaves]);

  const shiftGridWeek = (deltaDays: number) => {
    const d = new Date(`${gridWeekStart}T12:00:00`);
    if (Number.isNaN(d.getTime())) return;
    d.setDate(d.getDate() + deltaDays);
    setGridWeekStart(d.toISOString().slice(0, 10));
  };

  async function loadNavette() {
    if (!isNative) {
      setNavetteRows(
        employees.map((e) => ({
          employeeId: e.id,
          employeeName: `${e.lastName} ${e.firstName}`,
          siteId: e.siteId || "SITE-01",
          restDay: e.restDay || "DIM",
          days: { 1: "P" },
          present: 1,
          rcp: 0,
          cge: 0,
          jf: 0,
          repos: 0,
          cgs: 0,
          mal: 0,
          abs: 0,
          paidDays: 1,
          total: 1,
        })),
      );
      return;
    }
    try {
      const rows = await ListNavette(activeSiteId, month);
      setNavetteRows(rows as NavetteRow[]);
    } catch (error) {
      notify(friendlyError(error));
    }
  }

  return (
    <>
      <div className="page-title attendance-title">
        <div>
          <span className="eyebrow">{t("app.tempsControlePaie")}</span>
          <h1>{t("nav.attendance")}</h1>
          <p>{t("app.evenementsBrutsCorrectionsTraceesCalendr")}</p>
        </div>
        <div className="page-title-actions">
          {isAdmin && (
            <button className="button secondary" onClick={() => setEditing("new")}>
              {t("app.pointageManuel")}
            </button>
          )}
          <BusyButton busy={syncing} busyText={t("app.synchronisation")} className="button primary" onClick={synchronize} disabled={!isAdmin}>
            {t("app.synchroniser")}
          </BusyButton>
        </div>
      </div>

      <div className="attendance-flow" aria-label={t("app.fluxDeTraitementDuPointage")}>
        <span><b>01</b><strong>{t("app.collecte")}</strong><small>{t("app.pointeusesToutesLes5Min")}</small></span>
        <span><b>02</b><strong>{t("app.controle2")}</strong><small>{t("app.liensDoublonsAnomalies")}</small></span>
        <span><b>03</b><strong>{t("app.validation")}</strong><small>{t("app.correctionAvecMotif")}</small></span>
        <span><b>04</b><strong>{t("app.paie")}</strong><small>{t("app.impactApresApprobation")}</small></span>
      </div>

      <div className="folder-tabs" role="tablist">
        <button className={view === "journal" ? "active" : ""} onClick={() => setView("journal")}>{t("app.journal")}</button>
        <button className={view === "navette" ? "active" : ""} onClick={() => { setView("navette"); loadNavette(); }}>{t("app.etatNavette")}</button>
        <button className={view === "leaves" ? "active" : ""} onClick={() => { setView("leaves"); refreshLeaveBalance(leaveDraft.employeeId); }}>{t("app.congesAbsences")}</button>
        <button className={view === "calendar" ? "active" : ""} onClick={() => setView("calendar")}>{t("app.calendrierCoefficients")}</button>
        <button className={view === "rules" ? "active" : ""} onClick={() => setView("rules")}>{t("app.reglesDeTravail")}</button>
      </div>

      <div className="folder-body" role="tabpanel">
      {view === "journal" && (
        <>
          {isAdmin && (
            <section className="panel att-quick">
              <div className="att-quick-head">
                <div>
                  <span className="eyebrow">{t("app.pointageManuelInteractif")}</span>
                  <strong>{t("app.saisieRapideEn1Clic")}</strong>
                </div>
                <div className="att-actions">
                  <button
                    type="button"
                    className="button secondary"
                    onClick={() => quickPoint(quickEmployeeId, quickDate, quickTime, "entry", quickNote)}
                  >
                    + Entrée ({quickTime})
                  </button>
                  <button
                    type="button"
                    className="button secondary"
                    onClick={() => quickPoint(quickEmployeeId, quickDate, quickTime, "exit", quickNote)}
                  >
                    + Sortie ({quickTime})
                  </button>
                  <button
                    type="button"
                    className="button primary"
                    onClick={() => quickFullDay(quickEmployeeId, quickDate)}
                  >
                    {t("app.journee09h18h")}
                  </button>
                </div>
              </div>
              <div className="att-quick-grid">
                <SearchSelect label={t("app.salarie")} value={quickEmployeeId} set={setQuickEmployeeId} compact options={employeeOptions(employees, t("app.choisirUnSalarieEllipsis"))} />
                <DateField label={t("app.date")} value={quickDate} set={setQuickDate} compact />
                <TextField label={t("app.heure")} type="time" value={quickTime} set={setQuickTime} compact />
                <TextField label={t("app.note")} value={quickNote} set={setQuickNote} compact required={false} />
              </div>
            </section>
          )}
          <section className="panel attendance-filters">
            <DateField label={t("app.du")} value={filter.from} set={(from) => setFilter({ ...filter, from })} compact />
            <DateField label={t("app.au")} value={filter.to} set={(to) => setFilter({ ...filter, to })} compact />
            <SearchSelect label={t("app.salarie")} value={filter.employeeId} set={(employeeId) => setFilter({ ...filter, employeeId })} compact options={employeeOptions(employees, t("app.tousLesSalaries"))} />
            <SelectField label={t("app.pointeuse")} value={String(filter.deviceId)} set={(value) => setFilter({ ...filter, deviceId: Number(value) })} compact required={false}>
              <option value="0">{t("app.toutesLesPointeuses")}</option>
              {devices.map((device) => <option key={device.id} value={device.id}>{device.name}</option>)}
            </SelectField>
            <SearchInput className="compact" label={t("app.recherche")} value={filter.query} set={(query) => setFilter({ ...filter, query })} placeholder={t("app.matriculeNomOuIdZk")} />
            <button className="button secondary" onClick={() => loadJournal()}>{t("app.appliquer")}</button>
          </section>
          <div className="attendance-metrics">
            <span><small>{t("app.evenements")}</small><strong>{page.total.toLocaleString("fr")}</strong></span>
            <span><small>{t("app.nonRattaches")}</small><strong>{page.unlinked.toLocaleString("fr")}</strong></span>
            <span><small>{t("app.corrigesSurLaPage")}</small><strong>{page.items.filter((item) => item.edited).length}</strong></span>
            <span><small>{t("app.syncAuto")}</small><strong>{t("app.5Min")}</strong></span>
          </div>
          {page.unlinked > 0 && (
            <div className="banner attendance-warning"><Icon name="warning" /><div><strong>{t("app.unlinkedEvents", { count: page.unlinked })}</strong><small>{t("app.unlinkedEventsHelp")}</small></div></div>
          )}
          <section className="panel table-panel attendance-table">
            <div className="panel-head">
              <div><h2>{journalMode === "events" ? t("app.evenementsHorodates") : t("app.vueJournaliere")}</h2><p>{loadingJournal ? t("app.lectureDuCoffreLocal") : t("app.ligneSChargeeSMemoire", { itemsCount: page.items.length })}</p></div>
              <div className="table-actions">
                <div className="view-switch">
                  <button className={journalMode === "events" ? "active" : ""} onClick={() => setJournalMode("events")}>{t("app.evenements2")}</button>
                  <button className={journalMode === "grid" ? "active" : ""} onClick={() => setJournalMode("grid")}>{t("app.grilleInteractive")}</button>
                  <button className={journalMode === "days" ? "active" : ""} onClick={() => setJournalMode("days")}>{t("app.parJour")}</button>
                </div>
                <label className="pm-check">
                  <input type="checkbox" checked={!!filter.showDeleted} onChange={(event) => { const next = { ...filter, showDeleted: event.target.checked }; setFilter(next); loadJournal(0, false, next); }} />
                  {t("app.afficherSupprimes")}
                </label>
                <button className="button secondary" onClick={() => setExportOpen(true)} disabled={!isAdmin}><Icon name="send" /> {t("app.exportPersonnalise")}</button>
              </div>
            </div>
            {journalMode === "grid" ? (
              <VirtualTable
                innerClassName="att-week"
                tableClassName="att-week-table"
                count={employees.length}
                colSpan={gridDays.length + 1}
                estimate={53}
                before={
                  <div className="att-week-nav">
                    <div className="att-week-pager">
                      <button type="button" className="button secondary small" onClick={() => shiftGridWeek(-7)}>{t("app.semainePrec")}</button>
                      <strong>Semaine du {gridDays[0]} au {gridDays[6]}</strong>
                      <button type="button" className="button secondary small" onClick={() => shiftGridWeek(7)}>{t("app.semaineSuiv")}</button>
                    </div>
                    <small>{t("app.cliquezSurUneCellulePour")}</small>
                  </div>
                }
                head={
                    <thead>
                      <tr>
                        <th>{t("app.salarie2")}</th>
                        {gridDays.map((d) => {
                          const isHol = holidays.some((h) => h.date === d);
                        
  return (
                            <th key={d} className="att-week-day">
                              {new Date(`${d}T12:00:00`).toLocaleDateString(intlLocale(), { weekday: "short", day: "2-digit" })}
                              {isHol ? " ★" : ""}
                            </th>
                          );
                        })}
                      </tr>
                    </thead>
                }
                renderRow={(index, rowProps) => {
                  const emp = employees[index];
                  return (
                        <tr key={emp.id} {...rowProps}>
                          <td>
                            <strong>{emp.firstName} {emp.lastName}</strong>
                            <small>{emp.id}</small>
                          </td>
                          {gridDays.map((d) => {
                            const dayPunches = punchesByCell.get(`${emp.id}|${d}`) || [];
                            const ordered = [...dayPunches].sort((a, b) => a.occurredAt.localeCompare(b.occurredAt));
                            let entry: Date | null = null;
                            let mins = 0;
                            let anom = 0;
                            for (const p of ordered) {
                              const dir = p.direction === "unknown" ? (entry ? "exit" : "entry") : p.direction;
                              if (dir === "entry") { if (entry) anom++; entry = new Date(p.occurredAt); }
                              else if (!entry) anom++;
                              else { mins += Math.max(0, Math.round((new Date(p.occurredAt).getTime() - entry.getTime()) / 60000)); entry = null; }
                            }
                            if (entry) anom++;
                            const onLeave = approvedLeavesByEmployee.get(emp.id)?.find((l) => d >= l.startDate && d <= l.endDate);
                            const isSelected = selectedCell?.employeeId === emp.id && selectedCell?.date === d;
                          
  return (
                              <td key={d} className="att-week-cell">
                                <button
                                  type="button"
                                  className={`button ${isSelected ? "primary" : "secondary"}`}
                                  onClick={() => setSelectedCell(isSelected ? null : { employeeId: emp.id, date: d })}
                                >
                                  {anom > 0 ? `⚠ ${formatMinutes(mins)}` : mins > 0 ? `✓ ${formatMinutes(mins)}` : onLeave ? t("app.conge") : "+"}
                                </button>
                              </td>
                            );
                          })}
                        </tr>
                  );
                }}
                after={
                  selectedCell && (
                    <div className="att-day-card">
                      <div className="att-quick-head">
                        <div>
                          <span className="eyebrow">POINTAGE DU JOUR · {selectedCell.date}</span>
                          <strong>{employees.find((e) => e.id === selectedCell.employeeId)?.firstName} {employees.find((e) => e.id === selectedCell.employeeId)?.lastName}</strong>
                        </div>
                        <div className="att-actions">
                          {isAdmin && (
                            <>
                              <button type="button" className="button primary" onClick={() => quickFullDay(selectedCell.employeeId, selectedCell.date)}>
                                Journée 09:00 → 18:00
                              </button>
                              <button type="button" className="button secondary" onClick={() => quickPoint(selectedCell.employeeId, selectedCell.date, "09:00", "entry")}>
                                + Entrée 09:00
                              </button>
                              <button type="button" className="button secondary" onClick={() => quickPoint(selectedCell.employeeId, selectedCell.date, "18:00", "exit")}>
                                + Sortie 18:00
                              </button>
                            </>
                          )}
                          <button type="button" className="button secondary" onClick={() => setSelectedCell(null)}>{t("common.close")}</button>
                        </div>
                      </div>
                      <div className="att-actions att-day-punches">
                        {[...(punchesByCell.get(`${selectedCell.employeeId}|${selectedCell.date}`) || [])]
                          .sort((a, b) => a.occurredAt.localeCompare(b.occurredAt))
                          .map((p) => (
                            <span key={p.id} className="badge neutral">
                              {p.direction === "entry" ? t("app.entree") : p.direction === "exit" ? t("app.sortie") : t("app.aQualifier")} · {p.occurredAt.slice(11, 16)} ({punchSourceLabel(p.source)})
                            </span>
                          ))}
                      </div>
                    </div>
                  )
                }
              />
            ) : journalMode === "events" ? (
              <VirtualTable
                count={sortedEvents.length}
                colSpan={7}
                head={<thead><tr><SortableTh sortKey="salarie" sort={eventSort.sort} onSort={eventSort.onSort}>{t("app.salarie2")}</SortableTh><SortableTh sortKey="when" sort={eventSort.sort} onSort={eventSort.onSort}>{t("app.dateHeure")}</SortableTh><SortableTh sortKey="sens" sort={eventSort.sort} onSort={eventSort.onSort}>{t("app.sensHeader")}</SortableTh><th>{t("app.preuveHeader")}</th><SortableTh sortKey="pointeuse" sort={eventSort.sort} onSort={eventSort.onSort}>{t("app.pointeuse2")}</SortableTh><th>{t("app.etat")}</th><th><span className="visually-hidden">{t("app.actions")}</span></th></tr></thead>}
                renderRow={(index, rowProps) => {
                  const punch = sortedEvents[index];
                  return (
                    <tr key={punch.id} className={punch.deleted ? "punch-deleted" : punch.unlinked ? "row-warning" : ""} {...rowProps}>
                      <td className="site-framed" style={punch.employeeId ? siteStyle(siteColorOf(sites, siteOfEmployee.get(punch.employeeId))) : undefined}><span><strong>{punch.employeeName || `ID ZK ${punch.deviceUserId}`}</strong><small>{punch.employeeId || t("app.nonRattache")}{punch.employeeId && sites.length > 1 && <> · <SiteChip sites={sites} siteId={siteOfEmployee.get(punch.employeeId)} /></>}</small></span></td>
                      <td>{new Date(punch.occurredAt).toLocaleString(intlLocale())}</td>
                      <td><em className="badge neutral">{punch.direction === "entry" ? t("app.entree") : punch.direction === "exit" ? t("app.sortie") : t("app.aQualifier")}</em></td>
                      <td>{verificationLabel(punch.verification)}</td>
                      <td>{punch.deviceName || t("app.saisieManuelle")}</td>
                      <td>{punch.deleted ? <span className="punch-deleted-info" title={deletedInfo(punch)}><em className="badge neutral">{t("app.supprime")}</em> {deletedInfo(punch)}</span> : punch.edited ? <em className="badge neutral">{t("app.corrige")}</em> : punch.source === "device" ? t("dash.brut") : t("app.manuel")}</td>
                      <td>{isAdmin && !punch.deleted && <div className="row-actions"><button className="icon-button labeled" onClick={() => setEditing(punch)}><Icon name="more" /> {t("app.controler")}</button></div>}</td>
                    </tr>
                  );
                }}
              />
            ) : (
              <VirtualTable
                count={sortedDaily.length}
                colSpan={6}
                head={<thead><tr><SortableTh sortKey="salarie" sort={dailySort.sort} onSort={dailySort.onSort}>{t("app.salarie2")}</SortableTh><SortableTh sortKey="date" sort={dailySort.sort} onSort={dailySort.onSort}>DATE</SortableTh><th>{t("app.premiereEntree")}</th><th>{t("app.derniereSortie")}</th><SortableTh sortKey="worked" sort={dailySort.sort} onSort={dailySort.onSort}>{t("app.travailLu")}</SortableTh><SortableTh sortKey="anomalies" sort={dailySort.sort} onSort={dailySort.onSort}>{t("app.anomalies")}</SortableTh></tr></thead>}
                renderRow={(index, rowProps) => {
                  const row = sortedDaily[index];
                  return (
                    <tr key={`${row.items[0].employeeId}-${row.items[0].occurredAt.slice(0, 10)}`} {...rowProps}>
                      <td className="site-framed" style={row.items[0].employeeId ? siteStyle(siteColorOf(sites, siteOfEmployee.get(row.items[0].employeeId))) : undefined}><span><strong>{row.items[0].employeeName || `ID ZK ${row.items[0].deviceUserId}`}</strong><small>{row.items[0].employeeId || t("app.nonRattache")}</small></span></td>
                      <td>{row.items[0].occurredAt.slice(0, 10)}</td>
                      <td>{row.items.find((item) => item.direction !== "exit")?.occurredAt.slice(11, 16) || "—"}</td>
                      <td>{[...row.items].reverse().find((item) => item.direction === "exit")?.occurredAt.slice(11, 16) || "—"}</td>
                      <td>{formatMinutes(row.minutes)}</td>
                      <td>{row.anomalies ? <em className="badge neutral">{row.anomalies} à revoir</em> : t("app.controle")}</td>
                    </tr>
                  );
                }}
              />
            )}
            <div className="panel-foot"><span>{t("app.triDuPlusRecentDonnees")}</span>{page.nextCursor > 0 && <button className="button secondary small" onClick={() => loadJournal(page.nextCursor, true)}>{t("app.chargerLaSuite")}</button>}</div>
          </section>
          {periodSummary.length > 0 && (
            <section className="panel table-panel att-summary">
              <div className="panel-head">
                <div>
                  <h2>Synthèse mensuelle · {month}</h2>
                  <p>{t("app.calculeeSelonLesReglesMarocaines")}</p>
                </div>
              </div>
              <VirtualTable
                count={sortedSummary.length}
                colSpan={7}
                head={
                  <thead>
                    <tr>
                      <SortableTh sortKey="salarie" sort={summarySort.sort} onSort={summarySort.onSort}>{t("app.salarie2")}</SortableTh>
                      <SortableTh sortKey="days" sort={summarySort.sort} onSort={summarySort.onSort}>{t("app.joursPointes")}</SortableTh>
                      <SortableTh sortKey="worked" sort={summarySort.sort} onSort={summarySort.onSort}>{t("app.heuresTravaillees")}</SortableTh>
                      <SortableTh sortKey="late" sort={summarySort.sort} onSort={summarySort.onSort}>{t("app.retards")}</SortableTh>
                      <SortableTh sortKey="overtime" sort={summarySort.sort} onSort={summarySort.onSort}>{t("app.heuresSupp")}</SortableTh>
                      <SortableTh sortKey="holiday" sort={summarySort.sort} onSort={summarySort.onSort}>{t("app.feries")}</SortableTh>
                      <SortableTh sortKey="anomalies" sort={summarySort.sort} onSort={summarySort.onSort}>{t("app.anomalies")}</SortableTh>
                    </tr>
                  </thead>
                }
                renderRow={(index, rowProps) => {
                  const s = sortedSummary[index];
                  return (
                      <tr key={s.employeeId} {...rowProps}>
                        <td><strong>{s.employeeName || s.employeeId}</strong><small>{s.employeeId}</small></td>
                        <td>{s.daysWorked} j (suggéré : {s.suggestedDaysCount} j)</td>
                        <td>{formatMinutes(s.workedMinutes)}</td>
                        <td>{s.lateMinutes > 0 ? `${s.lateMinutes} min` : "—"}</td>
                        <td>{s.overtimeMinutes > 0 ? formatMinutes(s.overtimeMinutes) : "—"}</td>
                        <td>{s.holidayMinutes > 0 ? formatMinutes(s.holidayMinutes) : "—"}</td>
                        <td>{s.anomalyCount > 0 ? <em className="badge neutral">{s.anomalyCount}</em> : "OK"}</td>
                      </tr>
                  );
                }}
              />
            </section>
          )}
        </>
      )}

      {view === "leaves" && (
        <div className="attendance-calendar-layout">
          <section className="panel table-panel">
            <div className="panel-head">
              <div>
                <h2>{t("app.congesAbsences2")}</h2>
                <p>{t("app.suiviLegalMarocainArt231")}</p>
              </div>
            </div>
            {leaveBalance && (
              <div className="attendance-metrics att-leave-metrics">
                <span><small>{t("app.droitAnnuel")} <LegalTip rule="leave" /></small><strong>{t("unit.days", { days: leaveBalance.annualEntitlement })}</strong></span>
                <span><small>{t("app.acquisADate")}</small><strong>{t("unit.days", { days: leaveBalance.accruedDays })}</strong></span>
                <span><small>{t("app.prisPayes")}</small><strong>{t("unit.days", { days: leaveBalance.takenPaidDays })}</strong></span>
                <span><small>{t("app.soldeRestant")}</small><strong>{t("unit.days", { days: leaveBalance.remainingDays })}</strong></span>
              </div>
            )}
            <div className="table-scroll">
              <table>
                <thead>
                  <tr>
                    <SortableTh sortKey="salarie" sort={leaveSort.sort} onSort={leaveSort.onSort}>{t("app.salarie2")}</SortableTh>
                    <SortableTh sortKey="type" sort={leaveSort.sort} onSort={leaveSort.onSort}>{t("app.typeHeader")}</SortableTh>
                    <SortableTh sortKey="period" sort={leaveSort.sort} onSort={leaveSort.onSort}>{t("app.periode")}</SortableTh>
                    <SortableTh sortKey="days" sort={leaveSort.sort} onSort={leaveSort.onSort}>{t("app.col.days")}</SortableTh>
                    <th>{t("app.noteHeader")}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {sortedLeaves.map((l) => (
                    <tr key={l.id}>
                      <td><strong>{l.employeeName}</strong><small>{l.employeeId}</small></td>
                      <td>
                        <em className="badge neutral">
                          {l.leaveType === "conge_paye" ? t("leave.conge_paye") : l.leaveType === "maladie" ? t("leave.maladie") : l.leaveType === "maternite" ? t("leave.maternite") : l.leaveType === "exceptionnel" ? t("app.exceptionnel") : t("app.sansSolde")}
                        </em>
                      </td>
                      <td>{l.startDate} → {l.endDate}</td>
                      <td>{t("unit.days", { days: l.days })}</td>
                      <td>{l.note || "—"}</td>
                      <td>
                        {isAdmin && (
                          <button className="icon-button" onClick={() => removeLeave(l.id)} aria-label={t("app.supprimerCeConge")}>
                            <Icon name="trash" />
                          </button>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {leaves.length === 0 && <div className="empty-table">{t("app.aucunCongeOuAbsenceEnregistre")}</div>}
            </div>
          </section>
          <form ref={leaveForm.ref} className="panel holiday-form pm-side-form" noValidate onSubmit={saveLeave}>
            <h2>{t("app.enregistrerUnConge")}</h2>
            <SearchSelect
              label={t("app.salarie")}
              value={leaveDraft.employeeId}
              set={(employeeId) => {
                setLeaveDraft({ ...leaveDraft, employeeId });
                refreshLeaveBalance(employeeId);
              }}
              options={employeeOptions(employees)}
            />
            <SelectField
              label={t("app.typeDabsence")}
              value={leaveDraft.leaveType}
              set={(leaveType) => setLeaveDraft({ ...leaveDraft, leaveType: leaveType as LeaveRecord["leaveType"] })}
            >
              <option value="conge_paye">{t("app.congePayeAnnuelArt231")}</option>
              <option value="maladie">{t("app.arretMaladie")}</option>
              <option value="maternite">{t("app.congeMaternite14SemArt")}</option>
              <option value="exceptionnel">{t("app.absenceExceptionnelleMariageNaissance")}</option>
              <option value="sans_solde">{t("leave.sans_solde")}</option>
            </SelectField>
            <DateField name="startDate" label={t("app.du")} value={leaveDraft.startDate} set={(startDate) => setLeaveDraft({ ...leaveDraft, startDate })} error={leaveForm.errors.startDate} />
            <DateField name="endDate" label={t("app.au")} value={leaveDraft.endDate} set={(endDate) => setLeaveDraft({ ...leaveDraft, endDate })} error={leaveForm.errors.endDate} />
            <TextField
              name="days"
              error={leaveForm.errors.days}
              label={t("app.nombreDeJoursOuvrables")}
              type="number"
              value={String(leaveDraft.days)}
              set={(v) => setLeaveDraft({ ...leaveDraft, days: Number(v) })}
              min={0.5}
              max={365}
              step={0.5}
            />
            <Combobox
              kind="leaveNote"
              label={t("app.motifJustificatif")}
              value={leaveDraft.note}
              set={(note) => setLeaveDraft({ ...leaveDraft, note })}
              required={false}
            />
            <button className="button primary wide" disabled={!isAdmin}>{t("app.enregistrerLeConge")}</button>
          </form>
        </div>
      )}

      {view === "navette" && (
        <NavetteGrid
          rows={navetteRows}
          onRowsChange={setNavetteRows}
          month={month}
          siteId={activeSiteId}
          siteLabel={activeSiteId === "ALL" ? t("app.tousLesSites3", { sitesCount: sites.length }) : sites.find((s) => s.id === activeSiteId)?.name || activeSiteId}
          notify={notify}
          sites={sites}
          onApplied={onPayrollChanged}
        />
      )}

      {view === "calendar" && (
        <div className="attendance-calendar-layout">
          <section className="panel holiday-list">
            <div className="panel-head"><div><h2>{t("app.calendrierMonth", { month })}</h2><p>{t("app.calendrierLead")}</p></div></div>
            {holidays.map((holiday) => (
              <article key={holiday.date}>
                <time>{holiday.date.slice(8, 10)}<small>{new Date(`${holiday.date}T12:00:00`).toLocaleDateString(intlLocale(), { month: "short" })}</small></time>
                <span><strong>{holiday.name}</strong><small>{holiday.kind === "company" ? t("app.jourEntreprise") : holiday.kind === "religious" ? t("app.feteReligieuse") : t("app.feteNationale")} · {holiday.status === "confirmed" ? t("app.confirme") : t("app.aConfirmer")}</small></span>
                <b>+{holiday.premiumBasisPoints / 100}%</b>
                {isAdmin && holiday.kind === "company" && <button className="icon-button" onClick={() => removeHoliday(holiday.date)} aria-label={`Supprimer ${holiday.name}`}><Icon name="trash" /></button>}
              </article>
            ))}
            {holidays.length === 0 && <div className="empty-table">{t("app.aucunJourFerieNiJour")}</div>}
          </section>
          <form ref={holidayForm.ref} className="panel holiday-form pm-side-form" noValidate onSubmit={saveHoliday}>
            <span className="eyebrow">{t("app.regleExceptionnelle")}</span><h2>{t("app.ajouterUnJourSpecial")}</h2>
            <DateField name="date" label={t("app.date")} value={holidayDraft.date} set={(date) => setHolidayDraft({ ...holidayDraft, date })} error={holidayForm.errors.date} />
            <TextField name="name" label={t("app.libelle")} value={holidayDraft.name} set={(name) => setHolidayDraft({ ...holidayDraft, name })} error={holidayForm.errors.name} />
            <SelectField label={t("app.type")} value={holidayDraft.kind} set={(kind) => setHolidayDraft({ ...holidayDraft, kind: kind as Holiday["kind"] })}>
              <option value="company">{t("app.jourSpecialEntreprise")}</option><option value="religious">{t("app.feteReligieuse")}</option><option value="national">{t("app.feteNationale")}</option>
            </SelectField>
            <TextField name="premium" error={holidayForm.errors.premium} label={t("app.majorationHoraire")} type="number" value={String(holidayDraft.premiumBasisPoints / 100)} set={(value) => setHolidayDraft({ ...holidayDraft, premiumBasisPoints: Math.round(Number(value) * 100) })} min={0} max={500} step={1} />
            <SelectField label={t("app.validation")} value={holidayDraft.status} set={(status) => setHolidayDraft({ ...holidayDraft, status: status as Holiday["status"] })}>
              <option value="confirmed">{t("app.confirme")}</option><option value="provisional">{t("app.aConfirmer")}</option>
            </SelectField>
            <TextField name="source" label={t("app.sourceDecision")} value={holidayDraft.source} set={(source) => setHolidayDraft({ ...holidayDraft, source })} error={holidayForm.errors.source} />
            <button className="button primary wide" disabled={!isAdmin}>{t("app.enregistrerLeJourEtSon")}</button>
          </form>
        </div>
      )}

      {view === "rules" && (
        <form ref={policyForm.ref} className="panel attendance-rules" noValidate onSubmit={savePolicy}>
          <div className="rules-heading"><div><span className="eyebrow">{t("app.referentielVersionne")}</span><h2>{t("app.tempsDeTravailEtMajorations")}</h2><p>{t("app.basePriveeNonAgricole44")}</p></div><em>{policy.rulesVersion}</em></div>
          <div className="form-grid rules-grid">
            <SelectField label={t("app.secteur")} value={policy.sector} set={(sector) => setPolicy({ ...policy, sector: sector as WorkPolicy["sector"], weeklyMinutes: sector === "agricultural" ? (ENGINE_RULES.workTime.annualHoursAgricultural * 60) / 52 : ENGINE_RULES.workTime.legalWeeklyHours * 60 })}>
              <option value="non_agricultural">{t("app.nonAgricole")}</option><option value="agricultural">{t("app.agricole")}</option>
            </SelectField>
            <TextField rule="workTime" name="weeklyHours" error={policyForm.errors.weeklyHours} label={t("app.dureeHebdomadaireHeures")} type="number" value={String(policy.weeklyMinutes / 60)} set={(value) => setPolicy({ ...policy, weeklyMinutes: Math.round(Number(value) * 60) })} min={1} max={168} step={0.25} />
            <TextField name="dayStart" error={policyForm.errors.dayStart} label={t("app.debutPlageDeJour")} type="time" value={policy.dayStart} set={(dayStart) => setPolicy({ ...policy, dayStart })} />
            <TextField name="dayEnd" error={policyForm.errors.dayEnd} label={t("app.finPlageDeJour")} type="time" value={policy.dayEnd} set={(dayEnd) => setPolicy({ ...policy, dayEnd })} />
            <TextField name="breakMinutes" error={policyForm.errors.breakMinutes} label={t("app.pauseQuotidienneMin")} type="number" value={String(policy.breakMinutes)} set={(value) => setPolicy({ ...policy, breakMinutes: Number(value) })} min={0} max={720} />
            <TextField name="graceMinutes" error={policyForm.errors.graceMinutes} label={t("app.toleranceRetardMin")} type="number" value={String(policy.graceMinutes)} set={(value) => setPolicy({ ...policy, graceMinutes: Number(value) })} min={0} max={180} />
            <TextField rule="attendancePremiums" name="dayPremium" error={policyForm.errors.dayPremium} label={t("app.majorationJourOuvrable")} type="number" value={String(policy.dayPremiumBasisPoints / 100)} set={(value) => setPolicy({ ...policy, dayPremiumBasisPoints: Math.round(Number(value) * 100) })} min={0} />
            <TextField rule="attendancePremiums" name="nightPremium" error={policyForm.errors.nightPremium} label={t("app.majorationNuitOuvrable")} type="number" value={String(policy.nightPremiumBasisPoints / 100)} set={(value) => setPolicy({ ...policy, nightPremiumBasisPoints: Math.round(Number(value) * 100) })} min={0} />
            <TextField rule="attendancePremiums" name="restDayPremium" error={policyForm.errors.restDayPremium} label={t("app.reposHebdomadaireDeJour")} type="number" value={String(policy.restDayPremiumBasisPoints / 100)} set={(value) => setPolicy({ ...policy, restDayPremiumBasisPoints: Math.round(Number(value) * 100) })} min={0} />
            <TextField rule="attendancePremiums" name="restNightPremium" error={policyForm.errors.restNightPremium} label={t("app.reposHebdomadaireDeNuit")} type="number" value={String(policy.restNightPremiumBasisPoints / 100)} set={(value) => setPolicy({ ...policy, restNightPremiumBasisPoints: Math.round(Number(value) * 100) })} min={0} />
          </div>
          <div className="legal-control"><Icon name="shield" /><div><strong>{t("app.gardeFouDeCalcul")}</strong><small>{t("app.gardeFouHelp")}</small></div></div>
          <div className="dialog-actions"><button className="button primary" disabled={!isAdmin}>{t("app.enregistrerLesRegles")}</button></div>
        </form>
      )}
      </div>

      {editing && (
        <AttendancePunchDialog
          value={editing === "new" ? null : editing}
          employees={employees}
          devices={devices}
          close={() => setEditing(null)}
          saved={async () => { setEditing(null); await loadJournal(); }}
          notify={notify}
        />
      )}
      {exportOpen && <AttendanceExportDialog filter={filter} close={() => setExportOpen(false)} notify={notify} />}
    </>
  );
}

// « par Admin le 10/12/2026 09:00 : motif » of a deleted punch.
function deletedInfo(punch: Punch) {
  // paie_now(): UTC « YYYY-MM-DD HH:MM:SS ».
  const raw = punch.deletedAt?.replace(" ", "T") || "";
  const at = raw ? new Date(/Z|[+-]\d\d:?\d\d$/.test(raw) ? raw : `${raw}Z`) : null;
  return t("app.supprimeInfo", {
    by: punch.deletedBy || "—",
    at: at && !Number.isNaN(at.getTime()) ? at.toLocaleString(intlLocale()) : punch.deletedAt || "—",
    reason: punch.deleteReason || "—",
  });
}

export function AttendancePunchDialog({
  value,
  employees,
  devices,
  close,
  saved,
  notify,
}: {
  value: Punch | null;
  employees: Employee[];
  devices: Device[];
  close: () => void;
  saved: () => Promise<void>;
  notify: (value: string) => void;
}) {
  const localValue = value?.occurredAt
    ? new Date(value.occurredAt).toISOString().slice(0, 16)
    : new Date().toISOString().slice(0, 16),
    [employeeId, setEmployeeId] = useState(value?.employeeId || ""),
    [deviceId, setDeviceId] = useState(value?.deviceId || 0),
    [occurredAt, setOccurredAt] = useState(localValue),
    [direction, setDirection] = useState(value?.direction || "entry"),
    [verification, setVerification] = useState(value?.verification || "manual"),
    [note, setNote] = useState(value?.note || ""),
    [reason, setReason] = useState(""),
    [history, setHistory] = useState<{ id: number; action: string; reason: string; changedBy: string; changedAt: string }[]>([]),
    [error, setError] = useState(""),
    [deleting, setDeleting] = useState(false);
  const [occurredDate, occurredTime = ""] = occurredAt.split("T");
  const form = useFormValidation();
  useEffect(() => {
    if (value?.id && isNative) ListAttendancePunchChanges(value.id).then((rows) => setHistory(rows as typeof history)).catch(() => undefined);
  }, [value?.id]);
  async function submit(event: FormEvent) {
    event.preventDefault();
    setError("");
    if (!form.validate()) return;
    try {
      const input = {
        id: value?.id || 0,
        employeeId,
        deviceId,
        occurredAt: new Date(occurredAt).toISOString(),
        direction,
        verification,
        note,
        reason,
      };
      if (isNative) await SaveAttendancePunch(input as never);
      await saved();
      notify(value ? t("app.pointageCorrigeLancienneValeurReste") : t("app.pointageManuelAjouteEtJournalise"));
    } catch (caught) {
      setError(friendlyError(caught));
    }
  }

  // Deletion of a manual punch: the same reason as a correction, confirmed,
  // kept in the immutable history (the punch leaves the journal).
  async function remove() {
    setError("");
    if (!value?.id || deleting || !form.validate()) return;
    const ok = await confirmDialog({
      title: t("app.supprimerLePointage"),
      message: t("app.supprimerLePointageConfirm"),
      confirmLabel: t("common.delete"),
      danger: true,
    });
    if (!ok) return;
    setDeleting(true);
    try {
      if (isNative) await DeleteAttendancePunch(value.id, reason);
      await saved();
      notify(t("app.pointageSupprime"));
    } catch (caught) {
      setError(friendlyError(caught));
    } finally {
      setDeleting(false);
    }
  }

  return (
    <div className="backdrop" onMouseDown={close}>
      <form ref={form.ref} className="dialog attendance-dialog" noValidate onSubmit={submit} onMouseDown={(event) => event.stopPropagation()}>
        <DialogHead eyebrow={value ? t("app.correctionAuditee") : t("app.saisieControlee")} title={value ? t("app.corrigerLePointage") : t("app.ajouterUnPointage")} close={close} />
        <div className="form-grid two">
          <SearchSelect name="employeeId" label={t("app.salarie")} value={employeeId} set={setEmployeeId} required placeholder="" error={form.errors.employeeId} options={employeeOptions(employees)} />
          <div className="date-time-fields">
            <DateField name="occurredDate" label={t("app.date")} value={occurredDate} set={(date) => setOccurredAt(`${date}T${occurredTime || "08:00"}`)} error={form.errors.occurredDate} />
            <TextField name="occurredTime" label={t("app.heure")} type="time" value={occurredTime} set={(time) => setOccurredAt(`${occurredDate}T${time}`)} error={form.errors.occurredTime} />
          </div>
          <SelectField label={t("app.sens")} value={direction} set={(next) => setDirection(next as Punch["direction"])}>
            <option value="entry">{t("app.entree")}</option><option value="exit">{t("app.sortie")}</option><option value="unknown">{t("app.aQualifier")}</option>
          </SelectField>
          <SelectField label={t("app.methode")} value={verification} set={setVerification}>
            <option value="manual">{t("app.saisieManuelle")}</option><option value="face">{t("app.visage")}</option><option value="fingerprint">{t("app.empreinte")}</option><option value="card">{t("app.badge")}</option><option value="password">{t("app.code")}</option><option value="other">{t("app.autre")}</option>
          </SelectField>
          <SelectField label={t("app.pointeuseDorigine")} value={String(deviceId)} set={(next) => setDeviceId(Number(next))} required={false}>
            <option value="0">{t("app.aucuneSaisieManuelle")}</option>{devices.map((device) => <option key={device.id} value={device.id}>{device.name}</option>)}
          </SelectField>
          <TextField label={t("app.note")} value={note} set={setNote} required={false} />
          {value && <div className="span-two"><TextField name="reason" label={t("app.motifObligatoireDeLaCorrection")} value={reason} set={setReason} hint={t("app.auMoins5Caracteres")} minLength={5} error={form.errors.reason} /></div>}
        </div>
        {history.length > 0 && <div className="audit-strip"><strong>{t("app.historiqueImmuable")}</strong>{history.map((item) => <span key={item.id}><b>{item.changedBy}</b> · {item.reason} · {new Date(item.changedAt).toLocaleString(intlLocale())}</span>)}</div>}
        {error && <div className="form-error dialog-error"><Icon name="warning" />{error}</div>}
        {value ? (
          <div className="dialog-actions split">
            <button type="button" className="button danger" disabled={deleting} onClick={remove}>{t("app.supprimerLePointage")}</button>
            <div style={{ display: "flex", gap: 8 }}>
              <button type="button" className="button secondary" onClick={close}>{t("common.cancel")}</button>
              <button className="button primary" disabled={deleting}>{t("app.enregistrerLaCorrection")}</button>
            </div>
          </div>
        ) : (
          <div className="dialog-actions"><button type="button" className="button secondary" onClick={close}>{t("common.cancel")}</button><button className="button primary">{value ? t("app.enregistrerLaCorrection") : t("app.ajouterAuJournal")}</button></div>
        )}
      </form>
    </div>
  );
}

function AttendanceExportDialog({ filter, close, notify }: { filter: PunchFilter; close: () => void; notify: (value: string) => void }) {
  const options = [
      ["employeeId", t("field.matricule")], ["employeeName", t("app.salarie")], ["occurredAt", t("app.colDateTime")],
      ["direction", t("app.sens")], ["deviceName", t("app.pointeuse")], ["deviceUserId", t("app.idPointeuse")],
      ["verification", t("app.methode")], ["source", t("app.source")], ["note", t("app.note")], ["edited", t("app.corrige")],
    ],
    [columns, setColumns] = useState(options.slice(0, 8).map(([key]) => key)),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  async function submit(event: FormEvent) {
    event.preventDefault(); setBusy(true); setError("");
    try {
      if (isNative) {
        const result = await SaveAttendanceExport({ filter: { ...filter, cursor: 0 }, columns } as never);
        notify(t("app.pointageSExporteSVers", { recordCount: result.recordCount.toLocaleString("fr"), path: result.path }));
      } else notify(t("app.exportPersonnalisePretEnMode"));
      close();
    } catch (caught) {
      // A cancelled save dialog is not an error: say so and keep the dialog open.
      if (/annulé/i.test(String(caught))) notify(t("app.exportAnnuleAucunFichierEnregistre"));
      else setError(friendlyError(caught));
    }
    finally { setBusy(false); }
  }

  return (
    <div className="backdrop" onMouseDown={close}>
      <form className="dialog compact export-dialog" noValidate onSubmit={submit} onMouseDown={(event) => event.stopPropagation()}>
        <DialogHead eyebrow={t("app.exportSurMesure")} title={t("app.choisirLesColonnes")} close={close} />
        <p className="dialog-intro">{t("app.leFiltreActuelEstConserve")}</p>
        <div className="column-picker">{options.map(([key, label]) => (
          <label key={key}><input type="checkbox" checked={columns.includes(key)} onChange={(event) => setColumns(event.target.checked ? [...columns, key] : columns.filter((column) => column !== key))} /><span>{label}</span></label>
        ))}</div>
        {error && <div className="form-error dialog-error"><Icon name="warning" />{error}</div>}
        <div className="dialog-actions"><button type="button" className="button secondary" onClick={close}>{t("common.cancel")}</button><BusyButton busy={busy} busyText={t("app.ecriture")} className="button primary" disabled={columns.length === 0}>{t("app.enregistrerLeCsv")}</BusyButton></div>
      </form>
    </div>
  );
}

/** Site sync status stored by the backend ("never", "ok (12 enregistrements)", "error: …") in French. */
export function siteSyncLabel(value: string | undefined) {
  if (!value || value === "never") return t("app.siteSyncNever");
  if (value.startsWith("ok")) return t("app.siteSyncOk", { rest: value.slice(2) });
  if (value.startsWith("error:")) return t("app.siteSyncError", { error: value.slice(6).trim() });
  return value;
}

function displayDateTime(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString(intlLocale());
}

/** AAAA-MM-JJ → JJ/MM/AAAA (Moroccan display); other values unchanged. */
function formatDisplayDate(value: string) {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value.trim());
  return match ? `${match[3]}/${match[2]}/${match[1]}` : value;
}

function punchSourceLabel(value: string) {
  return ({ device: "pointeuse", manual: "saisie manuelle" } as Record<string, string>)[value] || value;
}

function verificationLabel(value: string) {

  // French labels resolved through the catalog (interface language).
  return translateKnown(({ face: "Visage", fingerprint: "Empreinte", card: "Badge", password: "Code", manual: "Manuel", other: "Autre" } as Record<string, string>)[value] || value);
}

function formatMinutes(value: number) {
  return `${Math.floor(value / 60)} h ${String(value % 60).padStart(2, "0")}`;
}

function DevicesPage({
  employees,
  isAdmin,
  notify,
}: {
  employees: Employee[];
  isAdmin: boolean;
  notify: (value: string) => void;
}) {
  const [devices, setDevices] = useState<Device[]>([]),
    [editing, setEditing] = useState<Device>(blankDevice),
    [profile, setProfile] = useState<{
      authentication: string[];
      faceCapacity: number;
      fingerCapacity: number;
      maxEvents: number;
    } | null>(null),
    [testing, setTesting] = useState(false),
    [linkEmployee, setLinkEmployee] = useState(""),
    [deviceUserID, setDeviceUserID] = useState("");
  const discovery = useDeviceDiscovery(notify);
  const load = () =>
    isNative
      ? ListAttendanceDevices().then((value) => setDevices(value as Device[]))
      : Promise.resolve(
          setDevices([
            { ...blankDevice, id: 1, lastStatus: "online", linkedUsers: 3 },
          ]),
        );
  useEffect(() => {
    load().catch((error) => notify(friendlyError(error)));
    if (isNative)
      AttendanceProfiles().then((value) => setProfile(value[0] || null));
    else
      setProfile({
        authentication: ["visage", "empreinte", "badge optionnel"],
        faceCapacity: 100,
        fingerCapacity: 500,
        maxEvents: 50000,
      });
  }, []);
  // The « Lier » row has its own button (it never went through the form's
  // validation): its fields must not block saving the device.
  const deviceForm = useFormValidation({ exclude: ".link-form" });
  async function save(event: FormEvent) {
    event.preventDefault();
    if (!deviceForm.validate()) return;
    try {
      const saved = isNative
        ? await SaveAttendanceDevice(editing as never)
        : { ...editing, id: editing.id || 2 };
      setEditing(saved as Device);
      await load();
      notify(t("app.enregistree2", { name: saved.name }));
    } catch (error) {
      notify(friendlyError(error));
    }
  }
  async function test() {
    setTesting(true);
    try {
      if (!isNative) {
        notify(t("app.mb10VlJoignable4Ms"));
        return;
      }
      const result = await TestAttendanceDevice(editing as never);
      notify(`${result.message} ${result.latencyMs} ms`);
      await load();
    } catch (error) {
      notify(friendlyError(error));
    } finally {
      setTesting(false);
    }
  }
  async function link(event: FormEvent) {
    event.preventDefault();
    try {
      if (isNative)
        await LinkAttendanceEmployee(editing.id, linkEmployee, deviceUserID);
      notify(
        t("app.identifiantZktecoLieAuSalarie", { deviceUserID, linkEmployee }),
      );
      setLinkEmployee("");
      setDeviceUserID("");
      await load();
    } catch (error) {
      notify(friendlyError(error));
    }
  }

  return (
    <>
      <div className="page-title">
        <div>
          <span className="eyebrow">{t("app.tempsPresence")}</span>
          <h1>{t("nav.devices")}</h1>
          <p>
            {t("app.devicesLead")}
          </p>
        </div>
        <button
          className="button primary"
          onClick={() => setEditing({ ...blankDevice })}
        >
          {t("app.ajouterUnePointeuse")}
        </button>
      </div>
      <div className="banner blue">
        <Icon name="shield" />
        <div>
          <strong>{t("app.profilPrioritaireMb10Vl")}</strong>
          <small>
            {t("app.mb10Profile")}
          </small>
        </div>
      </div>
      <PointerConnectivityPanel isAdmin={isAdmin} notify={notify} />
      <div className="device-layout">
        <section className="panel device-list">
          <div className="panel-head">
            <div>
              <h2>{t("app.terminaux")}</h2>
              <p>{devices.length} pointeuse(s) configurée(s)</p>
            </div>
            {isAdmin && <DiscoverDevicesButton busy={discovery.busy} onClick={() => void discovery.run()} />}
          </div>
          {isAdmin && (
            <DiscoveredDevicesList
              results={discovery.results}
              devices={devices}
              onPick={(form) => {
                setEditing({ ...blankDevice, ...form });
                notify(t("app.discoverFilled", { address: `${form.host}:${form.port}` }));
              }}
            />
          )}
          {devices.map((device) => (
            <button
              key={device.id}
              className={editing.id === device.id ? "selected" : ""}
              onClick={() => setEditing(device)}
            >
              <span className="device-symbol">
                <Icon name="device" />
              </span>
              <span>
                <strong>{device.name}</strong>
                <small>
                  {device.model} · {device.transport === "wireguard" ? t("app.tunnelPrive") : t("app.reseauLocal")} · {device.host}:{device.port}
                </small>
              </span>
              <em
                className={`badge ${device.lastStatus === "online" ? "success" : "neutral"}`}
              >
                {device.lastStatus === "online"
                  ? t("app.enLigne")
                  : device.lastStatus === "offline"
                    ? t("app.horsLigne")
                    : t("app.aTester")}
              </em>
              <b>{device.linkedUsers} lié(s)</b>
            </button>
          ))}
          {devices.length === 0 && (
            <div className="empty-table">{t("app.aucunePointeuseConfigureeRenseignezLe")}</div>
          )}
        </section>
        <form ref={deviceForm.ref} className="panel device-form" noValidate onSubmit={save}>
          <h2>{editing.id ? t("app.modifierLaPointeuse") : t("app.nouvellePointeuse")}</h2>
          <div className="form-grid">
            <TextField
              name="name"
              label={t("field.lastName")}
              value={editing.name}
              set={(value) => setEditing({ ...editing, name: value })}
              error={deviceForm.errors.name}
            />
            <TextField
              name="model"
              label={t("app.modele")}
              value={editing.model}
              set={(value) => setEditing({ ...editing, model: value })}
              error={deviceForm.errors.model}
            />
            <SelectField
              label={t("app.modeDeConnexion")}
              value={editing.protocol}
              set={(value) => setEditing({ ...editing, protocol: value })}
              hint={t("app.adaptateurUtilisePourDialoguerAvec")}
            >
              <option value="standalone">{t("app.standaloneTcpIp")}</option>
              <option value="adms">{t("app.pushAdms")}</option>
              <option value="biotime">{t("app.apiZkbioTime")}</option>
            </SelectField>
            <SelectField
              label={t("app.cheminReseau")}
              value={editing.transport}
              set={(value) =>
                setEditing({
                  ...editing,
                  transport: value as Device["transport"],
                })
              }
              hint={t("app.leTunnelResteInterneA")}
            >
              <option value="lan">{t("app.reseauLocalDirect")}</option>
              <option value="wireguard">{t("app.wireguardEspaceUtilisateur")}</option>
            </SelectField>
            <TextField
              name="host"
              label={t("app.adresseIpHote")}
              value={editing.host}
              set={(value) => setEditing({ ...editing, host: value })}
              error={deviceForm.errors.host}
            />
            <TextField
              name="port"
              label={t("app.port")}
              value={String(editing.port)}
              set={(value) => setEditing({ ...editing, port: Number(value) })}
              error={deviceForm.errors.port}
            />
            {editing.protocol === "adms" && (
              <TextField
                name="serialNumber"
                error={deviceForm.errors.serialNumber}
                label={t("app.nDeSerieZkteco")}
                value={editing.serialNumber}
                set={(value) =>
                  setEditing({ ...editing, serialNumber: value })
                }
                hint={t("app.doitCorrespondreExactementAuParametre")}
                pattern="[A-Za-z0-9._-]{1,64}"
                maxLength={64}
              />
            )}
          </div>
          <div className="device-capabilities">
            <span>
              <Icon name="users" />
              <strong>{profile?.faceCapacity || 100}</strong> visages
            </span>
            <span>
              <Icon name="users" />
              <strong>{profile?.fingerCapacity || 500}</strong> empreintes
            </span>
            <span>
              <Icon name="clock" />
              <strong>
                {(profile?.maxEvents || 50000).toLocaleString("fr")}
              </strong>{" "}
              événements
            </span>
            <span>
              <Icon name="shield" />
              <strong>
                {profile?.authentication.join(" · ") || "Visage · empreinte"}
              </strong>
            </span>
          </div>
          <div className="dialog-actions split">
            <BusyButton
              type="button"
              busy={testing}
              busyText={t("app.test")}
              className="button secondary"
              onClick={test}
            >
              {t("app.testerLaConnexion")}
            </BusyButton>
            <button className="button primary">
              {t("common.save")}
            </button>
          </div>
          {editing.id > 0 && (
            <div className="link-form">
              <div>
                <strong>{t("app.lierUnSalarie")}</strong>
                <small>{t("app.idNumeriqueSansZeroInitial")}</small>
              </div>
              <SearchSelect
                label={t("app.salarie")}
                value={linkEmployee}
                set={setLinkEmployee}
                compact
                required
                options={employeeOptions(employees, t("emp.choose"))}
              />
              <TextField
                label={t("app.idPointeuse")}
                value={deviceUserID}
                set={setDeviceUserID}
                compact
              />
              <button
                type="button"
                className="button secondary"
                onClick={(event) => link(event as unknown as FormEvent)}
              >
                {t("app.lier")}
              </button>
            </div>
          )}
        </form>
      </div>
      <section className="panel protocol-note">
        <Icon name="database" />
        <div>
          <strong>{t("app.compatibiliteParAdaptateurs")}</strong>
          <p>
            {t("app.compatNote")}
          </p>
        </div>
      </section>
    </>
  );
}

function PointerConnectivityPanel({
  isAdmin,
  notify,
}: {
  isAdmin: boolean;
  notify: (value: string) => void;
}) {
  const emptyConfig: PointerConnectivityConfig = {
    hook: {
      enabled: false,
      bindAddress: "0.0.0.0",
      port: 8088,
      allowedNetworks: ["192.168.0.0/16"],
      firewallConsent: false,
    },
    wireGuard: {
      enabled: false,
      address: "10.77.0.2/32",
      privateKey: "",
      peerPublicKey: "",
      presharedKey: "",
      endpoint: "",
      allowedIPs: ["10.90.0.0/24"],
      persistentKeepaliveSeconds: 25,
      mtu: 1420,
    },
  };
  const [status, setStatus] = useState<PointerConnectivityStatus | null>(null),
    [draft, setDraft] = useState<PointerConnectivityConfig>(emptyConfig),
    [open, setOpen] = useState(false),
    [saving, setSaving] = useState(false),
    [error, setError] = useState(""),
    [generatedPublicKey, setGeneratedPublicKey] = useState(""),
    [importText, setImportText] = useState(""),
    [testTarget, setTestTarget] = useState("10.255.255.34"),
    [testingTunnel, setTestingTunnel] = useState(false),
    [testResult, setTestResult] = useState<PointerConnectivityTest | null>(null);

  const applyStatus = (value: PointerConnectivityStatus) => {
    setStatus(value);
    setDraft({
      hook: { ...value.config.hook },
      wireGuard: {
        enabled: value.config.wireGuard.enabled,
        address: value.config.wireGuard.address || "10.77.0.2/32",
        privateKey: "",
        peerPublicKey: value.config.wireGuard.peerPublicKey || "",
        presharedKey: "",
        endpoint: value.config.wireGuard.endpoint || "",
        allowedIPs: value.config.wireGuard.allowedIPs?.length
          ? value.config.wireGuard.allowedIPs
          : ["10.90.0.0/24"],
        persistentKeepaliveSeconds:
          value.config.wireGuard.persistentKeepaliveSeconds || 25,
        mtu: value.config.wireGuard.mtu || 1420,
      },
    });
  };

  useEffect(() => {
    if (isNative) {
      GetPointerConnectivity()
        .then((value) => applyStatus(value as PointerConnectivityStatus))
        .catch((reason) => setError(friendlyError(reason)));
      return;
    }
    applyStatus({
      collectorActive: false,
      wireGuardActive: false,
      wireGuardHandshake: false,
      wireGuardResolvedEndpoint: "",
      wireGuardLastHandshakeAt: "",
      wireGuardReceivedBytes: 0,
      wireGuardSentBytes: 0,
      lanAddress: "",
      tunnelAddress: "",
      firewallGuidance:
        "Le système demandera l’autorisation des connexions entrantes uniquement pour PUSH / ADMS.",
      lastError: "",
      config: {
        hook: emptyConfig.hook,
        wireGuard: {
          ...emptyConfig.wireGuard,
          hasPrivateKey: false,
          publicKey: "",
          hasPresharedKey: false,
        },
      },
    });
  }, []);

  const networkList = (value: string) =>
    value
      .split(/[;,\n]+/)
      .map((item) => item.trim())
      .filter(Boolean);

  async function generateIdentity() {
    try {
      const identity = isNative
        ? await GeneratePointerWireGuardIdentity()
        : { privateKey: "clé-privée-générée", publicKey: "clé-publique-générée" };
      setDraft((current) => ({
        ...current,
        wireGuard: { ...current.wireGuard, privateKey: identity.privateKey },
      }));
      setGeneratedPublicKey(identity.publicKey);
      notify(t("app.nouvelleIdentiteWireguardCreeeLa"));
    } catch (reason) {
      setError(friendlyError(reason));
    }
  }

  function importConfiguration() {
    try {
      const imported = parseWireGuardConfig(importText);
      setDraft((current) => ({
        ...current,
        wireGuard: {
          ...current.wireGuard,
          enabled: true,
          address: imported.address,
          privateKey: imported.privateKey,
          peerPublicKey: imported.peerPublicKey,
          presharedKey: imported.presharedKey,
          endpoint: imported.endpoint,
          allowedIPs: imported.allowedIPs,
          persistentKeepaliveSeconds: imported.persistentKeepaliveSeconds,
          mtu: imported.mtu || current.wireGuard.mtu,
        },
      }));
      setImportText("");
      setError("");
      notify(t("app.configurationImporteeClesInterfaceEt"));
    } catch (reason) {
      setError(friendlyError(reason));
    }
  }

  async function testTunnel() {
    setTestingTunnel(true);
    setError("");
    setTestResult(null);
    try {
      const result = isNative
        ? await TestPointerWireGuard(testTarget)
        : {
            target: testTarget,
            reachable: true,
            latencyMilliseconds: 18,
            handshakeEstablished: true,
            lastHandshakeAt: new Date().toISOString(),
            resolvedEndpoint: "172.239.44.171:51820",
            receivedBytes: 128,
            sentBytes: 128,
            message: t("app.pointeuseJoignableViaWireguardEn", { testTarget }),
          };
      setTestResult(result as PointerConnectivityTest);
      if (isNative) {
        const nextStatus = await GetPointerConnectivity();
        applyStatus(nextStatus as PointerConnectivityStatus);
      }
    } catch (reason) {
      setError(friendlyError(reason));
    } finally {
      setTestingTunnel(false);
    }
  }

  const pointerForm = useFormValidation();
  async function save(event: FormEvent) {
    event.preventDefault();
    if (!pointerForm.validate()) return;
    setSaving(true);
    setError("");
    try {
      const next = isNative
        ? await SavePointerConnectivity(draft as never)
        : ({
            ...status,
            collectorActive: draft.hook.enabled,
            wireGuardActive: draft.wireGuard.enabled,
            lanAddress: draft.hook.enabled
              ? `${draft.hook.bindAddress}:${draft.hook.port}`
              : "",
            tunnelAddress:
              draft.hook.enabled && draft.wireGuard.enabled
                ? `${draft.wireGuard.address.split("/")[0]}:${draft.hook.port}`
                : "",
            lastError: "",
            config: {
              hook: draft.hook,
              wireGuard: {
                ...draft.wireGuard,
                hasPrivateKey: Boolean(draft.wireGuard.privateKey),
                publicKey: generatedPublicKey,
                hasPresharedKey: Boolean(draft.wireGuard.presharedKey),
              },
            },
          } as PointerConnectivityStatus);
      applyStatus(next as PointerConnectivityStatus);
      setGeneratedPublicKey("");
      notify(t("app.connectiviteDesPointeusesEnregistreeEt"));
      setOpen(false);
    } catch (reason) {
      setError(friendlyError(reason));
    } finally {
      setSaving(false);
    }
  }

  const localPublicKey = generatedPublicKey || status?.config.wireGuard.publicKey;

  return (
    <section className="panel pointer-connectivity" data-testid="pointer-connectivity">
      <header className="pointer-connectivity-head">
        <div>
          <span className="eyebrow">{t("app.passerellePointeuses")}</span>
          <h2>{t("app.connexionsLocalesEtSitesDistants")}</h2>
          <p>{t("app.servicesReservesAuxTerminauxConfigures")}</p>
        </div>
        <div className="pointer-service-state">
          <span className={status?.collectorActive ? "active" : "idle"}>
            Collecteur {status?.collectorActive ? "actif" : t("app.arrete")}
          </span>
          <span className={status?.wireGuardActive ? "active" : "idle"}>
            WireGuard {status?.wireGuardHandshake ? t("app.connecte") : status?.wireGuardActive ? t("app.initialise") : t("app.arrete")}
          </span>
        </div>
        <button className="button secondary" onClick={() => setOpen((value) => !value)} disabled={!isAdmin}>
          {open ? t("common.close") : t("app.configurer")}
        </button>
      </header>

      <div className="pointer-paths">
        <article>
          <b>01</b>
          <span><strong>{t("app.standalone")}</strong><small>{t("app.radexPaieRhAppelleLa")}</small></span>
        </article>
        <article>
          <b>02</b>
          <span><strong>{t("app.pushAdms")}</strong><small>{t("app.laPointeuseEnvoieSonJournal")}</small></span>
        </article>
        <article>
          <b>03</b>
          <span><strong>{t("app.siteDerriereNat")}</strong><small>{t("app.wireguardFonctionneDansRadexPaie")}</small></span>
        </article>
      </div>

      {status?.lastError && <div className="pointer-error" role="alert"><Icon name="warning" /><span><strong>{t("app.serviceNonDemarre")}</strong><small>{status.lastError}</small></span></div>}
      {error && <div className="pointer-error" role="alert"><Icon name="warning" /><span><strong>{t("app.configurationACorriger")}</strong><small>{error}</small></span></div>}

      {status?.wireGuardActive && <div className="wireguard-diagnostic">
        <div className="wireguard-diagnostic-copy">
          <span className="eyebrow">{t("app.testDuTunnel")}</span>
          <strong>{status.wireGuardHandshake ? t("app.handshakeEtabli") : t("app.enAttenteDuPremierHandshake")}</strong>
          <small>Endpoint résolu : {status.wireGuardResolvedEndpoint || t("app.enAttente")}</small>
        </div>
        <TextField label={t("app.ipDeLaPointeuseA")} value={testTarget} set={setTestTarget} inputMode="decimal" />
        <BusyButton type="button" busy={testingTunnel} busyText={t("app.test")} className="button secondary" onClick={testTunnel}>
          {t("app.testerLePing")}
        </BusyButton>
        {testResult && <div className={testResult.reachable ? "wireguard-test-result success" : "wireguard-test-result failure"} role="status">
          <strong>{testResult.reachable ? `${testResult.latencyMilliseconds} ms` : testResult.handshakeEstablished ? t("app.tunnelOkCibleMuette") : t("app.aucunHandshake")}</strong>
          <small>{testResult.message}</small>
          <small>{testResult.resolvedEndpoint} · RX {testResult.receivedBytes} o · TX {testResult.sentBytes} o</small>
        </div>}
      </div>}

      {open && (
        <form ref={pointerForm.ref} className="pointer-setup" noValidate onSubmit={save}>
          <fieldset>
            <legend><span>01</span><div><strong>{t("app.collecteurPushAdms")}</strong><small>{t("app.aActiverSeulementSiUne")}</small></div></legend>
            <label className="pointer-check">
              <input type="checkbox" checked={draft.hook.enabled} onChange={(event) => setDraft({ ...draft, hook: { ...draft.hook, enabled: event.target.checked } })} />
              <span><strong>{t("app.recevoirLesJournauxDesPointeuses")}</strong><small>{t("app.ecouteLocaleLimiteeAuxReseaux")}</small></span>
            </label>
            {draft.hook.enabled && <div className="pointer-grid">
              <TextField name="bindAddress" error={pointerForm.errors.bindAddress} label={t("app.adresseDecoute")} value={draft.hook.bindAddress} set={(bindAddress) => setDraft({ ...draft, hook: { ...draft.hook, bindAddress } })} hint={t("app.0000Ecoute")} />
              <TextField name="admsPort" error={pointerForm.errors.admsPort} label={t("app.portAdms")} type="number" value={String(draft.hook.port)} set={(port) => setDraft({ ...draft, hook: { ...draft.hook, port: Number(port) } })} min={1} max={65535} />
              <TextField name="allowedNetworks" error={pointerForm.errors.allowedNetworks} label={t("app.reseauxDePointeusesAutorises")} value={draft.hook.allowedNetworks.join(", ")} set={(value) => setDraft({ ...draft, hook: { ...draft.hook, allowedNetworks: networkList(value) } })} hint={t("app.cidrSeparesParDesVirgules")} />
              <div className="firewall-copy"><Icon name="shield" /><span><strong>{t("app.autorisationDuPareFeu")}</strong><small>{status?.firewallGuidance}</small></span></div>
              <label className="pointer-check consent">
                <input type="checkbox" checked={draft.hook.firewallConsent} onChange={(event) => setDraft({ ...draft, hook: { ...draft.hook, firewallConsent: event.target.checked } })} name="firewallConsent" aria-invalid={Boolean(pointerForm.errors.firewallConsent)} required />
                <span><strong>{t("app.jautoriseCetteEcouteEntrante")}</strong><small>{t("app.jeLimiteraiLaccesAuReseau")}</small>{pointerForm.errors.firewallConsent && <small className="field-error">{pointerForm.errors.firewallConsent}</small>}</span>
              </label>
            </div>}
          </fieldset>

          <fieldset>
            <legend><span>02</span><div><strong>{t("app.wireguardEnEspaceUtilisateur")}</strong><small>{t("app.pourJoindreUnePasserelleDistante")}</small></div></legend>
            <label className="pointer-check">
              <input type="checkbox" checked={draft.wireGuard.enabled} onChange={(event) => setDraft({ ...draft, wireGuard: { ...draft.wireGuard, enabled: event.target.checked } })} />
              <span><strong>{t("app.activerLeTunnelPriveDes")}</strong><small>{t("app.seulesLesFichesMarqueesWireguard")}</small></span>
            </label>
            {draft.wireGuard.enabled && <>
              <div className="wireguard-import">
                <div><strong>{t("app.importerUnFichierWireguard")}</strong><small>{t("app.collezLeContenuCompletDns")}</small></div>
                <textarea aria-label={t("app.configurationWireguardAImporter")} value={importText} onChange={(event) => setImportText(event.target.value)} placeholder={'[Interface]\nPrivateKey = …\nAddress = 10.255.255.36/32\n\n[Peer]\nPublicKey = …\nEndpoint = wg.example.ma:51820\nAllowedIPs = 10.255.255.32/27'} spellCheck={false} />
                <button type="button" className="button secondary" onClick={importConfiguration} disabled={!importText.trim()}>{t("app.analyserEtRemplir")}</button>
              </div>
              <div className="pointer-grid wireguard-grid">
                <TextField name="wgAddress" error={pointerForm.errors.wgAddress} label={t("app.adressePriveeRadexPaieRh")} value={draft.wireGuard.address} set={(address) => setDraft({ ...draft, wireGuard: { ...draft.wireGuard, address } })} />
                <TextField name="privateKey" error={pointerForm.errors.privateKey} label="[Interface] PrivateKey" type="password" value={draft.wireGuard.privateKey || ""} set={(privateKey) => setDraft({ ...draft, wireGuard: { ...draft.wireGuard, privateKey } })} required={!status?.config.wireGuard.hasPrivateKey} autoComplete="new-password" hint={status?.config.wireGuard.hasPrivateKey ? t("app.laisserVidePourConserverLa") : t("app.clePriveeDeCetteApplication")} />
                <TextField name="peerPublicKey" error={pointerForm.errors.peerPublicKey} label="[Peer] PublicKey" value={draft.wireGuard.peerPublicKey} set={(peerPublicKey) => setDraft({ ...draft, wireGuard: { ...draft.wireGuard, peerPublicKey } })} hint={t("app.clePubliqueDeLaPasserelle")} />
                <TextField name="endpoint" error={pointerForm.errors.endpoint} label="Passerelle WireGuard · [Peer] Endpoint" value={draft.wireGuard.endpoint} set={(endpoint) => setDraft({ ...draft, wireGuard: { ...draft.wireGuard, endpoint } })} hint={t("app.nomDnsOuAdresseIp")} />
                <TextField name="allowedIPs" error={pointerForm.errors.allowedIPs} label={t("app.sousReseauxDistantsDesPointeuses")} value={draft.wireGuard.allowedIPs.join(", ")} set={(value) => setDraft({ ...draft, wireGuard: { ...draft.wireGuard, allowedIPs: networkList(value) } })} hint={t("app.lesRoutesParDefautSont")} />
                <TextField name="presharedKey" error={pointerForm.errors.presharedKey} label={t("app.clePrepartageeOptionnelle")} type="password" value={draft.wireGuard.presharedKey || ""} set={(presharedKey) => setDraft({ ...draft, wireGuard: { ...draft.wireGuard, presharedKey } })} required={false} autoComplete="new-password" />
              </div>
              <div className="wireguard-identity">
                <div><small>{t("app.clePubliqueLocaleACopier")}</small><strong>{localPublicKey || t("app.generezDabordLidentiteRadexPaie")}</strong></div>
                <button type="button" className="button secondary" onClick={generateIdentity}>{t("app.genererLidentite")}</button>
              </div>
              <div className="pointer-grid compact-network-grid">
                <TextField name="keepalive" error={pointerForm.errors.keepalive} label={t("app.maintienNatSecondes")} type="number" value={String(draft.wireGuard.persistentKeepaliveSeconds)} set={(value) => setDraft({ ...draft, wireGuard: { ...draft.wireGuard, persistentKeepaliveSeconds: Number(value) } })} min={0} max={3600} hint={t("app.25SRecommandeDerriereNat")} />
                <TextField name="mtu" error={pointerForm.errors.mtu} label="MTU" type="number" value={String(draft.wireGuard.mtu)} set={(value) => setDraft({ ...draft, wireGuard: { ...draft.wireGuard, mtu: Number(value) } })} min={1280} max={9000} />
              </div>
            </>}
          </fieldset>
          <div className="pointer-setup-actions">
            <span><Icon name="lock" /><small>{t("app.laClePriveeNestJamais")}</small></span>
            <BusyButton busy={saving} busyText={t("app.demarrage")} className="button primary">{t("app.enregistrerEtAppliquer")}</BusyButton>
          </div>
        </form>
      )}
    </section>
  );
}

function EmployeeDialog({
  value,
  mode = "fiche",
  period = "",
  sites = [],
  close,
  save,
  openFiche,
  focus,
}: {
  value: Employee;
  /** "month": variables of the active month only; "fiche": identity and contract. */
  mode?: EmployeeDialogMode;
  period?: string;
  sites?: Site[];
  close: () => void;
  /** created: new record, saved with CreateEmployee (never overwrites). */
  save: (value: Employee, created?: boolean) => Promise<void>;
  /** Month mode: switches to the full fiche (Collaborateurs). */
  openFiche?: () => void;
  /** Field to focus on open (« Compléter » in the notifications centre). */
  focus?: string;
}) {
  const fiche = mode === "fiche";
  const hourlyGate = useHourlyGate();
  const [employee, setEmployee] = useState(value),
    [error, setError] = useState(""),
    [errors, setErrors] = useState<EmployeeErrors>({}),
    // Non-blocking warnings, surfaced with a distinct style; submit is allowed.
    [warnings, setWarnings] = useState<EmployeeErrors>({}),
    [busy, setBusy] = useState(false);
  // Matricule of a new employee: proposed by the numbering scheme (not
  // reserved); left untouched, the server attributes the next free one.
  const isNew = !value.firstName;
  // Optional photo (fiche only): stored at once by SetEmployeePhoto, not with
  // « Enregistrer », so it needs an existing record.
  const [photo, setPhoto] = useState("");
  const [zoomed, setZoomed] = useState(false);
  useEffect(() => {
    if (!fiche || isNew || !value.id) return;
    let live = true;
    fetchEmployeePhoto(value.id)
      .then((stored) => live && setPhoto(stored))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [fiche, isNew, value.id]);
  const changePhoto = async (dataURL: string) => {
    const stored = isNative ? ((await SetEmployeePhoto(value.id, dataURL)) as string) : dataURL;
    setPhoto(stored);
    forgetEmployeeThumb(value.id);
  };
  const [matricule, setMatricule] = useState<{ proposed: string; auto: boolean; editable: boolean }>({ proposed: "", auto: false, editable: true });
  const idTouched = useRef(false);
  const peekSite = employee.siteId || "SITE-01",
    peekHire = employee.hireDate || "";
  useEffect(() => {
    if (!isNew || !isNative) return;
    let cancelled = false;
    PeekMatricule(peekSite, peekHire)
      .then((preview) => {
        if (cancelled) return;
        const auto = preview.mode === "auto";
        setMatricule({ proposed: preview.value, auto, editable: preview.editable });
        if (!idTouched.current) setEmployee((current) => ({ ...current, id: auto ? preview.value : "" }));
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [isNew, peekSite, peekHire]);
  // « Aucun » (no fixed rest day) is the default of a new fiche when every
  // poste of the group knows it (model v4); else today's default, Sunday.
  const restTouched = useRef(false);
  useEffect(() => {
    if (!isNew || restTouched.current) return;
    const restDefault = hourlyGate.dailyBlocked ? "DIM" : "AUC";
    setEmployee((current) => (current.restDay === restDefault ? current : { ...current, restDay: restDefault }));
  }, [isNew, hourlyGate.dailyBlocked]);
  const update = (next: Employee, field: keyof Employee) => {
    if (field === "restDay") restTouched.current = true;
    setEmployee(next);
    setErrors((current) => ({ ...current, [field]: undefined }));
    setWarnings((current) => ({ ...current, [field]: undefined }));
    if (error) setError("");
  };
  const focusField = (field: keyof Employee) =>
    window.requestAnimationFrame(() =>
      document.querySelector<HTMLInputElement>(`[name="${field}"]`)?.focus(),
    );
  useEffect(() => {
    if (focus) focusFieldWhenReady(focus);
  }, [focus]);
  // On blur: put the normalised value back and show the format error inline
  // (moroccan-data-formats rules, ma-validation.ts).
  // Blur-time severity: a format problem on an optional identifier (phone,
  // e-mail, CIMR, mutuelle, foreign document, or a wrong RIB key) only warns;
  // the CIN, the CNSS and a wrong RIB length are calculation-blocking errors.
  const blurSeverity: Partial<Record<keyof Employee, Severity>> = {
    phone: "warning", email: "warning", cimrNumber: "warning",
    mutuelleNumber: "warning", idDocNumber: "warning",
  };
  const checkOnBlur =
    (
      field: "cin" | "cnss" | "rib" | "phone" | "email" | "cimrNumber" | "mutuelleNumber" | "idDocNumber",
      check: (value: string) => Checked,
    ) =>
    () => {
      const result = check(String(employee[field] ?? ""));
      setEmployee((current) => ({ ...current, [field]: result.value }));
      let severity: Severity = blurSeverity[field] ?? "error";
      // The RIB: a wrong key (24 digits present) only warns; a wrong length blocks.
      if (field === "rib" && result.error)
        severity = result.value.replace(/\D/g, "").length === 24 ? "warning" : "error";
      if (severity === "warning") {
        setWarnings((current) => ({ ...current, [field]: result.error || undefined }));
        setErrors((current) => ({ ...current, [field]: undefined }));
      } else {
        setErrors((current) => ({ ...current, [field]: result.error || undefined }));
        setWarnings((current) => ({ ...current, [field]: undefined }));
      }
    };

  return (
    <div
      className="backdrop"
      role="dialog"
      aria-modal="true"
      aria-label={
        value.firstName ? t("app.modifierLeSalarie") : t("app.ajouterUnSalarie")
      }
      onMouseDown={close}
    >
      <form
        className="dialog employee-dialog"
        noValidate
        onMouseDown={(event) => event.stopPropagation()}
        onSubmit={async (event) => {
          event.preventDefault();
          const issues = validateEmployee(employee);
          const blocking = issues.filter((issue) => issue.severity === "error");
          const advisories = issues.filter((issue) => issue.severity === "warning");
          // Warnings are surfaced inline but never block the submit.
          setWarnings(
            Object.fromEntries(
              advisories.map((issue) => [issue.field, issue.message]),
            ) as EmployeeErrors,
          );
          if (blocking.length) {
            setErrors(
              Object.fromEntries(
                blocking.map((issue) => [issue.field, issue.message]),
              ) as EmployeeErrors,
            );
            setError(
              blocking.length === 1
                ? blocking[0].message
                : t("app.corrigezLesChampsSignales2", { issuesCount: blocking.length }),
            );
            focusField(blocking[0].field);
            return;
          }
          setErrors({});
          setBusy(true);
          try {
            // Untouched proposal (or non-editable scheme): the server numbers it.
            const serverNumbered =
              isNew && isNative && matricule.auto && (!matricule.editable || !idTouched.current || employee.id === matricule.proposed);
            await save(serverNumbered ? { ...employee, id: "" } : employee, isNew && isNative);
          } catch (reason) {
            const message = friendlyError(reason);
            const field = employeeFieldFromError(String(reason).replace(/^Error:\s*/, ""));
            setError(message.replace(/^[^:]+:\s*/, ""));
            if (field) {
              setErrors((current) => ({
                ...current,
                [field]: message.replace(/^[^:]+:\s*/, ""),
              }));
              focusField(field);
            }
          } finally {
            setBusy(false);
          }
        }}
      >
        <DialogHead
          eyebrow={fiche ? undefined : t("app.variablesDuMoisPaie", { period })}
          title={
            employee.firstName
              ? `${employee.firstName} ${employee.lastName}`
              : t("app.nouveauCollaborateur")
          }
          media={
            fiche && !isNew ? (
              <PersonAvatar
                size="lg"
                name={`${employee.firstName} ${employee.lastName}`}
                src={photoSrc(photo)}
                onZoom={() => setZoomed(true)}
              />
            ) : undefined
          }
          close={close}
        />
        <div className="form-grid two employee-form-body">
          {!fiche && (
            <p className="span-two muted">
              {employee.id} · CIN {employee.cin || "—"} · CNSS {employee.cnss || "—"}
              {openFiche && (
                <>
                  {" · "}
                  <button type="button" className="link-button" onClick={openFiche}>
                    {t("app.editEmployeeFile")}
                  </button>
                </>
              )}
            </p>
          )}
          {fiche && (<>
          <div className="span-two">
            <PictureField
              label={t("pic.photo")}
              hint={t("pic.photoHint")}
              shape="round"
              src={photoSrc(photo)}
              disabledReason={isNew ? t("pic.photoSaveFirst") : undefined}
              onPick={changePhoto}
              onRemove={() => changePhoto("")}
            />
          </div>
          <TextField
            name="firstName"
            label={t("field.firstName")}
            value={employee.firstName}
            set={(firstName) => update({ ...employee, firstName }, "firstName")}
            error={errors.firstName}
          />
          <TextField
            name="lastName"
            label={t("field.lastName")}
            value={employee.lastName}
            set={(lastName) => update({ ...employee, lastName }, "lastName")}
            error={errors.lastName}
          />
          <TextField
            name="id"
            rule="matricule"
            label={t("app.matriculeUnique")}
            hint={
              isNew && matricule.auto
                ? matricule.editable
                  ? t("app.proposeAttribueALenregistrement")
                  : t("app.attribueAutomatiquement")
                : "A–Z · 0–9 · . _ / -"
            }
            value={employee.id}
            set={(id) => {
              idTouched.current = true;
              update({ ...employee, id: id.toUpperCase() }, "id");
            }}
            readOnly={!isNew || (matricule.auto && !matricule.editable)}
            error={errors.id}
            pattern={employeePatterns.id}
            maxLength={32}
          />
          <TextField
            name="cin"
            rule="cin"
            label="CIN"
            hint={isMoroccan(employee) ? t("app.exAb123456") : t("emp.cinForeignHint")}
            value={employee.cin}
            set={(cin) =>
              update({ ...employee, cin: cin.toUpperCase() }, "cin")
            }
            error={errors.cin}
            pattern={employeePatterns.cin}
            maxLength={12}
            required={isMoroccan(employee)}
            onBlur={checkOnBlur("cin", checkCIN)}
          />
          {fiche && (<>
          <Combobox
            kind="nationality"
            name="nationality"
            label={t("field.nationality")}
            hint={t("emp.nationalityHint")}
            value={employee.nationality || ""}
            set={(nationality) => update({ ...employee, nationality }, "nationality")}
            options={[t("emp.moroccan")]}
            error={errors.nationality}
            maxLength={maLimits.name}
          />
          {!isMoroccan(employee) && (<>
          <SelectField
            name="idDocType"
            label={t("field.idDocType")}
            value={employee.idDocType || ""}
            set={(idDocType) => update({ ...employee, idDocType }, "idDocType")}
            required={!employee.cin}
            error={errors.idDocType}
          >
            <option value="">{t("emp.choose")}</option>
            <option value="passport">{t("idDoc.passport")}</option>
            <option value="residence">{t("idDoc.residence")}</option>
          </SelectField>
          <TextField
            name="idDocNumber"
            label={t("field.idDocNumber")}
            value={employee.idDocNumber || ""}
            set={(idDocNumber) => update({ ...employee, idDocNumber: idDocNumber.toUpperCase() }, "idDocNumber")}
            error={errors.idDocNumber}
            maxLength={24}
            required={!employee.cin}
            onBlur={checkOnBlur("idDocNumber", employee.idDocType === "residence" ? checkResidenceCard : checkPassport)}
          />
          <DateField
            name="idDocExpiry"
            label={t("field.idDocExpiry")}
            value={employee.idDocExpiry || ""}
            set={(idDocExpiry) => update({ ...employee, idDocExpiry }, "idDocExpiry")}
            required={false}
          />
          </>)}
          </>)}
          <TextField
            name="cnss"
            rule="cnssNumber"
            label={t("field.cnss")}
            hint={t("app.9ChiffresVideSiNouvel")}
            value={employee.cnss}
            set={(cnss) =>
              update({ ...employee, cnss: cnss.replace(/[^0-9]/g, "") }, "cnss")
            }
            error={errors.cnss}
            pattern={employeePatterns.cnss}
            maxLength={9}
            inputMode="numeric"
            onBlur={checkOnBlur("cnss", checkCNSSNumber)}
          />
          </>)}
          {!fiche && (
          <TextField
            name="daysWorked"
            rule="daysWorked"
            label={t("app.joursCeMois")}
            hint="0–30"
            type="number"
            value={String(exactDaysWorked(employee))}
            set={(daysWorked) =>
              update(withExactDays(employee, Number(daysWorked)), "daysWorked")
            }
            error={errors.daysWorked}
            min={0}
            max={30}
            step={hourlyGate.blocked && !value.halfDay ? 1 : 0.5}
          />
          )}
          {fiche && (<>
          <TextField
            name="dependants"
            rule="family"
            label={t("field.dependants")}
            hint="0–6"
            type="number"
            value={String(employee.dependants)}
            set={(dependants) =>
              update(
                { ...employee, dependants: Number(dependants) },
                "dependants",
              )
            }
            error={errors.dependants}
            min={0}
            max={20}
          />
          <div className="span-two">
            <TextField
              name="rib"
              rule="rib"
              label={t("app.ribMarocain24Chiffres")}
              hint={t("wizard.digitsOnly")}
              value={employee.rib}
              set={(rib) =>
                update({ ...employee, rib: rib.replace(/[^0-9]/g, "") }, "rib")
              }
              error={errors.rib}
              pattern={employeePatterns.rib}
              maxLength={24}
              inputMode="numeric"
              onBlur={checkOnBlur("rib", checkRIB)}
            />
          </div>
          </>)}
          <TextField
            name="grossCentimes"
            rule="checkGross"
            label={isItemized(employee) ? t("app.salaireBrutCalculeALa") : t("app.salaireBrutCeMoisMad")}
            readOnly={isItemized(employee)}
            type="number"
            value={String(employee.grossCentimes / 100)}
            set={(value) =>
              update(
                {
                  ...employee,
                  grossCentimes: Math.round(Number(value) * 100),
                },
                "grossCentimes",
              )
            }
            error={errors.grossCentimes}
            min={0.01}
            step={0.01}
          />
          <TextField
            name="exemptCentimes"
            rule="exempt"
            label={t("app.montantExonereMad")}
            type="number"
            value={String(employee.exemptCentimes / 100)}
            set={(value) =>
              update(
                {
                  ...employee,
                  exemptCentimes: Math.round(Number(value) * 100),
                },
                "exemptCentimes",
              )
            }
            error={errors.exemptCentimes}
            min={0}
            step={0.01}
          />
          {!fiche && (
          <TextField
            name="advanceCentimes"
            rule="checkAdvance"
            label={t("app.avanceCeMoisMad")}
            type="number"
            value={String(employee.advanceCentimes / 100)}
            set={(value) =>
              update(
                {
                  ...employee,
                  advanceCentimes: Math.round(Number(value) * 100),
                },
                "advanceCentimes",
              )
            }
            error={errors.advanceCentimes}
            min={0}
            step={0.01}
          />
          )}
          <PayItemsEditor
            hourlyGate={hourlyGate}
            monthly={!fiche}
            employee={employee}
            onChange={(next) => update(next, "items")}
          />
          {fiche && (<>
          <Combobox
            kind="jobTitle"
            name="jobTitle"
            label={t("app.posteFonction")}
            hint={t("app.optionnelAfficheSurLeBulletin")}
            value={employee.jobTitle || ""}
            set={(jobTitle) => update({ ...employee, jobTitle }, "jobTitle")}
            error={errors.jobTitle}
            maxLength={80}
          />
          <DateField
            name="hireDate"
            rule="checkHireDate"
            label={t("field.hireDate")}
            value={employee.hireDate || ""}
            set={(hireDate) => update({ ...employee, hireDate }, "hireDate")}
            required={false}
          />
          <DateField
            name="exitDate"
            label={t("field.exitDate")}
            value={employee.exitDate || ""}
            set={(exitDate) => update({ ...employee, exitDate }, "exitDate")}
            required={false}
            min={employee.hireDate || undefined}
          />
          <SelectField
            name="exitReason"
            label={t("field.exitReason")}
            hint={t("emp.exitHint")}
            value={employee.exitReason || ""}
            set={(exitReason) => update({ ...employee, exitReason }, "exitReason")}
            required={Boolean(employee.exitDate)}
          >
            <option value="">{t("emp.choose")}</option>
            {exitReasons.map((reason) => (
              <option key={reason} value={reason}>{t(`exitReason.${reason}`)}</option>
            ))}
          </SelectField>
          {(errors.exitDate || errors.exitReason) && (
            <p className="form-error span-two" role="alert">{errors.exitDate || errors.exitReason}</p>
          )}
          {/* Rappels annuels: the medical visit is due 12 months after this date. */}
          <DateField
            name="lastMedicalVisit"
            label={t("field.lastMedicalVisit")}
            value={employee.lastMedicalVisit || ""}
            set={(lastMedicalVisit) => update({ ...employee, lastMedicalVisit }, "lastMedicalVisit")}
            required={false}
          />
          <SearchSelect
            label={t("app.siteEtablissement")}
            value={employee.siteId || "SITE-01"}
            set={(siteId) => update({ ...employee, siteId }, "siteId")}
            options={(sites.length ? sites : [{ id: "SITE-01", name: "Siège principal" }]).map((s) => ({ value: s.id, label: s.name, hint: s.id }))}
          />
          <Combobox
            kind="department"
            name="department"
            label={t("app.departementService")}
            value={employee.department || ""}
            set={(department) => update({ ...employee, department }, "department")}
            required={false}
            error={errors.department}
            maxLength={maLimits.name}
          />
          <Combobox
            kind="category"
            name="category"
            label={t("field.category")}
            value={employee.category || ""}
            set={(category) => update({ ...employee, category }, "category")}
            options={defaultCategories.map((category) => t(`category.${category}`))}
            error={errors.category}
            maxLength={maLimits.name}
          />
          <Combobox
            kind="costCenter"
            name="costCenter"
            label={t("field.costCenter")}
            value={employee.costCenter || ""}
            set={(costCenter) => update({ ...employee, costCenter }, "costCenter")}
            error={errors.costCenter}
            maxLength={maLimits.name}
          />
          <Combobox
            kind="city"
            name="city"
            label={t("field.city")}
            value={employee.city || ""}
            set={(city) => update({ ...employee, city }, "city")}
            error={errors.city}
            maxLength={maLimits.name}
          />
          <SelectField
            label={t("app.typeDeContrat")}
            name="contractType"
            value={employee.contractType || "CDI"}
            set={(contractType) => update({ ...employee, contractType }, "contractType")}
            required={false}
          >
            <option value="CDI">CDI</option>
            <option value="CDD">CDD</option>
            <option value="ANAPEC">{t("app.anapecIdmaj")}</option>
            <option value="Stage">{t("app.stage")}</option>
          </SelectField>
          <SelectField
            label={t("app.jourDeReposNavette")}
            value={employee.restDay || "DIM"}
            set={(restDay) => update({ ...employee, restDay }, "restDay")}
            required={false}
          >
            <option value="DIM">{t("app.dimancheDim")}</option>
            <option value="SAM">{t("app.samediSam")}</option>
            <option value="LUN">{t("app.lundiLun")}</option>
            <option value="MAR">{t("app.mardiMar")}</option>
            <option value="MER">{t("app.mercrediMer")}</option>
            <option value="JEU">{t("app.jeudiJeu")}</option>
            <option value="VEN">{t("app.vendrediVen")}</option>
            {/* Older postes of the group read « Aucun » as Sunday: held until they update (app_daily_gate.go); a stored value is kept. */}
            <option value="AUC" disabled={Boolean(hourlyGate.dailyBlocked) && value.restDay !== "AUC"}>
              {t("app.reposAucun")}
            </option>
          </SelectField>
          <SelectField
            label={t("field.gender")}
            value={employee.gender || "M"}
            set={(gender) => update({ ...employee, gender }, "gender")}
            required={false}
          >
            <option value="M">{t("app.masculin")}</option>
            <option value="F">{t("app.feminin")}</option>
          </SelectField>
          <SelectField
            label={t("app.situationFamilialeSF")}
            value={employee.maritalStatus || t("app.celibataire")}
            set={(maritalStatus) => update({ ...employee, maritalStatus }, "maritalStatus")}
            required={false}
          >
            <option value="Célibataire">{t("app.celibataire")}</option>
            <option value="Marié(e)">{t("app.marieE")}</option>
            <option value="Divorcé(e)">{t("app.divorceE")}</option>
            <option value="Veuf(ve)">{t("app.veufVe")}</option>
          </SelectField>
          <DateField
            name="birthDate"
            rule="minAge"
            label={t("field.birthDate")}
            value={employee.birthDate || ""}
            set={(birthDate) => update({ ...employee, birthDate }, "birthDate")}
            required={false}
          />
          <TextField
            name="childrenCount"
            label={t("app.enfantsNbEnf")}
            type="number"
            value={String(employee.childrenCount ?? 0)}
            set={(v) => update({ ...employee, childrenCount: Number(v) }, "childrenCount")}
            min={0}
            max={20}
            required={false}
            error={errors.childrenCount}
          />
          <SelectField
            label={t("app.modeDeReglement")}
            value={employee.paymentMethod || t("app.virement")}
            set={(paymentMethod) => update({ ...employee, paymentMethod }, "paymentMethod")}
            required={false}
          >
            <option value="Virement">{t("app.virement")}</option>
            <option value="Chèque">{t("app.cheque")}</option>
            <option value="Espèces">{t("app.especes")}</option>
          </SelectField>
          <Combobox
            kind="bankName"
            name="bankName"
            label={t("wizard.bank")}
            value={employee.bankName || ""}
            set={(bankName) => update({ ...employee, bankName }, "bankName")}
            required={false}
            error={errors.bankName}
            maxLength={maLimits.name}
          />
          <TextField
            name="mutuelleNumber"
            rule="mutuelleNumber"
            label={t("app.nMutuelle")}
            value={employee.mutuelleNumber || ""}
            set={(mutuelleNumber) => update({ ...employee, mutuelleNumber }, "mutuelleNumber")}
            required={false}
            error={errors.mutuelleNumber}
            maxLength={maLimits.mutuelle + 4}
            onBlur={checkOnBlur("mutuelleNumber", checkMutuelle)}
          />
          <TextField
            name="cimrNumber"
            rule="cimrNumber"
            label={t("field.cimrNumber")}
            value={employee.cimrNumber || ""}
            set={(cimrNumber) => update({ ...employee, cimrNumber }, "cimrNumber")}
            required={false}
            error={errors.cimrNumber}
            maxLength={maLimits.cimr + 4}
            onBlur={checkOnBlur("cimrNumber", checkCIMR)}
          />
          <TextField
            name="cimrRateBp"
            rule="cimr"
            label={t("app.tauxCimrSalarie")}
            type="number"
            value={String((employee.cimrRateBp ?? 0) / 100)}
            set={(v) => update({ ...employee, cimrRateBp: Math.round(Number(v) * 100) }, "cimrRateBp")}
            min={0}
            max={12}
            step={0.5}
            required={false}
          />
          <TextField
            name="phone"
            label={t("field.phone")}
            value={employee.phone || ""}
            set={(phone) => update({ ...employee, phone }, "phone")}
            required={false}
            hint={t("app.0612345678")}
            error={errors.phone}
            inputMode="tel"
            maxLength={maInputMax.phone}
            onBlur={checkOnBlur("phone", checkPhone)}
          />
          <TextField
            name="email"
            label={t("app.email")}
            value={employee.email || ""}
            set={(email) => update({ ...employee, email }, "email")}
            required={false}
            error={errors.email}
            inputMode="email"
            maxLength={maLimits.email}
            onBlur={checkOnBlur("email", checkEmail)}
          />
          <div className="span-two">
            <TextField
              name="address"
              label={t("wizard.address")}
              value={employee.address || ""}
              set={(address) => update({ ...employee, address }, "address")}
              required={false}
              error={errors.address}
              maxLength={maLimits.address}
            />
          </div>
          </>)}
          {fiche && employee.hireDate && /^\d{4}-\d{2}-\d{2}$/.test(employee.hireDate) && (
            <div className="span-two banner brand employee-seniority">
              <Icon name="check" />
              <div>
                <strong>
                  Ancienneté : {seniorityYears(employee.hireDate)} an(s) · Prime légale Art. 350 : +{seniorityRatePercent(seniorityYears(employee.hireDate))}%
                  <LegalTip rule="seniority" />
                </strong>
                <small>
                  Droit annuel aux congés payés (Art. 231) : {annualLeaveEntitlement(seniorityYears(employee.hireDate))} jours ouvrables/an.
                  <LegalTip rule="leave" />
                </small>
              </div>
            </div>
          )}
        </div>
        {error && (
          <div className="form-error dialog-error" role="alert">
            <Icon name="warning" size={14} />
            {error}
          </div>
        )}
        {Object.values(warnings).some(Boolean) && (
          <div className="form-warning dialog-warning" role="status">
            <Icon name="warning" size={14} />
            <ul>
              {Object.entries(warnings)
                .filter(([, message]) => Boolean(message))
                .map(([field, message]) => (
                  <li key={field}>{message}</li>
                ))}
            </ul>
          </div>
        )}
        <div className="secure-note">
          <Icon name="calendar" />
          <span>
            <strong>{fiche ? t("app.ficheUnique") : t("app.ceMoisSeulement")}</strong>
            {fiche
              ? t("app.identiteEtContratSontCommuns")
              : t("app.joursHeuresSupplementairesPrimesEt3")}
          </span>
        </div>
        <div className="dialog-actions">
          <button type="button" className="button secondary" onClick={close}>
            {t("common.cancel")}
          </button>
          <BusyButton busy={busy} busyText={t("common.saving")} className="button primary">
            {t("common.save")}
          </BusyButton>
        </div>
        {zoomed && photo && (
          <PhotoLightbox
            src={photoSrc(photo) ?? ""}
            name={`${employee.firstName} ${employee.lastName}`}
            onClose={() => setZoomed(false)}
          />
        )}
      </form>
    </div>
  );
}
/** Month proposed by « Nouveau mois »: the one after the latest, else the current month. */
export function suggestNextPeriod(existing: string[], today: Date): string {
  const latest = [...existing].filter((p) => /^\d{4}-\d{2}$/.test(p)).sort().pop();
  if (!latest) return `${today.getFullYear()}-${String(today.getMonth() + 1).padStart(2, "0")}`;
  const [year, month] = latest.split("-").map(Number);
  return month === 12 ? `${year + 1}-01` : `${year}-${String(month + 1).padStart(2, "0")}`;
}

function PeriodDialog({
  periods,
  close,
  create,
}: {
  periods: Period[];
  close: () => void;
  create: (period: string, copy: string) => void;
}) {
  const [period, setPeriod] = useState(() => suggestNextPeriod(periods.map((item) => item.period), new Date())),
    [source, setSource] = useState(periods[0]?.period || "");
  const form = useFormValidation();

  return (
    <div className="backdrop">
      <form
        ref={form.ref}
        className="dialog compact"
        noValidate
        onSubmit={(event) => {
          event.preventDefault();
          if (!form.validate()) return;
          create(period, source);
        }}
      >
        <DialogHead
          eyebrow={t("app.nouvellePaie")}
          title={t("app.creerUnMois")}
          close={close}
        />
        <MonthField name="period" label={t("app.periode2")} value={period} set={setPeriod} error={form.errors.period} />
        <SelectField
          label={t("app.reprendreLesSalairesDe")}
          value={source}
          set={setSource}
          required={false}
        >
          <option value="">{t("app.aucunMoisValeursDuReferentiel")}</option>
          {periods.map((item) => (
            <option key={item.period} value={item.period}>
              {item.period}
            </option>
          ))}
        </SelectField>
        <div className="banner mini">
          <Icon name="check" />
          <div>
            <strong>{t("app.repriseIntelligente")}</strong>
            <small>
              {source
                ? t("app.tousLesCollaborateursSalairesEt", { source })
                : t("app.tousLesCollaborateursAvecLes")}
            </small>
          </div>
        </div>
        <div className="dialog-actions">
          <button type="button" className="button secondary" onClick={close}>
            {t("common.cancel")}
          </button>
          <button className="button primary">{t("app.creerLaPeriode")}</button>
        </div>
      </form>
    </div>
  );
}
function Metric({
  label,
  value,
  detail,
  rule,
}: {
  label: string;
  value: string;
  detail: string;
  rule?: RuleId;
}) {

  return (
    <article className="panel metric">
      <div>
        <span>
          {label}
          {rule && <LegalTip rule={rule} />}
        </span>
      </div>
      <strong>{value}</strong>
      <small>{detail}</small>
    </article>
  );
}
function TextField({
  name,
  label,
  value,
  set,
  placeholder = "",
  type = "text",
  autoComplete,
  readOnly = false,
  hint,
  compact = false,
  required = true,
  error,
  pattern,
  maxLength,
  minLength,
  inputMode,
  min,
  max,
  step,
  onBlur,
  rule,
}: {
  name?: string;
  label: string;
  value: string;
  set: (value: string) => void;
  placeholder?: string;
  type?: string;
  autoComplete?: string;
  readOnly?: boolean;
  hint?: string;
  compact?: boolean;
  required?: boolean;
  error?: string;
  pattern?: string;
  maxLength?: number;
  minLength?: number;
  inputMode?:
    | "none"
    | "text"
    | "tel"
    | "url"
    | "email"
    | "numeric"
    | "decimal"
    | "search";
  min?: number;
  max?: number;
  step?: number;
  /** Normalisation / format check when the field loses focus. */
  onBlur?: () => void;
  /** Legal tooltip (« ? ») of the rule behind this field. */
  rule?: RuleId;
}) {
  const id = useId(),
    errorID = `${id}-error`;

  return (
    <FieldRoot
      rule={rule}
      className={`field pm-control ${compact ? "compact-control" : ""} ${error ? "invalid" : ""}`}
      htmlFor={id}
    >
      <span className="control-label">
        <FieldLabel id={id} label={label} rule={rule} />
        {hint && <small>{hint}</small>}
      </span>
      <span className="control-shell">
        <input
          id={id}
          name={name}
          type={type}
          value={value}
          onChange={(event) => set(event.target.value)}
          onBlur={onBlur}
          placeholder={placeholder}
          autoComplete={autoComplete}
          readOnly={readOnly}
          required={required}
          aria-invalid={Boolean(error)}
          aria-describedby={error ? errorID : undefined}
          pattern={pattern}
          maxLength={maxLength}
          minLength={minLength}
          inputMode={inputMode}
          min={min}
          max={max}
          step={step}
        />
        {(readOnly || type === "month") && (
          <span className="control-stamp" aria-hidden="true">
            {readOnly ? t("app.lie") : "MOIS"}
          </span>
        )}
      </span>
      {error && (
        <small className="field-error" id={errorID}>
          {translateKnown(error)}
        </small>
      )}
    </FieldRoot>
  );
}

function SelectField({
  label,
  value,
  set,
  children,
  hint,
  compact = false,
  required = true,
  name,
  rule,
  error,
}: {
  label: string;
  value: string;
  set: (value: string) => void;
  children: ReactNode;
  hint?: string;
  compact?: boolean;
  required?: boolean;
  name?: string;
  /** Legal tooltip (« ? ») of the rule behind this field. */
  rule?: RuleId;
  /** Shown under the control, inside the field (never as an extra grid cell). */
  error?: string;
}) {
  const id = useId();

  return (
    <FieldRoot
      rule={rule}
      className={`field pm-control select-control ${compact ? "compact-control" : ""} ${error ? "invalid" : ""}`}
      htmlFor={id}
    >
      <span className="control-label">
        <FieldLabel id={id} label={label} rule={rule} />
        {hint && <small>{hint}</small>}
      </span>
      <span className="control-shell">
        <Select
          id={id}
          name={name}
          value={value}
          onChange={(event) => set(event.target.value)}
          required={required}
          aria-invalid={Boolean(error)}
          aria-describedby={error ? `${id}-error` : undefined}
        >
          {children}
        </Select>
      </span>
      {error && (
        <small className="field-error" id={`${id}-error`}>
          {translateKnown(error)}
        </small>
      )}
    </FieldRoot>
  );
}

function SearchField({
  value,
  set,
}: {
  value: string;
  set: (value: string) => void;
}) {
  return (
    <SearchInput label={t("app.rechercherUnSalarie")} value={value} set={set} placeholder={t("app.nomCinOuCnss")} />
  );
}
function DialogHead({
  eyebrow,
  title,
  close,
  media,
}: {
  /** Optional line above the title (left out when the title says it all). */
  eyebrow?: string;
  title: string;
  close: () => void;
  /** Optional picture before the title (employee photo). */
  media?: ReactNode;
}) {

  return (
    <div className="dialog-head">
      <div className={media ? "dialog-head-media" : undefined}>
        {media}
        <div>
          {eyebrow && <span className="eyebrow">{eyebrow}</span>}
          <h2>{title}</h2>
        </div>
      </div>
      <button type="button" onClick={close} aria-label={t("common.closeWindow")} data-dialog-close>
        ×
      </button>
    </div>
  );
}
function CNSSWorkbench({
  period,
  employees,
  readiness,
  result,
  issue,
  busy,
  generate,
  feedback,
}: {
  period: Period;
  employees: Employee[];
  readiness: CNSSReadiness;
  result: CNSSResult | null;
  issue: CNSSErrorNotice | null;
  busy: boolean;
  generate: () => void;
  /** Lines left out of the last BDS, shown in flow below the action. */
  feedback?: ReactNode;
}) {
  const completed = Boolean(result);

  return (
    <section className="panel bds-workbench" data-testid="cnss-workbench">
      <header className="bds-head">
        <div>
          <span className="eyebrow">ASSISTANT E-BDS · {period.period}</span>
          <h2>{t("app.controlerAvantDeRemettre")}</h2>
          <p>
            {t("app.bdsLead")}
          </p>
          <LegalTip rule="exportBds" />
          <LegalTip rule="cnss" />
          <LegalTip rule="cnssAffiliate" />
        </div>
        <span
          className={`bds-status ${readiness.canGenerate ? "ready" : "blocked"}`}
        >
          <Icon name={readiness.canGenerate ? "check" : "warning"} size={14} />
          {readiness.canGenerate ? t("app.pretAControler") : t("app.correctionRequise")}
        </span>
      </header>

      <CnssExportOptions />
      <div className="bds-layout">
        <ol className="bds-steps" aria-label={t("app.etapesDeGenerationBds")}>
          <li className={readiness.canGenerate ? "complete" : "blocked"}>
            <b>01</b>
            <span>
              <strong>{t("app.periodeEnregistree")}</strong>
              <small>
                {period.employeeCount.toLocaleString("fr")} salarié(s) · données
                PostgreSQL du mois
              </small>
            </span>
            <em>{readiness.canGenerate ? "PRÊT" : t("app.aCorriger2")}</em>
          </li>
          <li className={busy || completed ? "active" : "waiting"}>
            <b>02</b>
            <span>
              <strong>{t("app.preetabliCnss")}</strong>
              <small>
                {t("app.controleA00a03PeriodeEtOrdre")}
              </small>
            </span>
            <em>{busy ? "LECTURE" : completed ? t("app.valide") : t("app.aChoisir")}</em>
          </li>
          <li className={completed ? "complete" : "waiting"}>
            <b>03</b>
            <span>
              <strong>{t("app.fichierBds")}</strong>
              <small>{t("app.assemblageB00b06EtControleDes")}</small>
            </span>
            <em>{completed ? t("app.cree") : t("app.enAttente2")}</em>
          </li>
        </ol>

        <div className="bds-control">
          <div className="bds-summary">
            <span>
              <small>{t("app.salariesDuMois")}</small>
              <strong>{period.employeeCount.toLocaleString("fr")}</strong>
            </span>
            <span>
              <small>{t("app.entrantsReperes")}</small>
              <strong>{readiness.entrantCount.toLocaleString("fr")}</strong>
            </span>
            <span>
              <small>{t("app.blocages")}</small>
              <strong>{readiness.errors.length}</strong>
            </span>
          </div>

          {readiness.errors.map((notice) => (
            <BDSNotice key={notice.code} tone="error" notice={notice} />
          ))}
          {readiness.warnings.map((notice) => (
            <BDSNotice key={notice.code} tone="warning" notice={notice} />
          ))}
          {issue && (
            <BDSNotice
              tone={issue.cancelled ? "info" : "error"}
              notice={issue}
              role={issue.cancelled ? "status" : "alert"}
            />
          )}
          {result && (
            <div className="bds-result" role="status">
              <Icon name="check" size={20} />
              <div>
                <span className="eyebrow">{t("app.bdsGenereEtControle")}</span>
                <strong>
                  {result.employeeCount.toLocaleString("fr")} salariés ·{" "}
                  {result.entrantCount.toLocaleString("fr")} entrant(s)
                </strong>
                <small>{result.path}</small>
              </div>
              <b>{money(result.grossCentimes)}</b>
            </div>
          )}

          <div className="bds-action">
            <div>
              <strong>{t("app.leFichierSourceResteIntact")}</strong>
              <small>
                {t("app.bdsSafety")}
              </small>
            </div>
            <button
              className="button primary"
              onClick={generate}
              disabled={busy || !readiness.canGenerate}
            >
              {busy
                ? t("app.controleEnCours")
                : completed
                  ? t("app.genererANouveau")
                  : t("app.choisirEtGenerer")}
            </button>
          </div>
          {feedback}
          {result?.preEstablished?.length ? (
            <CNSSSituations key={`${result.path}-${result.preEstablished.map((line) => line.cnss + line.situation).join()}`} period={period.period} lines={result.preEstablished} />
          ) : null}
        </div>
      </div>
    </section>
  );
}

function BDSNotice({
  notice,
  tone,
  role,
}: {
  notice: {
    code: string;
    title: string;
    detail: string;
    employeeIDs?: string[];
  };
  tone: "error" | "warning" | "info";
  role?: "alert" | "status";
}) {

  return (
    <div className={`bds-notice ${tone}`} role={role}>
      <span>
        <Icon
          name={
            tone === "error"
              ? "warning"
              : tone === "warning"
                ? "clock"
                : "shield"
          }
          size={16}
        />
      </span>
      <div>
        <small>{notice.code}</small>
        <strong>{notice.title}</strong>
        <p>{notice.detail}</p>
        {notice.employeeIDs?.length ? (
          <em>Fiches : {notice.employeeIDs.join(", ")}</em>
        ) : null}
      </div>
    </div>
  );
}
function EmptyState() {

  return (
    <section className="panel empty-state">
      <span>
        <Icon name="calendar" size={26} />
      </span>
      <h2>{t("app.commencezParCreerUnMois")}</h2>
      <p>
        {t("app.emptyLead")}
      </p>
      <button
        className="button primary"
        onClick={() =>
          document
            .querySelector<HTMLButtonElement>(".top-actions .primary")
            ?.click()
        }
      >
        {t("app.creerUnMois")}
      </button>
    </section>
  );
}
function Brand({ light = false }: { light?: boolean }) {

  return (
    <div className={`brand ${light ? "light" : ""}`}>
      <img
        src={light ? whiteBrandLogo : brandLogo}
        alt="Radex Paie & RH — Gestion des Ressources Humaines"
      />
    </div>
  );
}
function CenteredError({ message, onRetry }: { message: string; onRetry?: () => void }) {

  return (
    <div className="boot error">
      <Brand />
      <h1>{t("app.impossibleDouvrirRadexPaieRh")}</h1>
      <p>{message}</p>
      {onRetry && (
        <div className="startup-actions">
          <button type="button" className="primary" onClick={onRetry}>
            {t("common.retry")}
          </button>
        </div>
      )}
    </div>
  );
}
